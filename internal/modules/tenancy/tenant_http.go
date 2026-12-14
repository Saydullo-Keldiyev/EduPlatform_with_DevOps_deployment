package tenancy

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/subscription"
	"eduplatform/internal/platform/tenant"
)

// TenantHandler — markaz paneli uchun: o'z obunasi (to'xtatilgan markazda ham ishlaydi).
type TenantHandler struct {
	pool    *pgxpool.Pool
	support string
}

func NewTenantHandler(pool *pgxpool.Pool, support string) *TenantHandler {
	return &TenantHandler{pool: pool, support: support}
}

// Routes — /api/v1/subscription (RequireTenantUser ichida).
func (h *TenantHandler) Routes(r chi.Router) {
	r.Get("/", h.get)
}

type TenantSubscription struct {
	subscription.Summary
	Students int32                             `json:"students"`
	Support  string                            `json:"support"`
	Payments []dbq.ListSubscriptionPaymentsRow `json:"payments"` // faqat settings.manage
}

func (h *TenantHandler) get(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	p, _ := auth.PrincipalFrom(r.Context())
	q := dbq.New(h.pool)
	sum, err := subscription.Load(r.Context(), q, t.ID, time.Now())
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	out := TenantSubscription{Summary: sum, Support: SupportContact(r.Context(), q, h.support), Payments: []dbq.ListSubscriptionPaymentsRow{}}
	// O'quvchilar soni — RLS ostida, markaz kontekstida.
	_ = db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		if l, err := dbq.New(tx).StudentLimit(r.Context(), t.ID); err == nil {
			out.Students = l.Active
		}
		return nil
	})
	if p.Can(auth.PermSettings) {
		if out.Payments, err = q.ListSubscriptionPayments(r.Context(), t.ID); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	httpx.JSON(w, http.StatusOK, out)
}
