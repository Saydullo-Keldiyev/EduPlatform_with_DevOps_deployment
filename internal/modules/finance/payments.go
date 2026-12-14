package finance

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
)

// Qo'lda qabul qilinadigan to'lov turlari (onlayn to'lovlar faqat to'lov tizimidan keladi).
var manualMethods = map[string]bool{"cash": true, "card": true, "transfer": true}

type PaymentInput struct {
	StudentID uuid.UUID  `json:"student_id"`
	InvoiceID *uuid.UUID `json:"invoice_id"` // ixtiyoriy: avval shu hisob-fakturaga
	Amount    int64      `json:"amount"`
	Method    string     `json:"method"` // cash | card | transfer
	PaidAt    *time.Time `json:"paid_at"`
	Comment   string     `json:"comment"`
}

type PaymentResult struct {
	Payment     dbq.Payment  `json:"payment"`
	Allocations []Allocation `json:"allocations"`
	Credit      int64        `json:"credit"` // taqsimlanmay balansda qolgan summa
}

// RecordPayment kassada (naqd, karta, o'tkazma) qabul qilingan to'lovni yozadi.
func (s *Service) RecordPayment(ctx context.Context, tenantID uuid.UUID, actor Actor, in PaymentInput) (out PaymentResult, err error) {
	verr := ValidationError{}
	if in.Amount <= 0 {
		verr["amount"] = "invalid"
	}
	if !manualMethods[in.Method] {
		verr["method"] = "invalid"
	}
	paidAt := s.now()
	if in.PaidAt != nil {
		if in.PaidAt.After(paidAt.Add(time.Minute)) {
			verr["paid_at"] = "future"
		}
		paidAt = *in.PaidAt
	}
	if len(verr) > 0 {
		return out, verr
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		if _, err := q.GetStudent(ctx, in.StudentID); db.IsNotFound(err) {
			return ValidationError{"student_id": "invalid"}
		} else if err != nil {
			return err
		}
		if in.InvoiceID != nil {
			inv, err := q.GetInvoice(ctx, *in.InvoiceID)
			if db.IsNotFound(err) || (err == nil && inv.StudentID != in.StudentID) {
				return ValidationError{"invoice_id": "invalid"}
			}
			if err != nil {
				return err
			}
		}
		out, err = s.pay(ctx, tx, q, tenantID, actor, in.StudentID, in.Amount, in.Method, nil, paidAt, in.Comment, in.InvoiceID)
		return err
	})
	return out, err
}

func (s *Service) pay(ctx context.Context, tx pgx.Tx, q *dbq.Queries, tenantID uuid.UUID, actor Actor, studentID uuid.UUID,
	amount int64, method string, providerTxn *string, paidAt time.Time, comment string, invoice *uuid.UUID) (PaymentResult, error) {
	var out PaymentResult
	p, err := q.InsertPayment(ctx, dbq.InsertPaymentParams{
		TenantID: tenantID, StudentID: studentID, Amount: amount, Method: method, ProviderTxnID: providerTxn,
		PaidAt: paidAt, ReceivedBy: uuid.NullUUID{UUID: actor.UserID, Valid: actor.UserID != uuid.Nil}, Comment: strPtr(comment),
	})
	if err != nil {
		return out, err
	}
	out.Payment = p
	if out.Allocations, err = allocate(ctx, q, tenantID, studentID, p.ID, amount, invoice); err != nil {
		return out, err
	}
	out.Credit = amount
	for _, a := range out.Allocations {
		out.Credit -= a.Amount
	}
	if err := record(ctx, tx, tenantID, actor, "create", "payment", p.ID.String(), map[string]any{
		"amount": amount, "method": method, "student_id": studentID,
	}); err != nil {
		return out, err
	}
	return out, events.Publish(ctx, tx, tenantID, events.PaymentReceived, p.ID.String(), map[string]any{
		"payment_id": p.ID, "number": p.Number, "student_id": studentID, "amount": amount, "method": method,
		"allocations": out.Allocations, "credit": out.Credit,
	})
}

