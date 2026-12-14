package comms

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/subscription"
	"eduplatform/internal/platform/telegram"
	"eduplatform/internal/platform/tenant"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes — /api/v1/comms (RequireTenantUser ichida).
func (h *Handler) Routes(r chi.Router) {
	send := auth.Require(auth.PermMessagesSend)
	settings := auth.Require(auth.PermSettings)

	r.With(auth.Require(auth.PermMessagesSend, auth.PermSettings)).Get("/channels", h.channels)
	tg := subscription.RequireFeature(h.svc.pool, subscription.FeatureTelegram)
	sms := subscription.RequireFeature(h.svc.pool, subscription.FeatureSMS)
	r.With(settings, tg).Put("/channels/telegram", h.putTelegram)
	r.With(settings, sms).Put("/channels/sms", h.putSMS)
	r.With(settings, sms).Post("/channels/sms/test", h.testSMS)

	r.With(send).Get("/templates", h.templates)
	r.With(settings).Put("/templates/{key}/{locale}", h.putTemplate)

	r.With(send).Get("/broadcasts", h.broadcasts)
	r.With(send).Post("/broadcasts", h.broadcast)
	r.With(send).Get("/messages", h.messages)
	r.With(auth.Require(auth.PermStudentsRead)).Get("/students/{id}", h.studentLinks)
}

// PublicRoutes — /api/v1/tg/{secret}: Telegram webhook (prod). Markaz subdomendan,
// bot — yo'ldagi maxfiy qism va X-Telegram-Bot-Api-Secret-Token bo'yicha.
func (h *Handler) PublicRoutes(r chi.Router) {
	r.Post("/{secret}", h.webhook)
}

func actorFrom(r *http.Request) Actor {
	p, _ := auth.PrincipalFrom(r.Context())
	return Actor{UserID: p.UserID, IP: audit.ClientIP(r)}
}

func tenantOf(r *http.Request) tenant.Tenant { return tenant.MustFromContext(r.Context()) }

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var verr ValidationError
	switch {
	case errors.As(err, &verr):
		httpx.Validation(w, r, verr)
	case errors.Is(err, ErrInvalidToken):
		httpx.Validation(w, r, map[string]string{"token": "invalid"})
	case errors.Is(err, ErrInvalidAccount):
		httpx.Validation(w, r, map[string]string{"password": "invalid"})
	case errors.Is(err, ErrNotConfigured):
		httpx.Error(w, r, http.StatusConflict, "channel_not_configured")
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, r, http.StatusNotFound, "not_found")
	default:
		httpx.Internal(w, r, err)
	}
}

func respond[T any](w http.ResponseWriter, r *http.Request, status int, v T, err error) {
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, v)
}

func (h *Handler) channels(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Channels(r.Context(), tenantOf(r).ID)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) putTelegram(w http.ResponseWriter, r *http.Request) {
	var in TelegramInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	t := tenantOf(r)
	v, err := h.svc.SetTelegram(r.Context(), t.ID, t.Slug, actorFrom(r), in)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) putSMS(w http.ResponseWriter, r *http.Request) {
	var in SMSInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.SetSMS(r.Context(), tenantOf(r).ID, actorFrom(r), in)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) testSMS(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Phone string `json:"phone"`
		Text  string `json:"text"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	err := h.svc.TestSMS(r.Context(), tenantOf(r).ID, in.Phone, in.Text)
	respond(w, r, http.StatusAccepted, map[string]bool{"queued": true}, err)
}

func (h *Handler) templates(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Templates(r.Context(), tenantOf(r).ID)
	respond(w, r, http.StatusOK, map[string]any{"items": v}, err)
}

func (h *Handler) putTemplate(w http.ResponseWriter, r *http.Request) {
	var in TemplateInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.SetTemplate(r.Context(), tenantOf(r).ID, chi.URLParam(r, "key"), chi.URLParam(r, "locale"), in)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) broadcasts(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Broadcasts(r.Context(), tenantOf(r).ID)
	respond(w, r, http.StatusOK, map[string]any{"items": v}, err)
}

func (h *Handler) broadcast(w http.ResponseWriter, r *http.Request) {
	var in BroadcastInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	t := tenantOf(r)
	v, err := h.svc.Broadcast(r.Context(), t.ID, t.Timezone, actorFrom(r), in)
	respond(w, r, http.StatusCreated, v, err)
}

func queryUUID(r *http.Request, name string) *uuid.UUID {
	if id, err := uuid.Parse(r.URL.Query().Get(name)); err == nil {
		return &id
	}
	return nil
}

func (h *Handler) messages(w http.ResponseWriter, r *http.Request) {
	limit, offset := httpx.Page(r)
	q := r.URL.Query()
	v, err := h.svc.Messages(r.Context(), tenantOf(r).ID, MessageFilter{
		Status: q.Get("status"), Channel: q.Get("channel"), StudentID: queryUUID(r, "student_id"),
		BroadcastID: queryUUID(r, "broadcast_id"), Limit: limit, Offset: offset,
	})
	respond(w, r, http.StatusOK, map[string]any{"items": v}, err)
}

func (h *Handler) studentLinks(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found")
		return
	}
	n, err := h.svc.StudentLinks(r.Context(), tenantOf(r).ID, id)
	respond(w, r, http.StatusOK, map[string]int32{"telegram_chats": n}, err)
}

// webhook — Telegram'dan kelgan yangilanish. Doim 200 qaytariladi (aks holda Telegram
// qayta-qayta yuboradi); maxfiy qism mos kelmasa — jim e'tiborsiz qoldiriladi.
func (h *Handler) webhook(w http.ResponseWriter, r *http.Request) {
	secret := chi.URLParam(r, "secret")
	header := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	t := tenantOf(r)
	if subtle.ConstantTimeCompare([]byte(secret), []byte(header)) != 1 || !h.svc.WebhookValid(r.Context(), t.ID, secret) {
		w.WriteHeader(http.StatusOK)
		return
	}
	var u telegram.Update
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&u); err == nil {
		if err := h.svc.HandleUpdate(r.Context(), t.ID, u); err != nil {
			slog.Error("telegram webhook", "tenant", t.Slug, "err", err)
		}
	}
	w.WriteHeader(http.StatusOK)
}
