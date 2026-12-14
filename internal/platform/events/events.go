// Package events — outbox pattern.
//
// Publish eventni biznes o'zgarish bilan BITTA tranzaksiyada outbox jadvaliga yozadi:
// tranzaksiya bekor bo'lsa event ham yo'q, commit bo'lsa event albatta qayta ishlanadi
// (server o'chib qolsa ham). Relay (worker jarayoni) eventlarni o'qib handlerlarga uzatadi.
// Handlerlar idempotent bo'lishi kerak: kamida bir marta yetkazish kafolatlanadi.
package events

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
)

// Event turlari. Modullar o'z eventlarini shu yerga qo'shadi.
const (
	TenantCreated = "tenant.created"
	UserCreated   = "user.created"

	LeadCreated      = "lead.created"
	LeadAssigned     = "lead.assigned"
	LeadStageChanged = "lead.stage_changed"
	LeadRepeated     = "lead.repeat_inquiry"

	StudentCreated    = "student.created"
	EnrollmentCreated = "enrollment.created"
	EnrollmentFrozen  = "enrollment.frozen"
	EnrollmentLeft    = "enrollment.left"
	AttendanceAbsent  = "attendance.absent" // ota-onaga xabar uchun

	InvoiceIssued    = "invoice.issued"
	InvoiceOverdue   = "invoice.overdue"
	PaymentReceived  = "payment.received" // kvitansiya uchun
	PaymentCancelled = "payment.cancelled"

	// Avtomatlashtirish
	NotificationCreated = "notification.created" // xodimga: Telegram'ga ham yuborish
	LeadTrialReminder   = "lead.trial_reminder"  // mijozga: ertaga sinov darsi (SMS)
)

type Event struct {
	ID          int64
	TenantID    uuid.UUID
	Type        string
	AggregateID string
	Payload     json.RawMessage
	Attempts    int32
	CreatedAt   time.Time
}

// Publish tx tenant kontekstida bo'lishi kerak (db.WithTenant), aks holda RLS rad etadi.
func Publish(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, eventType, aggregateID string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("event payload: %w", err)
	}
	var agg *string
	if aggregateID != "" {
		agg = &aggregateID
	}
	_, err = dbq.New(tx).InsertOutboxEvent(ctx, dbq.InsertOutboxEventParams{
		TenantID: tenantID, EventType: eventType, AggregateID: agg, Payload: b,
	})
	return err
}

type Handler func(ctx context.Context, e Event) error

type Relay struct {
	pool        *pgxpool.Pool // edu_worker (BYPASSRLS)
	handlers    map[string][]Handler
	BatchSize   int32
	Interval    time.Duration
	MaxAttempts int32
	HandlerTTL  time.Duration
}

func NewRelay(pool *pgxpool.Pool) *Relay {
	return &Relay{
		pool: pool, handlers: map[string][]Handler{},
		BatchSize: 50, Interval: time.Second, MaxAttempts: 10, HandlerTTL: 30 * time.Second,
	}
}

func (r *Relay) On(eventType string, h Handler) {
	r.handlers[eventType] = append(r.handlers[eventType], h)
}

// Run ctx bekor qilinguncha outbox'ni so'rab turadi.
func (r *Relay) Run(ctx context.Context) error {
	slog.Info("outbox relay started")
	for {
		n, err := r.ProcessBatch(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("outbox batch failed", "err", err)
		}
		if n > 0 && err == nil {
			continue // navbatda yana bo'lishi mumkin
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(r.Interval):
		}
	}
}

// ProcessBatch bitta paketni qayta ishlaydi va nechta event olinganini qaytaradi.
// FOR UPDATE SKIP LOCKED tufayli bir nechta worker parallel ishlashi xavfsiz.
func (r *Relay) ProcessBatch(ctx context.Context) (int, error) {
	var n int
	err := db.Tx(ctx, r.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		rows, err := q.ClaimOutboxBatch(ctx, r.BatchSize)
		if err != nil {
			return err
		}
		n = len(rows)
		for _, row := range rows {
			e := Event{ID: row.ID, TenantID: row.TenantID, Type: row.EventType, Payload: row.Payload, Attempts: row.Attempts, CreatedAt: row.CreatedAt}
			if row.AggregateID != nil {
				e.AggregateID = *row.AggregateID
			}
			if herr := r.dispatch(ctx, e); herr != nil {
				msg := herr.Error()
				if row.Attempts+1 >= r.MaxAttempts {
					slog.Error("outbox event dead", "id", e.ID, "type", e.Type, "tenant", e.TenantID, "err", herr)
					err = q.MarkOutboxDead(ctx, dbq.MarkOutboxDeadParams{ID: row.ID, LastError: &msg})
				} else {
					slog.Warn("outbox event retry", "id", e.ID, "type", e.Type, "attempt", row.Attempts+1, "err", herr)
					err = q.MarkOutboxRetry(ctx, dbq.MarkOutboxRetryParams{ID: row.ID, LastError: &msg, BackoffSecs: backoff(row.Attempts)})
				}
			} else {
				err = q.MarkOutboxProcessed(ctx, row.ID)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

func (r *Relay) dispatch(ctx context.Context, e Event) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("handler panic: %v", p)
		}
	}()
	for _, h := range r.handlers[e.Type] {
		hctx, cancel := context.WithTimeout(ctx, r.HandlerTTL)
		err := h(hctx, e)
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

// backoff: 2, 4, 8 ... soniya, eng ko'pi 1 soat.
func backoff(attempts int32) int32 {
	s := int32(1) << min(attempts+1, 11)
	return min(s, 3600)
}
