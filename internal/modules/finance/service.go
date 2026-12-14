// Package finance — moliya (MVP moduli 3): oylik hisob-fakturalar, to'lovlarni qabul
// qilish va taqsimlash, qarzdorlar, xarajatlar, kassa hisoboti, onlayn to'lov (Click).
//
// Hisob-faktura qoidalari:
//   - oylik fiks narx; har oyning billing_day (5) sanasida barcha o'quvchilarga birdan;
//   - to'lov muddati — due_day (10); undan keyin o'quvchi qarzdor;
//   - oy o'rtasida (billing_day dan keyin) qo'shilgan o'quvchiga darhol, qolgan darslar
//     soniga qarab proporsional hisob-faktura; keyingi oydan — hamma bilan birga;
//   - chegirma va tuzatishlar qo'lda: egasi summani o'zgartiradi yoki bekor qiladi.
package finance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
	"eduplatform/internal/platform/secret"
)

var (
	ErrNotFound  = errors.New("finance: topilmadi")
	ErrForbidden = errors.New("finance: ruxsat yo'q")
)

type ValidationError map[string]string

func (v ValidationError) Error() string {
	return fmt.Sprintf("finance: validatsiya: %v", map[string]string(v))
}

// StateError — amal joriy holatda mumkin emas.
type StateError struct{ Code string }

func (e *StateError) Error() string { return "finance: " + e.Code }

type Actor struct {
	UserID uuid.UUID
	IP     string
}

type Service struct {
	pool *pgxpool.Pool
	box  *secret.Box // nil bo'lsa onlayn to'lov sozlamalari ishlamaydi (worker)
	now  func() time.Time
}

func NewService(pool *pgxpool.Pool, box *secret.Box) *Service {
	return &Service{pool: pool, box: box, now: time.Now}
}

func (s *Service) tx(ctx context.Context, tenantID uuid.UUID, fn func(tx pgx.Tx, q *dbq.Queries) error) error {
	return db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error { return fn(tx, dbq.New(tx)) })
}

func record(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, actor Actor, action, entity, id string, data any) error {
	return audit.Record(ctx, tx, audit.Entry{TenantID: tenantID, ActorID: actor.UserID, Action: action, Entity: entity, EntityID: id, Data: data, IP: actor.IP})
}

// --- Sozlamalar ----------------------------------------------------------------

type Settings struct {
	BillingDay          int32 `json:"billing_day"`
	DueDay              int32 `json:"due_day"`
	FirstInvoiceDueDays int32 `json:"first_invoice_due_days"`
	RoundTo             int32 `json:"round_to"`
}

var DefaultSettings = Settings{BillingDay: 5, DueDay: 10, FirstInvoiceDueDays: 5, RoundTo: 1000}

func settings(ctx context.Context, q *dbq.Queries, tenantID uuid.UUID) (Settings, error) {
	r, err := q.GetFinanceSettings(ctx, tenantID)
	if db.IsNotFound(err) {
		return DefaultSettings, nil
	}
	if err != nil {
		return Settings{}, err
	}
	return Settings{BillingDay: r.BillingDay, DueDay: r.DueDay, FirstInvoiceDueDays: r.FirstInvoiceDueDays, RoundTo: r.RoundTo}, nil
}

func (s *Service) Settings(ctx context.Context, tenantID uuid.UUID) (out Settings, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		out, err = settings(ctx, q, tenantID)
		return err
	})
	return out, err
}

