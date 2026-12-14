package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
	"eduplatform/internal/platform/subscription"
)

type ValidationError map[string]string

func (v ValidationError) Error() string {
	return fmt.Sprintf("automation: validatsiya: %v", map[string]string(v))
}

type Actor struct {
	UserID uuid.UUID
	IP     string
}

type Service struct {
	pool *pgxpool.Pool // edu_app — RLS ostida (worker'da ham)
	now  func() time.Time
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

func (s *Service) tx(ctx context.Context, tenantID uuid.UUID, fn func(tx pgx.Tx, q *dbq.Queries) error) error {
	return db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error { return fn(tx, dbq.New(tx)) })
}

// --- Sozlamalar ----------------------------------------------------------------

type RuleState struct {
	Key     string            `json:"key"`
	Enabled bool              `json:"enabled"`
	Params  Params            `json:"params"`
	Limits  map[string][2]int `json:"limits"`
}

type Settings struct {
	WorkDays  []int16     `json:"work_days"`
	WorkStart string      `json:"work_start"`
	WorkEnd   string      `json:"work_end"`
	Rules     []RuleState `json:"rules"`
}

type SettingsInput struct {
	WorkDays  []int16 `json:"work_days"`
	WorkStart string  `json:"work_start"`
	WorkEnd   string  `json:"work_end"`
	Rules     []struct {
		Key     string `json:"key"`
		Enabled bool   `json:"enabled"`
		Params  Params `json:"params"`
	} `json:"rules"`
}

func clockMin(t pgtype.Time) int { return int(t.Microseconds / 6e7) }

func fmtClock(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

func parseClock(s string) (pgtype.Time, bool) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return pgtype.Time{}, false
	}
	return pgtype.Time{Microseconds: int64(t.Hour()*3600+t.Minute()*60) * 1e6, Valid: true}, true
}

type loaded struct {
	wh       WorkHours
	days     []int16
	rules    map[string]RuleState
	settings Settings
}

func load(ctx context.Context, q *dbq.Queries) (loaded, error) {
	out := loaded{wh: DefaultWorkHours(), days: []int16{1, 2, 3, 4, 5, 6}, rules: map[string]RuleState{}}
	st, err := q.GetAutomationSettings(ctx)
	switch {
	case err == nil:
		out.days = st.WorkDays
		out.wh = WorkHours{Days: map[time.Weekday]bool{}, StartMin: clockMin(st.WorkStart), EndMin: clockMin(st.WorkEnd)}
		for _, d := range st.WorkDays {
			out.wh.Days[time.Weekday(d%7)] = true // ISO 7 (yakshanba) -> time.Sunday (0)
		}
	case !db.IsNotFound(err):
		return out, err
	}
	saved, err := q.ListAutomationRules(ctx)
	if err != nil {
		return out, err
	}
	byKey := map[string]dbq.AutomationRule{}
	for _, r := range saved {
		byKey[r.Key] = r
	}
	out.settings = Settings{WorkDays: out.days, WorkStart: fmtClock(out.wh.StartMin), WorkEnd: fmtClock(out.wh.EndMin)}
	for _, def := range Rules {
		rs := RuleState{Key: def.Key, Enabled: true, Params: def.merge(nil), Limits: def.Limits}
		if r, ok := byKey[def.Key]; ok {
			rs.Enabled = r.Enabled
			rs.Params = def.merge(r.Params)
		}
		out.rules[def.Key] = rs
		out.settings.Rules = append(out.settings.Rules, rs)
	}
	return out, nil
}

func (s *Service) Settings(ctx context.Context, tenantID uuid.UUID) (out Settings, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		l, err := load(ctx, q)
		out = l.settings
		return err
	})
	return out, err
}

