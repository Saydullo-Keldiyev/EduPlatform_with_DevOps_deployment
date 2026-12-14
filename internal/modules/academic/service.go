// Package academic — o'quv jarayoni (MVP moduli 2): kurslar, xonalar, guruhlar,
// dars jadvali va to'qnashuvlarni tekshirish, o'quvchilar, guruhga yozish /
// ko'chirish / muzlatish, davomat va dars baholari.
package academic

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/modules/crm"
	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
)

// LeadConverter — CRM moduli bilan bog'lanish (liddan o'quvchiga o'tkazish).
type LeadConverter interface {
	ConvertTx(ctx context.Context, tx pgx.Tx, actor crm.Actor, leadID uuid.UUID) (dbq.Lead, error)
}

type Service struct {
	pool  *pgxpool.Pool
	leads LeadConverter
	now   func() time.Time
}

func NewService(pool *pgxpool.Pool, leads LeadConverter) *Service {
	return &Service{pool: pool, leads: leads, now: time.Now}
}

func (s *Service) tx(ctx context.Context, tenantID uuid.UUID, fn func(tx pgx.Tx, q *dbq.Queries) error) error {
	return db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error { return fn(tx, dbq.New(tx)) })
}

func record(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, actor Actor, action, entity string, id uuid.UUID, data any) error {
	return audit.Record(ctx, tx, audit.Entry{
		TenantID: tenantID, ActorID: actor.UserID, Action: action, Entity: entity, EntityID: id.String(), Data: data, IP: actor.IP,
	})
}

// --- Xonalar -------------------------------------------------------------------

type RoomInput struct {
	BranchID *uuid.UUID `json:"branch_id"`
	Name     *string    `json:"name"`
	Capacity *int32     `json:"capacity"`
	IsActive *bool      `json:"is_active"`
}

func (s *Service) ListRooms(ctx context.Context, tenantID uuid.UUID) (out []dbq.Room, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		out, err = q.ListRooms(ctx)
		return err
	})
	return out, err
}

func (s *Service) CreateRoom(ctx context.Context, tenantID uuid.UUID, actor Actor, in RoomInput) (out dbq.Room, err error) {
	verr := ValidationError{}
	if in.Name == nil || !nonEmpty(*in.Name, 100) {
		verr["name"] = "required"
	}
	if in.Capacity != nil && *in.Capacity <= 0 {
		verr["capacity"] = "invalid"
	}
	if len(verr) > 0 {
		return out, verr
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		branch, err := resolveBranch(ctx, q, in.BranchID)
		if err != nil {
			return err
		}
		if out, err = q.CreateRoom(ctx, dbq.CreateRoomParams{TenantID: tenantID, BranchID: branch, Name: trim(*in.Name), Capacity: in.Capacity}); err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "create", "room", out.ID, in)
	})
	return out, err
}

func (s *Service) UpdateRoom(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, in RoomInput) (out dbq.Room, err error) {
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		r, err := q.GetRoom(ctx, id)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		p := dbq.UpdateRoomParams{ID: id, Name: r.Name, Capacity: r.Capacity, IsActive: r.IsActive}
		if in.Name != nil {
			if !nonEmpty(*in.Name, 100) {
				return ValidationError{"name": "required"}
			}
			p.Name = trim(*in.Name)
		}
		if in.Capacity != nil {
			if *in.Capacity <= 0 {
				return ValidationError{"capacity": "invalid"}
			}
			p.Capacity = in.Capacity
		}
		if in.IsActive != nil {
			p.IsActive = *in.IsActive
		}
		if out, err = q.UpdateRoom(ctx, p); err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "update", "room", id, in)
	})
	return out, err
}

