package academic

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
)

var groupStatuses = map[string]bool{"forming": true, "active": true, "finished": true, "archived": true}

// SlotInput — haftalik jadvaldagi bitta dars.
type SlotInput struct {
	Weekday   int16      `json:"weekday"`    // 1 = dushanba ... 7 = yakshanba
	StartTime string     `json:"start_time"` // "14:00"
	EndTime   string     `json:"end_time"`   // "15:30"
	RoomID    *uuid.UUID `json:"room_id"`    // ixtiyoriy: guruh xonasidan farqli bo'lsa
}

type Slot struct {
	Weekday   int16      `json:"weekday"`
	StartTime string     `json:"start_time"`
	EndTime   string     `json:"end_time"`
	RoomID    *uuid.UUID `json:"room_id"`
}

type slot struct {
	weekday    int16
	start, end pgtype.Time
	room       uuid.NullUUID
}

func toSlot(s dbq.GroupSchedule) Slot {
	out := Slot{Weekday: s.Weekday, StartTime: formatClock(s.StartTime), EndTime: formatClock(s.EndTime)}
	if s.RoomID.Valid {
		id := s.RoomID.UUID
		out.RoomID = &id
	}
	return out
}

func parseSlots(in []SlotInput) ([]slot, ValidationError) {
	verr := ValidationError{}
	out := make([]slot, 0, len(in))
	for i, s := range in {
		key := fmt.Sprintf("schedule[%d]", i)
		st, ok1 := parseClock(s.StartTime)
		en, ok2 := parseClock(s.EndTime)
		switch {
		case s.Weekday < 1 || s.Weekday > 7:
			verr[key+".weekday"] = "invalid"
		case !ok1 || !ok2 || en.Microseconds <= st.Microseconds:
			verr[key+".time"] = "invalid"
		}
		out = append(out, slot{weekday: s.Weekday, start: st, end: en, room: nullUUID(s.RoomID)})
	}
	// Bitta guruhning o'z darslari ham ustma-ust tushmasin.
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			a, b := out[i], out[j]
			if a.weekday == b.weekday && a.start.Microseconds < b.end.Microseconds && b.start.Microseconds < a.end.Microseconds {
				verr[fmt.Sprintf("schedule[%d]", j)] = "overlaps"
			}
		}
	}
	if len(verr) == 0 {
		return out, nil
	}
	return out, verr
}

type GroupInput struct {
	BranchID     *uuid.UUID  `json:"branch_id"`
	CourseID     *uuid.UUID  `json:"course_id"`
	TeacherID    *uuid.UUID  `json:"teacher_id"`
	RoomID       *uuid.UUID  `json:"room_id"`
	ClearTeacher bool        `json:"clear_teacher"`
	ClearRoom    bool        `json:"clear_room"`
	Name         *string     `json:"name"`
	Status       *string     `json:"status"`
	StartDate    *Date       `json:"start_date"`
	EndDate      *Date       `json:"end_date"`
	ClearEndDate bool        `json:"clear_end_date"`
	Capacity     *int32      `json:"capacity"`
	MonthlyPrice *int64      `json:"monthly_price"` // NULL = kurs narxi
	Schedule     []SlotInput `json:"schedule"`      // faqat yaratishda; keyin PUT /schedule
}

type GroupDetail struct {
	dbq.GetGroupViewRow
	Schedule []Slot                        `json:"schedule"`
	Students []dbq.ListGroupEnrollmentsRow `json:"students"`
}

type GroupFilter struct {
	Status   string
	CourseID *uuid.UUID
	BranchID *uuid.UUID
	Teacher  *uuid.UUID
	Limit    int32
	Offset   int32
}

func (s *Service) ListGroups(ctx context.Context, tenantID uuid.UUID, actor Actor, f GroupFilter) (out []dbq.ListGroupsRow, err error) {
	teacher := actor.teacherScope()
	if !teacher.Valid {
		teacher = nullUUID(f.Teacher)
	}
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		out, err = q.ListGroups(ctx, dbq.ListGroupsParams{
			Teacher: teacher, Status: strPtr(f.Status), CourseID: nullUUID(f.CourseID), BranchID: nullUUID(f.BranchID),
			Lim: f.Limit, Off: f.Offset,
		})
		return err
	})
	return out, err
}

