package tenancy

// SuperAdmin: tariflar, markaz obunasi, qo'lda qayd etiladigan obuna to'lovlari,
// to'xtatish/faollashtirish va umumiy ko'rsatkichlar.

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/subscription"
)

var (
	ErrNotFound       = errors.New("tenancy: topilmadi")
	ErrKeyTaken       = errors.New("tenancy: tarif kaliti band")
	ErrNotLatest      = errors.New("tenancy: faqat oxirgi to'lovni bekor qilish mumkin")
	ErrExpired        = errors.New("tenancy: obuna muddati (imtiyoz bilan) tugagan")
	ErrAlreadyRevoked = errors.New("tenancy: to'lov allaqachon bekor qilingan")
)

type ValidationError map[string]string

func (v ValidationError) Error() string { return "tenancy: validatsiya" }

// Admin — amalni bajargan SuperAdmin.
type Admin struct {
	ID uuid.UUID
	IP string
}

func (s *Service) now() time.Time { return time.Now() }

// tenantTx — platforma amali markaz kontekstida (audit_log RLS ostida).
func (s *Service) tenantTx(ctx context.Context, tenantID uuid.UUID, fn func(tx pgx.Tx, q *dbq.Queries) error) error {
	return db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error { return fn(tx, dbq.New(tx)) })
}

func record(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, a Admin, action string, data map[string]any) error {
	data["platform_admin_id"] = a.ID
	return audit.Record(ctx, tx, audit.Entry{
		TenantID: tenantID, Action: action, Entity: "subscription", EntityID: tenantID.String(), Data: data, IP: a.IP,
	})
}

// --- Tariflar ------------------------------------------------------------------

type PlanInput struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Price       int64    `json:"price"`
	MaxStudents *int32   `json:"max_students"`
	MaxBranches *int32   `json:"max_branches"`
	Features    []string `json:"features"`
	IsActive    *bool    `json:"is_active"`
	Position    int32    `json:"position"`
}

var planKeyRe = regexp.MustCompile(`^[a-z0-9_]{2,30}$`)

