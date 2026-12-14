// Package iam — markaz xodimlari: tizimga kirish, profil, xodimlar va rollar.
package iam

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/subscription"
	"eduplatform/internal/platform/tenant"
	"eduplatform/internal/platform/validate"
)

type Handler struct {
	pool         *pgxpool.Pool
	sessions     *auth.Sessions
	mw           *auth.Middleware
	limiter      *auth.RateLimiter
	secureCookie bool
	leads        LeadReassigner
}

func NewHandler(pool *pgxpool.Pool, sessions *auth.Sessions, mw *auth.Middleware, limiter *auth.RateLimiter, secureCookie bool, leads LeadReassigner) *Handler {
	return &Handler{pool: pool, sessions: sessions, mw: mw, limiter: limiter, secureCookie: secureCookie, leads: leads}
}

// Routes tenant middleware ichida ulanadi.
func (h *Handler) Routes(r chi.Router) {
	r.Post("/auth/login", h.login)
	r.Group(func(r chi.Router) {
		r.Use(h.mw.RequireTenantUser)
		r.Post("/auth/logout", h.logout)
		r.Get("/auth/me", h.me)
		r.With(auth.Require(auth.PermUsersRead)).Get("/users", h.listUsers)
		r.With(auth.Require(auth.PermUsersWrite)).Post("/users", h.createUser)
		r.With(auth.Require(auth.PermUsersRead)).Get("/roles", h.listRoles)
		r.Get("/branches", h.listBranches) // filial nomlari — formalardagi tanlov uchun
		r.With(auth.Require(auth.PermBranches)).Post("/branches", h.createBranch)
		r.With(auth.Require(auth.PermBranches)).Patch("/branches/{id}", h.updateBranch)
		h.roleRoutes(r)
	})
}

// UserDTO — tashqariga beriladigan ko'rinish (parol xeshisiz).
type UserDTO struct {
	ID          uuid.UUID  `json:"id"`
	Phone       string     `json:"phone"`
	Email       *string    `json:"email"`
	FullName    string     `json:"full_name"`
	Locale      string     `json:"locale"`
	IsActive    bool       `json:"is_active"`
	LastLoginAt *time.Time `json:"last_login_at"`
}

