package tenancy

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/httpx"
)

func adminFrom(r *http.Request) Admin {
	p, _ := auth.PrincipalFrom(r.Context())
	return Admin{ID: p.UserID, IP: audit.ClientIP(r)}
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var v ValidationError
	switch {
	case errors.As(err, &v):
		httpx.Validation(w, r, v)
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, r, http.StatusNotFound, "not_found")
	case errors.Is(err, ErrKeyTaken):
		httpx.Validation(w, r, map[string]string{"key": "taken"})
	case errors.Is(err, ErrNotLatest):
		httpx.Error(w, r, http.StatusConflict, "not_latest_payment")
	case errors.Is(err, ErrAlreadyRevoked):
		httpx.Error(w, r, http.StatusConflict, "already_cancelled")
	case errors.Is(err, ErrExpired):
		httpx.Error(w, r, http.StatusConflict, "subscription_expired")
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

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found")
		return id, false
	}
	return id, true
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	a, err := dbq.New(h.pool).GetPlatformAdmin(r.Context(), p.UserID)
	respond(w, r, http.StatusOK, map[string]any{"id": a.ID, "email": a.Email, "full_name": a.FullName}, err)
}

func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Stats(r.Context())
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) getTenant(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := h.svc.Tenant(r.Context(), id)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) putSubscription(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in SubscriptionInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.UpdateSubscription(r.Context(), id, adminFrom(r), in)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) recordPayment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in PaymentInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.RecordPayment(r.Context(), id, adminFrom(r), in)
	respond(w, r, http.StatusCreated, v, err)
}

func (h *Handler) cancelPayment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.svc.CancelPayment(r.Context(), id, adminFrom(r)); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) suspend(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Suspend(r.Context(), id, adminFrom(r)); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) activate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Activate(r.Context(), id, adminFrom(r)); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) settings(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.Settings(r.Context(), h.support))
}

func (h *Handler) putSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.SetSettings(r.Context(), in)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) plans(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Plans(r.Context())
	respond(w, r, http.StatusOK, map[string]any{"items": v}, err)
}

func (h *Handler) createPlan(w http.ResponseWriter, r *http.Request) {
	var in PlanInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.CreatePlan(r.Context(), in)
	respond(w, r, http.StatusCreated, v, err)
}

func (h *Handler) updatePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in PlanInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.UpdatePlan(r.Context(), id, in)
	respond(w, r, http.StatusOK, v, err)
}
