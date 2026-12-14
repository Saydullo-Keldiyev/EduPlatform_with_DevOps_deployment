// Package crm — lidlar, voronka, vazifalar va lid manbalari hisoboti (MVP moduli 1).
//
// Asosiy qoida: lid yo'qolmasligi kerak. Har bir yangi lid darhol voronkaning
// birinchi bosqichiga tushadi, navbatdagi sotuv menejeriga biriktiriladi va
// menejerga "qo'ng'iroq qiling" vazifasi yaratiladi. Takroriy murojaat yangi lid
// ochmaydi — mavjud lidga yozilib, menejerga yana vazifa beriladi.
package crm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
)

var (
	ErrNotFound  = errors.New("crm: topilmadi")
	ErrForbidden = errors.New("crm: ruxsat yo'q")
	// ErrLeadTaken — hovuzdagi lidni boshqa operator ulgurib oldi.
	ErrLeadTaken = errors.New("crm: lid allaqachon olingan")
)

// Lid taqsimlash usullari.
const (
	DistributionRoundRobin = "round_robin" // yangi lid navbatdagi operatorga
	DistributionPool       = "pool"        // umumiy hovuz: operator o'zi oladi
)

// ValidationError maydon -> xato kodi.
type ValidationError map[string]string

func (v ValidationError) Error() string {
	return fmt.Sprintf("crm: validatsiya: %v", map[string]string(v))
}

// DuplicateError qo'lda kiritilgan lid telefoni ochiq lidda allaqachon bor.
type DuplicateError struct{ LeadID uuid.UUID }

func (e *DuplicateError) Error() string { return "crm: ochiq lid allaqachon bor: " + e.LeadID.String() }

// Actor — amalni bajaruvchi. UserID == uuid.Nil — tizim yoki ommaviy forma.
type Actor struct {
	UserID     uuid.UUID
	CanReadAll bool // leads.read_all: barcha lidlar va boshqalarga biriktirish
	CanReceive bool // leads.receive: biriktirilmagan (hovuzdagi) lidlarni ko'radi va oladi
	IP         string
}

// seesUnassigned: biriktirilmagan lidlarni ko'rish (hovuz).
func (a Actor) seesUnassigned() bool { return !a.CanReadAll && a.CanReceive }

func (a Actor) isSystem() bool { return a.UserID == uuid.Nil }

func (a Actor) nullID() uuid.NullUUID {
	return uuid.NullUUID{UUID: a.UserID, Valid: a.UserID != uuid.Nil}
}

// scope: faqat o'ziga biriktirilganlarni ko'radigan xodim uchun filtr.
func (a Actor) scope() uuid.NullUUID {
	if a.CanReadAll || a.isSystem() {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: a.UserID, Valid: true}
}

type Service struct {
	pool *pgxpool.Pool
	// FirstCallDelay — yangi lid biriktirilgach qo'ng'iroq vazifasining muddati.
	FirstCallDelay time.Duration
	now            func() time.Time
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, FirstCallDelay: 15 * time.Minute, now: time.Now}
}

// --- Voronka -------------------------------------------------------------------

type defaultStage struct {
	key, nameUZ, nameRU, kind, color string
	position                         int32
}

// Standart voronka (hujjat: Yangi -> Aloqa -> Sinov dars -> Shartnoma -> O'quvchi).
// 00002_crm.sql dagi ro'yxat bilan bir xil bo'lishi kerak.
var defaultStages = []defaultStage{
	{"new", "Yangi", "Новый", "open", "#3b82f6", 10},
	{"contacted", "Aloqa qilindi", "Связались", "open", "#8b5cf6", 20},
	{"trial", "Sinov dars", "Пробный урок", "open", "#f59e0b", 30},
	{"contract", "Shartnoma", "Договор", "open", "#06b6d4", 40},
	{"won", "O'quvchi bo'ldi", "Стал учеником", "won", "#22c55e", 50},
	{"lost", "Rad etildi", "Отказ", "lost", "#ef4444", 60},
}

