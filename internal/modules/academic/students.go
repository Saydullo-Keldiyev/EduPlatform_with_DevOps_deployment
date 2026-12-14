package academic

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/modules/crm"
	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
	"eduplatform/internal/platform/subscription"
	"eduplatform/internal/platform/validate"
)

type StudentInput struct {
	FullName    *string    `json:"full_name"`
	Phone       *string    `json:"phone"`
	ParentName  *string    `json:"parent_name"`
	ParentPhone *string    `json:"parent_phone"`
	BirthDate   *Date      `json:"birth_date"`
	BranchID    *uuid.UUID `json:"branch_id"`
	Status      *string    `json:"status"`
	Comment     *string    `json:"comment"`

	// Faqat yaratishda:
	LeadID   *uuid.UUID `json:"lead_id"`   // liddan o'tkazish: lid "o'quvchi bo'ldi" bosqichiga o'tadi
	GroupID  *uuid.UUID `json:"group_id"`  // darhol guruhga yozish
	JoinedAt *Date      `json:"joined_at"` // standart: bugun
}

// applyTo o'zgarishlarni qo'llaydi (PATCH semantikasi: nil — o'zgarmaydi, "" — tozalaydi).
func (in StudentInput) applyTo(p *dbq.UpdateStudentParams) ValidationError {
	verr := ValidationError{}
	if in.FullName != nil {
		if !nonEmpty(*in.FullName, 200) {
			verr["full_name"] = "required"
		}
		p.FullName = trim(*in.FullName)
	}
	phone := func(field string, v *string, dst **string) {
		if v == nil {
			return
		}
		if trim(*v) == "" {
			*dst = nil
			return
		}
		n, ok := validate.Phone(*v)
		if !ok {
			verr[field] = "invalid"
			return
		}
		*dst = &n
	}
	phone("phone", in.Phone, &p.Phone)
	phone("parent_phone", in.ParentPhone, &p.ParentPhone)
	if in.ParentName != nil {
		p.ParentName = strPtr(*in.ParentName)
	}
	if in.BirthDate != nil {
		p.BirthDate = datePtr(in.BirthDate)
	}
	if in.BranchID != nil {
		p.BranchID = nullUUID(in.BranchID)
	}
	if in.Status != nil {
		if *in.Status != "active" && *in.Status != "inactive" {
			verr["status"] = "invalid"
		}
		p.Status = *in.Status
	}
	if in.Comment != nil {
		p.Comment = strPtr(*in.Comment)
	}
	if p.Phone == nil && p.ParentPhone == nil {
		verr["phone"] = "phone_or_parent_phone_required"
	}
	if len(verr) == 0 {
		return nil
	}
	return verr
}

type StudentFilter struct {
	GroupID *uuid.UUID
	Status  string
	Query   string
	Limit   int32
	Offset  int32
}

func (s *Service) ListStudents(ctx context.Context, tenantID uuid.UUID, actor Actor, f StudentFilter) (out []dbq.Student, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		out, err = q.ListStudents(ctx, dbq.ListStudentsParams{
			Teacher: actor.teacherScope(), GroupID: nullUUID(f.GroupID), Status: strPtr(f.Status), Q: strPtr(f.Query),
			Lim: f.Limit, Off: f.Offset,
		})
		return err
	})
	return out, err
}

func visibleStudent(ctx context.Context, q *dbq.Queries, actor Actor, id uuid.UUID) (dbq.Student, error) {
	st, err := q.GetStudent(ctx, id)
	if db.IsNotFound(err) {
		return st, ErrNotFound
	}
	if err != nil {
		return st, err
	}
	if sc := actor.teacherScope(); sc.Valid {
		ok, err := q.StudentVisibleToTeacher(ctx, dbq.StudentVisibleToTeacherParams{StudentID: id, TeacherID: sc})
		if err != nil {
			return st, err
		}
		if !ok {
			return st, ErrNotFound
		}
	}
	return st, nil
}

type StudentDetail struct {
	dbq.Student
	Enrollments []dbq.ListStudentEnrollmentsRow `json:"enrollments"`
}

func (s *Service) GetStudent(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID) (out StudentDetail, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if out.Student, err = visibleStudent(ctx, q, actor, id); err != nil {
			return err
		}
		out.Enrollments, err = q.ListStudentEnrollments(ctx, id)
		return err
	})
	return out, err
}

