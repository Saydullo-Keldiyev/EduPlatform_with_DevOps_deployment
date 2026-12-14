package automation

// Integratsion test: tayyor qoidalar haqiqiy DB'da (RLS ostida) — lid ishlanmadi,
// sinov eslatmasi va qo'ng'iroq vazifasi, ketish xavfi, qarzdorlik, takrorlanmaslik
// va markazlar izolyatsiyasi. TEST_DATABASE_URL kerak.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/modules/tenancy"
	"eduplatform/internal/platform/db"
)

func TestWorkMinutes(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Tashkent")
	wh := DefaultWorkHours() // du-sh 09:00-19:00
	at := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, loc) }
	cases := []struct {
		name     string
		from, to time.Time
		want     int
	}{
		{"ish vaqti ichida", at(25, 10, 0), at(25, 10, 20), 20},
		{"kechasi tushdi, ertalab 09:15", at(24, 22, 0), at(25, 9, 15), 15},
		{"kechqurun 18:50 -> ertasi 09:10", at(25, 18, 50), at(26, 9, 10), 20},
		{"yakshanba hisobga olinmaydi", at(28, 18, 0), at(30, 9, 30), 90}, // sh 18-19 (60) + du 09-09:30 (30)
		{"teskari oraliq", at(25, 11, 0), at(25, 10, 0), 0},
	}
	for _, c := range cases {
		if got := WorkMinutes(c.from, c.to, loc, wh); got != c.want {
			t.Errorf("%s: %d, kutilgan %d", c.name, got, c.want)
		}
	}
}

type fx struct {
	t        *testing.T
	pool     *pgxpool.Pool
	svc      *Service
	tenantID uuid.UUID
	ownerID  uuid.UUID
	branchID uuid.UUID
	now      time.Time
	loc      *time.Location
}

func setup(t *testing.T, now time.Time) *fx {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL o'rnatilmagan")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	var in tenancy.OnboardInput
	in.Slug, in.Name = "a-"+hex.EncodeToString(b), "Avto Markaz"
	in.Owner.FullName, in.Owner.Phone, in.Owner.Password = "Egasi", "+998901000000", "test-parol-123"
	if errs := in.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	res, err := tenancy.NewService(pool).Onboard(ctx, in, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// invoices -> groups bog'lanishi kaskadsiz: avval hisob-fakturalar.
		_ = db.WithTenant(context.Background(), pool, res.Tenant.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), "DELETE FROM invoices")
			return err
		})
		if _, err := pool.Exec(context.Background(), "DELETE FROM tenants WHERE id = $1", res.Tenant.ID); err != nil {
			t.Errorf("sinov markazini o'chirish: %v", err)
		}
	})
	loc, _ := time.LoadLocation("Asia/Tashkent")
	f := &fx{t: t, pool: pool, svc: NewService(pool), tenantID: res.Tenant.ID, ownerID: res.OwnerID, now: now, loc: loc}
	f.svc.now = func() time.Time { return f.now }
	f.scan("SELECT id FROM branches LIMIT 1", &f.branchID)
	return f
}

func (f *fx) exec(sql string, args ...any) {
	f.t.Helper()
	if err := db.WithTenant(context.Background(), f.pool, f.tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	}); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func (f *fx) scan(sql string, dst ...any) {
	f.t.Helper()
	if err := db.WithTenant(context.Background(), f.pool, f.tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql).Scan(dst...)
	}); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func (f *fx) count(sql string) int {
	f.t.Helper()
	var n int
	f.scan(sql, &n)
	return n
}

// user — berilgan roldagi xodim.
func (f *fx) user(name, phone, role string) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	f.exec("INSERT INTO users (id, tenant_id, phone, full_name, password_hash) VALUES ($1, app_current_tenant(), $2, $3, 'x')", id, phone, name)
	f.exec("INSERT INTO user_roles (tenant_id, user_id, role_id) SELECT app_current_tenant(), $1, id FROM roles WHERE key = $2", id, role)
	return id
}

func (f *fx) lead(name string, created time.Time, assignee *uuid.UUID, trial *time.Time) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	f.exec(`INSERT INTO leads (id, tenant_id, full_name, phone, source, stage_id, assigned_to, trial_at, created_at)
	        SELECT $1, app_current_tenant(), $2, '+998935550000', 'web_form', id, $3, $4, $5 FROM pipeline_stages WHERE key = 'new'`,
		id, name, assignee, trial, created)
	return id
}