// SeedTenant yangi markaz uchun standart voronkani yaratadi (onboarding tranzaksiyasida).
func SeedTenant(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, locale string) error {
	q := dbq.New(tx)
	for _, s := range defaultStages {
		name := s.nameUZ
		if locale == "ru" {
			name = s.nameRU
		}
		key := s.key
		if _, err := q.CreateStage(ctx, dbq.CreateStageParams{
			TenantID: tenantID, Key: &key, Name: name, Kind: s.kind, Position: s.position, Color: s.color,
		}); err != nil {
			return err
		}
	}
	return nil
}

type StageWithCount struct {
	dbq.PipelineStage
	LeadCount int32 `json:"lead_count"`
}

func (s *Service) Stages(ctx context.Context, tenantID uuid.UUID, actor Actor) ([]StageWithCount, error) {
	var out []StageWithCount
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		stages, err := q.ListStages(ctx)
		if err != nil {
			return err
		}
		counts, err := q.CountLeadsByStage(ctx, dbq.CountLeadsByStageParams{Assignee: actor.scope(), IncludeUnassigned: actor.seesUnassigned()})
		if err != nil {
			return err
		}
		byStage := map[uuid.UUID]int32{}
		for _, c := range counts {
			byStage[c.StageID] = c.Total
		}
		out = make([]StageWithCount, len(stages))
		for i, st := range stages {
			out[i] = StageWithCount{PipelineStage: st, LeadCount: byStage[st.ID]}
		}
		return nil
	})
	return out, err
}

// --- Lid yaratish --------------------------------------------------------------

type CreateResult struct {
	Lead    dbq.Lead
	Created bool // false — takroriy murojaat mavjud lidga qo'shildi
}

// CreateLead in.Normalize() dan o'tgan ma'lumot bilan chaqiriladi.
func (s *Service) CreateLead(ctx context.Context, tenantID uuid.UUID, actor Actor, in CreateLeadInput) (CreateResult, error) {
	var res CreateResult
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)

		// Dublikat: shu telefonli ochiq lid bor bo'lsa.
		existing, err := q.FindOpenLeadByPhone(ctx, in.Phone)
		switch {
		case err == nil:
			if !actor.isSystem() {
				return &DuplicateError{LeadID: existing.ID}
			}
			res.Lead = existing
			return s.repeatInquiry(ctx, q, tx, existing, in)
		case !db.IsNotFound(err):
			return err
		}

		stage, err := q.GetFirstOpenStage(ctx)
		if err != nil {
			return fmt.Errorf("voronkada ochiq bosqich yo'q: %w", err)
		}

		assignee, err := s.resolveAssignee(ctx, q, tenantID, actor, in.AssignedTo)
		if err != nil {
			return err
		}

		lead, err := q.CreateLead(ctx, dbq.CreateLeadParams{
			TenantID: tenantID, BranchID: nullUUID(in.BranchID), FullName: in.FullName, Phone: in.Phone,
			Email: strPtr(in.Email), Source: in.Source, SourceDetail: strPtr(in.SourceDetail), StageID: stage.ID,
			AssignedTo: assignee, CourseInterest: strPtr(in.CourseInterest), Comment: strPtr(in.Comment),
			CreatedBy: actor.nullID(),
		})
		if err != nil {
			return err
		}
		res.Lead, res.Created = lead, true

		if err := s.activity(ctx, q, lead, actor, "created", "", map[string]any{"source": in.Source, "source_detail": in.SourceDetail}); err != nil {
			return err
		}
		if assignee.Valid {
			if err := s.activity(ctx, q, lead, actor, "assigned", "", map[string]any{"to": assignee.UUID}); err != nil {
				return err
			}
			if assignee.UUID != actor.UserID {
				if err := s.firstCallTask(ctx, q, lead, assignee.UUID, actor); err != nil {
					return err
				}
			}
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			TenantID: tenantID, ActorID: actor.UserID, Action: "create", Entity: "lead", EntityID: lead.ID.String(),
			Data: map[string]any{"source": in.Source}, IP: actor.IP,
		}); err != nil {
			return err
		}
		return events.Publish(ctx, tx, tenantID, events.LeadCreated, lead.ID.String(), map[string]any{
			"lead_id": lead.ID, "source": lead.Source, "assigned_to": assignee, "stage_id": stage.ID,
		})
	})
	return res, err
}