func (in *PlanInput) validate(creating bool) ValidationError {
	v := ValidationError{}
	in.Key = strings.ToLower(strings.TrimSpace(in.Key))
	if creating && !planKeyRe.MatchString(in.Key) {
		v["key"] = "invalid"
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 60 {
		v["name"] = "required"
	}
	if in.Price < 0 {
		v["price"] = "invalid"
	}
	if in.MaxStudents != nil && *in.MaxStudents <= 0 {
		v["max_students"] = "invalid"
	}
	if in.MaxBranches != nil && *in.MaxBranches <= 0 {
		v["max_branches"] = "invalid"
	}
	feats := []string{}
	for _, f := range in.Features {
		if !slices.Contains(subscription.Features, f) {
			v["features"] = "invalid"
		} else if !slices.Contains(feats, f) {
			feats = append(feats, f)
		}
	}
	in.Features = feats
	if in.IsActive == nil {
		t := true
		in.IsActive = &t
	}
	return v
}

func (s *Service) Plans(ctx context.Context) ([]dbq.Plan, error) {
	return dbq.New(s.pool).ListPlans(ctx)
}

func (s *Service) CreatePlan(ctx context.Context, in PlanInput) (dbq.Plan, error) {
	if v := in.validate(true); len(v) > 0 {
		return dbq.Plan{}, v
	}
	p, err := dbq.New(s.pool).CreatePlan(ctx, dbq.CreatePlanParams{
		Key: in.Key, Name: in.Name, Price: in.Price, MaxStudents: in.MaxStudents, MaxBranches: in.MaxBranches,
		Features: in.Features, IsActive: *in.IsActive, Position: in.Position,
	})
	if db.IsUniqueViolation(err) {
		return p, ErrKeyTaken
	}
	return p, err
}

func (s *Service) UpdatePlan(ctx context.Context, id uuid.UUID, in PlanInput) (dbq.Plan, error) {
	if v := in.validate(false); len(v) > 0 {
		return dbq.Plan{}, v
	}
	p, err := dbq.New(s.pool).UpdatePlan(ctx, dbq.UpdatePlanParams{
		ID: id, Name: in.Name, Price: in.Price, MaxStudents: in.MaxStudents, MaxBranches: in.MaxBranches,
		Features: in.Features, IsActive: *in.IsActive, Position: in.Position,
	})
	if db.IsNotFound(err) {
		return p, ErrNotFound
	}
	return p, err
}

// --- Markazlar -----------------------------------------------------------------

type TenantRow struct {
	dbq.PlatformTenantsRow
	State     string `json:"state"`
	DaysLeft  int    `json:"days_left"`
	GraceLeft int    `json:"grace_left"`
}

func (s *Service) Tenants(ctx context.Context) ([]TenantRow, error) {
	rows, err := dbq.New(s.pool).PlatformTenants(ctx)
	if err != nil {
		return nil, err
	}
	today := subscription.Today(s.now())
	out := make([]TenantRow, len(rows))
	for i, r := range rows {
		st, dl, gl := subscription.State(r.Status, r.IsTrial, r.PaidUntil, today)
		out[i] = TenantRow{PlatformTenantsRow: r, State: st, DaysLeft: dl, GraceLeft: gl}
	}
	return out, nil
}

type TenantDetail struct {
	Tenant       dbq.Tenant                        `json:"tenant"`
	Subscription subscription.Summary              `json:"subscription"`
	Overrides    map[string]bool                   `json:"feature_overrides"`
	Note         *string                           `json:"note"`
	Usage        *TenantRow                        `json:"usage"`
	Payments     []dbq.ListSubscriptionPaymentsRow `json:"payments"`
}

func (s *Service) Tenant(ctx context.Context, id uuid.UUID) (out TenantDetail, err error) {
	q := dbq.New(s.pool)
	if out.Tenant, err = q.GetTenant(ctx, id); db.IsNotFound(err) {
		return out, ErrNotFound
	} else if err != nil {
		return out, err
	}
	row, err := q.GetSubscription(ctx, id)
	if err != nil {
		return out, err
	}
	out.Subscription = subscription.FromRow(row, subscription.Today(s.now()))
	out.Overrides = map[string]bool{}
	_ = json.Unmarshal(row.FeatureOverrides, &out.Overrides)
	out.Note = row.Note
	if out.Payments, err = q.ListSubscriptionPayments(ctx, id); err != nil {
		return out, err
	}
	rows, err := s.Tenants(ctx)
	if err != nil {
		return out, err
	}
	for i := range rows {
		if rows[i].ID == id {
			out.Usage = &rows[i]
		}
	}
	return out, nil
}

type SubscriptionInput struct {
	PlanID           uuid.UUID       `json:"plan_id"`
	FeatureOverrides map[string]bool `json:"feature_overrides"`
	PaidUntil        *civil.Date     `json:"paid_until"` // qo'lda tuzatish (masalan, sinovni uzaytirish)
	Note             *string         `json:"note"`
}

func (s *Service) UpdateSubscription(ctx context.Context, id uuid.UUID, a Admin, in SubscriptionInput) (TenantDetail, error) {
	v := ValidationError{}
	ov := map[string]bool{}
	for f, on := range in.FeatureOverrides {
		if !slices.Contains(subscription.Features, f) {
			v["feature_overrides"] = "invalid"
		}
		ov[f] = on
	}
	if len(v) > 0 {
		return TenantDetail{}, v
	}
	err := s.tenantTx(ctx, id, func(tx pgx.Tx, q *dbq.Queries) error {
		cur, err := q.GetSubscriptionForUpdate(ctx, id)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := q.GetPlan(ctx, in.PlanID); db.IsNotFound(err) {
			return ValidationError{"plan_id": "invalid"}
		} else if err != nil {
			return err
		}
		paid := cur.PaidUntil
		if in.PaidUntil != nil && !in.PaidUntil.IsZero() {
			paid = *in.PaidUntil
		}
		raw, _ := json.Marshal(ov)
		note := cur.Note
		if in.Note != nil {
			n := strings.TrimSpace(*in.Note)
			note = &n
		}
		if _, err := q.UpdateSubscription(ctx, dbq.UpdateSubscriptionParams{
			TenantID: id, PlanID: in.PlanID, IsTrial: cur.IsTrial, PaidUntil: paid, FeatureOverrides: raw,
			SuspendedReason: cur.SuspendedReason, Note: note,
		}); err != nil {
			return err
		}
		if err := s.resume(ctx, q, id, cur.IsTrial, paid, cur.SuspendedReason); err != nil {
			return err
		}
		return record(ctx, tx, id, a, "update", map[string]any{"plan_id": in.PlanID, "paid_until": paid, "feature_overrides": ov})
	})
	if err != nil {
		return TenantDetail{}, err
	}
	return s.Tenant(ctx, id)
}

// resume — muddat yangilangach, to'lanmagani uchun to'xtatilgan markazni qayta ochadi.
func (s *Service) resume(ctx context.Context, q *dbq.Queries, id uuid.UUID, isTrial bool, paid civil.Date, reason *string) error {
	if reason == nil || *reason != "unpaid" {
		return nil
	}
	if paid.AddDays(subscription.GraceDays).Before(subscription.Today(s.now())) {
		return nil // hali ham muddati o'tgan
	}
	if err := q.ClearSuspension(ctx, id); err != nil {
		return err
	}
	return q.SetTenantStatus(ctx, dbq.SetTenantStatusParams{ID: id, Status: statusFor(isTrial)})
}

func statusFor(isTrial bool) string {
	if isTrial {
		return "trial"
	}
	return "active"
}

type PaymentInput struct {
	PlanID *uuid.UUID  `json:"plan_id"` // bo'sh — joriy tarif
	Months int32       `json:"months"`
	Amount int64       `json:"amount"` // 0 — tarif narxi × oylar
	Method string      `json:"method"`
	PaidOn *civil.Date `json:"paid_on"`
	Note   string      `json:"note"`
}

// RecordPayment — obuna to'lovini qayd etadi va muddatni uzaytiradi: joriy muddat
// tugaganidan (yoki o'tib ketgan bo'lsa — bugundan) boshlab N oy.
func (s *Service) RecordPayment(ctx context.Context, id uuid.UUID, a Admin, in PaymentInput) (dbq.SubscriptionPayment, error) {
	v := ValidationError{}
	if in.Months < 1 || in.Months > 36 {
		v["months"] = "invalid"
	}
	if !slices.Contains([]string{"bank", "cash", "card", "other"}, in.Method) {
		v["method"] = "invalid"
	}
	if in.Amount < 0 {
		v["amount"] = "invalid"
	}
	today := subscription.Today(s.now())
	paidOn := today
	if in.PaidOn != nil && !in.PaidOn.IsZero() {
		if in.PaidOn.After(today) {
			v["paid_on"] = "future"
		}
		paidOn = *in.PaidOn
	}
	if len(v) > 0 {
		return dbq.SubscriptionPayment{}, v
	}
	var out dbq.SubscriptionPayment
	err := s.tenantTx(ctx, id, func(tx pgx.Tx, q *dbq.Queries) error {
		cur, err := q.GetSubscriptionForUpdate(ctx, id)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		planID := cur.PlanID
		if in.PlanID != nil {
			planID = *in.PlanID
		}
		plan, err := q.GetPlan(ctx, planID)
		if db.IsNotFound(err) {
			return ValidationError{"plan_id": "invalid"}
		}
		if err != nil {
			return err
		}
		amount := in.Amount
		if amount == 0 {
			amount = plan.Price * int64(in.Months)
		}
		if amount <= 0 {
			return ValidationError{"amount": "invalid"}
		}
		// Joriy muddat (sinov ham) tugaganidan davom etadi — qolgan kunlar yo'qolmaydi;
		// muddat o'tib ketgan bo'lsa — bugundan.
		from := cur.PaidUntil.AddDays(1)
		if from.Before(today) {
			from = today
		}
		to := civil.Of(from.AddDate(0, int(in.Months), 0)).AddDays(-1)
		var note *string
		if n := strings.TrimSpace(in.Note); n != "" {
			note = &n
		}
		if out, err = q.InsertSubscriptionPayment(ctx, dbq.InsertSubscriptionPaymentParams{
			TenantID: id, PlanID: plan.ID, Amount: amount, Months: in.Months, Method: in.Method, PaidOn: paidOn,
			PeriodFrom: from, PeriodTo: to, PrevPaidUntil: cur.PaidUntil, Note: note,
			CreatedBy: uuid.NullUUID{UUID: a.ID, Valid: a.ID != uuid.Nil},
		}); err != nil {
			return err
		}
		reason := cur.SuspendedReason
		if _, err := q.UpdateSubscription(ctx, dbq.UpdateSubscriptionParams{
			TenantID: id, PlanID: plan.ID, IsTrial: false, PaidUntil: to, FeatureOverrides: cur.FeatureOverrides,
			SuspendedReason: reason, Note: cur.Note,
		}); err != nil {
			return err
		}
		if reason == nil {
			if err := q.SetTenantStatus(ctx, dbq.SetTenantStatusParams{ID: id, Status: "active"}); err != nil {
				return err
			}
		} else if err := s.resume(ctx, q, id, false, to, reason); err != nil {
			return err
		}
		return record(ctx, tx, id, a, "payment", map[string]any{"amount": amount, "months": in.Months, "plan": plan.Key, "paid_until": to})
	})
	return out, err
}

// CancelPayment — faqat oxirgi (bekor qilinmagan) to'lovni; muddat avvalgi holatga qaytadi.
func (s *Service) CancelPayment(ctx context.Context, paymentID uuid.UUID, a Admin) error {
	p, err := dbq.New(s.pool).GetSubscriptionPayment(ctx, paymentID)
	if db.IsNotFound(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if p.CancelledAt != nil {
		return ErrAlreadyRevoked
	}
	return s.tenantTx(ctx, p.TenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		cur, err := q.GetSubscriptionForUpdate(ctx, p.TenantID)
		if err != nil {
			return err
		}
		last, err := q.LatestSubscriptionPayment(ctx, p.TenantID)
		if err != nil {
			return err
		}
		if last.ID != p.ID {
			return ErrNotLatest
		}
		if err := q.CancelSubscriptionPayment(ctx, p.ID); err != nil {
			return err
		}
		// Undan oldin to'lov bo'lmagan bo'lsa — markaz yana sinovda.
		isTrial := false
		if _, err := q.LatestSubscriptionPayment(ctx, p.TenantID); db.IsNotFound(err) {
			isTrial = true
		} else if err != nil {
			return err
		}
		if _, err := q.UpdateSubscription(ctx, dbq.UpdateSubscriptionParams{
			TenantID: p.TenantID, PlanID: cur.PlanID, IsTrial: isTrial, PaidUntil: p.PrevPaidUntil,
			FeatureOverrides: cur.FeatureOverrides, SuspendedReason: cur.SuspendedReason, Note: cur.Note,
		}); err != nil {
			return err
		}
		if cur.SuspendedReason == nil {
			if err := q.SetTenantStatus(ctx, dbq.SetTenantStatusParams{ID: p.TenantID, Status: statusFor(isTrial)}); err != nil {
				return err
			}
		}
		return record(ctx, tx, p.TenantID, a, "payment_cancel", map[string]any{"payment_id": p.ID, "paid_until": p.PrevPaidUntil})
	})
}

// Suspend — SuperAdmin qo'lda to'xtatadi (masalan, shartnoma buzilishi).
func (s *Service) Suspend(ctx context.Context, id uuid.UUID, a Admin) error {
	return s.tenantTx(ctx, id, func(tx pgx.Tx, q *dbq.Queries) error {
		if err := q.SetSuspension(ctx, dbq.SetSuspensionParams{TenantID: id, SuspendedReason: ptr("manual")}); err != nil {
			return err
		}
		if err := q.SetTenantStatus(ctx, dbq.SetTenantStatusParams{ID: id, Status: "suspended"}); err != nil {
			return err
		}
		return record(ctx, tx, id, a, "suspend", map[string]any{})
	})
}

// Activate — qayta ochadi; muddat (imtiyoz bilan) tugagan bo'lsa, avval to'lov kerak.
func (s *Service) Activate(ctx context.Context, id uuid.UUID, a Admin) error {
	return s.tenantTx(ctx, id, func(tx pgx.Tx, q *dbq.Queries) error {
		cur, err := q.GetSubscriptionForUpdate(ctx, id)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if cur.PaidUntil.AddDays(subscription.GraceDays).Before(subscription.Today(s.now())) {
			return ErrExpired
		}
		if err := q.ClearSuspension(ctx, id); err != nil {
			return err
		}
		if err := q.SetTenantStatus(ctx, dbq.SetTenantStatusParams{ID: id, Status: statusFor(cur.IsTrial)}); err != nil {
			return err
		}
		return record(ctx, tx, id, a, "activate", map[string]any{})
	})
}

func ptr[T any](v T) *T { return &v }

// SuspendExpired — imtiyoz ham tugagan markazlarni to'xtatadi (worker, har 10 daqiqada).
func (s *Service) SuspendExpired(ctx context.Context) (int, error) {
	ids, err := dbq.New(s.pool).SubscriptionsToSuspend(ctx, subscription.Today(s.now()))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		err := s.tenantTx(ctx, id, func(tx pgx.Tx, q *dbq.Queries) error {
			if err := q.SetSuspension(ctx, dbq.SetSuspensionParams{TenantID: id, SuspendedReason: ptr("unpaid")}); err != nil {
				return err
			}
			if err := q.SetTenantStatus(ctx, dbq.SetTenantStatusParams{ID: id, Status: "suspended"}); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Entry{TenantID: id, Action: "suspend", Entity: "subscription", EntityID: id.String(),
				Data: map[string]any{"reason": "unpaid"}})
		})
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// --- Platforma sozlamalari ------------------------------------------------------

// Settings — markazlarga ko'rinadigan platforma ma'lumoti.
type Settings struct {
	Support string `json:"support"` // obuna to'lovi uchun bog'lanish (telefon, Telegram, rekvizitlar)
}

// SupportContact — bazadagi qiymat, bo'sh yoki yo'q bo'lsa .env (PLATFORM_SUPPORT).
func SupportContact(ctx context.Context, q *dbq.Queries, fallback string) string {
	if v, err := q.GetPlatformSetting(ctx, "support"); err == nil && v != "" {
		return v
	}
	return fallback
}

func (s *Service) Settings(ctx context.Context, fallback string) Settings {
	return Settings{Support: SupportContact(ctx, dbq.New(s.pool), fallback)}
}

func (s *Service) SetSettings(ctx context.Context, in Settings) (Settings, error) {
	in.Support = strings.TrimSpace(in.Support)
	if len(in.Support) > 500 {
		return in, ValidationError{"support": "invalid"}
	}
	return in, dbq.New(s.pool).SetPlatformSetting(ctx, dbq.SetPlatformSettingParams{Key: "support", Value: in.Support})
}

// --- Ko'rsatkichlar --------------------------------------------------------------

type Stats struct {
	Tenants       int            `json:"tenants"`
	ByState       map[string]int `json:"by_state"`
	MRR           int64          `json:"mrr"`             // to'lab turgan markazlar tarif narxlari yig'indisi
	PaidThisMonth int64          `json:"paid_this_month"` // shu oy qayd etilgan to'lovlar
	TrialsEnding  int            `json:"trials_ending"`   // 7 kun ichida sinovi tugaydi
	Students      int            `json:"students"`
}

func (s *Service) Stats(ctx context.Context) (Stats, error) {
	rows, err := s.Tenants(ctx)
	if err != nil {
		return Stats{}, err
	}
	st := Stats{Tenants: len(rows), ByState: map[string]int{}}
	for _, r := range rows {
		st.ByState[r.State]++
		st.Students += int(r.Students)
		if r.State == subscription.StateActive {
			st.MRR += r.PlanPrice
		}
		if r.State == subscription.StateTrial && r.DaysLeft <= 7 {
			st.TrialsEnding++
		}
	}
	today := subscription.Today(s.now())
	from := civil.New(today.Year(), today.Month(), 1)
	st.PaidThisMonth, err = dbq.New(s.pool).PaymentsSum(ctx, dbq.PaymentsSumParams{FromDate: from, ToDate: civil.Of(from.AddDate(0, 1, 0))})
	return st, err
}
