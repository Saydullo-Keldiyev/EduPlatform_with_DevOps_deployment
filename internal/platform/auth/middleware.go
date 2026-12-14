package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/tenant"
)

const CookieName = "sid"

// Principal — so'rovni yuborgan, tizimga kirgan foydalanuvchi.
type Principal struct {
	Kind        SessionKind
	UserID      uuid.UUID
	TenantID    uuid.UUID
	Token       string
	Permissions map[string]struct{}
}

func (p Principal) Can(perm string) bool { return Can(p.Permissions, perm) }

type principalKey struct{}

func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// TokenFromRequest: avval "Authorization: Bearer", keyin "sid" cookie.
func TokenFromRequest(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	if c, err := r.Cookie(CookieName); err == nil {
		return c.Value
	}
	return ""
}

type Middleware struct {
	sessions *Sessions
	pool     *pgxpool.Pool
}

func NewMiddleware(sessions *Sessions, pool *pgxpool.Pool) *Middleware {
	return &Middleware{sessions: sessions, pool: pool}
}

// RequireTenantUser markaz xodimi sessiyasini talab qiladi. Sessiya aynan shu
// subdomendagi markazga tegishli bo'lishi shart: A markaz tokeni B markazda ishlamaydi.
// Huquqlar har so'rovda bazadan olinadi, shuning uchun rol o'zgarishi darhol kuchga kiradi.
func (m *Middleware) RequireTenantUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t := tenant.MustFromContext(r.Context())
		token := TokenFromRequest(r)
		sess, err := m.sessions.Get(r.Context(), token)
		if errors.Is(err, ErrNoSession) || (err == nil && (sess.Kind != KindTenant || sess.TenantID != t.ID)) {
			httpx.Error(w, r, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}

		var perms []string
		active := false
		err = db.WithTenant(r.Context(), m.pool, t.ID, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			u, err := q.GetUser(r.Context(), sess.UserID)
			if err != nil {
				return err
			}
			active = u.IsActive
			perms, err = q.GetUserPermissions(r.Context(), sess.UserID)
			return err
		})
		if db.IsNotFound(err) || (err == nil && !active) {
			_ = m.sessions.Delete(r.Context(), token)
			httpx.Error(w, r, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}

		p := Principal{Kind: KindTenant, UserID: sess.UserID, TenantID: t.ID, Token: token, Permissions: toSet(perms)}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
	})
}

// RequirePlatformAdmin SuperAdmin sessiyasini talab qiladi.
func (m *Middleware) RequirePlatformAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := TokenFromRequest(r)
		sess, err := m.sessions.Get(r.Context(), token)
		if errors.Is(err, ErrNoSession) || (err == nil && sess.Kind != KindPlatform) {
			httpx.Error(w, r, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		admin, err := dbq.New(m.pool).GetPlatformAdmin(r.Context(), sess.UserID)
		if db.IsNotFound(err) || (err == nil && !admin.IsActive) {
			_ = m.sessions.Delete(r.Context(), token)
			httpx.Error(w, r, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		p := Principal{Kind: KindPlatform, UserID: sess.UserID, Token: token, Permissions: toSet([]string{PermAll})}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
	})
}

// Require handlerni berilgan huquq bilan himoyalaydi (RequireTenantUser'dan keyin).
// Bir nechta huquq berilsa — ulardan bittasi yetarli.
func Require(perms ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := PrincipalFrom(r.Context())
			if !ok {
				httpx.Error(w, r, http.StatusUnauthorized, "unauthorized")
				return
			}
			for _, perm := range perms {
				if p.Can(perm) {
					next.ServeHTTP(w, r)
					return
				}
			}
			httpx.Error(w, r, http.StatusForbidden, "forbidden")
		})
	}
}

// SetSessionCookie sessiya cookie'sini o'rnatadi (HttpOnly, SameSite=Lax).
func SetSessionCookie(w http.ResponseWriter, token string, maxAge int, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
}

func ClearSessionCookie(w http.ResponseWriter, secure bool) { SetSessionCookie(w, "", -1, secure) }

func toSet(xs []string) map[string]struct{} {
	m := make(map[string]struct{}, len(xs))
	for _, x := range xs {
		m[x] = struct{}{}
	}
	return m
}