// resolveBranch: filial berilmasa va markazda bitta filial bo'lsa — o'sha.
// resolveBranch — faqat faol filiallar; bitta bo'lsa va berilmagan bo'lsa — o'sha.
func resolveBranch(ctx context.Context, q *dbq.Queries, id *uuid.UUID) (uuid.UUID, error) {
	all, err := q.ListBranches(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	branches := all[:0:0]
	for _, b := range all {
		if b.IsActive {
			branches = append(branches, b)
		}
	}
	if id == nil {
		if len(branches) == 1 {
			return branches[0].ID, nil
		}
		return uuid.Nil, ValidationError{"branch_id": "required"}
	}
	for _, b := range branches {
		if b.ID == *id {
			return b.ID, nil
		}
	}
	return uuid.Nil, ValidationError{"branch_id": "invalid"}
}

// --- Kurslar -------------------------------------------------------------------

type CourseInput struct {
	Name              *string `json:"name"`
	Description       *string `json:"description"`
	MonthlyPrice      *int64  `json:"monthly_price"`
	DurationMonths    *int32  `json:"duration_months"`
	LessonDurationMin *int32  `json:"lesson_duration_min"`
	IsActive          *bool   `json:"is_active"`
}

func (in CourseInput) apply(p *dbq.UpdateCourseParams) ValidationError {
	verr := ValidationError{}
	if in.Name != nil {
		if !nonEmpty(*in.Name, 200) {
			verr["name"] = "required"
		}
		p.Name = trim(*in.Name)
	}
	if in.Description != nil {
		p.Description = strPtr(*in.Description)
	}
	if in.MonthlyPrice != nil {
		if *in.MonthlyPrice < 0 {
			verr["monthly_price"] = "invalid"
		}
		p.MonthlyPrice = *in.MonthlyPrice
	}
	if in.DurationMonths != nil {
		if *in.DurationMonths <= 0 {
			verr["duration_months"] = "invalid"
		}
		p.DurationMonths = in.DurationMonths
	}
	if in.LessonDurationMin != nil {
		if *in.LessonDurationMin < 15 || *in.LessonDurationMin > 600 {
			verr["lesson_duration_min"] = "invalid"
		}
		p.LessonDurationMin = *in.LessonDurationMin
	}
	if in.IsActive != nil {
		p.IsActive = *in.IsActive
	}
	if len(verr) == 0 {
		return nil
	}
	return verr
}

func (s *Service) ListCourses(ctx context.Context, tenantID uuid.UUID) (out []dbq.Course, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		out, err = q.ListCourses(ctx)
		return err
	})
	return out, err
}

func (s *Service) CreateCourse(ctx context.Context, tenantID uuid.UUID, actor Actor, in CourseInput) (out dbq.Course, err error) {
	p := dbq.UpdateCourseParams{LessonDurationMin: 90, IsActive: true}
	verr := in.apply(&p)
	if in.Name == nil {
		if verr == nil {
			verr = ValidationError{}
		}
		verr["name"] = "required"
	}
	if verr != nil {
		return out, verr
	}
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		out, err = q.CreateCourse(ctx, dbq.CreateCourseParams{
			TenantID: tenantID, Name: p.Name, Description: p.Description, MonthlyPrice: p.MonthlyPrice,
			DurationMonths: p.DurationMonths, LessonDurationMin: p.LessonDurationMin,
		})
		if err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "create", "course", out.ID, in)
	})
	return out, err
}

func (s *Service) UpdateCourse(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, in CourseInput) (out dbq.Course, err error) {
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		c, err := q.GetCourse(ctx, id)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		p := dbq.UpdateCourseParams{
			ID: id, Name: c.Name, Description: c.Description, MonthlyPrice: c.MonthlyPrice,
			DurationMonths: c.DurationMonths, LessonDurationMin: c.LessonDurationMin, IsActive: c.IsActive,
		}
		if verr := in.apply(&p); verr != nil {
			return verr
		}
		if out, err = q.UpdateCourse(ctx, p); err != nil {
			return err
		}
		return record(ctx, tx, tenantID, actor, "update", "course", id, in)
	})
	return out, err
}

func nonEmpty(s string, max int) bool {
	s = trim(s)
	return s != "" && len([]rune(s)) <= max
}
