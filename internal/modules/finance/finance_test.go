package finance

// Integratsion test (TEST_DATABASE_URL kerak): oylik hisob-faktura, oy o'rtasida
// qo'shilish, to'lov taqsimoti, balans, qarzdorlar, egasi tuzatishlari, Click.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/modules/academic"
	"eduplatform/internal/modules/crm"
	"eduplatform/internal/modules/tenancy"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/secret"
)

const tz = "Asia/Tashkent"

type fx struct {
	t        *testing.T
	fin      *Service
	acad     *academic.Service
	tenantID uuid.UUID
	owner    Actor
	acActor  academic.Actor
	groupID  uuid.UUID
	group2   uuid.UUID
	clock    time.Time
}

func (f *fx) at(day string) { f.clock = dt(day).Add(9 * time.Hour) } // 14:00 Toshkent

func setup(t *testing.T) *fx {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL o'rnatilmagan")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	var in tenancy.OnboardInput
	in.Slug, in.Name = "f-"+hex.EncodeToString(b), "Finance test"
	in.Owner.FullName, in.Owner.Phone, in.Owner.Password = "Egasi", "+998901000000", "test-parol-123"
	if errs := in.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	res, err := tenancy.NewService(pool).Onboard(ctx, in, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Moliya jadvallari tenants'ga CASCADE emas — tartib bilan tozalaymiz.
		_ = db.WithTenant(context.Background(), pool, res.Tenant.ID, func(tx pgx.Tx) error {
			for _, tbl := range []string{"provider_callbacks", "click_transactions", "payment_allocations", "payments", "invoices"} {
				if _, err := tx.Exec(context.Background(), "DELETE FROM "+tbl); err != nil {
					return err
				}
			}
			return nil
		})
		_, _ = pool.Exec(context.Background(), "DELETE FROM tenants WHERE id = $1", res.Tenant.ID)
	})

	box, _ := secret.New("ZGV2LW9ubHktc2VjcmV0LWtleS0zMi1ieXRlcy1vayE=")
	f := &fx{t: t, fin: NewService(pool, box), acad: academic.NewService(pool, crm.NewService(pool)), tenantID: res.Tenant.ID,
		owner: Actor{UserID: res.OwnerID}, acActor: academic.Actor{UserID: res.OwnerID, CanReadAll: true}}
	f.fin.now = func() time.Time { return f.clock }
	f.at("2026-10-01")

	price := int64(400_000)
	name := "IELTS"
	course, err := f.acad.CreateCourse(ctx, f.tenantID, f.acActor, academic.CourseInput{Name: &name, MonthlyPrice: &price})
	if err != nil {
		t.Fatal(err)
	}
	mk := func(n string, slots []academic.SlotInput) uuid.UUID {
		st := "active"
		g, err := f.acad.CreateGroup(ctx, f.tenantID, f.acActor, academic.GroupInput{
			CourseID: &course.ID, Name: &n, Status: &st, StartDate: ptr(dt("2026-10-01")), Schedule: slots,
		})
		if err != nil {
			t.Fatal(err)
		}
		return g.ID
	}
	f.groupID = mk("G1", []academic.SlotInput{{Weekday: 1, StartTime: "14:00", EndTime: "15:30"}, {Weekday: 3, StartTime: "14:00", EndTime: "15:30"}, {Weekday: 5, StartTime: "14:00", EndTime: "15:30"}})
	f.group2 = mk("G2", []academic.SlotInput{{Weekday: 2, StartTime: "10:00", EndTime: "11:30"}})
	return f
}

// student o'quvchi yaratib guruhga yozadi va enrollment ID qaytaradi.
func (f *fx) student(name, phone string, group uuid.UUID, joined string) (uuid.UUID, uuid.UUID) {
	f.t.Helper()
	ctx := context.Background()
	st, err := f.acad.CreateStudent(ctx, f.tenantID, tz, f.acActor, academic.StudentInput{FullName: &name, Phone: &phone})
	if err != nil {
		f.t.Fatal(err)
	}
	e, err := f.acad.Enroll(ctx, f.tenantID, tz, f.acActor, group, academic.EnrollInput{StudentID: st.ID, JoinedAt: ptr(dt(joined))})
	if err != nil {
		f.t.Fatal(err)
	}
	return st.ID, e.ID
}