// visibleGroup guruhni oladi; o'qituvchi faqat o'z guruhini ko'radi.
func visibleGroup(ctx context.Context, q *dbq.Queries, actor Actor, id uuid.UUID, forUpdate bool) (dbq.Group, error) {
	var (
		g   dbq.Group
		err error
	)
	if forUpdate {
		g, err = q.GetGroupForUpdate(ctx, id)
	} else {
		var v dbq.GetGroupViewRow
		v, err = q.GetGroupView(ctx, id)
		g = dbq.Group{ID: v.ID, TenantID: v.TenantID, BranchID: v.BranchID, CourseID: v.CourseID, TeacherID: v.TeacherID,
			RoomID: v.RoomID, Name: v.Name, Status: v.Status, StartDate: v.StartDate, EndDate: v.EndDate}
	}
	if db.IsNotFound(err) {
		return g, ErrNotFound
	}
	if err != nil {
		return g, err
	}
	if sc := actor.teacherScope(); sc.Valid && (!g.TeacherID.Valid || g.TeacherID.UUID != sc.UUID) {
		return g, ErrNotFound
	}
	return g, nil
}

func (s *Service) GetGroup(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, includeClosed bool) (out GroupDetail, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if _, err := visibleGroup(ctx, q, actor, id, false); err != nil {
			return err
		}
		if out.GetGroupViewRow, err = q.GetGroupView(ctx, id); err != nil {
			return err
		}
		sched, err := q.ListGroupSchedules(ctx, id)
		if err != nil {
			return err
		}
		out.Schedule = make([]Slot, len(sched))
		for i, sl := range sched {
			out.Schedule[i] = toSlot(sl)
		}
		out.Students, err = q.ListGroupEnrollments(ctx, dbq.ListGroupEnrollmentsParams{GroupID: id, IncludeClosed: includeClosed})
		return err
	})
	return out, err
}

func (s *Service) CreateGroup(ctx context.Context, tenantID uuid.UUID, actor Actor, in GroupInput) (out GroupDetail, err error) {
	verr := ValidationError{}
	if in.Name == nil || !nonEmpty(*in.Name, 100) {
		verr["name"] = "required"
	}
	if in.CourseID == nil {
		verr["course_id"] = "required"
	}
	if in.StartDate == nil || in.StartDate.IsZero() {
		verr["start_date"] = "required"
	}
	status := "forming"
	if in.Status != nil {
		status = *in.Status
	}
	if !groupStatuses[status] || status == "archived" || status == "finished" {
		verr["status"] = "invalid"
	}
	slots, sverr := parseSlots(in.Schedule)
	for k, v := range sverr {
		verr[k] = v
	}
	if len(verr) > 0 {
		return out, verr
	}

	var groupID uuid.UUID
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		branch, err := resolveBranch(ctx, q, in.BranchID)
		if err != nil {
			return err
		}
		if _, err := q.GetCourse(ctx, *in.CourseID); db.IsNotFound(err) {
			return ValidationError{"course_id": "invalid"}
		} else if err != nil {
			return err
		}
		p := dbq.CreateGroupParams{
			TenantID: tenantID, BranchID: branch, CourseID: *in.CourseID, TeacherID: nullUUID(in.TeacherID),
			RoomID: nullUUID(in.RoomID), Name: trim(*in.Name), Status: status, StartDate: *in.StartDate,
			EndDate: datePtr(in.EndDate), Capacity: in.Capacity, MonthlyPrice: in.MonthlyPrice,
		}
		if verr := validateGroupRefs(ctx, q, branch, p.TeacherID, p.RoomID, p.StartDate, p.EndDate, p.Capacity, p.MonthlyPrice); verr != nil {
			return verr
		}
		g, err := q.CreateGroup(ctx, p)
		if db.IsUniqueViolation(err) {
			return ValidationError{"name": "taken"}
		}
		if err != nil {
			return err
		}
		groupID = g.ID
		if err := s.replaceSchedule(ctx, q, g, slots); err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "create", "group", g.ID, in)
	})
	if err != nil {
		return out, err
	}
	return s.GetGroup(ctx, tenantID, Actor{UserID: actor.UserID, CanReadAll: true}, groupID, false)
}

