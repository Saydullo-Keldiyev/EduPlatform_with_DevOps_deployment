package tenancy

// Integratsion test: obuna hayot sikli — 30 kunlik sinov, to'lov (muddat uzayadi),
// bekor qilish, imtiyoz va avtomatik to'xtatish, qo'lda to'xtatish, modul istisnolari
// va o'quvchilar limiti. TEST_DATABASE_URL kerak.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/modules/academic"
	"eduplatform/internal/modules/crm"
	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/subscription"
)

func setup(t *testing.T) (*Service, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL o'rnatilmagan")
	}
	pool, err := db.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return NewService(pool), pool
}

func onboard(t *testing.T, s *Service, pool *pgxpool.Pool, plan *uuid.UUID) uuid.UUID {
	t.Helper()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	var in OnboardInput
	in.Slug, in.Name, in.PlanID = "p-"+hex.EncodeToString(b), "Obuna Markazi", plan
	in.Owner.FullName, in.Owner.Phone, in.Owner.Password = "Egasi", "+998901000000", "test-parol-123"
	if errs := in.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	res, err := s.Onboard(context.Background(), in, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM tenants WHERE id = $1", res.Tenant.ID); err != nil {
			t.Errorf("sinov markazini o'chirish: %v", err)
		}
	})
	return res.Tenant.ID
}