// resolveAssignee kimga biriktirilishini aniqlaydi:
//   - read_all huquqli xodim aniq odamni tanlashi mumkin, tanlamasa — avtomatik;
//   - oddiy sotuv menejeri qo'lda kiritgan lid o'ziga biriktiriladi;
//   - forma/integratsiya (tizim) — avtomatik round-robin.
func (s *Service) resolveAssignee(ctx context.Context, q *dbq.Queries, tenantID uuid.UUID, actor Actor, requested *uuid.UUID) (uuid.NullUUID, error) {
	if requested != nil {
		if !actor.CanReadAll {
			return uuid.NullUUID{}, ErrForbidden
		}
		if err := checkCanWorkLeads(ctx, q, *requested); err != nil {
			return uuid.NullUUID{}, err
		}
		return uuid.NullUUID{UUID: *requested, Valid: true}, nil
	}
	if !actor.isSystem() && !actor.CanReadAll {
		return actor.nullID(), nil
	}
	mode, err := distribution(ctx, q, tenantID)
	if err != nil {
		return uuid.NullUUID{}, err
	}
	if mode == DistributionPool {
		return uuid.NullUUID{}, nil // hovuzga: operatorlar o'zlari oladi
	}
	return nextOperator(ctx, q)
}

// nextOperator navbatdagi operatorni tanlaydi (operator yo'q bo'lsa — biriktirilmaydi,
// lid rahbar va operatorlar ko'radigan umumiy ro'yxatda qoladi).
func nextOperator(ctx context.Context, q *dbq.Queries) (uuid.NullUUID, error) {
	if err := q.LockLeadAssignment(ctx); err != nil {
		return uuid.NullUUID{}, err
	}
	id, err := q.NextOperator(ctx)
	if db.IsNotFound(err) {
		return uuid.NullUUID{}, nil
	}
	if err != nil {
		return uuid.NullUUID{}, err
	}
	return uuid.NullUUID{UUID: id, Valid: true}, nil
}

func distribution(ctx context.Context, q *dbq.Queries, tenantID uuid.UUID) (string, error) {
	st, err := q.GetCrmSettings(ctx, tenantID)
	if db.IsNotFound(err) {
		return DistributionRoundRobin, nil
	}
	return st.Distribution, err
}

func checkCanWorkLeads(ctx context.Context, q *dbq.Queries, userID uuid.UUID) error {
	ok, err := q.UserHasPermission(ctx, dbq.UserHasPermissionParams{ID: userID, Permission: auth.PermLeadsWrite})
	if err != nil {
		return err
	}
	if !ok {
		return ValidationError{"assigned_to": "invalid"}
	}
	return nil
}

func (s *Service) repeatInquiry(ctx context.Context, q *dbq.Queries, tx pgx.Tx, lead dbq.Lead, in CreateLeadInput) error {
	if err := s.activity(ctx, q, lead, Actor{}, "repeat_inquiry", in.Comment, map[string]any{
		"source": in.Source, "source_detail": in.SourceDetail, "course_interest": in.CourseInterest,
	}); err != nil {
		return err
	}
	if lead.AssignedTo.Valid {
		if _, err := q.CreateTask(ctx, dbq.CreateTaskParams{
			TenantID: lead.TenantID, LeadID: uuid.NullUUID{UUID: lead.ID, Valid: true}, AssigneeID: lead.AssignedTo.UUID,
			Kind: "call", Title: "Qayta murojaat: " + lead.FullName, DueAt: s.now().Add(s.FirstCallDelay),
		}); err != nil {
			return err
		}
	}
	return events.Publish(ctx, tx, lead.TenantID, events.LeadRepeated, lead.ID.String(), map[string]any{
		"lead_id": lead.ID, "source": in.Source,
	})
}

func (s *Service) firstCallTask(ctx context.Context, q *dbq.Queries, lead dbq.Lead, assignee uuid.UUID, actor Actor) error {
	_, err := q.CreateTask(ctx, dbq.CreateTaskParams{
		TenantID: lead.TenantID, LeadID: uuid.NullUUID{UUID: lead.ID, Valid: true}, AssigneeID: assignee,
		Kind: "call", Title: "Yangi lid: " + lead.FullName + " — qo'ng'iroq qiling",
		DueAt: s.now().Add(s.FirstCallDelay), CreatedBy: actor.nullID(),
	})
	return err
}

