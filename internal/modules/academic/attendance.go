package academic

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
)

var attendanceStatuses = map[string]bool{"present": true, "absent": true, "late": true, "excused": true}

const maxCalendarDays = 62

// LessonEntry — kalendardagi dars: jadvaldan kelib chiqqan (planned) yoki o'tilgan/bekor qilingan.
type LessonEntry struct {
	Date      Date       `json:"date"`
	StartTime string     `json:"start_time"`
	EndTime   string     `json:"end_time"`
	Status    string     `json:"status"` // planned | held | cancelled
	Topic     *string    `json:"topic"`
	LessonID  *uuid.UUID `json:"lesson_id"`
	Present   int32      `json:"present"`
	Absent    int32      `json:"absent"`
}

// Calendar [from, to) oralig'idagi darslar: jadval bo'yicha rejalashtirilganlar va
// haqiqatda o'tilganlar birlashtirilgan holda.
func (s *Service) Calendar(ctx context.Context, tenantID uuid.UUID, actor Actor, groupID uuid.UUID, from, to Date) ([]LessonEntry, error) {
	if !from.Before(to) || to.Sub(from.Time) > maxCalendarDays*24*time.Hour {
		return nil, ValidationError{"to": "invalid_range"}
	}
	var out []LessonEntry
	err := s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		g, err := visibleGroup(ctx, q, actor, groupID, false)
		if err != nil {
			return err
		}
		sched, err := q.ListGroupSchedules(ctx, groupID)
		if err != nil {
			return err
		}
		lessons, err := q.ListLessons(ctx, dbq.ListLessonsParams{GroupID: groupID, FromDate: from, ToDate: to})
		if err != nil {
			return err
		}
		type key struct {
			d string
			t int64
		}
		byKey := map[key]int{}
		for d := from; d.Before(to); d = d.AddDays(1) {
			if d.Before(g.StartDate) || (g.EndDate != nil && d.After(*g.EndDate)) {
				continue
			}
			for _, sl := range sched {
				if sl.Weekday != d.ISOWeekday() {
					continue
				}
				byKey[key{d.Format(time.DateOnly), sl.StartTime.Microseconds}] = len(out)
				out = append(out, LessonEntry{Date: d, StartTime: formatClock(sl.StartTime), EndTime: formatClock(sl.EndTime), Status: "planned"})
			}
		}
		for _, l := range lessons {
			id := l.ID
			e := LessonEntry{
				Date: l.LessonDate, StartTime: formatClock(l.StartTime), EndTime: formatClock(l.EndTime),
				Status: l.Status, Topic: l.Topic, LessonID: &id, Present: l.PresentCount, Absent: l.AbsentCount,
			}
			if i, ok := byKey[key{l.LessonDate.Format(time.DateOnly), l.StartTime.Microseconds}]; ok {
				out[i] = e
			} else {
				out = append(out, e) // jadvaldan tashqari (qo'shimcha) dars
			}
		}
		slices.SortFunc(out, func(a, b LessonEntry) int {
			if c := a.Date.Compare(b.Date.Time); c != 0 {
				return c
			}
			return compareStr(a.StartTime, b.StartTime)
		})
		return nil
	})
	return out, err
}

type AttendanceRow struct {
	StudentID   uuid.UUID `json:"student_id"`
	FullName    string    `json:"full_name"`
	Phone       *string   `json:"phone"`
	ParentPhone *string   `json:"parent_phone"`
	Status      *string   `json:"status"` // nil — hali belgilanmagan
	Score       *int16    `json:"score"`
	Comment     *string   `json:"comment"`
}

type AttendanceSheet struct {
	Date      Date            `json:"date"`
	StartTime string          `json:"start_time"`
	EndTime   string          `json:"end_time"`
	Lesson    *LessonInfo     `json:"lesson"` // nil — davomat hali belgilanmagan
	Items     []AttendanceRow `json:"items"`
}

type LessonInfo struct {
	ID        uuid.UUID     `json:"id"`
	Status    string        `json:"status"`
	Topic     *string       `json:"topic"`
	TeacherID uuid.NullUUID `json:"teacher_id"`
	UpdatedAt time.Time     `json:"updated_at"`
}