func validateGroupRefs(ctx context.Context, q *dbq.Queries, branch uuid.UUID, teacher, room uuid.NullUUID,
	start Date, end *Date, capacity *int32, price *int64) ValidationError {
	verr := ValidationError{}
	if teacher.Valid {
		ok, err := q.UserHasPermission(ctx, dbq.UserHasPermissionParams{ID: teacher.UUID, Permission: auth.PermAttendance})
		if err != nil || !ok {
			verr["teacher_id"] = "invalid"
		}
	}
	if room.Valid {
		r, err := q.GetRoom(ctx, room.UUID)
		if err != nil || r.BranchID != branch || !r.IsActive {
			verr["room_id"] = "invalid"
		}
	}
	if end != nil && end.Before(start) {
		verr["end_date"] = "invalid"
	}
	if capacity != nil && *capacity <= 0 {
		verr["capacity"] = "invalid"
	}
	if price != nil && *price < 0 {
		verr["monthly_price"] = "invalid"
	}
	if len(verr) == 0 {
		return nil
	}
	return verr
}

func (s *Service) UpdateGroup(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, in GroupInput) (out GroupDetail, err error) {
	if in.Schedule != nil {
		return out, ValidationError{"schedule": "use_schedule_endpoint"}
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		g, err := visibleGroup(ctx, q, actor, id, true)
		if err != nil {
			return err
		}
		p := dbq.UpdateGroupParams{
			ID: id, Name: g.Name, TeacherID: g.TeacherID, RoomID: g.RoomID, Status: g.Status, StartDate: g.StartDate,
			EndDate: g.EndDate, Capacity: g.Capacity, MonthlyPrice: g.MonthlyPrice,
		}
		if in.Name != nil {
			if !nonEmpty(*in.Name, 100) {
				return ValidationError{"name": "required"}
			}
			p.Name = trim(*in.Name)
		}
		switch {
		case in.ClearTeacher:
			p.TeacherID = uuid.NullUUID{}
		case in.TeacherID != nil:
			p.TeacherID = nullUUID(in.TeacherID)
		}
		switch {
		case in.ClearRoom:
			p.RoomID = uuid.NullUUID{}
		case in.RoomID != nil:
			p.RoomID = nullUUID(in.RoomID)
		}
		if in.Status != nil {
			if !groupStatuses[*in.Status] {
				return ValidationError{"status": "invalid"}
			}
			p.Status = *in.Status
		}
		if in.StartDate != nil && !in.StartDate.IsZero() {
			p.StartDate = *in.StartDate
		}
		switch {
		case in.ClearEndDate:
			p.EndDate = nil
		case in.EndDate != nil:
			p.EndDate = datePtr(in.EndDate)
		}
		if in.Capacity != nil {
			p.Capacity = in.Capacity
		}
		if in.MonthlyPrice != nil {
			p.MonthlyPrice = in.MonthlyPrice
		}
		if verr := validateGroupRefs(ctx, q, g.BranchID, p.TeacherID, p.RoomID, p.StartDate, p.EndDate, p.Capacity, p.MonthlyPrice); verr != nil {
			return verr
		}
		updated, err := q.UpdateGroup(ctx, p)
		if db.IsUniqueViolation(err) {
			return ValidationError{"name": "taken"}
		}
		if err != nil {
			return err
		}
		// O'qituvchi, xona, sana yoki holat o'zgargan bo'lsa — mavjud jadvalni qayta tekshiramiz.
		sched, err := q.ListGroupSchedules(ctx, id)
		if err != nil {
			return err
		}
		if err := s.checkConflicts(ctx, q, updated, fromRows(sched)); err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "update", "group", id, in)
	})
	if err != nil {
		return out, err
	}
	return s.GetGroup(ctx, tenantID, actor, id, false)
}

