package automation

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/tenant"
)

// --- Bildirishnomalar (har bir xodim — faqat o'ziniki) --------------------------

type NotificationList struct {
	Items    []dbq.Notification `json:"items"`
	Unread   int32              `json:"unread"`
	Telegram int32              `json:"telegram_chats"` // xodim botga ulanganmi
	Bot      string             `json:"bot"`            // markaz boti (ulanish havolasi uchun)
}

func (s *Service) Notifications(ctx context.Context, tenantID, userID uuid.UUID, unreadOnly bool, limit int32) (out NotificationList, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		var err error
		if out.Items, err = q.ListNotifications(ctx, dbq.ListNotificationsParams{UserID: userID, UnreadOnly: unreadOnly, Lim: limit}); err != nil {
			return err
		}
		if out.Unread, err = q.CountUnreadNotifications(ctx, userID); err != nil {
			return err
		}
		if out.Telegram, err = q.CountStaffChats(ctx, userID); err != nil {
			return err
		}
		if out.Bot, err = q.BotUsername(ctx); db.IsNotFound(err) {
			err = nil
		}
		return err
	})
	return out, err
}

// MarkRead — ids bo'sh bo'lsa, barchasi o'qilgan.
func (s *Service) MarkRead(ctx context.Context, tenantID, userID uuid.UUID, ids []int64) error {
	if len(ids) == 0 {
		ids = nil
	}
	return s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		return q.MarkNotificationsRead(ctx, dbq.MarkNotificationsReadParams{UserID: userID, Ids: ids})
	})
}

// --- HTTP ----------------------------------------------------------------------

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes — /api/v1/automation: qoidalar va ish vaqti (markaz egasi).
func (h *Handler) Routes(r chi.Router) {
	m := auth.Require(auth.PermAutomation)
	r.With(m).Get("/settings", h.settings)
	r.With(m).Put("/settings", h.putSettings)
}

// NotificationRoutes — /api/v1/notifications: tizimga kirgan har bir xodim.
func (h *Handler) NotificationRoutes(r chi.Router) {
	r.Get("/", h.notifications)
	r.Post("/read", h.markRead)
}

func principal(r *http.Request) (uuid.UUID, uuid.UUID) {
	p, _ := auth.PrincipalFrom(r.Context())
	return tenant.MustFromContext(r.Context()).ID, p.UserID
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var verr ValidationError
	if errors.As(err, &verr) {
		httpx.Validation(w, r, verr)
		return
	}
	httpx.Internal(w, r, err)
}

func (h *Handler) settings(w http.ResponseWriter, r *http.Request) {
	tid, _ := principal(r)
	v, err := h.svc.Settings(r.Context(), tid)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func (h *Handler) putSettings(w http.ResponseWriter, r *http.Request) {
	var in SettingsInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	tid, uid := principal(r)
	v, err := h.svc.SetSettings(r.Context(), tid, Actor{UserID: uid, IP: audit.ClientIP(r)}, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func (h *Handler) notifications(w http.ResponseWriter, r *http.Request) {
	tid, uid := principal(r)
	limit, _ := httpx.Page(r)
	v, err := h.svc.Notifications(r.Context(), tid, uid, r.URL.Query().Get("unread") == "1", limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func (h *Handler) markRead(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	tid, uid := principal(r)
	if err := h.svc.MarkRead(r.Context(), tid, uid, in.IDs); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
