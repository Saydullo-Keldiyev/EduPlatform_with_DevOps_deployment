package tenancy

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/httpx"
)

// Handler — SuperAdmin (platforma jamoasi) API: /api/v1/platform/...
type Handler struct {
	svc          *Service
	pool         *pgxpool.Pool
	sessions     *auth.Sessions
	mw           *auth.Middleware
	limiter      *auth.RateLimiter
	secureCookie bool
	support      string // .env dagi standart bog'lanish (PLATFORM_SUPPORT)
}

func NewHandler(svc *Service, pool *pgxpool.Pool, sessions *auth.Sessions, mw *auth.Middleware, limiter *auth.RateLimiter, secureCookie bool, support string) *Handler {
	return &Handler{svc: svc, pool: pool, sessions: sessions, mw: mw, limiter: limiter, secureCookie: secureCookie, support: support}
}

func (h *Handler) Routes(r chi.Router) {
	r.Post("/auth/login", h.login)
	r.Group(func(r chi.Router) {
		r.Use(h.mw.RequirePlatformAdmin)
		r.Post("/auth/logout", h.logout)
		r.Get("/auth/me", h.me)
		r.Get("/stats", h.stats)
		r.Get("/tenants", h.listTenants)
		r.Post("/tenants", h.createTenant)
		r.Get("/tenants/{id}", h.getTenant)
		r.Put("/tenants/{id}/subscription", h.putSubscription)
		r.Post("/tenants/{id}/payments", h.recordPayment)
		r.Post("/tenants/{id}/suspend", h.suspend)
		r.Post("/tenants/{id}/activate", h.activate)
		r.Post("/payments/{id}/cancel", h.cancelPayment)
		r.Get("/settings", h.settings)
		r.Put("/settings", h.putSettings)
		r.Get("/plans", h.plans)
		r.Post("/plans", h.createPlan)
		r.Put("/plans/{id}", h.updatePlan)
	})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	rlKey := "platform-login:" + audit.ClientIP(r)
	if ok, err := h.limiter.Allow(r.Context(), rlKey); err != nil {
		httpx.Internal(w, r, err)
		return
	} else if !ok {
		httpx.Error(w, r, http.StatusTooManyRequests, "too_many_requests")
		return
	}

	admin, err := dbq.New(h.pool).GetPlatformAdminByEmail(r.Context(), email)
	if db.IsNotFound(err) {
		auth.VerifyDummy(in.Password)
		httpx.Error(w, r, http.StatusUnauthorized, "invalid_admin_login")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	ok, err := auth.VerifyPassword(in.Password, admin.PasswordHash)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !ok || !admin.IsActive {
		httpx.Error(w, r, http.StatusUnauthorized, "invalid_admin_login")
		return
	}
	h.limiter.Reset(r.Context(), rlKey)

	token, err := h.sessions.Create(r.Context(), auth.Session{Kind: auth.KindPlatform, UserID: admin.ID})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	auth.SetSessionCookie(w, token, int(h.sessions.TTL().Seconds()), h.secureCookie)
	httpx.JSON(w, http.StatusOK, map[string]any{
		"token": token,
		"admin": map[string]any{"id": admin.ID, "email": admin.Email, "full_name": admin.FullName},
	})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	if err := h.sessions.Delete(r.Context(), p.Token); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	auth.ClearSessionCookie(w, h.secureCookie)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) listTenants(w http.ResponseWriter, r *http.Request) {
	ts, err := h.svc.Tenants(r.Context())
	respond(w, r, http.StatusOK, map[string]any{"items": ts}, err)
}

func (h *Handler) createTenant(w http.ResponseWriter, r *http.Request) {
	var in OnboardInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if errs := in.Validate(); len(errs) > 0 {
		httpx.Validation(w, r, errs)
		return
	}
	res, err := h.svc.Onboard(r.Context(), in, audit.ClientIP(r))
	if errors.Is(err, ErrSlugTaken) {
		httpx.Error(w, r, http.StatusConflict, "slug_taken")
		return
	}
	if errors.Is(err, ErrPlanNotFound) {
		httpx.Validation(w, r, map[string]string{"plan_id": "invalid"})
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{
		"tenant": res.Tenant, "branch_id": res.BranchID, "owner_id": res.OwnerID,
	})
}