func (f *fx) invoices(student uuid.UUID) []dbq.ListInvoicesRow {
	f.t.Helper()
	v, err := f.fin.ListInvoices(context.Background(), f.tenantID, tz, InvoiceFilter{StudentID: &student, Limit: 50})
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

func (f *fx) run() RunResult {
	f.t.Helper()
	r, err := f.fin.RunTenant(context.Background(), f.tenantID, tz)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func TestFinanceFlow(t *testing.T) {
	ctx := context.Background()
	f := setup(t)

	a, _ := f.student("Ali", "901111111", f.groupID, "2026-10-01")
	f.at("2026-11-04")
	bID, bEnr := f.student("Bobur", "902222222", f.groupID, "2026-11-03")
	// 3-noyabrda qo'shildi, bugun 4-noyabr: birinchi hisob 5-sanada hamma bilan chiqadi.
	if n, err := f.fin.OnEnrollment(ctx, f.tenantID, tz, bEnr); err != nil || n != 0 {
		t.Fatalf("5-sanadan oldin birinchi hisob chiqmasligi kerak: n=%d err=%v", n, err)
	}

	t.Run("5-sanadan oldin hisob chiqmaydi, 5-sanada hammaga", func(t *testing.T) {
		if r := f.run(); r.Issued != 0 {
			t.Fatalf("4-noyabr: %d ta chiqdi", r.Issued)
		}
		f.at("2026-11-05")
		if r := f.run(); r.Issued != 2 {
			t.Fatalf("5-noyabr: %d ta, 2 kutilgan", r.Issued)
		}
		if r := f.run(); r.Issued != 0 {
			t.Fatal("qayta ishga tushirish takroriy hisob chiqardi")
		}
		ia := f.invoices(a)
		if len(ia) != 1 || ia[0].Amount != 400_000 || ia[0].DueDate.String() != "2026-11-10" || ia[0].Kind != "monthly" {
			t.Fatalf("Ali: %+v", ia)
		}
		ib := f.invoices(bID)
		// 13 darsdan 12 tasi (2-noyabr dushanba o'tib ketgan): 400000*12/13 = 369230 -> 369000
		if len(ib) != 1 || ib[0].LessonsBilled != 12 || ib[0].Amount != 369_000 {
			t.Fatalf("Bobur: %+v", ib)
		}
	})

	t.Run("oy o'rtasida qo'shilgan — darhol, qolgan darslar bo'yicha", func(t *testing.T) {
		f.at("2026-11-18")
		c, cEnr := f.student("Charos", "903333333", f.groupID, "2026-11-18")
		n, err := f.fin.OnEnrollment(ctx, f.tenantID, tz, cEnr)
		if err != nil || n != 1 {
			t.Fatalf("birinchi hisob: n=%d err=%v", n, err)
		}
		ic := f.invoices(c)
		if len(ic) != 1 || ic[0].Kind != "first_month" || ic[0].Amount != 185_000 || ic[0].DueDate.String() != "2026-11-23" {
			t.Fatalf("Charos: %+v", ic)
		}
	})

	t.Run("ko'chirilganda yangi guruhda shu oy qayta hisoblanmaydi", func(t *testing.T) {
		d, dEnr := f.student("Dilshod", "904444444", f.groupID, "2026-10-01")
		f.at("2026-11-18")
		if _, err := f.fin.GenerateNow(ctx, f.tenantID, tz, f.owner, dt("2026-11-01")); err != nil {
			t.Fatal(err)
		}
		e2, err := f.acad.Transfer(ctx, f.tenantID, f.acActor, dEnr, academic.TransferInput{ToGroupID: f.group2, Date: dt("2026-11-18")})
		if err != nil {
			t.Fatal(err)
		}
		if n, err := f.fin.OnEnrollment(ctx, f.tenantID, tz, e2.ID); err != nil || n != 0 {
			t.Fatalf("ko'chirish: n=%d err=%v", n, err)
		}
		if len(f.invoices(d)) != 1 {
			t.Fatal("Dilshodga bitta hisob bo'lishi kerak")
		}
	})

	var bigPay uuid.UUID
	t.Run("to'lov: qisman, ortiqcha — balansga, keyingi oyga o'tadi", func(t *testing.T) {
		inv := f.invoices(a)[0]
		r1, err := f.fin.RecordPayment(ctx, f.tenantID, f.owner, PaymentInput{StudentID: a, InvoiceID: &inv.ID, Amount: 200_000, Method: "cash"})
		if err != nil || r1.Credit != 0 || len(r1.Allocations) != 1 {
			t.Fatalf("qisman: %+v %v", r1, err)
		}
		r2, err := f.fin.RecordPayment(ctx, f.tenantID, f.owner, PaymentInput{StudentID: a, Amount: 250_000, Method: "card"})
		if err != nil || r2.Credit != 50_000 {
			t.Fatalf("ortiqcha: %+v %v", r2, err)
		}
		bigPay = r2.Payment.ID
		if f.invoices(a)[0].Status != "paid" {
			t.Fatal("noyabr yopilmadi")
		}
		f.at("2026-12-05")
		f.run()
		sf, err := f.fin.Student(ctx, f.tenantID, tz, a)
		if err != nil {
			t.Fatal(err)
		}
		// Dekabr: 400000, 50000 balansdan yozildi.
		if sf.Credit != 0 || sf.Debt != 350_000 || sf.Invoices[0].PaidAmount != 50_000 {
			t.Fatalf("dekabr: debt=%d credit=%d inv=%+v", sf.Debt, sf.Credit, sf.Invoices[0])
		}
	})

	t.Run("qarzdorlar va muddat o'tgani eventi", func(t *testing.T) {
		// 5-dekabrdagi ishga tushirish noyabrning to'lanmagan hisoblarini allaqachon belgilagan:
		// Bobur (10-noyabr), Dilshod (18-noyabr), Charos (23-noyabr).
		if n := f.countEvents("invoice.overdue"); n != 3 {
			t.Fatalf("invoice.overdue eventlari: %d, 3 kutilgan", n)
		}
		if again := f.run(); again.Overdue != 0 {
			t.Fatal("overdue eventi takrorlandi")
		}
		ds, err := f.fin.Debtors(ctx, f.tenantID, tz, 50, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, d := range ds {
			if d.StudentID == bID && d.OverdueAmount == 369_000 {
				found = true
			}
			if d.StudentID == a {
				t.Fatal("to'lagan Ali qarzdor bo'lmasligi kerak")
			}
		}
		if !found {
			t.Fatalf("Bobur qarzdorlar ro'yxatida yo'q: %+v", ds)
		}
	})

	t.Run("egasi: chegirma va to'lovni bekor qilish", func(t *testing.T) {
		inv := f.invoices(bID)[0]
		if _, err := f.fin.AdjustInvoice(ctx, f.tenantID, f.owner, inv.ID, 300_000, ""); err == nil {
			t.Fatal("sababsiz tuzatish rad etilishi kerak")
		}
		adj, err := f.fin.AdjustInvoice(ctx, f.tenantID, f.owner, inv.ID, 300_000, "Aka-uka chegirmasi")
		if err != nil || adj.Amount != 300_000 {
			t.Fatalf("chegirma: %+v %v", adj, err)
		}
		// Alining 250 000 lik to'lovi bekor: noyabr qayta ochiladi, dekabrdagi 50 000 ham qaytadi.
		if _, err := f.fin.CancelPayment(ctx, f.tenantID, f.owner, bigPay, "Xato kiritildi"); err != nil {
			t.Fatal(err)
		}
		ia := f.invoices(a) // dekabr, noyabr
		if ia[0].PaidAmount != 0 || ia[1].PaidAmount != 200_000 || ia[1].Status != "open" {
			t.Fatalf("bekor qilish: dek=%d noy=%d %s", ia[0].PaidAmount, ia[1].PaidAmount, ia[1].Status)
		}
		var se *StateError
		if _, err := f.fin.CancelInvoice(ctx, f.tenantID, f.owner, ia[1].ID, "x"); !errors.As(err, &se) || se.Code != "invoice_has_payments" {
			t.Fatalf("to'lovli hisobni bekor qilish: %v", err)
		}
	})

	t.Run("Click: prepare, complete, takror, imzo, summa", func(t *testing.T) {
		if _, err := f.fin.SetClickConfig(ctx, f.tenantID, f.owner, ClickConfigInput{ServiceID: 111, MerchantID: 222, MerchantUserID: 333, SecretKey: "click-secret-key"}); err != nil {
			t.Fatal(err)
		}
		inv := f.invoices(bID)[0] // 300 000, ochiq
		link, err := f.fin.ClickPayLink(ctx, f.tenantID, inv.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(link)
		if u.Query().Get("amount") != "300000" || u.Query().Get("transaction_param") != strconv.FormatInt(inv.Number, 10) {
			t.Fatalf("havola: %s", link)
		}
		req := func(action, prepareID, amount string) ClickRequest {
			r := ClickRequest{ClickTransID: "9001", ServiceID: "111", ClickPaydocID: "77", MerchantTransID: strconv.FormatInt(inv.Number, 10),
				MerchantPrepareID: prepareID, Amount: amount, Action: action, Error: "0", SignTime: "2026-11-18 10:00:00"}
			r.SignString = ClickSign(r, "click-secret-key")
			return r
		}
		bad := req("0", "", "300000")
		bad.SignString = "deadbeef"
		if r := f.fin.HandleClick(ctx, f.tenantID, "prepare", bad); r.Error != clickSignFailed {
			t.Fatalf("imzo: %+v", r)
		}
		if r := f.fin.HandleClick(ctx, f.tenantID, "prepare", req("0", "", "299000")); r.Error != clickBadAmount {
			t.Fatalf("summa: %+v", r)
		}
		p := f.fin.HandleClick(ctx, f.tenantID, "prepare", req("0", "", "300000.00"))
		if p.Error != 0 || p.MerchantPrepareID == 0 {
			t.Fatalf("prepare: %+v", p)
		}
		pid := strconv.FormatInt(p.MerchantPrepareID, 10)
		c := f.fin.HandleClick(ctx, f.tenantID, "complete", req("1", pid, "300000.00"))
		if c.Error != 0 || c.MerchantConfirmID == 0 {
			t.Fatalf("complete: %+v", c)
		}
		if again := f.fin.HandleClick(ctx, f.tenantID, "complete", req("1", pid, "300000.00")); again.Error != clickAlreadyPaid {
			t.Fatalf("takroriy complete: %+v", again)
		}
		if got := f.invoices(bID)[0]; got.Status != "paid" {
			t.Fatalf("Click to'lovidan keyin: %s", got.Status)
		}
		var se *StateError
		ps, _ := f.fin.ListPayments(ctx, f.tenantID, PaymentFilter{StudentID: &bID, From: time.Unix(0, 0), To: f.clock.Add(time.Hour), Limit: 10})
		if len(ps) != 1 || ps[0].Method != "click" {
			t.Fatalf("Click to'lovi: %+v", ps)
		}
		if _, err := f.fin.CancelPayment(ctx, f.tenantID, f.owner, ps[0].ID, "x"); !errors.As(err, &se) || se.Code != "online_payment" {
			t.Fatalf("onlayn to'lovni kassada bekor qilib bo'lmasligi kerak: %v", err)
		}
	})

	t.Run("kassa hisoboti", func(t *testing.T) {
		if _, err := f.fin.CreateExpense(ctx, f.tenantID, tz, f.owner, ExpenseInput{Category: "Ijara", Amount: 100_000, SpentOn: ptr(dt("2026-11-15"))}); err != nil {
			t.Fatal(err)
		}
		rep, err := f.fin.Cash(ctx, f.tenantID, tz, dt("2026-11-01"), dt("2026-12-06"))
		if err != nil {
			t.Fatal(err)
		}
		// Kassada: 200 000 naqd (Ali), 300 000 Click (Bobur); 250 000 karta bekor qilingan.
		if rep.TotalIn != 500_000 || rep.TotalOut != 100_000 || rep.CashInHand != 100_000 {
			t.Fatalf("kassa: %+v", rep)
		}
	})
}

func (f *fx) countEvents(typ string) int {
	f.t.Helper()
	var n int
	err := db.WithTenant(context.Background(), f.fin.pool, f.tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM outbox WHERE event_type = $1", typ).Scan(&n)
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return n
}