func (s *Service) SetSettings(ctx context.Context, tenantID uuid.UUID, actor Actor, in Settings) (Settings, error) {
	verr := ValidationError{}
	if in.BillingDay < 1 || in.BillingDay > 28 {
		verr["billing_day"] = "invalid"
	}
	if in.DueDay < in.BillingDay || in.DueDay > 28 {
		verr["due_day"] = "invalid"
	}
	if in.FirstInvoiceDueDays < 0 || in.FirstInvoiceDueDays > 60 {
		verr["first_invoice_due_days"] = "invalid"
	}
	switch in.RoundTo {
	case 1, 100, 500, 1000:
	default:
		verr["round_to"] = "invalid"
	}
	if len(verr) > 0 {
		return in, verr
	}
	err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		if _, err := q.UpsertFinanceSettings(ctx, dbq.UpsertFinanceSettingsParams{
			TenantID: tenantID, BillingDay: in.BillingDay, DueDay: in.DueDay, FirstInvoiceDueDays: in.FirstInvoiceDueDays, RoundTo: in.RoundTo,
		}); err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "update", "finance_settings", tenantID.String(), in)
	})
	return in, err
}

// --- Hisob-faktura chiqarish ---------------------------------------------------

type issueOpts struct {
	period   civil.Date
	kind     string
	issuedOn civil.Date
	due      civil.Date
}

