// Package subscription — markazning platforma obunasi: holati (sinov / faol / imtiyoz /
// to'xtatilgan), ochiq modullar va tarif limitlari. Iam (/auth/me), platforma (SuperAdmin)
// va modullar (funksiya tekshiruvi) shu yerdan foydalanadi.
package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/tenant"
)

const (
	TrialDays = 30 // yangi markazga bepul sinov
	GraceDays = 7  // muddat tugagach, to'xtatishdan oldin
	Zone      = "Asia/Tashkent"
)

// Modullar (tarifga bog'liq).
const (
	FeatureTelegram       = "telegram"
	FeatureSMS            = "sms"
	FeatureAutomation     = "automation"
	FeatureOnlinePayments = "online_payments"
)

var Features = []string{FeatureTelegram, FeatureSMS, FeatureAutomation, FeatureOnlinePayments}

// Holatlar.
const (
	StateTrial     = "trial"
	StateActive    = "active"
	StateGrace     = "grace"
	StateSuspended = "suspended"
)

var (
	ErrFeatureDisabled = errors.New("subscription: modul tarifda yo'q")
	ErrPlanLimit       = errors.New("subscription: tarif limiti")
	ErrBranchLimit     = errors.New("subscription: filiallar limiti")
)

type Summary struct {
	PlanID      uuid.UUID  `json:"plan_id"`
	PlanKey     string     `json:"plan_key"`
	PlanName    string     `json:"plan_name"`
	PlanPrice   int64      `json:"plan_price"`
	State       string     `json:"state"`
	IsTrial     bool       `json:"is_trial"`
	PaidUntil   civil.Date `json:"paid_until"`
	DaysLeft    int        `json:"days_left"`    // muddatgacha (manfiy — o'tib ketgan)
	GraceLeft   int        `json:"grace_left"`   // imtiyozda: to'xtatilgunga qadar kun
	Features    []string   `json:"features"`     // amaldagi (istisnolar bilan)
	MaxStudents *int32     `json:"max_students"` // nil — cheklanmagan
	MaxBranches *int32     `json:"max_branches"`
	Suspended   *string    `json:"suspended_reason"`
}

func Today(now time.Time) civil.Date { return civil.Today(Zone, now) }

func daysBetween(a, b civil.Date) int { return int(b.Time.Sub(a.Time).Hours() / 24) }

// Effective — tarif modullari + istisnolar ({"sms": true, "automation": false}).
func Effective(planFeatures []string, overrides []byte) []string {
	ov := map[string]bool{}
	_ = json.Unmarshal(overrides, &ov)
	out := []string{}
	for _, f := range Features {
		on := slices.Contains(planFeatures, f)
		if v, ok := ov[f]; ok {
			on = v
		}
		if on {
			out = append(out, f)
		}
	}
	return out
}

// State — holatni hisoblaydi.
func State(tenantStatus string, isTrial bool, paidUntil, today civil.Date) (state string, daysLeft, graceLeft int) {
	daysLeft = daysBetween(today, paidUntil)
	switch {
	case tenantStatus == "suspended":
		state = StateSuspended
	case daysLeft >= 0 && isTrial:
		state = StateTrial
	case daysLeft >= 0:
		state = StateActive
	default:
		state = StateGrace
		graceLeft = max(GraceDays+daysLeft, 0)
	}
	return
}

func FromRow(r dbq.GetSubscriptionRow, today civil.Date) Summary {
	st, dl, gl := State(r.TenantStatus, r.IsTrial, r.PaidUntil, today)
	return Summary{
		PlanID: r.PlanID, PlanKey: r.PlanKey, PlanName: r.PlanName, PlanPrice: r.PlanPrice,
		State: st, IsTrial: r.IsTrial, PaidUntil: r.PaidUntil, DaysLeft: dl, GraceLeft: gl,
		Features: Effective(r.PlanFeatures, r.FeatureOverrides), MaxStudents: r.MaxStudents, MaxBranches: r.MaxBranches,
		Suspended: r.SuspendedReason,
	}
}

// Load — markaz obunasi (jadval RLS'siz, istalgan ulanishda ishlaydi).
func Load(ctx context.Context, q *dbq.Queries, tenantID uuid.UUID, now time.Time) (Summary, error) {
	r, err := q.GetSubscription(ctx, tenantID)
	if err != nil {
		return Summary{}, err
	}
	return FromRow(r, Today(now)), nil
}

// Has — modul markazda ochiqmi.
func Has(ctx context.Context, q *dbq.Queries, tenantID uuid.UUID, feature string) bool {
	ok, err := q.TenantHasFeature(ctx, dbq.TenantHasFeatureParams{T: tenantID, F: feature})
	return err == nil && ok
}

// CheckStudentLimit — yana bitta faol o'quvchi qo'shish mumkinmi (tranzaksiya ichida chaqiriladi).
func CheckStudentLimit(ctx context.Context, q *dbq.Queries, tenantID uuid.UUID) error {
	l, err := q.StudentLimit(ctx, tenantID)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if l.MaxStudents != nil && l.Active >= *l.MaxStudents {
		return ErrPlanLimit
	}
	return nil
}

// CheckBranchLimit — yana bitta faol filial ochish mumkinmi (markaz tranzaksiyasi ichida).
func CheckBranchLimit(ctx context.Context, q *dbq.Queries, tenantID uuid.UUID) error {
	max, err := q.BranchLimit(ctx, tenantID)
	if db.IsNotFound(err) || (err == nil && max == nil) {
		return nil
	}
	if err != nil {
		return err
	}
	n, err := q.CountActiveBranches(ctx)
	if err != nil {
		return err
	}
	if int32(n) >= *max {
		return ErrBranchLimit
	}
	return nil
}

// RequireFeature — modul tarifda bo'lmasa 403 feature_disabled (markaz API'si).
func RequireFeature(pool *pgxpool.Pool, feature string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t, ok := tenant.FromContext(r.Context())
			if !ok || !Has(r.Context(), dbq.New(pool), t.ID, feature) {
				httpx.ErrorWith(w, r, http.StatusForbidden, "feature_disabled", map[string]any{"feature": feature})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
