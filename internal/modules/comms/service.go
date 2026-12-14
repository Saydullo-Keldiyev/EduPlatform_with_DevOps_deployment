// Package comms — aloqa (MVP moduli 4): har markazning o'z Telegram boti (ota-onalar),
// Eskiz SMS, xabar shablonlari, eventlardan avtomatik xabarlar, ommaviy xabarnomalar.
//
// Oqim: modul eventi (attendance.absent, invoice.issued, ...) -> worker handler ->
// messages navbatiga yoziladi -> yuboruvchi (sender) Telegram yoki SMS orqali yuboradi,
// xatoda qayta urinadi, natija jurnalda qoladi.
//
// Muhim: markazga tegishli barcha so'rovlar RLS ostidagi ulanishda (edu_app) bajariladi;
// BYPASSRLS ulanish (sys) faqat navbatdan olish va faol botlar ro'yxati uchun.
package comms

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/eskiz"
	"eduplatform/internal/platform/secret"
	"eduplatform/internal/platform/telegram"
	"eduplatform/internal/platform/validate"
)

var (
	ErrNotFound       = errors.New("comms: topilmadi")
	ErrNotConfigured  = errors.New("comms: kanal ulanmagan")
	ErrInvalidToken   = errors.New("comms: bot tokeni noto'g'ri")
	ErrInvalidAccount = errors.New("comms: Eskiz login yoki parol noto'g'ri")
)

type ValidationError map[string]string

func (v ValidationError) Error() string {
	return fmt.Sprintf("comms: validatsiya: %v", map[string]string(v))
}

type Actor struct {
	UserID uuid.UUID
	IP     string
}

// Options — muhitga bog'liq sozlamalar.
type Options struct {
	TelegramMode string // "polling" (dev) yoki "webhook" (prod)
	BaseDomain   string // webhook URL uchun: https://<slug>.<BaseDomain>/api/v1/tg/<secret>
}

type Service struct {
	pool *pgxpool.Pool // edu_app — RLS ostida
	sys  *pgxpool.Pool // edu_worker — faqat navbat/ro'yxat (API'da nil)
	box  *secret.Box
	tg   *telegram.Client
	sms  *eskiz.Client
	opt  Options
	now  func() time.Time
}

func NewService(pool, sys *pgxpool.Pool, box *secret.Box, tg *telegram.Client, sms *eskiz.Client, opt Options) *Service {
	if opt.TelegramMode == "" {
		opt.TelegramMode = "polling"
	}
	return &Service{pool: pool, sys: sys, box: box, tg: tg, sms: sms, opt: opt, now: time.Now}
}

func (s *Service) tx(ctx context.Context, tenantID uuid.UUID, fn func(tx pgx.Tx, q *dbq.Queries) error) error {
	return db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error { return fn(tx, dbq.New(tx)) })
}

// --- Kanallar ------------------------------------------------------------------

type TelegramPublic struct {
	BotID    int64  `json:"bot_id"`
	Username string `json:"username"`
	Name     string `json:"name"`
}

type SMSPublic struct {
	Email string `json:"email"`
	From  string `json:"from"`
}

// Channels — panel uchun: nima ulangan (maxfiy qiymatlarsiz).
type Channels struct {
	Telegram *struct {
		TelegramPublic
		IsActive bool   `json:"is_active"`
		Mode     string `json:"mode"`
		Link     string `json:"link"`
	} `json:"telegram"`
	SMS *struct {
		SMSPublic
		IsActive bool `json:"is_active"`
	} `json:"sms"`
}

func (s *Service) Channels(ctx context.Context, tenantID uuid.UUID) (out Channels, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if c, err := q.GetCommChannel(ctx, "telegram"); err == nil {
			out.Telegram = &struct {
				TelegramPublic
				IsActive bool   `json:"is_active"`
				Mode     string `json:"mode"`
				Link     string `json:"link"`
			}{IsActive: c.IsActive, Mode: s.opt.TelegramMode}
			_ = json.Unmarshal(c.PublicConfig, &out.Telegram.TelegramPublic)
			out.Telegram.Link = "https://t.me/" + out.Telegram.Username
		} else if !db.IsNotFound(err) {
			return err
		}
		if c, err := q.GetCommChannel(ctx, "sms"); err == nil {
			out.SMS = &struct {
				SMSPublic
				IsActive bool `json:"is_active"`
			}{IsActive: c.IsActive}
			_ = json.Unmarshal(c.PublicConfig, &out.SMS.SMSPublic)
		} else if !db.IsNotFound(err) {
			return err
		}
		return nil
	})
	return out, err
}

type TelegramInput struct {
	Token    string `json:"token"` // bo'sh — avvalgisi saqlanadi
	IsActive *bool  `json:"is_active"`
}

