package academic

// Integratsion testlar (TEST_DATABASE_URL kerak, aks holda o'tkazib yuboriladi).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/modules/crm"
	"eduplatform/internal/modules/tenancy"
	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
)

const tz = "Asia/Tashkent"

type fx struct {
	svc      *Service
	crm      *crm.Service
	tenantID uuid.UUID
	owner    Actor
	teachers []Actor
}

func setup(t *testing.T) fx {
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
	in.Slug, in.Name = "a-"+hex.EncodeToString(b), "Academic test"
	in.Owner.FullName, in.Owner.Phone, in.Owner.Password = "Egasi", "+998901000000", "test-parol-123"
	if errs := in.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	res, err := tenancy.NewService(pool).Onboard(ctx, in, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM tenants WHERE id = $1", res.Tenant.ID) })

	crmSvc := crm.NewService(pool)
	f := fx{svc: NewService(pool, crmSvc), crm: crmSvc, tenantID: res.Tenant.ID,
		owner: Actor{UserID: res.OwnerID, CanReadAll: true, CanReadAllLeads: true}}
	// "Bugun" — 2026-11-17 (seshanba), testlar sanaga bog'liq bo'lmasin.
	f.svc.now = func() time.Time { return time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC) }

	err = db.WithTenant(ctx, pool, f.tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		role, err := q.GetRoleByKey(ctx, "teacher")
		if err != nil {
			return err
		}
		for i := range 2 {
			u, err := q.CreateUser(ctx, dbq.CreateUserParams{
				TenantID: f.tenantID, Phone: "+99890300000" + string(rune('1'+i)), FullName: "O'qituvchi", PasswordHash: "x", Locale: "uz",
			})
			if err != nil {
				return err
			}
			if err := q.AssignUserRole(ctx, dbq.AssignUserRoleParams{TenantID: f.tenantID, UserID: u.ID, RoleID: role.ID}); err != nil {
				return err
			}
			f.teachers = append(f.teachers, Actor{UserID: u.ID})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func d(s string) Date     { v, _ := civil.Parse(s); return v }
func dp(s string) *Date   { v := d(s); return &v }
func sp(s string) *string { return &s }
func i32(v int32) *int32  { return &v }

// must(f.svc.X(...))(t) — xato bo'lsa testni to'xtatadi.
func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func TestAcademicFlow(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	t1, t2 := f.teachers[0], f.teachers[1]

	room1 := must(f.svc.CreateRoom(ctx, f.tenantID, f.owner, RoomInput{Name: sp("101-xona"), Capacity: i32(12)}))(t)
	room2 := must(f.svc.CreateRoom(ctx, f.tenantID, f.owner, RoomInput{Name: sp("102-xona")}))(t)
	price := int64(500_000)
	course := must(f.svc.CreateCourse(ctx, f.tenantID, f.owner, CourseInput{Name: sp("IELTS"), MonthlyPrice: &price}))(t)

	ga := must(f.svc.CreateGroup(ctx, f.tenantID, f.owner, GroupInput{
		CourseID: &course.ID, TeacherID: &t1.UserID, RoomID: &room1.ID, Name: sp("IELTS-1"),
		StartDate: dp("2026-11-02"), Status: sp("active"),
		Schedule: []SlotInput{{1, "14:00", "15:30", nil}, {3, "14:00", "15:30", nil}, {5, "14:00", "15:30", nil}},
	}))(t)
	if ga.EffectivePrice != price || len(ga.Schedule) != 3 {
		t.Fatalf("guruh: narx %d, jadval %d", ga.EffectivePrice, len(ga.Schedule))
	}

	t.Run("jadval to'qnashuvi: xona va o'qituvchi", func(t *testing.T) {
		_, err := f.svc.CreateGroup(ctx, f.tenantID, f.owner, GroupInput{
			CourseID: &course.ID, TeacherID: &t2.UserID, RoomID: &room1.ID, Name: sp("X1"), StartDate: dp("2026-11-02"),
			Schedule: []SlotInput{{1, "15:00", "16:30", nil}},
		})
		var ce *ConflictError
		if !errors.As(err, &ce) || !ce.Items[0].Room || ce.Items[0].Teacher {
			t.Fatalf("xona to'qnashuvi kutilgan: %v", err)
		}
		_, err = f.svc.CreateGroup(ctx, f.tenantID, f.owner, GroupInput{
			CourseID: &course.ID, TeacherID: &t1.UserID, RoomID: &room2.ID, Name: sp("X2"), StartDate: dp("2026-11-02"),
			Schedule: []SlotInput{{3, "13:00", "14:30", nil}},
		})
		if !errors.As(err, &ce) || !ce.Items[0].Teacher || ce.Items[0].Room {
			t.Fatalf("o'qituvchi to'qnashuvi kutilgan: %v", err)
		}
		// Guruh boshlanishidan oldin tugaydigan guruh to'qnashmaydi.
		must(f.svc.CreateGroup(ctx, f.tenantID, f.owner, GroupInput{
			CourseID: &course.ID, TeacherID: &t1.UserID, RoomID: &room1.ID, Name: sp("Eski"),
			StartDate: dp("2026-09-01"), EndDate: dp("2026-10-31"), Schedule: []SlotInput{{1, "14:00", "15:30", nil}},
		}))(t)
		// Ichki ustma-ustlik.
		_, err = f.svc.CreateGroup(ctx, f.tenantID, f.owner, GroupInput{
			CourseID: &course.ID, Name: sp("X3"), StartDate: dp("2026-11-02"),
			Schedule: []SlotInput{{2, "10:00", "11:30", nil}, {2, "11:00", "12:00", nil}},
		})
		var verr ValidationError
		if !errors.As(err, &verr) || verr["schedule[1]"] != "overlaps" {
			t.Fatalf("ichki ustma-ustlik: %v", err)
		}
	})

	// Darsga tegib turgan (15:30 da boshlanadigan) guruh — to'qnashuv emas.
	gb := must(f.svc.CreateGroup(ctx, f.tenantID, f.owner, GroupInput{
		CourseID: &course.ID, TeacherID: &t2.UserID, RoomID: &room1.ID, Name: sp("IELTS-2"), StartDate: dp("2026-11-02"),
		Status: sp("active"), Schedule: []SlotInput{{1, "15:30", "17:00", nil}, {5, "15:30", "17:00", nil}},
	}))(t)

	t.Run("o'qituvchi faqat o'z guruhini ko'radi", func(t *testing.T) {
		gs := must(f.svc.ListGroups(ctx, f.tenantID, t1, GroupFilter{Limit: 50}))(t)
		if len(gs) != 2 { // IELTS-1 va Eski
			t.Fatalf("t1 guruhlari: %d", len(gs))
		}
		if _, err := f.svc.GetGroup(ctx, f.tenantID, t1, gb.ID, false); !errors.Is(err, ErrNotFound) {
			t.Fatalf("boshqa o'qituvchi guruhi yashirin bo'lishi kerak: %v", err)
		}
	})

	// Lid -> o'quvchi -> guruh.
	lead := crm.CreateLeadInput{FullName: "Aziz Karimov", Phone: "93 555 66 77", Source: "web_form"}
	if verr := lead.Normalize(); verr != nil {
		t.Fatal(verr)
	}
	lr := must(f.crm.CreateLead(ctx, f.tenantID, crm.Actor{}, lead))(t)
	s1 := must(f.svc.CreateStudent(ctx, f.tenantID, tz, f.owner, StudentInput{
		LeadID: &lr.Lead.ID, GroupID: &ga.ID, JoinedAt: dp("2026-11-02"), ParentPhone: sp("90 777 88 99"),
	}))(t)

	t.Run("liddan o'quvchi: ma'lumot ko'chdi, lid yopildi", func(t *testing.T) {
		if s1.FullName != "Aziz Karimov" || s1.Phone == nil || *s1.Phone != "+998935556677" || len(s1.Enrollments) != 1 {
			t.Fatalf("o'quvchi: %+v", s1)
		}
		ld := must(f.crm.GetLead(ctx, f.tenantID, crm.Actor{UserID: f.owner.UserID, CanReadAll: true}, lr.Lead.ID))(t)
		if ld.Lead.ConvertedAt == nil {
			t.Fatal("lid won bosqichiga o'tmadi")
		}
		_, err := f.svc.CreateStudent(ctx, f.tenantID, tz, f.owner, StudentInput{LeadID: &lr.Lead.ID})
		var se *StateError
		if !errors.As(err, &se) || se.Code != "lead_already_student" {
			t.Fatalf("takroriy o'tkazish: %v", err)
		}
	})

	s2 := must(f.svc.CreateStudent(ctx, f.tenantID, tz, f.owner, StudentInput{
		FullName: sp("Malika"), ParentPhone: sp("+998 90 111 22 33"),
	}))(t)
	e2 := must(f.svc.Enroll(ctx, f.tenantID, tz, f.owner, ga.ID, EnrollInput{StudentID: s2.ID, JoinedAt: dp("2026-11-02")}))(t)

	t.Run("a'zolik qoidalari", func(t *testing.T) {
		_, err := f.svc.Enroll(ctx, f.tenantID, tz, f.owner, ga.ID, EnrollInput{StudentID: s2.ID})
		var se *StateError
		if !errors.As(err, &se) || se.Code != "already_enrolled" {
			t.Fatalf("takroriy yozish: %v", err)
		}
		must(f.svc.UpdateGroup(ctx, f.tenantID, f.owner, ga.ID, GroupInput{Capacity: i32(2)}))(t)
		s3 := must(f.svc.CreateStudent(ctx, f.tenantID, tz, f.owner, StudentInput{FullName: sp("Bobur"), Phone: sp("901234567")}))(t)
		if _, err := f.svc.Enroll(ctx, f.tenantID, tz, f.owner, ga.ID, EnrollInput{StudentID: s3.ID}); !errors.As(err, &se) || se.Code != "group_full" {
			t.Fatalf("to'lgan guruh: %v", err)
		}
		if _, err := f.svc.CreateStudent(ctx, f.tenantID, tz, f.owner, StudentInput{FullName: sp("Telefonsiz")}); err == nil {
			t.Fatal("telefonsiz o'quvchi rad etilishi kerak")
		}
	})

	t.Run("davomat va ota-onaga xabar eventi", func(t *testing.T) {
		in := MarkInput{Topic: "Listening"}
		in.Items = append(in.Items,
			struct {
				StudentID uuid.UUID `json:"student_id"`
				Status    string    `json:"status"`
				Score     *int16    `json:"score"`
				Comment   string    `json:"comment"`
			}{StudentID: s1.ID, Status: "present", Score: func() *int16 { v := int16(90); return &v }()},
			struct {
				StudentID uuid.UUID `json:"student_id"`
				Status    string    `json:"status"`
				Score     *int16    `json:"score"`
				Comment   string    `json:"comment"`
			}{StudentID: s2.ID, Status: "absent"},
		)
		sh := must(f.svc.MarkAttendance(ctx, f.tenantID, tz, t1, ga.ID, d("2026-11-09"), in))(t)
		if sh.Lesson == nil || sh.StartTime != "14:00" || sh.EndTime != "15:30" || len(sh.Items) != 2 {
			t.Fatalf("varaq: %+v", sh)
		}
		// Qayta yuborish — yangi absent eventi chiqmaydi.
		must(f.svc.MarkAttendance(ctx, f.tenantID, tz, t1, ga.ID, d("2026-11-09"), in))(t)
		if n := countEvents(t, f, "attendance.absent"); n != 1 {
			t.Fatalf("attendance.absent eventlari: %d, 1 kutilgan", n)
		}
		if _, err := f.svc.MarkAttendance(ctx, f.tenantID, tz, t2, ga.ID, d("2026-11-09"), in); !errors.Is(err, ErrNotFound) {
			t.Fatalf("boshqa o'qituvchi belgilay olmasligi kerak: %v", err)
		}
		var verr ValidationError
		if _, err := f.svc.MarkAttendance(ctx, f.tenantID, tz, t1, ga.ID, d("2026-11-20"), in); !errors.As(err, &verr) || verr["date"] != "future" {
			t.Fatalf("kelajak sana: %v", err)
		}
		if _, err := f.svc.MarkAttendance(ctx, f.tenantID, tz, t1, ga.ID, d("2026-11-10"), in); !errors.As(err, &verr) || verr["start_time"] != "required" {
			t.Fatalf("jadvalda yo'q kun: %v", err)
		}
		hist := must(f.svc.StudentAttendance(ctx, f.tenantID, t1, s1.ID, d("2026-11-01"), d("2026-12-01")))(t)
		if len(hist) != 1 || hist[0].Score == nil || *hist[0].Score != 90 {
			t.Fatalf("o'quvchi tarixi: %+v", hist)
		}
	})

	t.Run("muzlatish va ko'chirish davomat ro'yxatiga ta'sir qiladi", func(t *testing.T) {
		must(f.svc.Freeze(ctx, f.tenantID, f.owner, e2.ID, FreezeInput{From: d("2026-11-10"), Until: dp("2026-11-20")}))(t)
		roster := func(g uuid.UUID, day string) int {
			sh := must(f.svc.AttendanceSheet(ctx, f.tenantID, f.owner, g, d(day), ""))(t)
			return len(sh.Items)
		}
		if roster(ga.ID, "2026-11-09") != 2 || roster(ga.ID, "2026-11-11") != 1 {
			t.Fatal("muzlatilgan o'quvchi ro'yxatda qolmasligi kerak")
		}
		must(f.svc.Transfer(ctx, f.tenantID, f.owner, s1.Enrollments[0].ID, TransferInput{ToGroupID: gb.ID, Date: d("2026-11-12")}))(t)
		if roster(ga.ID, "2026-11-13") != 0 || roster(gb.ID, "2026-11-13") != 1 || roster(ga.ID, "2026-11-11") != 1 {
			t.Fatal("ko'chirish ro'yxatlarni noto'g'ri o'zgartirdi")
		}
		must(f.svc.Leave(ctx, f.tenantID, f.owner, e2.ID, LeaveInput{Date: d("2026-11-16"), Reason: "Narx qimmat"}))(t)
		var se *StateError
		if _, err := f.svc.Leave(ctx, f.tenantID, f.owner, e2.ID, LeaveInput{Date: d("2026-11-16")}); !errors.As(err, &se) || se.Code != "enrollment_closed" {
			t.Fatalf("yopilgan a'zolik: %v", err)
		}
	})

	t.Run("kalendar: jadval + o'tilgan darslar", func(t *testing.T) {
		cal := must(f.svc.Calendar(ctx, f.tenantID, f.owner, ga.ID, d("2026-11-02"), d("2026-11-17")))(t)
		if len(cal) != 7 { // 2,4,6,9,11,13,16 noyabr
			t.Fatalf("kalendar: %d ta dars", len(cal))
		}
		if cal[3].Status != "held" || cal[3].Present != 1 || cal[3].Absent != 1 || cal[0].Status != "planned" {
			t.Fatalf("kalendar holatlari: %+v", cal[3])
		}
	})

	t.Run("o'qituvchi faqat o'z o'quvchilarini ko'radi", func(t *testing.T) {
		st := must(f.svc.ListStudents(ctx, f.tenantID, t2, StudentFilter{Limit: 50}))(t)
		if len(st) != 1 || st[0].ID != s1.ID { // s1 IELTS-2 ga ko'chdi
			t.Fatalf("t2 o'quvchilari: %d", len(st))
		}
		if _, err := f.svc.GetStudent(ctx, f.tenantID, t2, s2.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("begona o'quvchi yashirin bo'lishi kerak: %v", err)
		}
	})
}

func countEvents(t *testing.T, f fx, typ string) int {
	t.Helper()
	var n int
	err := db.WithTenant(context.Background(), f.svc.pool, f.tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM outbox WHERE event_type = $1", typ).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}
