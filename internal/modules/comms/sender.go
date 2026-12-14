package comms

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/telegram"
)

const maxAttempts = 5

// RunSender navbatdagi xabarlarni ctx bekor qilinguncha yuboradi (worker).
func (s *Service) RunSender(ctx context.Context) {
	for {
		n, err := s.SendBatch(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("comms sender", "err", err)
		}
		if n > 0 && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// SendBatch bir paket xabarni yuboradi. Navbatdan olish — sys (BYPASSRLS) ulanishda,
// kanal kalitlari — har markaz uchun RLS ostida.
func (s *Service) SendBatch(ctx context.Context) (int, error) {
	if s.sys == nil {
		return 0, errors.New("comms: sys pool yo'q")
	}
	n := 0
	err := db.Tx(ctx, s.sys, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		msgs, err := q.ClaimQueuedMessages(ctx, 30)
		if err != nil {
			return err
		}
		n = len(msgs)
		cache := map[uuid.UUID]*creds{}
		for _, m := range msgs {
			c, ok := cache[m.TenantID]
			if !ok {
				c = &creds{}
				if err := s.tx(ctx, m.TenantID, func(_ pgx.Tx, tq *dbq.Queries) error {
					v, err := s.loadCreds(ctx, tq, m.TenantID)
					*c = v
					return err
				}); err != nil {
					slog.Error("comms creds", "tenant", m.TenantID, "err", err)
					c = &creds{}
				}
				cache[m.TenantID] = c
			}
			providerID, sendErr := s.deliver(ctx, c, m)
			if err := s.markResult(ctx, q, m, providerID, sendErr); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

var errChannelOff = errors.New("kanal ulanmagan yoki o'chirilgan")

func (s *Service) deliver(ctx context.Context, c *creds, m dbq.Message) (string, error) {
	sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	switch m.Channel {
	case "telegram":
		if c.telegramToken == "" {
			return "", errChannelOff
		}
		chat, err := strconv.ParseInt(m.Recipient, 10, 64)
		if err != nil {
			return "", err
		}
		id, err := s.tg.SendMessage(sctx, c.telegramToken, chat, m.Body, nil)
		return strconv.FormatInt(id, 10), err
	case "sms":
		if c.sms == nil {
			return "", errChannelOff
		}
		return s.sms.Send(sctx, *c.sms, m.Recipient, m.Body)
	}
	return "", errChannelOff
}

func (s *Service) markResult(ctx context.Context, q *dbq.Queries, m dbq.Message, providerID string, sendErr error) error {
	if sendErr == nil {
		return q.MarkMessageSent(ctx, dbq.MarkMessageSentParams{ID: m.ID, ProviderID: &providerID})
	}
	msg := sendErr.Error()
	var te *telegram.Error
	permanent := errors.Is(sendErr, errChannelOff)
	retryAfter := int32(30) << min(m.Attempts, 6) // 30s, 1m, 2m, ...
	if errors.As(sendErr, &te) {
		switch {
		case te.Code == 403 || te.Code == 400:
			// Bot bloklangan yoki chat yo'q — bu chatga boshqa yubormaymiz.
			permanent = true
			if te.Code == 403 {
				chat, _ := strconv.ParseInt(m.Recipient, 10, 64)
				_ = s.tx(ctx, m.TenantID, func(_ pgx.Tx, tq *dbq.Queries) error {
					if err := tq.DeactivateChat(ctx, chat); err != nil {
						return err
					}
					return tq.DeactivateStaffChat(ctx, chat)
				})
			}
		case te.Code == 429 && te.RetryAfter > 0:
			retryAfter = int32(te.RetryAfter)
		}
	}
	if permanent || m.Attempts+1 >= maxAttempts {
		slog.Warn("comms message failed", "id", m.ID, "channel", m.Channel, "err", sendErr)
		return q.MarkMessageFailed(ctx, dbq.MarkMessageFailedParams{ID: m.ID, Error: &msg})
	}
	return q.MarkMessageRetry(ctx, dbq.MarkMessageRetryParams{ID: m.ID, Error: &msg, BackoffSecs: retryAfter})
}
