package academic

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

// Routes — /api/v1/academic (RequireTenantUser ichida).
func (h *Handler) Routes(r chi.Router) {
	gRead := auth.Require(auth.PermGroupsRead)
	gWrite := auth.Require(auth.PermGroupsWrite)
	sRead := auth.Require(auth.PermStudentsRead)
	sWrite := auth.Require(auth.PermStudentsWrite)
	sCreate := auth.Require(auth.PermStudentsCreate, auth.PermStudentsWrite)

	r.With(gRead).Get("/rooms", h.listRooms)
	r.With(gWrite).Post("/rooms", h.createRoom)
	r.With(gWrite).Patch("/rooms/{id}", h.updateRoom)

	r.With(gRead).Get("/courses", h.listCourses)
	r.With(gWrite).Post("/courses", h.createCourse)
	r.With(gWrite).Patch("/courses/{id}", h.updateCourse)

	r.With(gRead).Get("/groups", h.listGroups)
	r.With(gWrite).Post("/groups", h.createGroup)
	r.With(gRead).Get("/groups/{id}", h.getGroup)
	r.With(gWrite).Patch("/groups/{id}", h.updateGroup)
	r.With(gWrite).Put("/groups/{id}/schedule", h.setSchedule)
	r.With(sCreate).Post("/groups/{id}/students", h.enroll)
	r.With(gRead).Get("/groups/{id}/lessons", h.calendar)
	r.With(gRead).Get("/groups/{id}/attendance/{date}", h.attendanceSheet)
	r.With(auth.Require(auth.PermAttendance)).Put("/groups/{id}/attendance/{date}", h.markAttendance)

	r.With(sRead).Get("/students", h.listStudents)
	r.With(sCreate).Post("/students", h.createStudent)
	r.With(sRead).Get("/students/{id}", h.getStudent)
	r.With(sWrite).Patch("/students/{id}", h.updateStudent)
	r.With(sRead).Get("/students/{id}/attendance", h.studentAttendance)

	r.With(sWrite).Post("/enrollments/{id}/freeze", h.freeze)
	r.With(sWrite).Post("/enrollments/{id}/unfreeze", h.unfreeze)
	r.With(sWrite).Post("/enrollments/{id}/leave", h.leave)
	r.With(sWrite).Post("/enrollments/{id}/transfer", h.transfer)
}

func actorFrom(r *http.Request) Actor {
	p, _ := auth.PrincipalFrom(r.Context())
	return Actor{
		UserID: p.UserID, CanReadAll: p.Can(auth.PermGroupsReadAll),
		CanReadAllLeads: p.Can(auth.PermLeadsReadAll), IP: audit.ClientIP(r),
	}
}

func tenantOf(r *http.Request) tenant.Tenant { return tenant.MustFromContext(r.Context()) }

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var (
		verr  ValidationError
		conf  *ConflictError
		state *StateError
	)
	switch {
	case errors.As(err, &verr):
		httpx.Validation(w, r, verr)
	case errors.As(err, &conf):
		httpx.ErrorWith(w, r, http.StatusConflict, "schedule_conflict", map[string]any{"conflicts": conf.Items})
	case errors.As(err, &state):
		httpx.Error(w, r, http.StatusConflict, state.Code)
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, r, http.StatusNotFound, "not_found")
	case errors.Is(err, ErrForbidden):
		httpx.Error(w, r, http.StatusForbidden, "forbidden")
	case errors.Is(err, subscription.ErrPlanLimit):
		httpx.Error(w, r, http.StatusConflict, "plan_limit")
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
		return uuid.Nil, false
	}
	return id, true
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

// dateRange ?from=&to= (to kirmaydi). Standart: joriy oy.
func dateRange(w http.ResponseWriter, r *http.Request, tz string, defaultDays int) (Date, Date, bool) {
	t := civil.Today(tz, time.Now())
	from, to := t.AddDays(-defaultDays), t.AddDays(1)
	if v := r.URL.Query().Get("from"); v != "" {
		d, err := civil.Parse(v)
		if err != nil {
			httpx.Validation(w, r, map[string]string{"from": "invalid"})
			return from, to, false
		}
		from = d
	}
	if v := r.URL.Query().Get("to"); v != "" {
		d, err := civil.Parse(v)
		if err != nil {
			httpx.Validation(w, r, map[string]string{"to": "invalid"})
			return from, to, false
		}
		to = d
	}
	return from, to, true
}

// --- Xonalar va kurslar --------------------------------------------------------

func (h *Handler) listRooms(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.ListRooms(r.Context(), tenantOf(r).ID)
	respond(w, r, http.StatusOK, items(v), err)
}

func (h *Handler) createRoom(w http.ResponseWriter, r *http.Request) {
	var in RoomInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.CreateRoom(r.Context(), tenantOf(r).ID, actorFrom(r), in)
	respond(w, r, http.StatusCreated, v, err)
}

func (h *Handler) updateRoom(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in RoomInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.UpdateRoom(r.Context(), tenantOf(r).ID, actorFrom(r), id, in)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) listCourses(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.ListCourses(r.Context(), tenantOf(r).ID)
	respond(w, r, http.StatusOK, items(v), err)
}

func (h *Handler) createCourse(w http.ResponseWriter, r *http.Request) {
	var in CourseInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.CreateCourse(r.Context(), tenantOf(r).ID, actorFrom(r), in)
	respond(w, r, http.StatusCreated, v, err)
}