// PayInvoice — "to'landi" deb belgilash: hisob-fakturaning qolgan summasi (yoki berilgan
// summa) uchun to'lov yoziladi.
func (s *Service) PayInvoice(ctx context.Context, tenantID uuid.UUID, actor Actor, invoiceID uuid.UUID, method string, amount int64, comment string) (out PaymentResult, err error) {
	if !manualMethods[method] {
		return out, ValidationError{"method": "invalid"}
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		inv, err := q.GetInvoiceForUpdate(ctx, invoiceID)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if inv.Status != "open" {
			return &StateError{Code: "invoice_not_open"}
		}
		if amount <= 0 {
			amount = inv.Amount - inv.PaidAmount
		}
		out, err = s.pay(ctx, tx, q, tenantID, actor, inv.StudentID, amount, method, nil, s.now(), comment, &inv.ID)
		return err
	})
	return out, err
}

// AdjustInvoice — chegirma yoki tuzatish (faqat egasi). Yangi summa to'langandan kam bo'lmasin.
func (s *Service) AdjustInvoice(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, amount int64, reason string) (out dbq.Invoice, err error) {
	reason = strings.TrimSpace(reason)
	if amount < 0 {
		return out, ValidationError{"amount": "invalid"}
	}
	if reason == "" {
		return out, ValidationError{"reason": "required"}
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		inv, err := q.GetInvoiceForUpdate(ctx, id)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if inv.Status == "cancelled" {
			return &StateError{Code: "invoice_cancelled"}
		}
		if amount < inv.PaidAmount {
			return ValidationError{"amount": "less_than_paid"}
		}
		if out, err = q.AdjustInvoice(ctx, dbq.AdjustInvoiceParams{
			ID: id, Amount: amount, Reason: &reason, AdjustedBy: uuid.NullUUID{UUID: actor.UserID, Valid: true},
		}); err != nil {
			return err
		}
		if err := applyCredit(ctx, q, tenantID, inv.StudentID); err != nil {
			return err
		}
		if out, err = q.GetInvoice(ctx, id); err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "adjust", "invoice", id.String(), map[string]any{
			"from": inv.Amount, "to": amount, "reason": reason,
		})
	})
	return out, err
}

// CancelInvoice — hisob-fakturani bekor qilish (faqat to'lov yozilmagan bo'lsa).
func (s *Service) CancelInvoice(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, reason string) (out dbq.Invoice, err error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return out, ValidationError{"reason": "required"}
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		inv, err := q.GetInvoiceForUpdate(ctx, id)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if inv.Status == "cancelled" {
			out = inv
			return nil
		}
		if inv.PaidAmount > 0 {
			return &StateError{Code: "invoice_has_payments"}
		}
		if out, err = q.CancelInvoice(ctx, dbq.CancelInvoiceParams{
			ID: id, Reason: &reason, AdjustedBy: uuid.NullUUID{UUID: actor.UserID, Valid: true},
		}); err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "cancel", "invoice", id.String(), map[string]any{"reason": reason})
	})
	return out, err
}

// CancelPayment — xato kiritilgan kassa to'lovini bekor qilish (faqat egasi).
// Onlayn to'lovlar faqat to'lov tizimi orqali qaytariladi.
func (s *Service) CancelPayment(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, reason string) (out dbq.Payment, err error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return out, ValidationError{"reason": "required"}
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		p, err := q.GetPaymentForUpdate(ctx, id)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if p.Status == "cancelled" {
			out = p
			return nil
		}
		if !manualMethods[p.Method] {
			return &StateError{Code: "online_payment"}
		}
		allocs, err := q.PaymentAllocations(ctx, id)
		if err != nil {
			return err
		}
		for _, a := range allocs {
			if _, err := q.GetInvoiceForUpdate(ctx, a.InvoiceID); err != nil {
				return err
			}
			if _, err := q.AddInvoicePaid(ctx, dbq.AddInvoicePaidParams{ID: a.InvoiceID, Delta: -a.Amount}); err != nil {
				return err
			}
		}
		if err := q.DeletePaymentAllocations(ctx, id); err != nil {
			return err
		}
		if out, err = q.CancelPayment(ctx, dbq.CancelPaymentParams{ID: id, CancelReason: &reason}); err != nil {
			return err
		}
		// Boshqa ortiqcha to'lovlar bo'shagan hisob-fakturalarni yopadi.
		if err := applyCredit(ctx, q, tenantID, p.StudentID); err != nil {
			return err
		}
		if err := record(ctx, tx, tenantID, actor, "cancel", "payment", id.String(), map[string]any{"reason": reason, "amount": p.Amount}); err != nil {
			return err
		}
		return events.Publish(ctx, tx, tenantID, events.PaymentCancelled, id.String(), map[string]any{
			"payment_id": id, "student_id": p.StudentID, "amount": p.Amount, "reason": reason,
		})
	})
	return out, err
}

