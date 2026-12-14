package crm

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/tenant"
)

type Handler struct {
	svc           *Service
	publicLimiter *auth.RateLimiter
}

func NewHandler(svc *Service, publicLimiter *auth.RateLimiter) *Handler {
	return &Handler{svc: svc, publicLimiter: publicLimiter}
}

// Routes — xodimlar uchun /api/v1/crm (RequireTenantUser ichida ulanadi).
func (h *Handler) Routes(r chi.Router) {
	read := auth.Require(auth.PermLeadsRead)
	write := auth.Require(auth.PermLeadsWrite)

	r.With(read).Get("/stages", h.stages)
	r.With(read).Get("/leads", h.listLeads)
	r.With(write).Post("/leads", h.createLead)
	r.With(read).Get("/leads/{id}", h.getLead)
	r.With(write).Patch("/leads/{id}", h.updateLead)
	r.With(write).Post("/leads/{id}/stage", h.changeStage)
	r.With(write, auth.Require(auth.PermLeadsReadAll)).Post("/leads/{id}/assign", h.assign)
	r.With(write).Post("/leads/{id}/notes", h.addNote)
	r.With(auth.Require(auth.PermLeadsReceive)).Post("/leads/{id}/claim", h.claim)
	r.With(read).Get("/settings", h.getSettings)
	r.With(auth.Require(auth.PermSettings)).Put("/settings", h.putSettings)

	r.With(read).Get("/tasks", h.listTasks)
	r.With(write).Post("/tasks", h.createTask)
	r.With(write).Post("/tasks/{id}/complete", h.taskStatus("done"))
	r.With(write).Post("/tasks/{id}/cancel", h.taskStatus("cancelled"))

	r.With(auth.Require(auth.PermReportsView)).Get("/reports/sources", h.sourceReport)
}

// PublicRoutes — markaz saytidagi forma uchun /api/v1/public (avtorizatsiyasiz).
func (h *Handler) PublicRoutes(r chi.Router) {
	r.Use(publicCORS)
	r.Options("/leads", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r.Post("/leads", h.publicLead)
}

func actorFrom(r *http.Request) Actor {
	p, _ := auth.PrincipalFrom(r.Context())
	return Actor{UserID: p.UserID, CanReadAll: p.Can(auth.PermLeadsReadAll), CanReceive: p.Can(auth.PermLeadsReceive), IP: audit.ClientIP(r)}
}

func tenantID(r *http.Request) uuid.UUID { return tenant.MustFromContext(r.Context()).ID }

// fail servis xatosini HTTP javobiga aylantiradi.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var verr ValidationError
	var dup *DuplicateError
	switch {
	case errors.As(err, &verr):
		httpx.Validation(w, r, verr)
	case errors.As(err, &dup):
		httpx.ErrorWith(w, r, http.StatusConflict, "lead_exists", map[string]any{"lead_id": dup.LeadID})
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, r, http.StatusNotFound, "not_found")
	case errors.Is(err, ErrLeadTaken):
		httpx.Error(w, r, http.StatusConflict, "lead_taken")
	case errors.Is(err, ErrForbidden):
		httpx.Error(w, r, http.StatusForbidden, "forbidden")
	case db.IsFKViolation(err):
		httpx.Validation(w, r, map[string]string{"branch_id": "invalid"})
	case db.IsUniqueViolation(err):
		httpx.Error(w, r, http.StatusConflict, "bad_request")
	default:
		httpx.Internal(w, r, err)
	}
}

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found")
		return uuid.Nil, false
	}
	return id, true
}

// queryUUID ixtiyoriy UUID parametr; noto'g'ri bo'lsa javob yozib false qaytaradi.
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