func (h *Handler) updateCourse(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in CourseInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.UpdateCourse(r.Context(), tenantOf(r).ID, actorFrom(r), id, in)
	respond(w, r, http.StatusOK, v, err)
}

// --- Guruhlar ------------------------------------------------------------------

func (h *Handler) listGroups(w http.ResponseWriter, r *http.Request) {
	course, ok1 := queryUUID(w, r, "course_id")
	if !ok1 {
		return
	}
	branch, ok2 := queryUUID(w, r, "branch_id")
	if !ok2 {
		return
	}
	teacher, ok3 := queryUUID(w, r, "teacher_id")
	if !ok3 {
		return
	}
	limit, offset := httpx.Page(r)
	v, err := h.svc.ListGroups(r.Context(), tenantOf(r).ID, actorFrom(r), GroupFilter{
		Status: r.URL.Query().Get("status"), CourseID: course, BranchID: branch, Teacher: teacher, Limit: limit, Offset: offset,
	})
	respond(w, r, http.StatusOK, items(v), err)
}

func (h *Handler) createGroup(w http.ResponseWriter, r *http.Request) {
	var in GroupInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.CreateGroup(r.Context(), tenantOf(r).ID, actorFrom(r), in)
	respond(w, r, http.StatusCreated, v, err)
}

func (h *Handler) getGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := h.svc.GetGroup(r.Context(), tenantOf(r).ID, actorFrom(r), id, r.URL.Query().Get("include_closed") == "1")
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) updateGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in GroupInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.UpdateGroup(r.Context(), tenantOf(r).ID, actorFrom(r), id, in)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) setSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in struct {
		Schedule []SlotInput `json:"schedule"`
	}
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.SetSchedule(r.Context(), tenantOf(r).ID, actorFrom(r), id, in.Schedule)
	respond(w, r, http.StatusOK, map[string]any{"schedule": v}, err)
}

func (h *Handler) enroll(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in EnrollInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	t := tenantOf(r)
	v, err := h.svc.Enroll(r.Context(), t.ID, t.Timezone, actorFrom(r), id, in)
	respond(w, r, http.StatusCreated, v, err)
}

func (h *Handler) calendar(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	t := tenantOf(r)
	from, to, ok := dateRange(w, r, t.Timezone, 30)
	if !ok {
		return
	}
	v, err := h.svc.Calendar(r.Context(), t.ID, actorFrom(r), id, from, to)
	respond(w, r, http.StatusOK, items(v), err)
}

func lessonDate(w http.ResponseWriter, r *http.Request) (Date, bool) {
	d, err := civil.Parse(chi.URLParam(r, "date"))
	if err != nil {
		httpx.Validation(w, r, map[string]string{"date": "invalid"})
	}
	return d, err == nil
}

func (h *Handler) attendanceSheet(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, ok := lessonDate(w, r)
	if !ok {
		return
	}
	v, err := h.svc.AttendanceSheet(r.Context(), tenantOf(r).ID, actorFrom(r), id, d, r.URL.Query().Get("start_time"))
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) markAttendance(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, ok := lessonDate(w, r)
	var in MarkInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	t := tenantOf(r)
	v, err := h.svc.MarkAttendance(r.Context(), t.ID, t.Timezone, actorFrom(r), id, d, in)
	respond(w, r, http.StatusOK, v, err)
}

// --- O'quvchilar ---------------------------------------------------------------

func (h *Handler) listStudents(w http.ResponseWriter, r *http.Request) {
	group, ok := queryUUID(w, r, "group_id")
	if !ok {
		return
	}
	limit, offset := httpx.Page(r)
	q := r.URL.Query()
	v, err := h.svc.ListStudents(r.Context(), tenantOf(r).ID, actorFrom(r), StudentFilter{
		GroupID: group, Status: q.Get("status"), Query: q.Get("q"), Limit: limit, Offset: offset,
	})
	respond(w, r, http.StatusOK, items(v), err)
}

func (h *Handler) createStudent(w http.ResponseWriter, r *http.Request) {
	var in StudentInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	t := tenantOf(r)
	v, err := h.svc.CreateStudent(r.Context(), t.ID, t.Timezone, actorFrom(r), in)
	respond(w, r, http.StatusCreated, v, err)
}

func (h *Handler) getStudent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := h.svc.GetStudent(r.Context(), tenantOf(r).ID, actorFrom(r), id)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) updateStudent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in StudentInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.UpdateStudent(r.Context(), tenantOf(r).ID, actorFrom(r), id, in)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) studentAttendance(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	t := tenantOf(r)
	from, to, ok := dateRange(w, r, t.Timezone, 90)
	if !ok {
		return
	}
	v, err := h.svc.StudentAttendance(r.Context(), t.ID, actorFrom(r), id, from, to)
	respond(w, r, http.StatusOK, items(v), err)
}

// --- A'zolik -------------------------------------------------------------------

func (h *Handler) freeze(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in FreezeInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.Freeze(r.Context(), tenantOf(r).ID, actorFrom(r), id, in)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) unfreeze(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := h.svc.Unfreeze(r.Context(), tenantOf(r).ID, actorFrom(r), id)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) leave(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in LeaveInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.Leave(r.Context(), tenantOf(r).ID, actorFrom(r), id, in)
	respond(w, r, http.StatusOK, v, err)
}

func (h *Handler) transfer(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	var in TransferInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	v, err := h.svc.Transfer(r.Context(), tenantOf(r).ID, actorFrom(r), id, in)
	respond(w, r, http.StatusCreated, v, err)
}
