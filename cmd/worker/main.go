// worker — fon jarayoni:
//   - outbox eventlarini o'qib handlerlarga uzatadi;
//   - har 10 daqiqada moliya davriy ishlari: oylik hisob-fakturalar (billing_day),
//     muddati o'tgan hisob-fakturalar uchun invoice.overdue eventi;
//   - har daqiqada avtomatlashtirish qoidalari (lid ishlanmadi, sinov dars, ketish xavfi, qarz);
//   - obuna: muddati + imtiyozi tugagan markazlarni to'xtatish (har 10 daqiqada);
//   - Meta Lead Ads: webhook lidlari va har 3 daqiqada zaxira so'rov;
//   - aloqa: eventlardan xabarlar (Telegram/SMS), navbatdagi xabarlarni yuborish,
//     dev'da Telegram botlaridan long polling.
//
// Ikki ulanish: sys (edu_worker, BYPASSRLS) — faqat barcha markazlar bo'yicha navbat va
// ro'yxatlar uchun; app (edu_app, RLS) — markazga tegishli barcha ish. Shu tufayli
// bitta markaz uchun bajarilgan ish boshqa markaz ma'lumotiga tega olmaydi.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/modules/automation"
	"eduplatform/internal/modules/comms"
	"eduplatform/internal/modules/crm"
	"eduplatform/internal/modules/finance"
	"eduplatform/internal/modules/integrations"
	"eduplatform/internal/modules/tenancy"
	"eduplatform/internal/platform/config"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/eskiz"
	"eduplatform/internal/platform/events"
	"eduplatform/internal/platform/meta"
	"eduplatform/internal/platform/secret"
	"eduplatform/internal/platform/telegram"
)

const (
	scheduleInterval   = 10 * time.Minute
	automationInterval = time.Minute
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("worker stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := config.Require("WORKER_DATABASE_URL", cfg.WorkerDatabaseURL, "DATABASE_URL", cfg.DatabaseURL, "SECRET_KEY", cfg.SecretKey); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sys, err := db.Connect(ctx, cfg.WorkerDatabaseURL)
	if err != nil {
		return err
	}
	defer sys.Close()
	app, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer app.Close()
	box, err := secret.New(cfg.SecretKey)
	if err != nil {
		return err
	}

	fin := finance.NewService(app, nil)
	auto := automation.NewService(app)
	integ := integrations.NewService(app, sys, box, meta.New(cfg.MetaGraphURL, cfg.MetaDialogURL, cfg.MetaAppID, cfg.MetaAppSecret),
		crm.NewService(app), integrations.Options{StateKey: cfg.SecretKey, PanelURL: cfg.TenantPanelURL})
	com := comms.NewService(app, sys, box, telegram.New(cfg.TelegramAPIURL), eskiz.New(cfg.EskizAPIURL),
		comms.Options{TelegramMode: cfg.TelegramMode, BaseDomain: cfg.BaseDomain})
	relay := events.NewRelay(sys)

	logEvent := func(_ context.Context, e events.Event) error {
		slog.Info("event", "type", e.Type, "tenant", e.TenantID, "aggregate", e.AggregateID)
		return nil
	}
	for _, t := range []string{
		events.TenantCreated, events.UserCreated,
		events.LeadCreated, events.LeadAssigned, events.LeadStageChanged, events.LeadRepeated,
		events.StudentCreated, events.EnrollmentCreated, events.EnrollmentFrozen, events.EnrollmentLeft,
		events.AttendanceAbsent,
		events.InvoiceIssued, events.InvoiceOverdue, events.PaymentReceived, events.PaymentCancelled,
		events.NotificationCreated, events.LeadTrialReminder,
	} {
		relay.On(t, logEvent)
	}
	// Meta webhook lidlari: Graph'dan olib CRM'ga.
	relay.On(integrations.EventLeadgen, integ.OnLeadgen)
	// Aloqa: ota-onalarga Telegram/SMS xabarlari.
	for t, h := range com.Handlers() {
		relay.On(t, h)
	}

	// Oy o'rtasida guruhga yozilgan o'quvchiga birinchi hisob-faktura darhol chiqadi.
	relay.On(events.EnrollmentCreated, func(ctx context.Context, e events.Event) error {
		var p struct {
			EnrollmentID uuid.UUID `json:"enrollment_id"`
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return err
		}
		t, err := dbq.New(app).GetTenant(ctx, e.TenantID)
		if err != nil {
			return err
		}
		n, err := fin.OnEnrollment(ctx, e.TenantID, t.Timezone, p.EnrollmentID)
		if n > 0 {
			slog.Info("first invoice issued", "tenant", e.TenantID, "enrollment", p.EnrollmentID, "count", n)
		}
		return err
	})

	go schedule(ctx, sys, fin, tenancy.NewService(app))
	go automate(ctx, sys, auto)
	go integ.RunPolling(ctx)
	go com.RunSender(ctx)
	go com.RunPolling(ctx)
	return relay.Run(ctx)
}

// schedule ishga tushganda va keyin har scheduleInterval da barcha markazlar uchun
// moliya davriy ishlarini bajaradi. Ishlar idempotent: bir necha worker yoki qayta
// ishga tushirish takroriy hisob-faktura chiqarmaydi.
func schedule(ctx context.Context, sys *pgxpool.Pool, fin *finance.Service, plat *tenancy.Service) {
	for {
		// Obuna: muddati va 7 kunlik imtiyozi tugagan markazlar to'xtatiladi.
		if n, err := plat.SuspendExpired(ctx); err != nil && ctx.Err() == nil {
			slog.Error("scheduler: subscriptions", "err", err)
		} else if n > 0 {
			slog.Info("scheduler: suspended unpaid tenants", "count", n)
		}
		tenants, err := dbq.New(sys).ActiveTenants(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("scheduler: tenants", "err", err)
		}
		for _, t := range tenants {
			res, err := fin.RunTenant(ctx, t.ID, t.Timezone)
			switch {
			case err != nil && ctx.Err() == nil:
				slog.Error("scheduler: finance", "tenant", t.ID, "err", err)
			case res.Issued > 0 || res.Overdue > 0:
				slog.Info("scheduler: finance", "tenant", t.ID, "period", res.Period, "issued", res.Issued, "overdue", res.Overdue)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(scheduleInterval):
		}
	}
}

// automate har automationInterval da barcha faol markazlar uchun avtomatlashtirish
// qoidalarini bajaradi. Har qoida bitta holat uchun bir marta ishlaydi (automation_runs).
func automate(ctx context.Context, sys *pgxpool.Pool, auto *automation.Service) {
	for {
		tenants, err := dbq.New(sys).ActiveTenants(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("automation: tenants", "err", err)
		}
		for _, t := range tenants {
			res, err := auto.RunTenant(ctx, t.ID, t.Timezone)
			if err != nil && ctx.Err() == nil {
				slog.Error("automation", "tenant", t.ID, "err", err)
			}
			for rule, n := range res {
				if n > 0 {
					slog.Info("automation", "tenant", t.ID, "rule", rule, "count", n)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(automationInterval):
		}
	}
}