// issue bitta a'zolik uchun hisob-faktura chiqaradi (bor bo'lsa — hech narsa qilmaydi).
// Qaytaradi: yangi hisob-faktura yoki nil.
func (s *Service) issue(ctx context.Context, tx pgx.Tx, q *dbq.Queries, set Settings, e dbq.BillableEnrollmentsRow,
	weekdays map[uuid.UUID][]int16, o issueOpts) (*dbq.Invoice, error) {
	if exists, err := q.InvoiceExists(ctx, dbq.InvoiceExistsParams{EnrollmentID: e.ID, Period: o.period}); err != nil || exists {
		return nil, err
	}
	// Ko'chirilgan o'quvchi: eski guruhda shu oy uchun allaqachon hisob chiqqan bo'lsa,
	// yangi guruhdagi birinchi oy uchun qayta hisoblanmaydi (oy oldindan to'langan).
	if e.TransferredFrom.Valid && o.kind == "first_month" {
		if exists, err := q.InvoiceExists(ctx, dbq.InvoiceExistsParams{EnrollmentID: e.TransferredFrom.UUID, Period: o.period}); err != nil || exists {
			return nil, err
		}
	}
	wd, ok := weekdays[e.GroupID]
	if !ok {
		sched, err := q.ListGroupSchedules(ctx, e.GroupID)
		if err != nil {
			return nil, err
		}
		for _, sl := range sched {
			wd = append(wd, sl.Weekday)
		}
		weekdays[e.GroupID] = wd
	}
	c := Compute(o.period, wd, Membership{
		Price: e.Price, Joined: e.JoinedAt, Left: e.LeftAt, FrozenFrom: e.FrozenFrom, FrozenUntil: e.FrozenUntil,
		GroupStart: e.GroupStart, GroupEnd: e.GroupEnd,
	}, int64(set.RoundTo))
	if c.Amount <= 0 {
		return nil, nil
	}
	inv, err := q.InsertInvoice(ctx, dbq.InsertInvoiceParams{
		TenantID: e.TenantID, StudentID: e.StudentID, EnrollmentID: e.ID, GroupID: e.GroupID, Period: o.period,
		Kind: o.kind, LessonsTotal: c.LessonsTotal, LessonsBilled: c.LessonsBilled, BaseAmount: c.BaseAmount,
		Amount: c.Amount, IssuedOn: o.issuedOn, DueDate: o.due,
	})
	if db.IsNotFound(err) { // parallel ishga tushirishda boshqasi ulgurdi
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// O'quvchida avvalgi ortiqcha to'lov bo'lsa — darhol shu hisob-fakturaga yoziladi.
	if err := applyCredit(ctx, q, inv.TenantID, inv.StudentID); err != nil {
		return nil, err
	}
	if err := events.Publish(ctx, tx, inv.TenantID, events.InvoiceIssued, inv.ID.String(), map[string]any{
		"invoice_id": inv.ID, "number": inv.Number, "student_id": inv.StudentID, "group_id": inv.GroupID,
		"period": inv.Period, "amount": inv.Amount, "due_date": inv.DueDate, "kind": inv.Kind,
	}); err != nil {
		return nil, err
	}
	return &inv, nil
}

type RunResult struct {
	Period  civil.Date `json:"period"`
	Issued  int        `json:"issued"`
	Overdue int        `json:"overdue"`
}

// RunTenant markaz uchun davriy ishlar (worker har 10 daqiqada chaqiradi, idempotent):
//   - billing_day kelgan bo'lsa — joriy oy hisob-fakturalari;
//   - muddati o'tgan hisob-fakturalar uchun invoice.overdue eventi (bir marta).
func (s *Service) RunTenant(ctx context.Context, tenantID uuid.UUID, tz string) (RunResult, error) {
	today := civil.Today(tz, s.now())
	res := RunResult{Period: MonthStart(today)}
	err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		set, err := settings(ctx, q, tenantID)
		if err != nil {
			return err
		}
		if today.Day() >= int(set.BillingDay) {
			n, err := s.generate(ctx, tx, q, set, res.Period, today, uuid.NullUUID{}, "monthly")
			if err != nil {
				return err
			}
			res.Issued = n
		}
		overdue, err := q.NewlyOverdueInvoices(ctx, today)
		if err != nil {
			return err
		}
		res.Overdue = len(overdue)
		for _, o := range overdue {
			if err := events.Publish(ctx, tx, tenantID, events.InvoiceOverdue, o.ID.String(), map[string]any{
				"invoice_id": o.ID, "number": o.Number, "student_id": o.StudentID, "group_id": o.GroupID,
				"period": o.Period, "debt": o.Amount - o.PaidAmount, "due_date": o.DueDate,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

// GenerateNow — qo'lda ishga tushirish (masalan, billing_day dan oldin yoki o'tgan oy uchun).
func (s *Service) GenerateNow(ctx context.Context, tenantID uuid.UUID, tz string, actor Actor, period civil.Date) (RunResult, error) {
	today := civil.Today(tz, s.now())
	period = MonthStart(period)
	if period.After(MonthStart(today)) {
		return RunResult{}, ValidationError{"period": "future"}
	}
	res := RunResult{Period: period}
	err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		set, err := settings(ctx, q, tenantID)
		if err != nil {
			return err
		}
		if res.Issued, err = s.generate(ctx, tx, q, set, period, today, uuid.NullUUID{}, "monthly"); err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "generate", "invoices", period.String(), res)
	})
	return res, err
}

func (s *Service) generate(ctx context.Context, tx pgx.Tx, q *dbq.Queries, set Settings, period, today civil.Date,
	enrollment uuid.NullUUID, kind string) (int, error) {
	rows, err := q.BillableEnrollments(ctx, dbq.BillableEnrollmentsParams{PeriodStart: period, PeriodEnd: MonthEnd(period), EnrollmentID: enrollment})
	if err != nil {
		return 0, err
	}
	due := maxDate(dayOf(period, set.DueDay), today)
	if kind == "first_month" {
		due = today.AddDays(int(set.FirstInvoiceDueDays))
	}
	weekdays := map[uuid.UUID][]int16{}
	n := 0
	for _, e := range rows {
		k := kind
		if kind == "first_month" && MonthStart(e.JoinedAt) != period {
			k = "monthly" // orqaga sanab qo'shilganda oldingi oylar
		}
		inv, err := s.issue(ctx, tx, q, set, e, weekdays, issueOpts{period: period, kind: k, issuedOn: today, due: due})
		if err != nil {
			return n, err
		}
		if inv != nil {
			n++
		}
	}
	return n, nil
}

// OnEnrollment — o'quvchi guruhga yozilganda (enrollment.created eventi).
// Shu oyning billing_day sanasi o'tib ketgan bo'lsa, birinchi hisob-faktura darhol chiqadi
// (qolgan darslar bo'yicha); aks holda u billing_day da hamma bilan birga chiqadi.
func (s *Service) OnEnrollment(ctx context.Context, tenantID uuid.UUID, tz string, enrollmentID uuid.UUID) (int, error) {
	today := civil.Today(tz, s.now())
	total := 0
	err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		set, err := settings(ctx, q, tenantID)
		if err != nil {
			return err
		}
		e, err := q.BillableEnrollments(ctx, dbq.BillableEnrollmentsParams{
			PeriodStart: civil.New(1970, 1, 1), PeriodEnd: civil.New(9999, 12, 31), EnrollmentID: uuid.NullUUID{UUID: enrollmentID, Valid: true},
		})
		if err != nil || len(e) == 0 {
			return err
		}
		current := MonthStart(today)
		for p := MonthStart(e[0].JoinedAt); !p.After(current); p = civil.Of(p.AddDate(0, 1, 0)) {
			if p.Equal(current) && today.Day() < int(set.BillingDay) {
				break // billing_day da umumiy hisob bilan chiqadi
			}
			n, err := s.generate(ctx, tx, q, set, p, today, uuid.NullUUID{UUID: enrollmentID, Valid: true}, "first_month")
			if err != nil {
				return err
			}
			total += n
		}
		return nil
	})
	return total, err
}

