package finance

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/subscription"
	"eduplatform/internal/platform/tenant"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes — /api/v1/finance (RequireTenantUser ichida).
func (h *Handler) Routes(r chi.Router) {
	read := auth.Require(auth.PermPaymentsRead)
	write := auth.Require(auth.PermPaymentsWrite)
	adjust := auth.Require(auth.PermInvoicesAdj)
	settings := auth.Require(auth.PermSettings)

	r.With(read).Get("/settings", h.getSettings)
	r.With(settings).Put("/settings", h.putSettings)

	r.With(read).Get("/invoices", h.listInvoices)
	r.With(auth.Require(auth.PermInvoices)).Post("/invoices/generate", h.generate)
	r.With(write).Post("/invoices/{id}/pay", h.payInvoice)
	r.With(adjust).Post("/invoices/{id}/adjust", h.adjustInvoice)
	r.With(adjust).Post("/invoices/{id}/cancel", h.cancelInvoice)
	r.With(read).Get("/invoices/{id}/click-link", h.clickLink)

	r.With(read).Get("/payments", h.listPayments)
	r.With(write).Post("/payments", h.createPayment)
	r.With(adjust).Post("/payments/{id}/cancel", h.cancelPayment)

	r.With(read).Get("/students/{id}", h.student)
	r.With(read).Get("/debtors", h.debtors)

	exp := auth.Require(auth.PermExpenses)
	r.With(exp).Get("/expenses", h.listExpenses)
	r.With(exp).Post("/expenses", h.createExpense)
	r.With(exp).Delete("/expenses/{id}", h.deleteExpense)
	r.With(auth.Require(auth.PermReportsView)).Get("/reports/cash", h.cash)

	r.With(settings).Get("/providers/click", h.getClick)
	r.With(settings, subscription.RequireFeature(h.svc.pool, subscription.FeatureOnlinePayments)).Put("/providers/click", h.putClick)
}

// PublicRoutes — to'lov tizimlari callback'lari: /api/v1/pay (avtorizatsiyasiz, imzo bilan).
// Click kabinetida: Prepare URL = https://<markaz>.<domen>/api/v1/pay/click/prepare,
// Complete URL = .../complete.
func (h *Handler) PublicRoutes(r chi.Router) {
	r.Post("/click/prepare", h.click("prepare"))
	r.Post("/click/complete", h.click("complete"))
}

func actorFrom(r *http.Request) Actor {
	p, _ := auth.PrincipalFrom(r.Context())
	return Actor{UserID: p.UserID, IP: audit.ClientIP(r)}
}

func tenantOf(r *http.Request) tenant.Tenant { return tenant.MustFromContext(r.Context()) }

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var (
		verr  ValidationError
		state *StateError
	)
	switch {
	case errors.As(err, &verr):
		httpx.Validation(w, r, verr)
	case errors.As(err, &state):
		httpx.Error(w, r, http.StatusConflict, state.Code)
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, r, http.StatusNotFound, "not_found")
	case errors.Is(err, ErrForbidden):
		httpx.Error(w, r, http.StatusForbidden, "forbidden")
	case db.IsUniqueViolation(err):
		httpx.Error(w, r, http.StatusConflict, "bad_request")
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

func items[T any](v []T) map[string]any { return map[string]any{"items": v} }

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found")
	}
	return id, err == nil
}

func queryUUID(w http.ResponseWriter, r *http.Request, name string) (*uuid.UUID, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return nil, true
	}
	id, err := uuid.Parse(v)
	if err != nil {
		httpx.Validation(w, r, map[string]string{name: "invalid"})
		return nil, false
	}
	return &id, true
}

func queryDate(w http.ResponseWriter, r *http.Request, name string, def civil.Date) (civil.Date, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, true
	}
	d, err := civil.Parse(v)
	if err != nil {
		httpx.Validation(w, r, map[string]string{name: "invalid"})
		return d, false
	}
	return d, true
}

// monthRange ?from=&to= (to kirmaydi). Standart: joriy oy.
func (h *Handler) monthRange(w http.ResponseWriter, r *http.Request) (civil.Date, civil.Date, bool) {
	today := civil.Today(tenantOf(r).Timezone, h.svc.now())
	from, ok := queryDate(w, r, "from", MonthStart(today))
	if !ok {
		return from, from, false
	}
	to, ok := queryDate(w, r, "to", today.AddDays(1))
	if !ok {
		return from, to, false
	}
	if !from.Before(to) {
		httpx.Validation(w, r, map[string]string{"to": "invalid_range"})
		return from, to, false
	}
	return from, to, true
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Settings(r.Context(), tenantOf(r).ID)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) putSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.SetSettings(r.Context(), tenantOf(r).ID, actorFrom(r), in)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) listInvoices(w http.ResponseWriter, r *http.Request) {
	student, ok := queryUUID(w, r, "student_id")
	if !ok {
		return
	}
	var period *civil.Date
	if v := r.URL.Query().Get("period"); v != "" {
		d, ok := queryDate(w, r, "period", civil.Date{})
		if !ok {
			return
		}
		period = &d
	}
	limit, offset := httpx.Page(r)
	t := tenantOf(r)
	v, err := h.svc.ListInvoices(r.Context(), t.ID, t.Timezone, InvoiceFilter{
		StudentID: student, Status: r.URL.Query().Get("status"), Period: period,
		OverdueOnly: r.URL.Query().Get("overdue") == "1", Limit: limit, Offset: offset,
	})
	respond(w, r, http.StatusOK, items(v), err)
}