// --- Ko'rish -------------------------------------------------------------------

type InvoiceFilter struct {
	StudentID   *uuid.UUID
	Status      string
	Period      *civil.Date
	OverdueOnly bool
	Limit       int32
	Offset      int32
}

func (s *Service) ListInvoices(ctx context.Context, tenantID uuid.UUID, tz string, f InvoiceFilter) (out []dbq.ListInvoicesRow, err error) {
	var period *civil.Date
	if f.Period != nil {
		period = ptr(MonthStart(*f.Period))
	}
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		out, err = q.ListInvoices(ctx, dbq.ListInvoicesParams{
			StudentID: nullUUID(f.StudentID), Status: strPtr(f.Status), Period: period, OverdueOnly: f.OverdueOnly,
			Today: civil.Today(tz, s.now()), Lim: f.Limit, Off: f.Offset,
		})
		return err
	})
	return out, err
}

type PaymentFilter struct {
	StudentID *uuid.UUID
	Method    string
	From, To  time.Time
	Limit     int32
	Offset    int32
}

func (s *Service) ListPayments(ctx context.Context, tenantID uuid.UUID, f PaymentFilter) (out []dbq.ListPaymentsRow, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		out, err = q.ListPayments(ctx, dbq.ListPaymentsParams{
			StudentID: nullUUID(f.StudentID), Method: strPtr(f.Method), FromTs: f.From, ToTs: f.To, Lim: f.Limit, Off: f.Offset,
		})
		return err
	})
	return out, err
}

type StudentFinance struct {
	Debt     int64                 `json:"debt"`     // jami to'lanmagan
	Overdue  int64                 `json:"overdue"`  // muddati o'tgan qismi
	Credit   int64                 `json:"credit"`   // oldindan to'langan (balans)
	Invoices []dbq.ListInvoicesRow `json:"invoices"` // oxirgi 24
	Payments []dbq.ListPaymentsRow `json:"payments"` // oxirgi 50
}

func (s *Service) Student(ctx context.Context, tenantID uuid.UUID, tz string, studentID uuid.UUID) (out StudentFinance, err error) {
	today := civil.Today(tz, s.now())
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if _, err := q.GetStudent(ctx, studentID); db.IsNotFound(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		b, err := q.StudentBalance(ctx, dbq.StudentBalanceParams{StudentID: studentID, Today: today})
		if err != nil {
			return err
		}
		out.Debt, out.Overdue, out.Credit = b.Debt, b.Overdue, b.Credit
		id := uuid.NullUUID{UUID: studentID, Valid: true}
		if out.Invoices, err = q.ListInvoices(ctx, dbq.ListInvoicesParams{StudentID: id, Today: today, Lim: 24}); err != nil {
			return err
		}
		out.Payments, err = q.ListPayments(ctx, dbq.ListPaymentsParams{
			StudentID: id, FromTs: time.Unix(0, 0), ToTs: s.now().Add(24 * time.Hour), Lim: 50,
		})
		return err
	})
	return out, err
}

func (s *Service) Debtors(ctx context.Context, tenantID uuid.UUID, tz string, limit, offset int32) (out []dbq.DebtorsRow, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		out, err = q.Debtors(ctx, dbq.DebtorsParams{Today: civil.Today(tz, s.now()), Lim: limit, Off: offset})
		return err
	})
	return out, err
}