func (f *fx) run() Result {
	f.t.Helper()
	res, err := f.svc.RunTenant(context.Background(), f.tenantID, "Asia/Tashkent")
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

func TestRules(t *testing.T) {
	ctx := context.Background()
	loc, _ := time.LoadLocation("Asia/Tashkent")
	y, m, d := time.Now().In(loc).Date()
	now := time.Date(y, m, d, 19, 0, 0, 0, loc) // bugun 19:00 (mahalliy)
	f := setup(t, now)

	// Ish vaqti — har kuni 09:00-21:00, qolgani standart.
	in := SettingsInput{WorkDays: []int16{1, 2, 3, 4, 5, 6, 7}, WorkStart: "09:00", WorkEnd: "21:00"}
	if _, err := f.svc.SetSettings(ctx, f.tenantID, Actor{UserID: f.ownerID}, in); err != nil {
		t.Fatal(err)
	}
	head := f.user("Sotuv Boshlig'i", "+998901000001", "sales_head")
	oper := f.user("Operator", "+998901000002", "operator")
	admin := f.user("Administrator", "+998901000003", "admin")

	// 1) Lid ishlanmadi: 40 daqiqa — ogohlantirish; 10 daqiqa — hali emas; javob berilgan — yo'q.
	late := f.lead("Kech Lid", now.Add(-40*time.Minute), &oper, nil)
	f.lead("Yangi Lid", now.Add(-10*time.Minute), &oper, nil)
	done := f.lead("Javob Berilgan", now.Add(-2*time.Hour), &oper, nil)
	f.exec("UPDATE leads SET first_response_at = now() WHERE id = $1", done)

	// 2) Sinov: ertaga 10:00 — eslatma (19:00 >= 18:00); 25 soat oldin bo'lgan — qo'ng'iroq vazifasi.
	tomorrow := time.Date(y, m, d, 10, 0, 0, 0, loc).AddDate(0, 0, 1)
	trialLead := f.lead("Sinov Ertaga", now.Add(-48*time.Hour), &oper, &tomorrow)
	f.exec("UPDATE leads SET first_response_at = now() WHERE id = $1", trialLead)
	past := now.Add(-25 * time.Hour)
	followLead := f.lead("Sinov O'tdi", now.Add(-72*time.Hour), &oper, &past)
	f.exec("UPDATE leads SET first_response_at = now() WHERE id = $1", followLead)

	// 3) Ketma-ket 3 dars qoldirgan o'quvchi.
	var course, group, student uuid.UUID
	f.scan("INSERT INTO courses (tenant_id, name, monthly_price) VALUES (app_current_tenant(), 'Kurs', 500000) RETURNING id", &course)
	f.exec("INSERT INTO groups (tenant_id, branch_id, course_id, name, status, start_date) VALUES (app_current_tenant(), $1, $2, 'G-1', 'active', current_date - 60)", f.branchID, course)
	f.scan("SELECT id FROM groups WHERE name = 'G-1'", &group)
	f.scan("INSERT INTO students (tenant_id, full_name, parent_phone) VALUES (app_current_tenant(), 'Ali Valiyev', '+998901112233') RETURNING id", &student)
	var enrollment uuid.UUID
	f.scan("SELECT gen_random_uuid()", &enrollment)
	f.exec("INSERT INTO enrollments (id, tenant_id, group_id, student_id, joined_at) VALUES ($1, app_current_tenant(), $2, $3, current_date - 60)", enrollment, group, student)
	mark := func(daysAgo int, status string) {
		var lesson uuid.UUID
		f.scan("SELECT gen_random_uuid()", &lesson)
		f.exec(`INSERT INTO lessons (id, tenant_id, group_id, lesson_date, start_time, end_time)
		        VALUES ($1, app_current_tenant(), $2, current_date - $3::int, '09:00', '10:30')`, lesson, group, daysAgo)
		f.exec("INSERT INTO attendance (tenant_id, lesson_id, student_id, status) VALUES (app_current_tenant(), $1, $2, $3)", lesson, student, status)
	}
	mark(20, "present")
	mark(18, "absent")
	mark(16, "absent")
	mark(14, "absent")

	// 4) Qarz: muddati 4 kun oldin o'tgan, to'lanmagan.
	f.exec(`INSERT INTO invoices (tenant_id, student_id, enrollment_id, group_id, period, kind, lessons_total, lessons_billed,
	                              base_amount, amount, issued_on, due_date)
	        VALUES (app_current_tenant(), $1, $2, $3, date_trunc('month', current_date)::date, 'monthly', 12, 12,
	                500000, 500000, $4::date - 9, $4::date - 4)`, student, enrollment, group, now.In(loc).Format(time.DateOnly))

	res := f.run()
	want := Result{RuleLeadUnprocessed: 1, RuleTrialReminder: 1, RuleTrialFollowup: 1, RuleAbsenceStreak: 1, RuleOverdueTask: 1}
	for k, v := range want {
		if res[k] != v {
			t.Errorf("%s: %d, kutilgan %d (hammasi: %v)", k, res[k], v, res)
		}
	}

	// Kim nima oldi.
	if n := f.count("SELECT count(*) FROM notifications WHERE kind = 'lead_unprocessed' AND user_id = '" + head.String() + "' AND lead_id = '" + late.String() + "'"); n != 1 {
		t.Errorf("rahbarga ogohlantirish: %d", n)
	}
	if n := f.count("SELECT count(*) FROM tasks WHERE kind = 'call' AND assignee_id = '" + oper.String() + "' AND lead_id = '" + followLead.String() + "'"); n != 1 {
		t.Errorf("operatorga sinovdan keyingi qo'ng'iroq: %d", n)
	}
	if n := f.count("SELECT count(*) FROM tasks WHERE kind = 'follow_up' AND assignee_id = '" + admin.String() + "' AND student_id = '" + student.String() + "'"); n != 1 {
		t.Errorf("administratorga ketish xavfi: %d", n)
	}
	if n := f.count("SELECT count(*) FROM tasks WHERE kind = 'call' AND assignee_id = '" + admin.String() + "' AND student_id = '" + student.String() + "'"); n != 1 {
		t.Errorf("administratorga qarzdorlik vazifasi: %d", n)
	}
	if n := f.count("SELECT count(*) FROM outbox WHERE event_type = 'lead.trial_reminder' AND aggregate_id = '" + trialLead.String() + "'"); n != 1 {
		t.Errorf("sinov eslatmasi eventi: %d", n)
	}
	// Har bildirishnoma Telegram uchun event chiqaradi.
	if n, e := f.count("SELECT count(*) FROM notifications"), f.count("SELECT count(*) FROM outbox WHERE event_type = 'notification.created'"); n != e || n != 4 {
		t.Errorf("bildirishnomalar %d, eventlar %d (kutilgan 4)", n, e)
	}

	// Takroran ishga tushirish — hech narsa qayta chiqmaydi.
	if res := f.run(); len(nonzero(res)) != 0 {
		t.Errorf("takroriy ishga tushirish: %v", res)
	}

	// 4-qoldirish — o'sha ketma-ketlik, yangi vazifa yo'q; "keldi"dan keyin yana 3 ta — yangi vazifa.
	mark(12, "absent")
	if res := f.run(); res[RuleAbsenceStreak] != 0 {
		t.Errorf("davom etayotgan ketma-ketlik qayta ishladi: %v", res)
	}
	mark(10, "present")
	mark(8, "absent")
	mark(6, "absent")
	mark(4, "absent")
	if res := f.run(); res[RuleAbsenceStreak] != 1 {
		t.Errorf("yangi ketma-ketlik: %v", res)
	}

	// Qoidani o'chirish: yangi ishlanmagan lid ogohlantirilmaydi.
	in.Rules = append(in.Rules, struct {
		Key     string `json:"key"`
		Enabled bool   `json:"enabled"`
		Params  Params `json:"params"`
	}{Key: RuleLeadUnprocessed, Enabled: false, Params: Params{"minutes": 30}})
	st, err := f.svc.SetSettings(ctx, f.tenantID, Actor{UserID: f.ownerID}, in)
	if err != nil {
		t.Fatal(err)
	}
	if st.Rules[0].Enabled || st.Rules[0].Params["minutes"] != 30 {
		t.Errorf("sozlama saqlanmadi: %+v", st.Rules[0])
	}
	f.lead("O'chiq Qoida", now.Add(-3*time.Hour), &oper, nil)
	if res := f.run(); res[RuleLeadUnprocessed] != 0 {
		t.Errorf("o'chirilgan qoida ishladi: %v", res)
	}

	// Validatsiya.
	bad := SettingsInput{WorkDays: []int16{8}, WorkStart: "19:00", WorkEnd: "09:00"}
	bad.Rules = in.Rules[:0]
	bad.Rules = append(bad.Rules, in.Rules...)
	bad.Rules[0].Params = Params{"minutes": 1}
	if _, err := f.svc.SetSettings(ctx, f.tenantID, Actor{UserID: f.ownerID}, bad); err == nil {
		t.Error("noto'g'ri sozlama qabul qilindi")
	} else if v, ok := err.(ValidationError); !ok || v["work_days"] == "" || v["work_end"] == "" || v["rules.0.minutes"] == "" {
		t.Errorf("validatsiya xatolari: %v", err)
	}

	// Bildirishnomalar: faqat o'ziniki, o'qildi belgisi.
	nl, err := f.svc.Notifications(ctx, f.tenantID, head, false, 50)
	if err != nil || nl.Unread != 1 || len(nl.Items) != 1 {
		t.Fatalf("rahbar bildirishnomalari: %+v %v", nl, err)
	}
	if err := f.svc.MarkRead(ctx, f.tenantID, head, nil); err != nil {
		t.Fatal(err)
	}
	if nl, _ := f.svc.Notifications(ctx, f.tenantID, head, true, 50); nl.Unread != 0 || len(nl.Items) != 0 {
		t.Errorf("o'qilgandan keyin: %+v", nl)
	}
	if nl, _ := f.svc.Notifications(ctx, f.tenantID, oper, false, 50); len(nl.Items) != 1 {
		t.Errorf("operatorda faqat o'z vazifasi bildirishnomasi bo'lishi kerak: %d", len(nl.Items))
	}

	// Izolyatsiya: boshqa markaz bu markazning lid/o'quvchisini ko'rmaydi va hech narsa olmaydi.
	other := setup(t, now)
	if res := other.run(); len(nonzero(res)) != 0 {
		t.Errorf("boshqa markazda qoida ishladi: %v", res)
	}
	if n := other.count("SELECT count(*) FROM notifications"); n != 0 {
		t.Errorf("boshqa markazda bildirishnoma: %d", n)
	}
}

func nonzero(r Result) Result {
	out := Result{}
	for k, v := range r {
		if v != 0 {
			out[k] = v
		}
	}
	return out
}