func (s *Service) SetSettings(ctx context.Context, tenantID uuid.UUID, actor Actor, in SettingsInput) (Settings, error) {
	verr := ValidationError{}
	start, ok1 := parseClock(in.WorkStart)
	end, ok2 := parseClock(in.WorkEnd)
	if !ok1 {
		verr["work_start"] = "invalid"
	}
	if !ok2 {
		verr["work_end"] = "invalid"
	}
	if ok1 && ok2 && end.Microseconds <= start.Microseconds {
		verr["work_end"] = "before_start"
	}
	days := []int16{}
	for _, d := range in.WorkDays {
		if d < 1 || d > 7 {
			verr["work_days"] = "invalid"
		} else if !slices.Contains(days, d) {
			days = append(days, d)
		}
	}
	slices.Sort(days)
	if len(days) == 0 {
		verr["work_days"] = "required"
	}
	type rule struct {
		key     string
		enabled bool
		params  Params
	}
	var rules []rule
	for i, r := range in.Rules {
		def, ok := ruleByKey(r.Key)
		if !ok {
			verr[fmt.Sprintf("rules.%d.key", i)] = "invalid"
			continue
		}
		p, field, ok := def.clean(r.Params)
		if !ok {
			verr[fmt.Sprintf("rules.%d.%s", i, field)] = "out_of_range"
			continue
		}
		rules = append(rules, rule{r.Key, r.Enabled, p})
	}
	if len(verr) > 0 {
		return Settings{}, verr
	}
	var out Settings
	err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		if _, err := q.UpsertAutomationSettings(ctx, dbq.UpsertAutomationSettingsParams{WorkDays: days, WorkStart: start, WorkEnd: end}); err != nil {
			return err
		}
		for _, r := range rules {
			raw, _ := json.Marshal(r.params)
			if err := q.UpsertAutomationRule(ctx, dbq.UpsertAutomationRuleParams{Key: r.key, Enabled: r.enabled, Params: raw}); err != nil {
				return err
			}
		}
		l, err := load(ctx, q)
		if err != nil {
			return err
		}
		out = l.settings
		return audit.Record(ctx, tx, audit.Entry{
			TenantID: tenantID, ActorID: actor.UserID, Action: "update", Entity: "automation_settings",
			EntityID: tenantID.String(), Data: out, IP: actor.IP,
		})
	})
	return out, err
}

// --- Qoidalarni bajarish -------------------------------------------------------

// Result — har qoida bo'yicha nechta holat ishlandi.
type Result map[string]int

// RunTenant bitta markaz uchun barcha yoqilgan qoidalarni bajaradi. Har qoida alohida
// tranzaksiyada: biri xato bersa, qolganlari ishlayveradi.
func (s *Service) RunTenant(ctx context.Context, tenantID uuid.UUID, tz string) (Result, error) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	now := s.now()
	var cfg loaded
	enabled := false
	if err := s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if enabled = subscription.Has(ctx, q, tenantID, subscription.FeatureAutomation); !enabled {
			return nil
		}
		var err error
		cfg, err = load(ctx, q)
		return err
	}); err != nil || !enabled {
		return Result{}, err // tarifda avtomatlashtirish yo'q
	}
	res := Result{}
	run := map[string]func(context.Context, pgx.Tx, *dbq.Queries, runCtx) (int, error){
		RuleLeadUnprocessed: s.leadUnprocessed,
		RuleTrialReminder:   s.trialReminder,
		RuleTrialFollowup:   s.trialFollowup,
		RuleAbsenceStreak:   s.absenceStreak,
		RuleOverdueTask:     s.overdueTask,
	}
	var errs []error
	for _, def := range Rules {
		rs := cfg.rules[def.Key]
		if !rs.Enabled {
			continue
		}
		rc := runCtx{tenantID: tenantID, tz: tz, loc: loc, now: now, wh: cfg.wh, p: rs.Params}
		err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
			n, err := run[def.Key](ctx, tx, q, rc)
			res[def.Key] = n
			return err
		})
		if err != nil {
			res[def.Key] = 0
			errs = append(errs, fmt.Errorf("%s: %w", def.Key, err))
		}
	}
	return res, errors.Join(errs...)
}

type runCtx struct {
	tenantID uuid.UUID
	tz       string
	loc      *time.Location
	now      time.Time
	wh       WorkHours
	p        Params
}

type staff struct {
	id     uuid.UUID
	locale string
}

