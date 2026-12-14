package integrations

import (
	"crypto/subtle"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/meta"
	"eduplatform/internal/platform/tenant"
)

type Handler struct {
	svc         *Service
	meta        *meta.Client
	verifyToken string
}

func NewHandler(svc *Service, mc *meta.Client, verifyToken string) *Handler {
	return &Handler{svc: svc, meta: mc, verifyToken: verifyToken}
}

// PublicRoutes — /api/v1/meta (markaz subdomenisiz): OAuth qaytishi va webhook.
func (h *Handler) PublicRoutes(r chi.Router) {
	r.Get("/oauth/callback", h.callback)
	r.Get("/webhook", h.verify)
	r.Post("/webhook", h.webhook)
}

// Routes — /api/v1/integrations (RequireTenantUser ichida, markaz sozlamalari huquqi).
func (h *Handler) Routes(r chi.Router) {
	r.Use(auth.Require(auth.PermSettings))
	r.Get("/", h.status)
	r.Get("/meta/connect", h.connect)
	r.Post("/meta/pages", h.connectPages)
	r.Delete("/meta/pending", h.cancelPending)
	r.Delete("/meta/pages/{id}", h.disconnect)
	r.Post("/meta/pages/{id}/sync", h.sync)
	r.Put("/meta/forms/{form_id}", h.setForm)
}

func actorFrom(r *http.Request) Actor {
	p, _ := auth.PrincipalFrom(r.Context())
	return Actor{UserID: p.UserID, IP: audit.ClientIP(r)}
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var me *meta.Error
	switch {
	case errors.Is(err, ErrNotConfigured):
		httpx.Error(w, r, http.StatusConflict, "meta_not_configured")
	case errors.Is(err, ErrNoPending):
		httpx.Error(w, r, http.StatusConflict, "meta_not_connected")
	case errors.Is(err, ErrPageTaken):
		httpx.Error(w, r, http.StatusConflict, "meta_page_taken")
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, r, http.StatusNotFound, "not_found")
	case errors.As(err, &me):
		httpx.ErrorWith(w, r, http.StatusBadGateway, "meta_error", map[string]any{"detail": me.Message})
	default:
		httpx.Internal(w, r, err)
	}
}

func (h *Handler) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back, err := h.svc.Callback(r.Context(), q.Get("code"), q.Get("state"), q.Get("error"))
	if err != nil {
		if errors.Is(err, ErrBadState) {
			httpx.Error(w, r, http.StatusBadRequest, "meta_bad_state")
			return
		}
		httpx.Internal(w, r, err)
		return
	}
	http.Redirect(w, r, back, http.StatusFound)
}

// verify — Meta webhook'ni ulashda tekshiradi: hub.challenge qaytariladi.
func (h *Handler) verify(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if h.verifyToken == "" || q.Get("hub.mode") != "subscribe" ||
		subtle.ConstantTimeCompare([]byte(q.Get("hub.verify_token")), []byte(h.verifyToken)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	_, _ = io.WriteString(w, q.Get("hub.challenge"))
}

func (h *Handler) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if !h.meta.VerifySignature(body, r.Header.Get("X-Hub-Signature-256")) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if _, err := h.svc.Webhook(r.Context(), body); err != nil {
		slog.Error("meta webhook", "err", err)
		w.WriteHeader(http.StatusInternalServerError) // Meta qayta yuboradi
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	v, err := h.svc.Status(r.Context(), t.ID, t.Slug)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func (h *Handler) connect(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	u, err := h.svc.ConnectURL(t.ID, t.Slug, actorFrom(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"url": u})
}

func (h *Handler) connectPages(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PageIDs []string `json:"page_ids"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if len(in.PageIDs) == 0 {
		httpx.Validation(w, r, map[string]string{"page_ids": "required"})
		return
	}
	n, err := h.svc.ConnectPages(r.Context(), tenant.MustFromContext(r.Context()).ID, actorFrom(r), in.PageIDs)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]int{"connected": n})
}

func (h *Handler) cancelPending(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.CancelPending(r.Context(), tenant.MustFromContext(r.Context()).ID); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found")
	}
	return id, err == nil
}

func (h *Handler) disconnect(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.svc.DisconnectPage(r.Context(), tenant.MustFromContext(r.Context()).ID, actorFrom(r), id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) sync(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	n, err := h.svc.SyncPage(r.Context(), tenant.MustFromContext(r.Context()).ID, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]int{"received": n})
}

func (h *Handler) setForm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Course string `json:"course"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := h.svc.SetFormCourse(r.Context(), tenant.MustFromContext(r.Context()).ID, chi.URLParam(r, "form_id"), in.Course); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