// --- Lid bilan ishlash ---------------------------------------------------------

type LeadDetail struct {
	Lead       dbq.Lead                    `json:"lead"`
	Activities []dbq.ListLeadActivitiesRow `json:"activities"`
	Tasks      []dbq.ListTasksRow          `json:"tasks"`
}

// visible lidni oladi va xodim uni ko'ra olishini tekshiradi
// (ko'ra olmasa ErrNotFound — lid borligini ham oshkor qilmaymiz).
func visible(ctx context.Context, q *dbq.Queries, actor Actor, id uuid.UUID, forUpdate bool) (dbq.Lead, error) {
	var (
		l   dbq.Lead
		err error
	)
	if forUpdate {
		l, err = q.GetLeadForUpdate(ctx, id)
	} else {
		l, err = q.GetLead(ctx, id)
	}
	if db.IsNotFound(err) {
		return l, ErrNotFound
	}
	if err != nil {
		return l, err
	}
	if sc := actor.scope(); sc.Valid {
		mine := l.AssignedTo.Valid && l.AssignedTo.UUID == sc.UUID
		pooled := !l.AssignedTo.Valid && actor.seesUnassigned()
		if !mine && !pooled {
			return l, ErrNotFound
		}
	}
	return l, nil
}

func (s *Service) GetLead(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID) (LeadDetail, error) {
	var d LeadDetail
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		l, err := visible(ctx, q, actor, id, false)
		if err != nil {
			return err
		}
		d.Lead = l
		if d.Activities, err = q.ListLeadActivities(ctx, id); err != nil {
			return err
		}
		d.Tasks, err = q.ListTasks(ctx, dbq.ListTasksParams{LeadID: uuid.NullUUID{UUID: id, Valid: true}, Lim: 100})
		return err
	})
	return d, err
}

type ListFilter struct {
	StageID  *uuid.UUID
	Assignee *uuid.UUID
	Source   string
	Query    string
	Limit    int32
	Offset   int32
}

func (s *Service) ListLeads(ctx context.Context, tenantID uuid.UUID, actor Actor, f ListFilter) ([]dbq.ListLeadsRow, error) {
	assignee := actor.scope()
	if !assignee.Valid && f.Assignee != nil {
		assignee = uuid.NullUUID{UUID: *f.Assignee, Valid: true}
	}
	var rows []dbq.ListLeadsRow
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		var err error
		rows, err = dbq.New(tx).ListLeads(ctx, dbq.ListLeadsParams{
			Assignee: assignee, IncludeUnassigned: actor.seesUnassigned() && f.Assignee == nil,
			StageID: nullUUID(f.StageID), Source: strPtr(f.Source), Q: strPtr(f.Query),
			Lim: f.Limit, Off: f.Offset,
		})
		return err
	})
	return rows, err
}

func (s *Service) UpdateLead(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, in UpdateLeadInput) (dbq.Lead, error) {
	var out dbq.Lead
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		l, err := visible(ctx, q, actor, id, true)
		if err != nil {
			return err
		}
		p, changed := in.apply(l)
		if len(changed) == 0 {
			out = l
			return nil
		}
		if out, err = q.UpdateLead(ctx, p); err != nil {
			return err
		}
		return s.activity(ctx, q, out, actor, "updated", "", map[string]any{"fields": changed})
	})
	return out, err
}

func (s *Service) ChangeStage(ctx context.Context, tenantID uuid.UUID, actor Actor, id, stageID uuid.UUID, lostReason string) (dbq.Lead, error) {
	var out dbq.Lead
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		l, err := visible(ctx, q, actor, id, true)
		if err != nil {
			return err
		}
		stage, err := q.GetStage(ctx, stageID)
		if db.IsNotFound(err) || (err == nil && !stage.IsActive) {
			return ValidationError{"stage_id": "invalid"}
		}
		if err != nil {
			return err
		}
		out, err = s.moveStage(ctx, tx, l, stage, actor, lostReason)
		return err
	})
	return out, err
}