// SetTelegram bot tokenini tekshiradi (getMe), shifrlab saqlaydi va webhook/pollingni sozlaydi.
func (s *Service) SetTelegram(ctx context.Context, tenantID uuid.UUID, slug string, actor Actor, in TelegramInput) (Channels, error) {
	in.Token = strings.TrimSpace(in.Token)
	err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		token := in.Token
		active := true
		if in.IsActive != nil {
			active = *in.IsActive
		}
		old, oerr := q.GetCommChannel(ctx, "telegram")
		if oerr != nil && !db.IsNotFound(oerr) {
			return oerr
		}
		if token == "" {
			if db.IsNotFound(oerr) {
				return ValidationError{"token": "required"}
			}
			plain, err := s.box.Open(old.SecretEnc, tenantID[:])
			if err != nil {
				return err
			}
			token = string(plain)
		}
		me, err := s.tg.GetMe(ctx, token)
		if err != nil {
			var te *telegram.Error
			if errors.As(err, &te) && (te.Code == 401 || te.Code == 404) {
				return ErrInvalidToken
			}
			return fmt.Errorf("telegram getMe: %w", err)
		}
		sealed, err := s.box.Seal([]byte(token), tenantID[:])
		if err != nil {
			return err
		}
		pub, _ := json.Marshal(TelegramPublic{BotID: me.ID, Username: me.Username, Name: me.FirstName})
		b := make([]byte, 24)
		_, _ = rand.Read(b)
		hook := hex.EncodeToString(b)
		if _, err := q.UpsertCommChannel(ctx, dbq.UpsertCommChannelParams{
			TenantID: tenantID, Channel: "telegram", IsActive: active, PublicConfig: pub, SecretEnc: sealed, WebhookSecret: &hook,
		}); err != nil {
			return err
		}
		if s.opt.TelegramMode == "webhook" && active {
			url := fmt.Sprintf("https://%s.%s/api/v1/tg/%s", slug, s.opt.BaseDomain, hook)
			if err := s.tg.SetWebhook(ctx, token, url, hook); err != nil {
				return fmt.Errorf("telegram setWebhook: %w", err)
			}
		} else if err := s.tg.DeleteWebhook(ctx, token); err != nil {
			return fmt.Errorf("telegram deleteWebhook: %w", err)
		}
		return audit.Record(ctx, tx, audit.Entry{TenantID: tenantID, ActorID: actor.UserID, Action: "update", Entity: "comm_channel",
			EntityID: "telegram", Data: map[string]any{"bot": me.Username, "active": active, "token_changed": in.Token != ""}, IP: actor.IP})
	})
	if err != nil {
		return Channels{}, err
	}
	return s.Channels(ctx, tenantID)
}

type SMSInput struct {
	Email    string `json:"email"`
	Password string `json:"password"` // bo'sh — avvalgisi saqlanadi
	From     string `json:"from"`
	IsActive *bool  `json:"is_active"`
}

func (s *Service) SetSMS(ctx context.Context, tenantID uuid.UUID, actor Actor, in SMSInput) (Channels, error) {
	in.Email = strings.TrimSpace(strings.ToLower(in.Email))
	in.From = strings.TrimSpace(in.From)
	verr := ValidationError{}
	if _, ok := validate.Email(in.Email); !ok {
		verr["email"] = "invalid"
	}
	if in.From == "" {
		in.From = "4546" // Eskiz standart jo'natuvchisi
	}
	if len(verr) > 0 {
		return Channels{}, verr
	}
	err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		password := in.Password
		if password == "" {
			old, err := q.GetCommChannel(ctx, "sms")
			if db.IsNotFound(err) {
				return ValidationError{"password": "required"}
			}
			if err != nil {
				return err
			}
			plain, err := s.box.Open(old.SecretEnc, tenantID[:])
			if err != nil {
				return err
			}
			password = string(plain)
		}
		if err := s.sms.Check(ctx, eskiz.Account{Email: in.Email, Password: password, From: in.From}); err != nil {
			if errors.Is(err, eskiz.ErrAuth) {
				return ErrInvalidAccount
			}
			return err
		}
		sealed, err := s.box.Seal([]byte(password), tenantID[:])
		if err != nil {
			return err
		}
		active := true
		if in.IsActive != nil {
			active = *in.IsActive
		}
		pub, _ := json.Marshal(SMSPublic{Email: in.Email, From: in.From})
		if _, err := q.UpsertCommChannel(ctx, dbq.UpsertCommChannelParams{
			TenantID: tenantID, Channel: "sms", IsActive: active, PublicConfig: pub, SecretEnc: sealed,
		}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{TenantID: tenantID, ActorID: actor.UserID, Action: "update", Entity: "comm_channel",
			EntityID: "sms", Data: map[string]any{"email": in.Email, "from": in.From, "active": active}, IP: actor.IP})
	})
	if err != nil {
		return Channels{}, err
	}
	return s.Channels(ctx, tenantID)
}

// creds — kanalning ochilgan maxfiy qiymati (faol bo'lsa).
type creds struct {
	telegramToken string
	sms           *eskiz.Account
}

func (s *Service) loadCreds(ctx context.Context, q *dbq.Queries, tenantID uuid.UUID) (creds, error) {
	var c creds
	if ch, err := q.GetCommChannel(ctx, "telegram"); err == nil && ch.IsActive {
		plain, err := s.box.Open(ch.SecretEnc, tenantID[:])
		if err != nil {
			return c, err
		}
		c.telegramToken = string(plain)
	} else if err != nil && !db.IsNotFound(err) {
		return c, err
	}
	if ch, err := q.GetCommChannel(ctx, "sms"); err == nil && ch.IsActive {
		plain, err := s.box.Open(ch.SecretEnc, tenantID[:])
		if err != nil {
			return c, err
		}
		var pub SMSPublic
		_ = json.Unmarshal(ch.PublicConfig, &pub)
		c.sms = &eskiz.Account{Email: pub.Email, Password: string(plain), From: pub.From}
	} else if err != nil && !db.IsNotFound(err) {
		return c, err
	}
	return c, nil
}