// resolveLessonTime: vaqt berilmasa — shu hafta kunidagi yagona jadval darsi.
func resolveLessonTime(ctx context.Context, q *dbq.Queries, groupID uuid.UUID, date Date, start, end string) (pgtype.Time, pgtype.Time, error) {
	if start != "" {
		st, ok := parseClock(start)
		if !ok {
			return st, st, ValidationError{"start_time": "invalid"}
		}
		if end != "" {
			en, ok := parseClock(end)
			if !ok || en.Microseconds <= st.Microseconds {
				return st, en, ValidationError{"end_time": "invalid"}
			}
			return st, en, nil
		}
	}
	sched, err := q.ListGroupSchedules(ctx, groupID)
	if err != nil {
		return pgtype.Time{}, pgtype.Time{}, err
	}
	var match []dbq.GroupSchedule
	for _, sl := range sched {
		if sl.Weekday == date.ISOWeekday() && (start == "" || formatClock(sl.StartTime) == start) {
			match = append(match, sl)
		}
	}
	if len(match) == 1 {
		return match[0].StartTime, match[0].EndTime, nil
	}
	// Mavjud dars (jadvaldan tashqari qo'shilgan bo'lishi mumkin).
	if start != "" {
		st, _ := parseClock(start)
		if l, err := q.GetLesson(ctx, dbq.GetLessonParams{GroupID: groupID, LessonDate: date, StartTime: st}); err == nil {
			return l.StartTime, l.EndTime, nil
		}
		return st, st, ValidationError{"end_time": "required"}
	}
	return pgtype.Time{}, pgtype.Time{}, ValidationError{"start_time": "required"}
}

func (s *Service) AttendanceSheet(ctx context.Context, tenantID uuid.UUID, actor Actor, groupID uuid.UUID, date Date, start string) (out AttendanceSheet, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if _, err := visibleGroup(ctx, q, actor, groupID, false); err != nil {
			return err
		}
		st, en, err := resolveLessonTime(ctx, q, groupID, date, start, "")
		if err != nil {
			return err
		}
		out, err = sheet(ctx, q, groupID, date, st, en)
		return err
	})
	return out, err
}

func sheet(ctx context.Context, q *dbq.Queries, groupID uuid.UUID, date Date, st, en pgtype.Time) (AttendanceSheet, error) {
	out := AttendanceSheet{Date: date, StartTime: formatClock(st), EndTime: formatClock(en)}
	roster, err := q.RosterOnDate(ctx, dbq.RosterOnDateParams{GroupID: groupID, OnDate: date})
	if err != nil {
		return out, err
	}
	marks := map[uuid.UUID]dbq.Attendance{}
	l, err := q.GetLesson(ctx, dbq.GetLessonParams{GroupID: groupID, LessonDate: date, StartTime: st})
	switch {
	case err == nil:
		out.Lesson = &LessonInfo{ID: l.ID, Status: l.Status, Topic: l.Topic, TeacherID: l.TeacherID, UpdatedAt: l.UpdatedAt}
		out.EndTime = formatClock(l.EndTime)
		rows, err := q.ListLessonAttendance(ctx, l.ID)
		if err != nil {
			return out, err
		}
		for _, a := range rows {
			marks[a.StudentID] = a
		}
	case !db.IsNotFound(err):
		return out, err
	}
	out.Items = make([]AttendanceRow, len(roster))
	for i, r := range roster {
		row := AttendanceRow{StudentID: r.StudentID, FullName: r.FullName, Phone: r.Phone, ParentPhone: r.ParentPhone}
		if a, ok := marks[r.StudentID]; ok {
			status := a.Status
			row.Status, row.Score, row.Comment = &status, a.Score, a.Comment
		}
		out.Items[i] = row
	}
	return out, nil
}

type MarkInput struct {
	StartTime string `json:"start_time"` // jadvalda shu kun bitta dars bo'lsa — shart emas
	EndTime   string `json:"end_time"`   // jadvaldan tashqari dars uchun
	Topic     string `json:"topic"`
	Cancelled bool   `json:"cancelled"` // dars bo'lmadi (bayram, o'qituvchi kasal)
	Items     []struct {
		StudentID uuid.UUID `json:"student_id"`
		Status    string    `json:"status"` // present | absent | late | excused
		Score     *int16    `json:"score"`  // 0..100, ixtiyoriy
		Comment   string    `json:"comment"`
	} `json:"items"`
}