// ConvertTx lidni "o'quvchi bo'ldi" (won) bosqichiga o'tkazadi. O'quv jarayoni moduli
// o'quvchi yaratganda o'z tranzaksiyasi ichida chaqiradi. Lid allaqachon yopilgan
// (won) bo'lsa o'zgarishsiz qaytariladi.
func (s *Service) ConvertTx(ctx context.Context, tx pgx.Tx, actor Actor, leadID uuid.UUID) (dbq.Lead, error) {
	q := dbq.New(tx)
	l, err := visible(ctx, q, actor, leadID, true)
	if err != nil {
		return l, err
	}
	stage, err := q.GetWonStage(ctx)
	if err != nil {
		return l, fmt.Errorf("voronkada won bosqichi yo'q: %w", err)
	}
	return s.moveStage(ctx, tx, l, stage, actor, "")
}

func (s *Service) moveStage(ctx context.Context, tx pgx.Tx, l dbq.Lead, stage dbq.PipelineStage, actor Actor, lostReason string) (dbq.Lead, error) {
	if stage.ID == l.StageID {
		return l, nil
	}
	if stage.Kind == "lost" && lostReason == "" {
		return l, ValidationError{"lost_reason": "required"}
	}
	var reason *string
	if stage.Kind == "lost" {
		reason = &lostReason
	}
	q := dbq.New(tx)
	out, err := q.SetLeadStage(ctx, dbq.SetLeadStageParams{ID: l.ID, StageID: stage.ID, LostReason: reason, Won: stage.Kind == "won"})
	if err != nil {
		return l, err
	}
	if stage.Kind != "open" {
		if err := q.CancelOpenLeadTasks(ctx, uuid.NullUUID{UUID: l.ID, Valid: true}); err != nil {
			return out, err
		}
	}
	if err := q.MarkLeadFirstResponse(ctx, l.ID); err != nil {
		return out, err
	}
	if err := s.activity(ctx, q, out, actor, "stage_changed", lostReason, map[string]any{"from": l.StageID, "to": stage.ID}); err != nil {
		return out, err
	}
	var toKey string
	if stage.Key != nil {
		toKey = *stage.Key
	}
	return out, events.Publish(ctx, tx, l.TenantID, events.LeadStageChanged, l.ID.String(), map[string]any{
		"lead_id": l.ID, "from_stage_id": l.StageID, "to_stage_id": stage.ID, "to_stage_key": toKey, "kind": stage.Kind,
	})
}

// Assign lidni boshqa xodimga o'tkazadi (faqat read_all huquqli xodim).
func (s *Service) Assign(ctx context.Context, tenantID uuid.UUID, actor Actor, id, userID uuid.UUID) (dbq.Lead, error) {
	if !actor.CanReadAll {
		return dbq.Lead{}, ErrForbidden
	}
	var out dbq.Lead
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		l, err := visible(ctx, q, actor, id, true)
		if err != nil {
			return err
		}
		if l.AssignedTo.Valid && l.AssignedTo.UUID == userID {
			out = l
			return nil
		}
		if err := checkCanWorkLeads(ctx, q, userID); err != nil {
			return err
		}
		if out, err = q.AssignLead(ctx, dbq.AssignLeadParams{ID: id, AssignedTo: uuid.NullUUID{UUID: userID, Valid: true}}); err != nil {
			return err
		}
		if err := s.activity(ctx, q, out, actor, "assigned", "", map[string]any{"from": l.AssignedTo, "to": userID}); err != nil {
			return err
		}
		if userID != actor.UserID {
			if err := s.firstCallTask(ctx, q, out, userID, actor); err != nil {
				return err
			}
		}
		return events.Publish(ctx, tx, tenantID, events.LeadAssigned, id.String(), map[string]any{"lead_id": id, "to": userID})
	})
	return out, err
}

// AddNote izoh yoki qo'ng'iroq natijasini yozadi.
func (s *Service) AddNote(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, kind, body string) (dbq.LeadActivity, error) {
	var out dbq.LeadActivity
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		l, err := visible(ctx, q, actor, id, false)
		if err != nil {
			return err
		}
		if out, err = q.AddLeadActivity(ctx, dbq.AddLeadActivityParams{
			TenantID: tenantID, LeadID: l.ID, ActorID: actor.nullID(), Type: kind, Body: &body, Data: []byte("{}"),
		}); err != nil {
			return err
		}
		return q.MarkLeadFirstResponse(ctx, id)
	})
	return out, err
}