func (h *Handler) generate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Period *civil.Date `json:"period"` // standart: joriy oy
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	t := tenantOf(r)
	period := civil.Today(t.Timezone, h.svc.now())
	if in.Period != nil && !in.Period.IsZero() {
		period = *in.Period
	}
	v, err := h.svc.GenerateNow(r.Context(), t.ID, t.Timezone, actorFrom(r), period)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) payInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in struct {
		Method  string `json:"method"`
		Amount  int64  `json:"amount"` // 0 — qolgan summa to'liq
		Comment string `json:"comment"`
	}
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.PayInvoice(r.Context(), tenantOf(r).ID, actorFrom(r), id, in.Method, in.Amount, in.Comment)
	respond(w, r, http.StatusCreated, v, err)
}

func (h *Handler) adjustInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in struct {
		Amount int64  `json:"amount"`
		Reason string `json:"reason"`
	}
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.AdjustInvoice(r.Context(), tenantOf(r).ID, actorFrom(r), id, in.Amount, in.Reason)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) cancelInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in struct {
		Reason string `json:"reason"`
	}
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.CancelInvoice(r.Context(), tenantOf(r).ID, actorFrom(r), id, in.Reason)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) clickLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	link, err := h.svc.ClickPayLink(r.Context(), tenantOf(r).ID, id, r.URL.Query().Get("return_url"))
	respond(w, r, http.StatusOK, map[string]string{"url": link}, err)
}

func (h *Handler) listPayments(w http.ResponseWriter, r *http.Request) {
	student, ok := queryUUID(w, r, "student_id")
	if !ok {
		return
	}
	from, to, ok := h.monthRange(w, r)
	if !ok {
		return
	}
	loc, err := time.LoadLocation(tenantOf(r).Timezone)
	if err != nil {
		loc = time.UTC
	}
	limit, offset := httpx.Page(r)
	v, err := h.svc.ListPayments(r.Context(), tenantOf(r).ID, PaymentFilter{
		StudentID: student, Method: r.URL.Query().Get("method"),
		From:  time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc),
		To:    time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, loc),
		Limit: limit, Offset: offset,
	})
	respond(w, r, http.StatusOK, items(v), err)
}

func (h *Handler) createPayment(w http.ResponseWriter, r *http.Request) {
	var in PaymentInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.RecordPayment(r.Context(), tenantOf(r).ID, actorFrom(r), in)
	respond(w, r, http.StatusCreated, v, err)
}

func (h *Handler) cancelPayment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in struct {
		Reason string `json:"reason"`
	}
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.CancelPayment(r.Context(), tenantOf(r).ID, actorFrom(r), id, in.Reason)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) student(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	t := tenantOf(r)
	v, err := h.svc.Student(r.Context(), t.ID, t.Timezone, id)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) debtors(w http.ResponseWriter, r *http.Request) {
	limit, offset := httpx.Page(r)
	t := tenantOf(r)
	v, err := h.svc.Debtors(r.Context(), t.ID, t.Timezone, limit, offset)
	respond(w, r, http.StatusOK, items(v), err)
}

func (h *Handler) listExpenses(w http.ResponseWriter, r *http.Request) {
	from, to, ok := h.monthRange(w, r)
	if !ok {
		return
	}
	v, err := h.svc.ListExpenses(r.Context(), tenantOf(r).ID, from, to, r.URL.Query().Get("category"))
	respond(w, r, http.StatusOK, items(v), err)
}

func (h *Handler) createExpense(w http.ResponseWriter, r *http.Request) {
	var in ExpenseInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	t := tenantOf(r)
	v, err := h.svc.CreateExpense(r.Context(), t.ID, t.Timezone, actorFrom(r), in)
	respond(w, r, http.StatusCreated, v, err)
}

func (h *Handler) deleteExpense(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteExpense(r.Context(), tenantOf(r).ID, actorFrom(r), id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) cash(w http.ResponseWriter, r *http.Request) {
	from, to, ok := h.monthRange(w, r)
	if !ok {
		return
	}
	t := tenantOf(r)
	v, err := h.svc.Cash(r.Context(), t.ID, t.Timezone, from, to)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) getClick(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.ClickConfig(r.Context(), tenantOf(r).ID)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) putClick(w http.ResponseWriter, r *http.Request) {
	var in ClickConfigInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.SetClickConfig(r.Context(), tenantOf(r).ID, actorFrom(r), in)
	respond(w, r, http.StatusOK, v, err)
}

// click — Click serveridan kelgan so'rov (form-urlencoded). Javob doim 200 va Click formatida.
func (h *Handler) click(stage string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := r.ParseForm(); err != nil {
			httpx.JSON(w, http.StatusOK, ClickResponse{Error: clickBadRequest, ErrorNote: "Error in request from click"})
			return
		}
		resp := h.svc.HandleClick(r.Context(), tenantOf(r).ID, stage, ParseClickRequest(r.PostForm))
		httpx.JSON(w, http.StatusOK, resp)
	}
}