// MarkAttendance davomat va baholarni saqlaydi. Qayta yuborilsa yangilaydi.
// Yangi "kelmadi" belgilari uchun attendance.absent eventi chiqadi (ota-onaga xabar).
func (s *Service) MarkAttendance(ctx context.Context, tenantID uuid.UUID, tz string, actor Actor, groupID uuid.UUID, date Date, in MarkInput) (out AttendanceSheet, err error) {
	if date.After(civil.Today(tz, s.now())) {
		return out, ValidationError{"date": "future"}
	}
	if in.Cancelled && len(in.Items) > 0 {
		return out, ValidationError{"items": "must_be_empty_when_cancelled"}
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		g, err := visibleGroup(ctx, q, actor, groupID, true)
		if err != nil {
			return err
		}
		if date.Before(g.StartDate) || (g.EndDate != nil && date.After(*g.EndDate)) {
			return ValidationError{"date": "outside_group_period"}
		}
		st, en, err := resolveLessonTime(ctx, q, groupID, date, in.StartTime, in.EndTime)
		if err != nil {
			return err
		}
		roster, err := q.RosterOnDate(ctx, dbq.RosterOnDateParams{GroupID: groupID, OnDate: date})
		if err != nil {
			return err
		}
		inRoster := map[uuid.UUID]dbq.RosterOnDateRow{}
		for _, r := range roster {
			inRoster[r.StudentID] = r
		}
		verr := ValidationError{}
		seen := map[uuid.UUID]bool{}
		for i, it := range in.Items {
			k := fmt.Sprintf("items[%d]", i)
			switch {
			case seen[it.StudentID]:
				verr[k+".student_id"] = "duplicate"
			case inRoster[it.StudentID].StudentID == uuid.Nil:
				verr[k+".student_id"] = "not_in_group"
			case !attendanceStatuses[it.Status]:
				verr[k+".status"] = "invalid"
			case it.Score != nil && (*it.Score < 0 || *it.Score > 100):
				verr[k+".score"] = "invalid"
			}
			seen[it.StudentID] = true
		}
		if len(verr) > 0 {
			return verr
		}

		status := "held"
		if in.Cancelled {
			status = "cancelled"
		}
		lesson, err := q.UpsertLesson(ctx, dbq.UpsertLessonParams{
			TenantID: tenantID, GroupID: groupID, LessonDate: date, StartTime: st, EndTime: en,
			TeacherID: g.TeacherID, Status: status, Topic: strPtr(in.Topic),
		})
		if err != nil {
			return err
		}
		prev, err := q.ListLessonAttendance(ctx, lesson.ID)
		if err != nil {
			return err
		}
		wasAbsent := map[uuid.UUID]bool{}
		for _, a := range prev {
			wasAbsent[a.StudentID] = a.Status == "absent"
		}
		for _, it := range in.Items {
			if err := q.UpsertAttendance(ctx, dbq.UpsertAttendanceParams{
				TenantID: tenantID, LessonID: lesson.ID, StudentID: it.StudentID, Status: it.Status,
				Score: it.Score, Comment: strPtr(it.Comment), MarkedBy: uuid.NullUUID{UUID: actor.UserID, Valid: actor.UserID != uuid.Nil},
			}); err != nil {
				return err
			}
			if it.Status == "absent" && !wasAbsent[it.StudentID] {
				r := inRoster[it.StudentID]
				if err := events.Publish(ctx, tx, tenantID, events.AttendanceAbsent, it.StudentID.String(), map[string]any{
					"student_id": it.StudentID, "student_name": r.FullName, "parent_phone": r.ParentPhone, "phone": r.Phone,
					"group_id": groupID, "group_name": g.Name, "lesson_id": lesson.ID,
					"lesson_date": date.Format(time.DateOnly), "start_time": formatClock(st),
				}); err != nil {
					return err
				}
			}
		}
		if err := record(ctx, tx, tenantID, actor, "mark", "attendance", lesson.ID, map[string]any{
			"group_id": groupID, "date": date.Format(time.DateOnly), "status": status, "count": len(in.Items),
		}); err != nil {
			return err
		}
		out, err = sheet(ctx, q, groupID, date, st, en)
		return err
	})
	return out, err
}

func (s *Service) StudentAttendance(ctx context.Context, tenantID uuid.UUID, actor Actor, studentID uuid.UUID, from, to Date) (out []dbq.StudentAttendanceRow, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if _, err := visibleStudent(ctx, q, actor, studentID); err != nil {
			return err
		}
		out, err = q.StudentAttendance(ctx, dbq.StudentAttendanceParams{StudentID: studentID, FromDate: from, ToDate: to})
		return err
	})
	return out, err
}

func compareStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
