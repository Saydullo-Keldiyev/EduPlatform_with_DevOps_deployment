// api — HTTP server: markazlar paneli (subdomen orqali) va SuperAdmin API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // markaz vaqt zonalari (Asia/Tashkent) konteynerda ham ishlashi uchun

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/redis/go-redis/v9"

	"eduplatform/internal/modules/academic"
	"eduplatform/internal/modules/automation"
	"eduplatform/internal/modules/comms"
	"eduplatform/internal/modules/crm"
	"eduplatform/internal/modules/finance"
	"eduplatform/internal/modules/iam"
	"eduplatform/internal/modules/integrations"
	"eduplatform/internal/modules/tenancy"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/config"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/eskiz"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/meta"
	"eduplatform/internal/platform/secret"
	"eduplatform/internal/platform/subscription"
	"eduplatform/internal/platform/telegram"
	"eduplatform/internal/platform/tenant"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := config.Require("DATABASE_URL", cfg.DatabaseURL, "SECRET_KEY", cfg.SecretKey); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	ropt, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return err
	}
	rdb := redis.NewClient(ropt)
	defer rdb.Close()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return err
	}

	box, err := secret.New(cfg.SecretKey)
	if err != nil {
		return err
	}

	sessions := auth.NewSessions(rdb, cfg.SessionTTL)
	authMW := auth.NewMiddleware(sessions, pool)
	loginLimiter := auth.NewRateLimiter(rdb, 10, 15*time.Minute)
	resolver := tenant.NewResolver(pool, cfg.BaseDomain, cfg.IsDev())
	secure := !cfg.IsDev()

	crmSvc := crm.NewService(pool)
	iamH := iam.NewHandler(pool, sessions, authMW, loginLimiter, secure, crmSvc)
	crmH := crm.NewHandler(crmSvc, auth.NewRateLimiter(rdb, 20, time.Hour))
	academicH := academic.NewHandler(academic.NewService(pool, crmSvc))
	financeH := finance.NewHandler(finance.NewService(pool, box))
	commsH := comms.NewHandler(comms.NewService(pool, nil, box, telegram.New(cfg.TelegramAPIURL), eskiz.New(cfg.EskizAPIURL),
		comms.Options{TelegramMode: cfg.TelegramMode, BaseDomain: cfg.BaseDomain}))
	autoH := automation.NewHandler(automation.NewService(pool))
	metaClient := meta.New(cfg.MetaGraphURL, cfg.MetaDialogURL, cfg.MetaAppID, cfg.MetaAppSecret)
	integH := integrations.NewHandler(integrations.NewService(pool, nil, box, metaClient, crmSvc, integrations.Options{
		RedirectURL: cfg.MetaRedirectURL, StateKey: cfg.SecretKey, PanelURL: cfg.TenantPanelURL,
	}), metaClient, cfg.MetaVerifyToken)
	platformH := tenancy.NewHandler(tenancy.NewService(pool), pool, sessions, authMW, loginLimiter, secure, cfg.SupportContact)

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP) // faqat ishonchli reverse proxy (nginx) ortida ishlatiladi
	r.Use(requestLogger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "db_down"})
			return
		}
		if err := rdb.Ping(r.Context()).Err(); err != nil {
			httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "redis_down"})
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Route("/api/v1", func(r chi.Router) {
		// SuperAdmin: subdomenga bog'liq emas.
		r.Route("/platform", platformH.Routes)
		// Meta OAuth qaytishi va webhook: subdomensiz (markaz state/page_id orqali topiladi).
		r.Route("/meta", integH.PublicRoutes)
		// Markaz API: subdomen -> tenant.
		r.Group(func(r chi.Router) {
			r.Use(resolver.Middleware)
			iamH.Routes(r)
			r.Route("/public", crmH.PublicRoutes)
			r.Route("/pay", financeH.PublicRoutes)
			r.Route("/tg", commsH.PublicRoutes)
			r.Group(func(r chi.Router) {
				r.Use(authMW.RequireTenantUser)
				r.Route("/crm", crmH.Routes)
				r.Route("/academic", academicH.Routes)
				r.Route("/finance", financeH.Routes)
				r.Route("/comms", commsH.Routes)
				r.Route("/subscription", tenancy.NewTenantHandler(pool, cfg.SupportContact).Routes)
				r.With(subscription.RequireFeature(pool, subscription.FeatureAutomation)).Route("/automation", autoH.Routes)
				r.Route("/notifications", autoH.NotificationRoutes)
				r.Route("/integrations", integH.Routes)
			})
		})
	})
	r.NotFound(func(w http.ResponseWriter, r *http.Request) { httpx.Error(w, r, http.StatusNotFound, "not_found") })

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		slog.Info("api listening", "addr", cfg.HTTPAddr, "env", cfg.Env, "base_domain", cfg.BaseDomain)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	slog.Info("api shutting down")
	return srv.Shutdown(shutdownCtx)
}

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		slog.Info("http",
			"method", r.Method, "host", r.Host, "path", r.URL.Path, "status", ww.Status(),
			"dur_ms", time.Since(start).Milliseconds(), "req_id", middleware.GetReqID(r.Context()))
	})
}