func (s *Service) CreateStudent(ctx context.Context, tenantID uuid.UUID, tz string, actor Actor, in StudentInput) (out StudentDetail, err error) {
	var id uuid.UUID
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		p := dbq.UpdateStudentParams{Status: "active"}
		var leadID uuid.NullUUID
		if in.LeadID != nil {
			lead, err := s.leads.ConvertTx(ctx, tx, crm.Actor{UserID: actor.UserID, CanReadAll: actor.CanReadAllLeads, IP: actor.IP}, *in.LeadID)
			if errors.Is(err, crm.ErrNotFound) {
				return ValidationError{"lead_id": "invalid"}
			}
			if err != nil {
				return err
			}
			leadID = uuid.NullUUID{UUID: lead.ID, Valid: true}
			// Liddagi ma'lumotlar standart qiymat bo'ladi.
			p.FullName, p.Phone, p.BranchID = lead.FullName, &lead.Phone, lead.BranchID
		}
		if verr := in.applyTo(&p); verr != nil {
			return verr
		}
		if p.FullName == "" {
			return ValidationError{"full_name": "required"}
		}
		if p.BranchID.Valid {
			if _, err := resolveBranch(ctx, q, &p.BranchID.UUID); err != nil {
				return err
			}
		}
		if err := subscription.CheckStudentLimit(ctx, q, tenantID); err != nil {
			return err
		}
		st, err := q.CreateStudent(ctx, dbq.CreateStudentParams{
			TenantID: tenantID, BranchID: p.BranchID, FullName: p.FullName, Phone: p.Phone, ParentName: p.ParentName,
			ParentPhone: p.ParentPhone, BirthDate: p.BirthDate, LeadID: leadID, Comment: p.Comment,
		})
		if db.IsUniqueViolation(err, "students_lead_uniq") {
			return &StateError{Code: "lead_already_student"}
		}
		if err != nil {
			return err
		}
		id = st.ID
		if err := record(ctx, tx, tenantID, actor, "create", "student", st.ID, map[string]any{"lead_id": leadID}); err != nil {
			return err
		}
		if err := events.Publish(ctx, tx, tenantID, events.StudentCreated, st.ID.String(), map[string]any{
			"student_id": st.ID, "lead_id": leadID,
		}); err != nil {
			return err
		}
		if in.GroupID != nil {
			joined := civil.Today(tz, s.now())
			if in.JoinedAt != nil && !in.JoinedAt.IsZero() {
				joined = *in.JoinedAt
			}
			if _, err := s.enroll(ctx, tx, q, actor, *in.GroupID, st, joined, nil, uuid.NullUUID{}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	return s.GetStudent(ctx, tenantID, Actor{UserID: actor.UserID, CanReadAll: true}, id)
}

func (s *Service) UpdateStudent(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, in StudentInput) (out StudentDetail, err error) {
	if in.LeadID != nil || in.GroupID != nil || in.JoinedAt != nil {
		return out, ValidationError{"lead_id": "create_only"}
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		st, err := visibleStudent(ctx, q, actor, id)
		if err != nil {
			return err
		}
		p := dbq.UpdateStudentParams{
			ID: id, FullName: st.FullName, Phone: st.Phone, ParentName: st.ParentName, ParentPhone: st.ParentPhone,
			BirthDate: st.BirthDate, BranchID: st.BranchID, Status: st.Status, Comment: st.Comment,
		}
		if verr := in.applyTo(&p); verr != nil {
			return verr
		}
		if in.BranchID != nil {
			if _, err := resolveBranch(ctx, q, in.BranchID); err != nil {
				return err
			}
		}
		// Nofaol o'quvchini qayta faollashtirish ham tarif limitiga kiradi.
		if st.Status != "active" && p.Status == "active" {
			if err := subscription.CheckStudentLimit(ctx, q, tenantID); err != nil {
				return err
			}
		}
		if _, err := q.UpdateStudent(ctx, p); err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "update", "student", id, in)
	})
	if err != nil {
		return out, err
	}
	return s.GetStudent(ctx, tenantID, actor, id)
}

// --- A'zolik -------------------------------------------------------------------