// --- To'lovlarni taqsimlash ----------------------------------------------------

type Allocation struct {
	InvoiceID uuid.UUID `json:"invoice_id"`
	Number    int64     `json:"number"`
	Amount    int64     `json:"amount"`
}

// allocate to'lovning bo'sh qismini o'quvchining ochiq hisob-fakturalariga yozadi:
// avval tanlangan hisob-fakturaga, keyin eng eskisidan boshlab. Qoldiq — balansda qoladi.
func allocate(ctx context.Context, q *dbq.Queries, tenantID, studentID, paymentID uuid.UUID, amount int64, preferred *uuid.UUID) ([]Allocation, error) {
	var out []Allocation
	pay := func(inv dbq.Invoice) error {
		due := inv.Amount - inv.PaidAmount
		if amount <= 0 || due <= 0 {
			return nil
		}
		x := min(due, amount)
		if err := q.InsertAllocation(ctx, dbq.InsertAllocationParams{TenantID: tenantID, PaymentID: paymentID, InvoiceID: inv.ID, Amount: x}); err != nil {
			return err
		}
		if _, err := q.AddInvoicePaid(ctx, dbq.AddInvoicePaidParams{ID: inv.ID, Delta: x}); err != nil {
			return err
		}
		amount -= x
		out = append(out, Allocation{InvoiceID: inv.ID, Number: inv.Number, Amount: x})
		return nil
	}
	if preferred != nil {
		inv, err := q.GetInvoiceForUpdate(ctx, *preferred)
		if err != nil {
			return nil, err
		}
		if inv.Status == "open" {
			if err := pay(inv); err != nil {
				return nil, err
			}
		}
	}
	if amount > 0 {
		open, err := q.OpenInvoicesForUpdate(ctx, studentID)
		if err != nil {
			return nil, err
		}
		for _, inv := range open {
			if preferred != nil && inv.ID == *preferred {
				continue
			}
			if err := pay(inv); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// applyCredit o'quvchining taqsimlanmagan to'lovlarini ochiq hisob-fakturalarga yozadi.
func applyCredit(ctx context.Context, q *dbq.Queries, tenantID, studentID uuid.UUID) error {
	credits, err := q.PaymentsWithCredit(ctx, studentID)
	if err != nil {
		return err
	}
	for _, c := range credits {
		if _, err := allocate(ctx, q, tenantID, studentID, c.ID, c.Remaining, nil); err != nil {
			return err
		}
	}
	return nil
}

func ptr[T any](v T) *T { return &v }