// targets — birinchi bo'sh bo'lmagan rol bo'yicha xodimlar (masalan: sotuv boshlig'i, bo'lmasa — egasi).
func targets(ctx context.Context, q *dbq.Queries, roles ...string) ([]staff, error) {
	for _, r := range roles {
		us, err := q.UsersWithRole(ctx, r)
		if err != nil {
			return nil, err
		}
		if len(us) > 0 {
			out := make([]staff, len(us))
			for i, u := range us {
				out[i] = staff{u.ID, u.Locale}
			}
			return out, nil
		}
	}
	return nil, nil
}

func claim(ctx context.Context, q *dbq.Queries, rule, key string) (bool, error) {
	n, err := q.ClaimAutomationRun(ctx, dbq.ClaimAutomationRunParams{RuleKey: rule, DedupeKey: key})
	return n == 1, err
}

func nullID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

// notify — panel bildirishnomasi + Telegram'ga yuborish uchun event (aloqa moduli yuboradi).
func notify(ctx context.Context, tx pgx.Tx, q *dbq.Queries, tenantID, userID uuid.UUID, kind, title, body string, lead, student, task uuid.UUID) error {
	var b *string
	if body != "" {
		b = &body
	}
	n, err := q.InsertNotification(ctx, dbq.InsertNotificationParams{
		UserID: userID, Kind: kind, Title: title, Body: b,
		LeadID: nullID(lead), StudentID: nullID(student), TaskID: nullID(task),
	})
	if err != nil {
		return err
	}
	return events.Publish(ctx, tx, tenantID, events.NotificationCreated, strconv.FormatInt(n.ID, 10), map[string]any{
		"notification_id": n.ID, "user_id": userID, "kind": kind, "title": title, "body": body,
	})
}

// task — vazifa yaratadi va mas'ulga bildirishnoma yuboradi.
func task(ctx context.Context, tx pgx.Tx, q *dbq.Queries, rc runCtx, to staff, kind, title, body string, lead, student uuid.UUID) error {
	id, err := q.CreateAutoTask(ctx, dbq.CreateAutoTaskParams{
		LeadID: nullID(lead), StudentID: nullID(student), AssigneeID: to.id, Kind: kind, Title: title, DueAt: rc.now,
	})
	if err != nil {
		return err
	}
	return notify(ctx, tx, q, rc.tenantID, to.id, "task", title, body, lead, student, id)
}

func (s *Service) leadUnprocessed(ctx context.Context, tx pgx.Tx, q *dbq.Queries, rc runCtx) (int, error) {
	leads, err := q.UnprocessedLeads(ctx)
	if err != nil || len(leads) == 0 {
		return 0, err
	}
	heads, err := targets(ctx, q, "sales_head", "owner")
	if err != nil || len(heads) == 0 {
		return 0, err
	}
	n := 0
	for _, l := range leads {
		if WorkMinutes(l.CreatedAt, rc.now, rc.loc, rc.wh) < rc.p["minutes"] {
			continue
		}
		ok, err := claim(ctx, q, RuleLeadUnprocessed, l.ID.String())
		if err != nil {
			return n, err
		}
		if !ok {
			continue
		}
		for _, h := range heads {
			who := tr(h.locale, "unassigned")
			if l.AssigneeName != nil {
				who = *l.AssigneeName
			}
			if err := notify(ctx, tx, q, rc.tenantID, h.id, RuleLeadUnprocessed,
				tr(h.locale, "lead_unprocessed.title", rc.p["minutes"], l.FullName),
				tr(h.locale, "lead_unprocessed.body", l.Phone, who), l.ID, uuid.Nil, uuid.Nil); err != nil {
				return n, err
			}
		}
		n++
	}
	return n, nil
}

