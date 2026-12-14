// Package tenant so'rov qaysi markazga tegishli ekanini subdomendan aniqlaydi.
// markaznomi.platforma.uz -> slug "markaznomi" -> tenants jadvalidagi markaz.
package tenant

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/httpx"
)

type Tenant struct {
	ID            uuid.UUID
	Slug          string
	Name          string
	Status        string
	DefaultLocale string
	Timezone      string
}

type ctxKey struct{}

func WithContext(ctx context.Context, t Tenant) context.Context {
	return context.WithValue(ctx, ctxKey{}, t)
}

func FromContext(ctx context.Context) (Tenant, bool) {
	t, ok := ctx.Value(ctxKey{}).(Tenant)
	return t, ok
}

// MustFromContext faqat tenant middleware'dan o'tgan handlerlarda ishlatiladi.
func MustFromContext(ctx context.Context) Tenant {
	t, ok := FromContext(ctx)
	if !ok {
		panic("tenant: kontekstda markaz yo'q (Middleware ulanmagan)")
	}
	return t
}

// Reserved markaz nomi sifatida berib bo'lmaydigan subdomenlar.
var Reserved = map[string]bool{
	"www": true, "api": true, "admin": true, "app": true, "static": true,
	"mail": true, "status": true, "help": true, "docs": true, "platform": true,
}

type Resolver struct {
	pool       *pgxpool.Pool
	baseDomain string
	dev        bool

	mu    sync.Mutex
	cache map[string]cached
	ttl   time.Duration
}

type cached struct {
	t       Tenant
	found   bool
	expires time.Time
}

func NewResolver(pool *pgxpool.Pool, baseDomain string, dev bool) *Resolver {
	return &Resolver{pool: pool, baseDomain: baseDomain, dev: dev, cache: map[string]cached{}, ttl: 30 * time.Second}
}

// Slug Host sarlavhasidan markaz slug'ini ajratadi.
// Dev rejimda X-Tenant sarlavhasi ham qabul qilinadi (curl va testlar uchun).
func (r *Resolver) Slug(req *http.Request) string {
	if r.dev {
		if s := strings.ToLower(strings.TrimSpace(req.Header.Get("X-Tenant"))); s != "" {
			return s
		}
	}
	host := strings.ToLower(req.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	suffix := "." + r.baseDomain
	if !strings.HasSuffix(host, suffix) {
		return ""
	}
	sub := strings.TrimSuffix(host, suffix)
	if sub == "" || strings.Contains(sub, ".") {
		return ""
	}
	return sub
}

func (r *Resolver) Lookup(ctx context.Context, slug string) (Tenant, bool, error) {
	now := time.Now()
	r.mu.Lock()
	if c, ok := r.cache[slug]; ok && now.Before(c.expires) {
		r.mu.Unlock()
		return c.t, c.found, nil
	}
	r.mu.Unlock()

	row, err := dbq.New(r.pool).GetTenantBySlug(ctx, slug)
	found := true
	if db.IsNotFound(err) {
		found, err = false, nil
	}
	if err != nil {
		return Tenant{}, false, err
	}
	t := Tenant{ID: row.ID, Slug: row.Slug, Name: row.Name, Status: row.Status, DefaultLocale: row.DefaultLocale, Timezone: row.Timezone}

	r.mu.Lock()
	r.cache[slug] = cached{t: t, found: found, expires: now.Add(r.ttl)}
	r.mu.Unlock()
	return t, found, nil
}

// Middleware markazni aniqlaydi va kontekstga qo'yadi. Markaz topilmasa 404,
// to'xtatilgan bo'lsa 403 qaytaradi.
func (r *Resolver) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		slug := r.Slug(req)
		if slug == "" || Reserved[slug] {
			httpx.Error(w, req, http.StatusNotFound, "tenant_not_found")
			return
		}
		t, found, err := r.Lookup(req.Context(), slug)
		if err != nil {
			httpx.Internal(w, req, err)
			return
		}
		if !found {
			httpx.Error(w, req, http.StatusNotFound, "tenant_not_found")
			return
		}
		// To'xtatilgan markaz: faqat kirish va obuna sahifasi (ega to'lov ma'lumotini ko'radi).
		if t.Status == "suspended" && !suspendedAllowed(req.URL.Path) {
			httpx.Error(w, req, http.StatusForbidden, "tenant_suspended")
			return
		}
		next.ServeHTTP(w, req.WithContext(WithContext(req.Context(), t)))
	})
}

// suspendedAllowed — to'xtatilgan markazda ham ishlaydigan yo'llar.
func suspendedAllowed(path string) bool {
	for _, p := range []string{"/api/v1/auth/login", "/api/v1/auth/logout", "/api/v1/auth/me", "/api/v1/subscription"} {
		if path == p {
			return true
		}
	}
	return false
}
