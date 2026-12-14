package comms

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
)

// onStaffNotification — avtomatlashtirish bildirishnomasini xodimning Telegram'iga
// (markaz botiga raqami bilan ulangan bo'lsa) yuboradi.
func (s *Service) onStaffNotification(ctx context.Context, e events.Event) error {
	var p struct {
		UserID uuid.UUID `json:"user_id"`
		Title  string    `json:"title"`
		Body   string    `json:"body"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return err
	}
	return s.tx(ctx, e.TenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if tg, _ := s.activeChannels(ctx, q); !tg {
			return nil
		}
		chats, err := q.StaffChats(ctx, p.UserID)
		if err != nil || len(chats) == 0 {
			return err
		}
		text := "🔔 <b>" + tgEscape.Replace(p.Title) + "</b>"
		if p.Body != "" {
			text += "\n" + tgEscape.Replace(p.Body)
		}
		for _, c := range chats {
			if err := enqueue(ctx, q, e.TenantID, "telegram", strconv.FormatInt(c, 10), uuid.Nil, uuid.Nil, "staff.notification", text); err != nil {
				return err
			}
		}
		return nil
	})
}

// onTrialReminder — mijozga (lid) ertangi sinov darsi haqida SMS.
func (s *Service) onTrialReminder(ctx context.Context, e events.Event) error {
	var p struct {
		LeadID uuid.UUID `json:"lead_id"`
		Name   string    `json:"name"`
		Phone  string    `json:"phone"`
		Date   string    `json:"date"`
		Time   string    `json:"time"`
		Course string    `json:"course"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return err
	}
	ti, err := s.tenantInfo(ctx, e.TenantID)
	if err != nil {
		return err
	}
	return s.tx(ctx, e.TenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		tpl, err := template(ctx, q, TplTrialReminder, ti.locale)
		if err != nil || !tpl.SMSFallback {
			return err
		}
		if _, sms := s.activeChannels(ctx, q); !sms {
			return nil
		}
		name := p.Name
		if f := strings.Fields(p.Name); len(f) > 0 {
			name = f[0]
		}
		return enqueue(ctx, q, e.TenantID, "sms", p.Phone, uuid.Nil, p.LeadID, TplTrialReminder, render(tpl.Body, map[string]string{
			"name": name, "date": p.Date, "time": p.Time, "course": p.Course, "center": ti.name,
		}, false))
	})
}