// --- Xarajatlar va kassa -------------------------------------------------------

type ExpenseInput struct {
	BranchID *uuid.UUID  `json:"branch_id"`
	Category string      `json:"category"` // ijara, oylik, reklama, kommunal, ...
	Amount   int64       `json:"amount"`
	SpentOn  *civil.Date `json:"spent_on"` // standart: bugun
	Comment  string      `json:"comment"`
}

func (s *Service) CreateExpense(ctx context.Context, tenantID uuid.UUID, tz string, actor Actor, in ExpenseInput) (out dbq.Expense, err error) {
	verr := ValidationError{}
	in.Category = strings.TrimSpace(strings.ToLower(in.Category))
	if in.Category == "" || len([]rune(in.Category)) > 60 {
		verr["category"] = "required"
	}
	if in.Amount <= 0 {
		verr["amount"] = "invalid"
	}
	today := civil.Today(tz, s.now())
	spent := today
	if in.SpentOn != nil && !in.SpentOn.IsZero() {
		if in.SpentOn.After(today) {
			verr["spent_on"] = "future"
		}
		spent = *in.SpentOn
	}
	if len(verr) > 0 {
		return out, verr
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		out, err = q.InsertExpense(ctx, dbq.InsertExpenseParams{
			TenantID: tenantID, BranchID: nullUUID(in.BranchID), Category: in.Category, Amount: in.Amount,
			SpentOn: spent, Comment: strPtr(in.Comment), CreatedBy: uuid.NullUUID{UUID: actor.UserID, Valid: true},
		})
		if db.IsFKViolation(err) {
			return ValidationError{"branch_id": "invalid"}
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "create", "expense", out.ID.String(), in)
	})
	return out, err
}

func (s *Service) ListExpenses(ctx context.Context, tenantID uuid.UUID, from, to civil.Date, category string) (out []dbq.Expense, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		out, err = q.ListExpenses(ctx, dbq.ListExpensesParams{FromDate: from, ToDate: to, Category: strPtr(category)})
		return err
	})
	return out, err
}

func (s *Service) DeleteExpense(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID) error {
	return s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		e, err := q.DeleteExpense(ctx, id)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "delete", "expense", id.String(), map[string]any{"amount": e.Amount, "category": e.Category})
	})
}

type CashReport struct {
	From       civil.Date                  `json:"from"`
	To         civil.Date                  `json:"to"`
	Income     []dbq.CashByMethodRow       `json:"income"`   // to'lov turlari bo'yicha
	Expenses   []dbq.ExpensesByCategoryRow `json:"expenses"` // toifalar bo'yicha
	TotalIn    int64                       `json:"total_in"`
	TotalOut   int64                       `json:"total_out"`
	Net        int64                       `json:"net"`
	CashInHand int64                       `json:"cash_in_hand"` // naqd tushum (xarajatlar naqd deb hisoblanadi)
}

// Cash [from, to) oralig'idagi kassa hisoboti (sanalar markaz vaqt zonasida).
func (s *Service) Cash(ctx context.Context, tenantID uuid.UUID, tz string, from, to civil.Date) (out CashReport, err error) {
	loc, lerr := time.LoadLocation(tz)
	if lerr != nil {
		loc = time.UTC
	}
	fromTs := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	toTs := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, loc)
	out.From, out.To = from, to
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if out.Income, err = q.CashByMethod(ctx, dbq.CashByMethodParams{FromTs: fromTs, ToTs: toTs}); err != nil {
			return err
		}
		out.Expenses, err = q.ExpensesByCategory(ctx, dbq.ExpensesByCategoryParams{FromDate: from, ToDate: to})
		return err
	})
	var cash int64
	for _, r := range out.Income {
		out.TotalIn += r.Total
		if r.Method == "cash" {
			cash = r.Total
		}
	}
	for _, r := range out.Expenses {
		out.TotalOut += r.Total
	}
	out.Net = out.TotalIn - out.TotalOut
	out.CashInHand = cash - out.TotalOut
	return out, err
}

func strPtr(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func nullUUID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}