// SetSchedule guruh jadvalini to'liq almashtiradi.
func (s *Service) SetSchedule(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, in []SlotInput) ([]Slot, error) {
	slots, verr := parseSlots(in)
	if verr != nil {
		return nil, verr
	}
	var out []Slot
	err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		g, err := visibleGroup(ctx, q, actor, id, true)
		if err != nil {
			return err
		}
		if err := s.replaceSchedule(ctx, q, g, slots); err != nil {
			return err
		}
		rows, err := q.ListGroupSchedules(ctx, id)
		if err != nil {
			return err
		}
		out = make([]Slot, len(rows))
		for i, r := range rows {
			out[i] = toSlot(r)
		}
		return record(ctx, tx, tenantID, actor, "update", "group_schedule", id, in)
	})
	return out, err
}

func (s *Service) replaceSchedule(ctx context.Context, q *dbq.Queries, g dbq.Group, slots []slot) error {
	if err := q.LockSchedule(ctx); err != nil {
		return err
	}
	verr := ValidationError{}
	for i, sl := range slots {
		if sl.room.Valid {
			r, err := q.GetRoom(ctx, sl.room.UUID)
			if err != nil || r.BranchID != g.BranchID || !r.IsActive {
				verr[fmt.Sprintf("schedule[%d].room_id", i)] = "invalid"
			}
		}
	}
	if len(verr) > 0 {
		return verr
	}
	if err := s.checkConflicts(ctx, q, g, slots); err != nil {
		return err
	}
	if err := q.DeleteGroupSchedules(ctx, g.ID); err != nil {
		return err
	}
	for _, sl := range slots {
		if _, err := q.InsertGroupSchedule(ctx, dbq.InsertGroupScheduleParams{
			TenantID: g.TenantID, GroupID: g.ID, Weekday: sl.weekday, StartTime: sl.start, EndTime: sl.end, RoomID: sl.room,
		}); err != nil {
			return err
		}
	}
	return nil
}

// checkConflicts: shu vaqtda xona yoki o'qituvchi boshqa faol guruhda band emasmi.
// Tugagan/arxivlangan guruh jadvali hech kimga xalaqit bermaydi.
func (s *Service) checkConflicts(ctx context.Context, q *dbq.Queries, g dbq.Group, slots []slot) error {
	if g.Status != "forming" && g.Status != "active" {
		return nil
	}
	var conflicts []Conflict
	for _, sl := range slots {
		room := sl.room
		if !room.Valid {
			room = g.RoomID
		}
		rows, err := q.FindScheduleConflicts(ctx, dbq.FindScheduleConflictsParams{
			RoomID: room, TeacherID: g.TeacherID, GroupID: g.ID, Weekday: sl.weekday,
			StartTime: sl.start, EndTime: sl.end, StartDate: g.StartDate, EndDate: g.EndDate,
		})
		if err != nil {
			return err
		}
		for _, r := range rows {
			conflicts = append(conflicts, Conflict{
				GroupID: r.GroupID, GroupName: r.GroupName, Weekday: r.Weekday,
				StartTime: formatClock(r.StartTime), EndTime: formatClock(r.EndTime),
				Room: r.RoomConflict, Teacher: r.TeacherConflict,
			})
		}
	}
	if len(conflicts) > 0 {
		slices.SortFunc(conflicts, func(a, b Conflict) int { return int(a.Weekday) - int(b.Weekday) })
		return &ConflictError{Items: conflicts}
	}
	return nil
}

func fromRows(rows []dbq.GroupSchedule) []slot {
	out := make([]slot, len(rows))
	for i, r := range rows {
		out[i] = slot{weekday: r.Weekday, start: r.StartTime, end: r.EndTime, room: r.RoomID}
	}
	return out
}