func (s *Service) activity(ctx context.Context, q *dbq.Queries, l dbq.Lead, actor Actor, typ, body string, data map[string]any) error {
	b, err := marshal(data)
	if err != nil {
		return err
	}
	_, err = q.AddLeadActivity(ctx, dbq.AddLeadActivityParams{
		TenantID: l.TenantID, LeadID: l.ID, ActorID: actor.nullID(), Type: typ, Body: strPtr(body), Data: b,
	})
	return err
}

// --- Vazifalar -----------------------------------------------------------------

type TaskFilter struct {
	Assignee *uuid.UUID
	Status   string
	LeadID   *uuid.UUID
	Limit    int32
	Offset   int32
}

func (s *Service) ListTasks(ctx context.Context, tenantID uuid.UUID, actor Actor, f TaskFilter) ([]dbq.ListTasksRow, error) {
	assignee := actor.scope()
	if !assignee.Valid && f.Assignee != nil {
		assignee = uuid.NullUUID{UUID: *f.Assignee, Valid: true}
	}
	var rows []dbq.ListTasksRow
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		var err error
		rows, err = dbq.New(tx).ListTasks(ctx, dbq.ListTasksParams{
			Assignee: assignee, Status: strPtr(f.Status), LeadID: nullUUID(f.LeadID), Lim: f.Limit, Off: f.Offset,
		})
		return err
	})
	return rows, err
}

func (s *Service) CreateTask(ctx context.Context, tenantID uuid.UUID, actor Actor, in CreateTaskInput) (dbq.Task, error) {
	assignee := actor.UserID
	if in.AssigneeID != nil && *in.AssigneeID != actor.UserID {
		if !actor.CanReadAll {
			return dbq.Task{}, ErrForbidden
		}
		assignee = *in.AssigneeID
	}
	var out dbq.Task
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if in.LeadID != nil {
			if _, err := visible(ctx, q, actor, *in.LeadID, false); err != nil {
				return err
			}
		}
		if assignee != actor.UserID {
			if err := checkCanWorkLeads(ctx, q, assignee); err != nil {
				return ValidationError{"assignee_id": "invalid"}
			}
		}
		var err error
		out, err = q.CreateTask(ctx, dbq.CreateTaskParams{
			TenantID: tenantID, LeadID: nullUUID(in.LeadID), AssigneeID: assignee, Kind: in.Kind,
			Title: in.Title, DueAt: in.DueAt, CreatedBy: actor.nullID(),
		})
		return err
	})
	return out, err
}

// SetTaskStatus vazifani bajarilgan yoki bekor qilingan deb belgilaydi.
// Lidga tegishli qo'ng'iroq bajarilsa — lidga birinchi javob qayd etiladi.
func (s *Service) SetTaskStatus(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID, status string) (dbq.Task, error) {
	var out dbq.Task
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		t, err := q.GetTask(ctx, id)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !actor.CanReadAll && t.AssigneeID != actor.UserID {
			return ErrNotFound
		}
		if out, err = q.SetTaskStatus(ctx, dbq.SetTaskStatusParams{ID: id, Status: status}); err != nil {
			return err
		}
		if status == "done" && t.LeadID.Valid {
			return q.MarkLeadFirstResponse(ctx, t.LeadID.UUID)
		}
		return nil
	})
	return out, err
}

// --- Hisobot -------------------------------------------------------------------

func (s *Service) SourceReport(ctx context.Context, tenantID uuid.UUID, from, to time.Time) ([]dbq.LeadSourceReportRow, error) {
	var rows []dbq.LeadSourceReportRow
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		var err error
		rows, err = dbq.New(tx).LeadSourceReport(ctx, dbq.LeadSourceReportParams{FromTs: from, ToTs: to})
		return err
	})
	return rows, err
}

// --- Taqsimlash ----------------------------------------------------------------