func (h *Handler) stages(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Stages(r.Context(), tenantID(r), actorFrom(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": st})
}

func (h *Handler) listLeads(w http.ResponseWriter, r *http.Request) {
	stage, ok := queryUUID(w, r, "stage_id")
	if !ok {
		return
	}
	assignee, ok := queryUUID(w, r, "assigned_to")
	if !ok {
		return
	}
	limit, offset := httpx.Page(r)
	q := r.URL.Query()
	rows, err := h.svc.ListLeads(r.Context(), tenantID(r), actorFrom(r), ListFilter{
		StageID: stage, Assignee: assignee, Source: q.Get("source"), Query: clip(q.Get("q"), 100), Limit: limit, Offset: offset,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handler) createLead(w http.ResponseWriter, r *http.Request) {
	var in CreateLeadInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if verr := in.Normalize(); verr != nil {
		httpx.Validation(w, r, verr)
		return
	}
	res, err := h.svc.CreateLead(r.Context(), tenantID(r), actorFrom(r), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, res.Lead)
}

func (h *Handler) getLead(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, err := h.svc.GetLead(r.Context(), tenantID(r), actorFrom(r), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, d)
}

func (h *Handler) updateLead(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in UpdateLeadInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if verr := in.Normalize(); verr != nil {
		httpx.Validation(w, r, verr)
		return
	}
	l, err := h.svc.UpdateLead(r.Context(), tenantID(r), actorFrom(r), id, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, l)
}

func (h *Handler) changeStage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		StageID    uuid.UUID `json:"stage_id"`
		LostReason string    `json:"lost_reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	l, err := h.svc.ChangeStage(r.Context(), tenantID(r), actorFrom(r), id, in.StageID, clip(in.LostReason, 500))
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, l)
}

func (h *Handler) assign(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		UserID uuid.UUID `json:"user_id"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	l, err := h.svc.Assign(r.Context(), tenantID(r), actorFrom(r), id, in.UserID)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, l)
}

func (h *Handler) addNote(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Type string `json:"type"`
		Body string `json:"body"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Type == "" {
		in.Type = "comment"
	}
	in.Body = clip(in.Body, 4000)
	errs := map[string]string{}
	if in.Type != "comment" && in.Type != "call" {
		errs["type"] = "invalid"
	}
	if in.Body == "" {
		errs["body"] = "required"
	}
	if len(errs) > 0 {
		httpx.Validation(w, r, errs)
		return
	}
	a, err := h.svc.AddNote(r.Context(), tenantID(r), actorFrom(r), id, in.Type, in.Body)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, a)
}

func (h *Handler) listTasks(w http.ResponseWriter, r *http.Request) {
	assignee, ok := queryUUID(w, r, "assignee_id")
	if !ok {
		return
	}
	lead, ok := queryUUID(w, r, "lead_id")
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status != "" && status != "open" && status != "done" && status != "cancelled" {
		httpx.Validation(w, r, map[string]string{"status": "invalid"})
		return
	}
	limit, offset := httpx.Page(r)
	rows, err := h.svc.ListTasks(r.Context(), tenantID(r), actorFrom(r), TaskFilter{
		Assignee: assignee, Status: status, LeadID: lead, Limit: limit, Offset: offset,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handler) createTask(w http.ResponseWriter, r *http.Request) {
	var in CreateTaskInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if verr := in.Normalize(); verr != nil {
		httpx.Validation(w, r, verr)
		return
	}
	t, err := h.svc.CreateTask(r.Context(), tenantID(r), actorFrom(r), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, t)
}

func (h *Handler) taskStatus(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t, err := h.svc.SetTaskStatus(r.Context(), tenantID(r), actorFrom(r), id, status)
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, t)
	}
}

// sourceReport ?from=2026-11-01&to=2026-12-01 (sana, to — kirmaydi). Standart: oxirgi 30 kun.
func (h *Handler) sourceReport(w http.ResponseWriter, r *http.Request) {
	to := time.Now().UTC().Add(24 * time.Hour).Truncate(24 * time.Hour)
	from := to.AddDate(0, 0, -30)
	q := r.URL.Query()
	errs := map[string]string{}
	if v := q.Get("from"); v != "" {
		t, err := time.Parse(time.DateOnly, v)
		if err != nil {
			errs["from"] = "invalid"
		}
		from = t
	}
	if v := q.Get("to"); v != "" {
		t, err := time.Parse(time.DateOnly, v)
		if err != nil {
			errs["to"] = "invalid"
		}
		to = t
	}
	if len(errs) > 0 || !from.Before(to) {
		if len(errs) == 0 {
			errs["to"] = "invalid"
		}
		httpx.Validation(w, r, errs)
		return
	}
	rows, err := h.svc.SourceReport(r.Context(), tenantID(r), from, to)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "items": rows})
}

// publicLead — markaz saytidagi formadan lid. Spamga qarshi: IP bo'yicha limit va
// "website" yashirin maydoni (honeypot) — odam uni to'ldirmaydi, bot to'ldiradi.
func (h *Handler) publicLead(w http.ResponseWriter, r *http.Request) {
	tid := tenantID(r)
	if ok, err := h.publicLimiter.Allow(r.Context(), "public-lead:"+tid.String()+":"+audit.ClientIP(r)); err != nil {
		httpx.Internal(w, r, err)
		return
	} else if !ok {
		httpx.Error(w, r, http.StatusTooManyRequests, "too_many_requests")
		return
	}
	var in struct {
		FullName    string `json:"full_name"`
		Phone       string `json:"phone"`
		Course      string `json:"course"`
		Comment     string `json:"comment"`
		Form        string `json:"form"`
		Website     string `json:"website"` // honeypot: odam to'ldirmaydi
		UTMSource   string `json:"utm_source"`
		UTMMedium   string `json:"utm_medium"`
		UTMCampaign string `json:"utm_campaign"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Website != "" {
		httpx.JSON(w, http.StatusCreated, map[string]bool{"ok": true})
		return
	}
	// Qaysi reklama/kampaniyadan kelgani: forma nomi + UTM teglari.
	detail := []string{}
	for _, v := range []string{in.Form, in.UTMSource, in.UTMMedium, in.UTMCampaign} {
		if v = strings.TrimSpace(v); v != "" {
			detail = append(detail, v)
		}
	}
	lead := CreateLeadInput{
		FullName: in.FullName, Phone: in.Phone, Source: "web_form", SourceDetail: strings.Join(detail, " · "),
		CourseInterest: in.Course, Comment: in.Comment,
	}
	if verr := lead.Normalize(); verr != nil {
		httpx.Validation(w, r, verr)
		return
	}
	if _, err := h.svc.CreateLead(r.Context(), tid, Actor{IP: audit.ClientIP(r)}, lead); err != nil {
		fail(w, r, err)
		return
	}
	// Ichki ma'lumot (lid ID, menejer) tashqariga berilmaydi.
	httpx.JSON(w, http.StatusCreated, map[string]bool{"ok": true})
}

// publicCORS — forma markazning istalgan saytida bo'lishi mumkin; cookie ishlatilmaydi.
func publicCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Content-Type, Accept-Language")
		h.Set("Access-Control-Max-Age", "86400")
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) claim(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	l, err := h.svc.Claim(r.Context(), tenantID(r), actorFrom(r), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, l)
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.Settings(r.Context(), tenantID(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func (h *Handler) putSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, _ := auth.PrincipalFrom(r.Context())
	v, err := h.svc.SetSettings(r.Context(), tenantID(r), Actor{UserID: p.UserID, IP: audit.ClientIP(r)}, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}