func toDTO(u dbq.User) UserDTO {
	return UserDTO{ID: u.ID, Phone: u.Phone, Email: u.Email, FullName: u.FullName, Locale: u.Locale, IsActive: u.IsActive, LastLoginAt: u.LastLoginAt}
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	var in struct {
		Phone    string `json:"phone"`
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	ip := audit.ClientIP(r)
	rlKey := "login:" + t.ID.String() + ":" + ip
	if ok, err := h.limiter.Allow(r.Context(), rlKey); err != nil {
		httpx.Internal(w, r, err)
		return
	} else if !ok {
		httpx.Error(w, r, http.StatusTooManyRequests, "too_many_requests")
		return
	}
	phone, ok := validate.Phone(in.Phone)
	if !ok {
		auth.VerifyDummy(in.Password)
		httpx.Error(w, r, http.StatusUnauthorized, "invalid_credentials")
		return
	}

	var user dbq.User
	valid := false
	err := db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		u, err := q.GetUserByPhone(r.Context(), phone)
		if db.IsNotFound(err) {
			auth.VerifyDummy(in.Password)
			return nil
		}
		if err != nil {
			return err
		}
		match, err := auth.VerifyPassword(in.Password, u.PasswordHash)
		if err != nil {
			return err
		}
		if !match || !u.IsActive {
			return nil
		}
		valid, user = true, u
		if err := q.TouchUserLogin(r.Context(), u.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{TenantID: t.ID, ActorID: u.ID, Action: "login", Entity: "user", EntityID: u.ID.String(), IP: ip})
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !valid {
		httpx.Error(w, r, http.StatusUnauthorized, "invalid_credentials")
		return
	}
	h.limiter.Reset(r.Context(), rlKey)

	token, err := h.sessions.Create(r.Context(), auth.Session{Kind: auth.KindTenant, UserID: user.ID, TenantID: t.ID})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	auth.SetSessionCookie(w, token, int(h.sessions.TTL().Seconds()), h.secureCookie)
	httpx.JSON(w, http.StatusOK, map[string]any{"token": token, "user": toDTO(user)})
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

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	p, _ := auth.PrincipalFrom(r.Context())
	var (
		user  dbq.User
		roles []dbq.GetUserRolesRow
	)
	err := db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		var err error
		if user, err = q.GetUser(r.Context(), p.UserID); err != nil {
			return err
		}
		roles, err = q.GetUserRoles(r.Context(), p.UserID)
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	perms := make([]string, 0, len(p.Permissions))
	for k := range p.Permissions {
		perms = append(perms, k)
	}
	sub, err := subscription.Load(r.Context(), dbq.New(h.pool), t.ID, time.Now())
	if err != nil && !db.IsNotFound(err) {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"user":         toDTO(user),
		"roles":        roles,
		"permissions":  perms,
		"tenant":       map[string]any{"id": t.ID, "slug": t.Slug, "name": t.Name, "default_locale": t.DefaultLocale, "timezone": t.Timezone},
		"subscription": sub,
	})
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	limit, offset := httpx.Page(r)
	var role *string
	if v := r.URL.Query().Get("role"); v != "" {
		role = &v
	}
	var users []dbq.ListUsersRow
	err := db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		var err error
		users, err = dbq.New(tx).ListUsers(r.Context(), dbq.ListUsersParams{
			Role: role, Permission: strPtr(r.URL.Query().Get("permission")), ActiveOnly: r.URL.Query().Get("active") == "1", Lim: limit, Off: offset,
		})
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	type userWithRoles struct {
		UserDTO
		Roles []string `json:"roles"`
	}
	items := make([]userWithRoles, len(users))
	for i, u := range users {
		items[i] = userWithRoles{UserDTO: UserDTO{
			ID: u.ID, Phone: u.Phone, Email: u.Email, FullName: u.FullName, Locale: u.Locale, IsActive: u.IsActive, LastLoginAt: u.LastLoginAt,
		}, Roles: u.RoleKeys}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

type roleAssignment struct {
	Key      string     `json:"key"`
	BranchID *uuid.UUID `json:"branch_id"`
}

var errRoleNotFound = errors.New("role not found")

func (h *Handler) createUser(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	p, _ := auth.PrincipalFrom(r.Context())
	var in struct {
		FullName string           `json:"full_name"`
		Phone    string           `json:"phone"`
		Email    string           `json:"email"`
		Password string           `json:"password"`
		Locale   string           `json:"locale"`
		Roles    []roleAssignment `json:"roles"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}

	errs := map[string]string{}
	in.FullName = strings.TrimSpace(in.FullName)
	if !validate.NonEmpty(in.FullName, 200) {
		errs["full_name"] = "required"
	}
	phone, ok := validate.Phone(in.Phone)
	if !ok {
		errs["phone"] = "invalid"
	}
	var email *string
	if in.Email != "" {
		if e, ok := validate.Email(in.Email); ok {
			email = &e
		} else {
			errs["email"] = "invalid"
		}
	}
	if !validate.Password(in.Password) {
		errs["password"] = "too_short"
	}
	if in.Locale == "" {
		in.Locale = t.DefaultLocale
	}
	if in.Locale != "uz" && in.Locale != "ru" {
		errs["locale"] = "invalid"
	}
	if len(errs) > 0 {
		httpx.Validation(w, r, errs)
		return
	}
	// Rol berish: users.write yetarli, lekin faqat o'zida bor huquqlar doirasida
	// (assignRoles -> checkGrant). Administrator egasi yoki kassir qila olmaydi.

	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var created dbq.User
	err = db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		u, err := q.CreateUser(r.Context(), dbq.CreateUserParams{
			TenantID: t.ID, Phone: phone, Email: email, FullName: in.FullName, PasswordHash: hash, Locale: in.Locale,
		})
		if err != nil {
			return err
		}
		created = u
		if err := assignRoles(r.Context(), q, t.ID, u.ID, p, in.Roles); err != nil {
			return err
		}
		if err := audit.Record(r.Context(), tx, audit.Entry{
			TenantID: t.ID, ActorID: p.UserID, Action: "create", Entity: "user", EntityID: u.ID.String(),
			Data: map[string]any{"phone": u.Phone, "roles": in.Roles}, IP: audit.ClientIP(r),
		}); err != nil {
			return err
		}
		return events.Publish(r.Context(), tx, t.ID, events.UserCreated, u.ID.String(), map[string]any{"user_id": u.ID})
	})
	switch {
	case errors.Is(err, errRoleNotFound):
		httpx.Error(w, r, http.StatusUnprocessableEntity, "role_not_found")
	case errors.Is(err, errEscalation):
		httpx.Error(w, r, http.StatusForbidden, "forbidden")
	case db.IsUniqueViolation(err, "users_tenant_id_phone_key"):
		httpx.Error(w, r, http.StatusConflict, "phone_taken")
	case db.IsFKViolation(err):
		// boshqa markaz filiali yoki mavjud bo'lmagan branch_id
		httpx.Validation(w, r, map[string]string{"roles.branch_id": "invalid"})
	case err != nil:
		httpx.Internal(w, r, err)
	default:
		httpx.JSON(w, http.StatusCreated, toDTO(created))
	}
}

func (h *Handler) listBranches(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	var bs []dbq.Branch
	err := db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		var err error
		bs, err = dbq.New(tx).ListBranches(r.Context())
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": bs})
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