type EnrollInput struct {
	StudentID    uuid.UUID `json:"student_id"`
	JoinedAt     *Date     `json:"joined_at"`
	MonthlyPrice *int64    `json:"monthly_price"` // shaxsiy narx (chegirma); NULL = guruh narxi
}

func (s *Service) Enroll(ctx context.Context, tenantID uuid.UUID, tz string, actor Actor, groupID uuid.UUID, in EnrollInput) (out dbq.Enrollment, err error) {
	if in.MonthlyPrice != nil && *in.MonthlyPrice < 0 {
		return out, ValidationError{"monthly_price": "invalid"}
	}
	joined := civil.Today(tz, s.now())
	if in.JoinedAt != nil && !in.JoinedAt.IsZero() {
		joined = *in.JoinedAt
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		st, err := q.GetStudent(ctx, in.StudentID)
		if db.IsNotFound(err) {
			return ValidationError{"student_id": "invalid"}
		}
		if err != nil {
			return err
		}
		out, err = s.enroll(ctx, tx, q, actor, groupID, st, joined, in.MonthlyPrice, uuid.NullUUID{})
		return err
	})
	return out, err
}

func (s *Service) enroll(ctx context.Context, tx pgx.Tx, q *dbq.Queries, actor Actor, groupID uuid.UUID, st dbq.Student,
	joined Date, price *int64, transferredFrom uuid.NullUUID) (dbq.Enrollment, error) {
	g, err := visibleGroup(ctx, q, actor, groupID, true)
	if errors.Is(err, ErrNotFound) {
		return dbq.Enrollment{}, ValidationError{"group_id": "invalid"}
	}
	if err != nil {
		return dbq.Enrollment{}, err
	}
	if g.Status != "forming" && g.Status != "active" {
		return dbq.Enrollment{}, &StateError{Code: "group_closed"}
	}
	if st.Status != "active" {
		return dbq.Enrollment{}, &StateError{Code: "student_inactive"}
	}
	if joined.Before(g.StartDate) {
		joined = g.StartDate
	}
	if g.EndDate != nil && joined.After(*g.EndDate) {
		return dbq.Enrollment{}, ValidationError{"joined_at": "after_group_end"}
	}
	if g.Capacity != nil {
		n, err := q.CountOpenEnrollments(ctx, g.ID)
		if err != nil {
			return dbq.Enrollment{}, err
		}
		if n >= *g.Capacity {
			return dbq.Enrollment{}, &StateError{Code: "group_full"}
		}
	}
	e, err := q.CreateEnrollment(ctx, dbq.CreateEnrollmentParams{
		TenantID: g.TenantID, GroupID: g.ID, StudentID: st.ID, JoinedAt: joined, MonthlyPrice: price, TransferredFrom: transferredFrom,
	})
	if db.IsUniqueViolation(err, "enrollments_one_open_idx") {
		return e, &StateError{Code: "already_enrolled"}
	}
	if err != nil {
		return e, err
	}
	if err := record(ctx, tx, g.TenantID, actor, "create", "enrollment", e.ID, map[string]any{"group_id": g.ID, "student_id": st.ID}); err != nil {
		return e, err
	}
	return e, events.Publish(ctx, tx, g.TenantID, events.EnrollmentCreated, e.ID.String(), map[string]any{
		"enrollment_id": e.ID, "group_id": g.ID, "student_id": st.ID, "joined_at": joined.Format(time.DateOnly),
		"transferred_from": transferredFrom,
	})
}

// openEnrollment a'zolikni oladi (o'qituvchi doirasida) va ochiqligini tekshiradi.
func openEnrollment(ctx context.Context, q *dbq.Queries, actor Actor, id uuid.UUID) (dbq.Enrollment, error) {
	e, err := q.GetEnrollmentForUpdate(ctx, id)
	if db.IsNotFound(err) {
		return e, ErrNotFound
	}
	if err != nil {
		return e, err
	}
	if _, err := visibleGroup(ctx, q, actor, e.GroupID, false); err != nil {
		return e, err
	}
	if e.Status != "active" && e.Status != "frozen" {
		return e, &StateError{Code: "enrollment_closed"}
	}
	return e, nil
}

type FreezeInput struct {
	From  Date  `json:"from"`
	Until *Date `json:"until"` // bo'sh — muddatsiz
}