func dayStart(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

func (s *Service) trialReminder(ctx context.Context, tx pgx.Tx, q *dbq.Queries, rc runCtx) (int, error) {
	if rc.now.In(rc.loc).Hour() < rc.p["hour"] {
		return 0, nil
	}
	from := dayStart(rc.now, rc.loc).AddDate(0, 0, 1)
	to := from.AddDate(0, 0, 1)
	leads, err := q.TrialLeadsBetween(ctx, dbq.TrialLeadsBetweenParams{FromTs: &from, ToTs: &to})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, l := range leads {
		at := l.TrialAt.In(rc.loc)
		ok, err := claim(ctx, q, RuleTrialReminder, l.ID.String()+":"+strconv.FormatInt(at.Unix(), 10))
		if err != nil {
			return n, err
		}
		if !ok {
			continue
		}
		course := ""
		if l.CourseInterest != nil {
			course = *l.CourseInterest
		}
		if err := events.Publish(ctx, tx, rc.tenantID, events.LeadTrialReminder, l.ID.String(), map[string]any{
			"lead_id": l.ID, "name": l.FullName, "phone": l.Phone,
			"date": at.Format("02.01.2006"), "time": at.Format("15:04"), "course": course,
		}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (s *Service) trialFollowup(ctx context.Context, tx pgx.Tx, q *dbq.Queries, rc runCtx) (int, error) {
	to := rc.now.Add(-time.Duration(rc.p["hours"]) * time.Hour)
	from := to.AddDate(0, 0, -14)
	leads, err := q.TrialLeadsBetween(ctx, dbq.TrialLeadsBetweenParams{FromTs: &from, ToTs: &to})
	if err != nil || len(leads) == 0 {
		return 0, err
	}
	fallback, err := targets(ctx, q, "sales_head", "owner")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, l := range leads {
		var to staff
		if l.AssignedTo.Valid {
			if u, err := q.GetUser(ctx, l.AssignedTo.UUID); err == nil && u.IsActive {
				to = staff{u.ID, u.Locale}
			}
		}
		if to.id == uuid.Nil {
			if len(fallback) == 0 {
				continue
			}
			to = fallback[0]
		}
		at := l.TrialAt.In(rc.loc)
		ok, err := claim(ctx, q, RuleTrialFollowup, l.ID.String()+":"+strconv.FormatInt(at.Unix(), 10))
		if err != nil {
			return n, err
		}
		if !ok {
			continue
		}
		if err := task(ctx, tx, q, rc, to, "call", tr(to.locale, "trial_followup.title", l.FullName),
			tr(to.locale, "trial_followup.body", at.Format("02.01.2006 15:04")), l.ID, uuid.Nil); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (s *Service) absenceStreak(ctx context.Context, tx pgx.Tx, q *dbq.Queries, rc runCtx) (int, error) {
	rows, err := q.AbsenceStreaks(ctx, int32(rc.p["count"]))
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	admins, err := targets(ctx, q, "admin", "owner")
	if err != nil || len(admins) == 0 {
		return 0, err
	}
	n := 0
	for _, r := range rows {
		ok, err := claim(ctx, q, RuleAbsenceStreak, r.EnrollmentID.String()+":"+r.LastOk.String())
		if err != nil {
			return n, err
		}
		if !ok {
			continue
		}
		to := admins[0]
		if err := task(ctx, tx, q, rc, to, "follow_up",
			tr(to.locale, "absence_streak.title", r.StudentName, r.GroupName, rc.p["count"]),
			tr(to.locale, "absence_streak.body", r.LastAbsent.Format("02.01.2006")), uuid.Nil, r.StudentID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (s *Service) overdueTask(ctx context.Context, tx pgx.Tx, q *dbq.Queries, rc runCtx) (int, error) {
	dueBefore := civil.Today(rc.tz, rc.now).AddDays(-rc.p["days"]) // muddat 10-sana, 3 kun -> 13-sanada
	rows, err := q.OverdueInvoicesSince(ctx, dueBefore)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	staffs, err := targets(ctx, q, "admin", "cashier", "owner")
	if err != nil || len(staffs) == 0 {
		return 0, err
	}
	n := 0
	for _, r := range rows {
		ok, err := claim(ctx, q, RuleOverdueTask, r.ID.String())
		if err != nil {
			return n, err
		}
		if !ok {
			continue
		}
		to := staffs[0]
		if err := task(ctx, tx, q, rc, to, "call",
			tr(to.locale, "overdue_task.title", r.StudentName, r.GroupName, money(r.Amount-r.PaidAmount)),
			tr(to.locale, "overdue_task.body", r.DueDate.Format("02.01.2006"), r.Number), uuid.Nil, r.StudentID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// money — 1250000 -> "1 250 000".
func money(n int64) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 && s[i-1] != '-' {
			b.WriteByte(' ')
		}
		b.WriteRune(c)
	}
	return b.String()
}