// Claim — operator hovuzdagi (biriktirilmagan) lidni o'ziga oladi. Ikki operator bir
// vaqtda bossa, faqat bittasi oladi, ikkinchisiga ErrLeadTaken.
func (s *Service) Claim(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID) (dbq.Lead, error) {
	if !actor.CanReceive {
		return dbq.Lead{}, ErrForbidden
	}
	var out dbq.Lead
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		l, err := q.ClaimLead(ctx, dbq.ClaimLeadParams{ID: id, AssignedTo: actor.nullID()})
		if db.IsNotFound(err) {
			if _, gerr := q.GetLead(ctx, id); db.IsNotFound(gerr) {
				return ErrNotFound
			}
			return ErrLeadTaken
		}
		if err != nil {
			return err
		}
		out = l
		if err := s.activity(ctx, q, l, actor, "assigned", "", map[string]any{"to": actor.UserID, "claimed": true}); err != nil {
			return err
		}
		return events.Publish(ctx, tx, tenantID, events.LeadAssigned, id.String(), map[string]any{"lead_id": id, "to": actor.UserID, "claimed": true})
	})
	return out, err
}

// ReassignFrom ishdan ketgan (faolsizlantirilgan) xodimning ochiq lidlarini qayta
// taqsimlaydi: navbat rejimida — boshqa operatorlarga, hovuz rejimida — hovuzga.
// Xodimni faolsizlantirgan tranzaksiya ichida, is_active=false qilinganidan KEYIN chaqiriladi.
func (s *Service) ReassignFrom(ctx context.Context, tx pgx.Tx, tenantID, userID uuid.UUID, actorID uuid.UUID) (int, error) {
	q := dbq.New(tx)
	leads, err := q.OpenLeadsOf(ctx, uuid.NullUUID{UUID: userID, Valid: true})
	if err != nil || len(leads) == 0 {
		return 0, err
	}
	mode, err := distribution(ctx, q, tenantID)
	if err != nil {
		return 0, err
	}
	actor := Actor{UserID: actorID}
	for _, l := range leads {
		if err := q.CancelOpenLeadTasks(ctx, uuid.NullUUID{UUID: l.ID, Valid: true}); err != nil {
			return 0, err
		}
		to := uuid.NullUUID{}
		if mode == DistributionRoundRobin {
			if to, err = nextOperator(ctx, q); err != nil {
				return 0, err
			}
		}
		if to.Valid {
			if l, err = q.AssignLead(ctx, dbq.AssignLeadParams{ID: l.ID, AssignedTo: to}); err != nil {
				return 0, err
			}
			if err := s.firstCallTask(ctx, q, l, to.UUID, actor); err != nil {
				return 0, err
			}
		} else if err := q.UnassignLead(ctx, l.ID); err != nil {
			return 0, err
		}
		if err := s.activity(ctx, q, l, actor, "assigned", "", map[string]any{"from": userID, "to": to, "reason": "user_deactivated"}); err != nil {
			return 0, err
		}
		if err := events.Publish(ctx, tx, tenantID, events.LeadAssigned, l.ID.String(), map[string]any{"lead_id": l.ID, "from": userID, "to": to}); err != nil {
			return 0, err
		}
	}
	return len(leads), nil
}

type Settings struct {
	Distribution string `json:"distribution"` // round_robin | pool
}

func (s *Service) Settings(ctx context.Context, tenantID uuid.UUID) (out Settings, err error) {
	err = db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		out.Distribution, err = distribution(ctx, dbq.New(tx), tenantID)
		return err
	})
	return out, err
}

func (s *Service) SetSettings(ctx context.Context, tenantID uuid.UUID, actor Actor, in Settings) (Settings, error) {
	if in.Distribution != DistributionRoundRobin && in.Distribution != DistributionPool {
		return in, ValidationError{"distribution": "invalid"}
	}
	err := db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		if _, err := dbq.New(tx).UpsertCrmSettings(ctx, dbq.UpsertCrmSettingsParams{TenantID: tenantID, Distribution: in.Distribution}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{TenantID: tenantID, ActorID: actor.UserID, Action: "update", Entity: "crm_settings", EntityID: tenantID.String(), Data: in, IP: actor.IP})
	})
	return in, err
}