func (s *Service) Freeze(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, in FreezeInput) (out dbq.Enrollment, err error) {
	if in.From.IsZero() {
		return out, ValidationError{"from": "required"}
	}
	if u := datePtr(in.Until); u != nil && u.Before(in.From) {
		return out, ValidationError{"until": "invalid"}
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		e, err := openEnrollment(ctx, q, actor, id)
		if err != nil {
			return err
		}
		if in.From.Before(e.JoinedAt) {
			return ValidationError{"from": "before_joined"}
		}
		from := in.From
		if out, err = q.FreezeEnrollment(ctx, dbq.FreezeEnrollmentParams{ID: id, FrozenFrom: &from, FrozenUntil: datePtr(in.Until)}); err != nil {
			return err
		}
		if err := record(ctx, tx, tenantID, actor, "freeze", "enrollment", id, in); err != nil {
			return err
		}
		return events.Publish(ctx, tx, tenantID, events.EnrollmentFrozen, id.String(), map[string]any{
			"enrollment_id": id, "student_id": e.StudentID, "group_id": e.GroupID, "from": in.From, "until": in.Until,
		})
	})
	return out, err
}

func (s *Service) Unfreeze(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID) (out dbq.Enrollment, err error) {
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		if _, err := openEnrollment(ctx, q, actor, id); err != nil {
			return err
		}
		if out, err = q.UnfreezeEnrollment(ctx, id); err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "unfreeze", "enrollment", id, nil)
	})
	return out, err
}

type LeaveInput struct {
	Date   Date   `json:"date"`   // oxirgi kun emas, chiqqan kun (shu kundan boshlab hisobga olinmaydi)
	Reason string `json:"reason"` // ketish sababi (churn tahlili uchun)
}

// Leave o'quvchini guruhdan chiqaradi.
func (s *Service) Leave(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, in LeaveInput) (out dbq.Enrollment, err error) {
	if in.Date.IsZero() {
		return out, ValidationError{"date": "required"}
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		e, err := openEnrollment(ctx, q, actor, id)
		if err != nil {
			return err
		}
		if in.Date.Before(e.JoinedAt) {
			return ValidationError{"date": "before_joined"}
		}
		d := in.Date
		if out, err = q.CloseEnrollment(ctx, dbq.CloseEnrollmentParams{ID: id, Status: "left", LeftAt: &d, LeaveReason: strPtr(in.Reason)}); err != nil {
			return err
		}
		if err := record(ctx, tx, tenantID, actor, "leave", "enrollment", id, in); err != nil {
			return err
		}
		return events.Publish(ctx, tx, tenantID, events.EnrollmentLeft, id.String(), map[string]any{
			"enrollment_id": id, "student_id": e.StudentID, "group_id": e.GroupID, "date": in.Date, "reason": in.Reason,
		})
	})
	return out, err
}

type TransferInput struct {
	ToGroupID    uuid.UUID `json:"to_group_id"`
	Date         Date      `json:"date"`
	MonthlyPrice *int64    `json:"monthly_price"`
}

// Transfer o'quvchini boshqa guruhga ko'chiradi: eski a'zolik yopiladi, yangisi ochiladi.
func (s *Service) Transfer(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, in TransferInput) (out dbq.Enrollment, err error) {
	if in.Date.IsZero() {
		return out, ValidationError{"date": "required"}
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		e, err := openEnrollment(ctx, q, actor, id)
		if err != nil {
			return err
		}
		if in.ToGroupID == e.GroupID {
			return ValidationError{"to_group_id": "same_group"}
		}
		if in.Date.Before(e.JoinedAt) {
			return ValidationError{"date": "before_joined"}
		}
		d := in.Date
		if _, err := q.CloseEnrollment(ctx, dbq.CloseEnrollmentParams{ID: id, Status: "transferred", LeftAt: &d}); err != nil {
			return err
		}
		st, err := q.GetStudent(ctx, e.StudentID)
		if err != nil {
			return err
		}
		price := in.MonthlyPrice
		if price == nil {
			price = e.MonthlyPrice // shaxsiy chegirma saqlanadi
		}
		out, err = s.enroll(ctx, tx, q, actor, in.ToGroupID, st, d, price, uuid.NullUUID{UUID: id, Valid: true})
		return err
	})
	return out, err
}
