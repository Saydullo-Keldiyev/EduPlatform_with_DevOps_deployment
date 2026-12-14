package comms

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/validate"
)

type BroadcastInput struct {
	Body        string      `json:"body"`
	GroupIDs    []uuid.UUID `json:"group_ids"`    // bo'sh — barcha faol o'quvchilar
	DebtorsOnly bool        `json:"debtors_only"` // faqat muddati o'tgan qarzi borlar
	UseSMS      bool        `json:"use_sms"`      // Telegram'da bo'lmaganlarga SMS
}

type BroadcastResult struct {
	ID          uuid.UUID `json:"id"`
	Students    int       `json:"students"`
	Telegram    int       `json:"telegram"`
	SMS         int       `json:"sms"`
	Unreachable int       `json:"unreachable"` // Telegram'da yo'q va SMS yuborilmadi
}

// Broadcast ota-onalarga ommaviy xabar yuboradi (navbatga qo'yadi).
func (s *Service) Broadcast(ctx context.Context, tenantID uuid.UUID, tz string, actor Actor, in BroadcastInput) (BroadcastResult, error) {
	in.Body = strings.TrimSpace(in.Body)
	if !validate.NonEmpty(in.Body, 1000) {
		return BroadcastResult{}, ValidationError{"body": "required"}
	}
	if in.GroupIDs == nil {
		in.GroupIDs = []uuid.UUID{}
	}
	var res BroadcastResult
	err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		tg, sms := s.activeChannels(ctx, q)
		if !tg && !(sms && in.UseSMS) {
			return ErrNotConfigured
		}
		aud, _ := json.Marshal(map[string]any{"group_ids": in.GroupIDs, "debtors_only": in.DebtorsOnly})
		b, err := q.InsertBroadcast(ctx, dbq.InsertBroadcastParams{
			TenantID: tenantID, Body: in.Body, Audience: aud, UseSms: in.UseSMS,
			CreatedBy: uuid.NullUUID{UUID: actor.UserID, Valid: actor.UserID != uuid.Nil},
		})
		if err != nil {
			return err
		}
		res.ID = b.ID
		students, err := q.AudienceStudents(ctx, dbq.AudienceStudentsParams{
			GroupIds: in.GroupIDs, DebtorsOnly: in.DebtorsOnly, Today: civil.Today(tz, s.now()),
		})
		if err != nil {
			return err
		}
		res.Students = len(students)
		htmlBody := render(in.Body, nil, true)
		sentPhones := map[string]bool{} // bir ota-onaga (aka-uka) bitta SMS
		for _, st := range students {
			chats := []int64{}
			if tg {
				if chats, err = q.StudentChats(ctx, st.ID); err != nil {
					return err
				}
			}
			for _, c := range chats {
				if err := s.enqueueBroadcast(ctx, q, tenantID, b.ID, "telegram", strconv.FormatInt(c, 10), st.ID, htmlBody); err != nil {
					return err
				}
				res.Telegram++
			}
			if len(chats) > 0 {
				continue
			}
			phone := st.ParentPhone
			if phone == nil {
				phone = st.Phone
			}
			if in.UseSMS && sms && phone != nil && !sentPhones[*phone] {
				sentPhones[*phone] = true
				if err := s.enqueueBroadcast(ctx, q, tenantID, b.ID, "sms", *phone, st.ID, in.Body); err != nil {
					return err
				}
				res.SMS++
				continue
			}
			res.Unreachable++
		}
		if err := q.SetBroadcastTotal(ctx, dbq.SetBroadcastTotalParams{ID: b.ID, Total: int32(res.Telegram + res.SMS)}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{TenantID: tenantID, ActorID: actor.UserID, Action: "create", Entity: "broadcast",
			EntityID: b.ID.String(), Data: res, IP: actor.IP})
	})
	return res, err
}

func (s *Service) enqueueBroadcast(ctx context.Context, q *dbq.Queries, tenantID, broadcastID uuid.UUID, channel, recipient string, studentID uuid.UUID, body string) error {
	_, err := q.InsertMessage(ctx, dbq.InsertMessageParams{
		TenantID: tenantID, Channel: channel, Recipient: recipient,
		StudentID: uuid.NullUUID{UUID: studentID, Valid: true}, BroadcastID: uuid.NullUUID{UUID: broadcastID, Valid: true}, Body: body,
	})
	return err
}

func (s *Service) Broadcasts(ctx context.Context, tenantID uuid.UUID) (out []dbq.ListBroadcastsRow, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		out, err = q.ListBroadcasts(ctx)
		return err
	})
	return out, err
}

type MessageFilter struct {
	Status, Channel string
	StudentID       *uuid.UUID
	BroadcastID     *uuid.UUID
	Limit, Offset   int32
}

func (s *Service) Messages(ctx context.Context, tenantID uuid.UUID, f MessageFilter) (out []dbq.ListMessagesRow, err error) {
	str := func(v string) *string {
		if v == "" {
			return nil
		}
		return &v
	}
	nu := func(v *uuid.UUID) uuid.NullUUID {
		if v == nil {
			return uuid.NullUUID{}
		}
		return uuid.NullUUID{UUID: *v, Valid: true}
	}
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		out, err = q.ListMessages(ctx, dbq.ListMessagesParams{
			Status: str(f.Status), Channel: str(f.Channel), StudentID: nu(f.StudentID), BroadcastID: nu(f.BroadcastID),
			Lim: f.Limit, Off: f.Offset,
		})
		return err
	})
	return out, err
}

// StudentLinks — o'quvchiga nechta Telegram chat ulangan (panelda belgi uchun).
func (s *Service) StudentLinks(ctx context.Context, tenantID, studentID uuid.UUID) (n int32, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		n, err = q.CountStudentChats(ctx, studentID)
		return err
	})
	return n, err
}

// TestSMS sozlamani tekshirish uchun bitta SMS navbatga qo'yadi.
func (s *Service) TestSMS(ctx context.Context, tenantID uuid.UUID, phone, text string) error {
	p, ok := validate.Phone(phone)
	if !ok {
		return ValidationError{"phone": "invalid"}
	}
	if strings.TrimSpace(text) == "" {
		return ValidationError{"text": "required"}
	}
	return s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if _, sms := s.activeChannels(ctx, q); !sms {
			return ErrNotConfigured
		}
		return enqueue(ctx, q, tenantID, "sms", p, uuid.Nil, uuid.Nil, "test", strings.TrimSpace(text))
	})
}