func TestSubscriptionLifecycle(t *testing.T) {
	ctx := context.Background()
	s, pool := setup(t)
	admin := Admin{}
	id := onboard(t, s, pool, nil)
	today := subscription.Today(s.now())

	d, err := s.Tenant(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Tenant.Status != "trial" || d.Subscription.State != subscription.StateTrial || d.Subscription.DaysLeft != 30 || d.Subscription.PlanKey != "standard" {
		t.Fatalf("sinov: status %s, %+v", d.Tenant.Status, d.Subscription)
	}

	// To'lov sinov tugaganidan davom etadi (sinovning qolgan kunlari yo'qolmaydi): 2 oy.
	p, err := s.RecordPayment(ctx, id, admin, PaymentInput{Months: 2, Method: "bank"})
	if err != nil {
		t.Fatal(err)
	}
	trialEnd := today.AddDays(30)
	wantTo := civil.Of(trialEnd.AddDays(1).AddDate(0, 2, 0)).AddDays(-1)
	if p.Amount != 2*600000 || !p.PeriodFrom.Equal(trialEnd.AddDays(1)) || !p.PeriodTo.Equal(wantTo) {
		t.Fatalf("to'lov: %+v", p)
	}
	d, _ = s.Tenant(ctx, id)
	if d.Tenant.Status != "active" || d.Subscription.State != subscription.StateActive || d.Subscription.IsTrial {
		t.Fatalf("to'lovdan keyin: %s %+v", d.Tenant.Status, d.Subscription)
	}
	// Ikkinchi to'lov joriy muddat tugaganidan davom etadi.
	p2, err := s.RecordPayment(ctx, id, admin, PaymentInput{Months: 1, Method: "cash", Amount: 550000})
	if err != nil {
		t.Fatal(err)
	}
	if !p2.PeriodFrom.Equal(wantTo.AddDays(1)) || p2.Amount != 550000 {
		t.Fatalf("ikkinchi to'lov: %+v", p2)
	}
	// Faqat oxirgisini bekor qilish mumkin.
	if err := s.CancelPayment(ctx, p.ID, admin); !errors.Is(err, ErrNotLatest) {
		t.Fatalf("eski to'lovni bekor qilish: %v", err)
	}
	if err := s.CancelPayment(ctx, p2.ID, admin); err != nil {
		t.Fatal(err)
	}
	if err := s.CancelPayment(ctx, p.ID, admin); err != nil {
		t.Fatal(err)
	}
	d, _ = s.Tenant(ctx, id)
	if !d.Subscription.IsTrial || !d.Subscription.PaidUntil.Equal(today.AddDays(30)) || d.Tenant.Status != "trial" {
		t.Fatalf("bekor qilingach sinovga qaytishi kerak: %s %+v", d.Tenant.Status, d.Subscription)
	}

	// Muddat 3 kun oldin tugagan — imtiyozda, hali ishlaydi.
	past := today.AddDays(-3)
	sub := SubscriptionInput{PlanID: d.Subscription.PlanID, PaidUntil: &past}
	if d, err = s.UpdateSubscription(ctx, id, admin, sub); err != nil {
		t.Fatal(err)
	}
	if d.Subscription.State != subscription.StateGrace || d.Subscription.GraceLeft != 4 {
		t.Fatalf("imtiyoz: %+v", d.Subscription)
	}
	if n, _ := s.SuspendExpired(ctx); n != 0 {
		t.Fatalf("imtiyozdagi markaz to'xtatildi")
	}
	// 8 kun oldin — imtiyoz ham tugagan: worker to'xtatadi.
	past = today.AddDays(-8)
	if _, err := s.UpdateSubscription(ctx, id, admin, SubscriptionInput{PlanID: d.Subscription.PlanID, PaidUntil: &past}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.SuspendExpired(ctx); err != nil || n < 1 {
		t.Fatalf("to'xtatish: %d %v", n, err)
	}
	d, _ = s.Tenant(ctx, id)
	if d.Tenant.Status != "suspended" || d.Subscription.State != subscription.StateSuspended || *d.Subscription.Suspended != "unpaid" {
		t.Fatalf("to'xtatilgan bo'lishi kerak: %s %+v", d.Tenant.Status, d.Subscription)
	}
	if err := s.Activate(ctx, id, admin); !errors.Is(err, ErrExpired) {
		t.Fatalf("to'lovsiz faollashtirish: %v", err)
	}
	// To'lov qayta ochadi; muddat o'tib ketgani uchun yangi davr bugundan.
	if p3, err := s.RecordPayment(ctx, id, admin, PaymentInput{Months: 1, Method: "bank"}); err != nil {
		t.Fatal(err)
	} else if !p3.PeriodFrom.Equal(today) {
		t.Fatalf("uzilishdan keyin davr bugundan boshlanishi kerak: %v", p3.PeriodFrom)
	}
	if d, _ = s.Tenant(ctx, id); d.Tenant.Status != "active" || d.Subscription.Suspended != nil {
		t.Fatalf("to'lovdan keyin ochilishi kerak: %s %+v", d.Tenant.Status, d.Subscription)
	}

	// Qo'lda to'xtatish to'lov bilan ochilmaydi, faqat Activate bilan.
	if err := s.Suspend(ctx, id, admin); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordPayment(ctx, id, admin, PaymentInput{Months: 1, Method: "bank"}); err != nil {
		t.Fatal(err)
	}
	if d, _ = s.Tenant(ctx, id); d.Tenant.Status != "suspended" {
		t.Fatalf("qo'lda to'xtatilgan to'lov bilan ochilmasligi kerak: %s", d.Tenant.Status)
	}
	if err := s.Activate(ctx, id, admin); err != nil {
		t.Fatal(err)
	}
	if d, _ = s.Tenant(ctx, id); d.Tenant.Status != "active" {
		t.Fatalf("faollashtirish: %s", d.Tenant.Status)
	}

	// Validatsiya.
	if _, err := s.RecordPayment(ctx, id, admin, PaymentInput{Months: 0, Method: "crypto"}); err == nil {
		t.Error("noto'g'ri to'lov qabul qilindi")
	}
}

func TestFeaturesAndLimits(t *testing.T) {
	ctx := context.Background()
	s, pool := setup(t)
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	one := int32(1)
	plan, err := s.CreatePlan(ctx, PlanInput{Key: "t_" + hex.EncodeToString(b), Name: "Mini", Price: 100000, MaxStudents: &one, MaxBranches: &one, Features: []string{"telegram"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM plans WHERE id = $1", plan.ID) })
	if _, err := s.CreatePlan(ctx, PlanInput{Key: plan.Key, Name: "X"}); !errors.Is(err, ErrKeyTaken) {
		t.Fatalf("takror kalit: %v", err)
	}
	if _, err := s.CreatePlan(ctx, PlanInput{Key: "Bad Key", Name: "X", Features: []string{"ai"}}); err == nil {
		t.Fatal("noto'g'ri tarif qabul qilindi")
	}

	id := onboard(t, s, pool, &plan.ID)
	q := dbq.New(pool)
	if !subscription.Has(ctx, q, id, "telegram") || subscription.Has(ctx, q, id, "sms") {
		t.Fatal("tarif modullari noto'g'ri")
	}
	// Istisno: SMS qo'shimcha ochiladi, Telegram yopiladi.
	d, err := s.UpdateSubscription(ctx, id, Admin{}, SubscriptionInput{PlanID: plan.ID, FeatureOverrides: map[string]bool{"sms": true, "telegram": false}})
	if err != nil {
		t.Fatal(err)
	}
	if subscription.Has(ctx, q, id, "telegram") || !subscription.Has(ctx, q, id, "sms") || len(d.Subscription.Features) != 1 || d.Subscription.Features[0] != "sms" {
		t.Fatalf("istisnolar: %+v", d.Subscription.Features)
	}

	// O'quvchilar limiti: 1 ta.
	acad := academic.NewService(pool, crm.NewService(pool))
	var owner uuid.UUID
	_ = db.WithTenant(ctx, pool, id, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT id FROM users LIMIT 1").Scan(&owner)
	})
	actor := academic.Actor{UserID: owner, CanReadAll: true}
	name, phone := "Birinchi", "+998901112233"
	if _, err := acad.CreateStudent(ctx, id, "Asia/Tashkent", actor, academic.StudentInput{FullName: &name, ParentPhone: &phone}); err != nil {
		t.Fatal(err)
	}
	name = "Ikkinchi"
	if _, err := acad.CreateStudent(ctx, id, "Asia/Tashkent", actor, academic.StudentInput{FullName: &name, ParentPhone: &phone}); !errors.Is(err, subscription.ErrPlanLimit) {
		t.Fatalf("limitdan oshdi: %v", err)
	}
	// Qayta faollashtirish ham limitga kiradi: birinchisini nofaol qilib, ikkinchisini qo'shamiz,
	// keyin birinchisini qayta faollashtirish rad etiladi.
	var first uuid.UUID
	_ = db.WithTenant(ctx, pool, id, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT id FROM students WHERE full_name = 'Birinchi'").Scan(&first)
	})
	inactive, active := "inactive", "active"
	if _, err := acad.UpdateStudent(ctx, id, actor, first, academic.StudentInput{Status: &inactive}); err != nil {
		t.Fatal(err)
	}
	if _, err := acad.CreateStudent(ctx, id, "Asia/Tashkent", actor, academic.StudentInput{FullName: &name, ParentPhone: &phone}); err != nil {
		t.Fatal(err)
	}
	if _, err := acad.UpdateStudent(ctx, id, actor, first, academic.StudentInput{Status: &active}); !errors.Is(err, subscription.ErrPlanLimit) {
		t.Fatalf("qayta faollashtirish limitdan oshdi: %v", err)
	}

	// Filiallar limiti: 1 ta (markazda asosiy filial bor).
	if err := db.WithTenant(ctx, pool, id, func(tx pgx.Tx) error {
		return subscription.CheckBranchLimit(ctx, dbq.New(tx), id)
	}); !errors.Is(err, subscription.ErrBranchLimit) {
		t.Fatalf("filial limiti: %v", err)
	}

	// Platforma sozlamasi: bog'lanish.
	old, oldErr := dbq.New(pool).GetPlatformSetting(ctx, "support")
	t.Cleanup(func() {
		if oldErr == nil {
			_, _ = s.SetSettings(context.Background(), Settings{Support: old})
		} else {
			_, _ = pool.Exec(context.Background(), "DELETE FROM platform_settings WHERE key = 'support'")
		}
	})
	if _, err := s.SetSettings(ctx, Settings{Support: " +998 90 000 00 00 "}); err != nil {
		t.Fatal(err)
	}
	if got := s.Settings(ctx, "env-qiymat").Support; got != "+998 90 000 00 00" {
		t.Fatalf("sozlama: %q", got)
	}

	// Platforma ro'yxati va ko'rsatkichlar.
	rows, err := s.Tenants(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.ID == id {
			found = r.Students == 1 && r.Staff == 1 && r.State == subscription.StateTrial
		}
	}
	if !found {
		t.Error("ro'yxatda markaz/ko'rsatkichlar noto'g'ri")
	}
	if st, err := s.Stats(ctx); err != nil || st.Tenants < 1 {
		t.Fatalf("ko'rsatkichlar: %+v %v", st, err)
	}
}
