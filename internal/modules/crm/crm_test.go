package crm_test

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
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/modules/crm"
	"eduplatform/internal/modules/tenancy"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
)

type fixture struct {
	pool     *pgxpool.Pool
	svc      *crm.Service
	tenantID uuid.UUID
	ownerID  uuid.UUID
	sales    []uuid.UUID
}

func setup(t *testing.T, salesCount int) fixture {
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
	in.Slug, in.Name = "c-"+hex.EncodeToString(b), "CRM test"
	in.Owner.FullName, in.Owner.Phone, in.Owner.Password = "Egasi", "+998901000000", "test-parol-123"
	if errs := in.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	res, err := tenancy.NewService(pool).Onboard(ctx, in, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM tenants WHERE id = $1", res.Tenant.ID) })

	f := fixture{pool: pool, svc: crm.NewService(pool), tenantID: res.Tenant.ID, ownerID: res.OwnerID}
	err = db.WithTenant(ctx, pool, f.tenantID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		role, err := q.GetRoleByKey(ctx, "operator")
		if err != nil {
			return err
		}
		for i := range salesCount {
			u, err := q.CreateUser(ctx, dbq.CreateUserParams{
				TenantID: f.tenantID, Phone: "+99890200000" + string(rune('1'+i)), FullName: "Menejer", PasswordHash: "x", Locale: "uz",
			})
			if err != nil {
				return err
			}
			if err := q.AssignUserRole(ctx, dbq.AssignUserRoleParams{TenantID: f.tenantID, UserID: u.ID, RoleID: role.ID}); err != nil {
				return err
			}
			f.sales = append(f.sales, u.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func lead(name, phone, source string) crm.CreateLeadInput {
	in := crm.CreateLeadInput{FullName: name, Phone: phone, Source: source}
	if verr := in.Normalize(); verr != nil {
		panic(verr)
	}
	return in
}

var system = crm.Actor{} // forma / integratsiya

func (f fixture) owner() crm.Actor { return crm.Actor{UserID: f.ownerID, CanReadAll: true} }
func (f fixture) seller(i int) crm.Actor {
	return crm.Actor{UserID: f.sales[i]}
}

func stageByKey(t *testing.T, f fixture, key string) uuid.UUID {
	t.Helper()
	st, err := f.svc.Stages(context.Background(), f.tenantID, f.owner())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range st {
		if s.Key != nil && *s.Key == key {
			return s.ID
		}
	}
	t.Fatalf("bosqich %q topilmadi", key)
	return uuid.Nil
}

func TestLeadFlow(t *testing.T) {
	ctx := context.Background()
	f := setup(t, 2)

	// Formadan kelgan lidlar menejerlarga navbat bilan taqsimlanadi.
	r1, err := f.svc.CreateLead(ctx, f.tenantID, system, lead("Ali", "90 111 11 11", "web_form"))
	if err != nil {
		t.Fatal(err)
	}
	r2, err := f.svc.CreateLead(ctx, f.tenantID, system, lead("Vali", "90 222 22 22", "telegram"))
	if err != nil {
		t.Fatal(err)
	}
	a1, a2 := r1.Lead.AssignedTo, r2.Lead.AssignedTo
	if !a1.Valid || !a2.Valid || a1.UUID == a2.UUID {
		t.Fatalf("round-robin ishlamadi: %v, %v", a1, a2)
	}

	// Menejerga birinchi qo'ng'iroq vazifasi yaratiladi.
	d, err := f.svc.GetLead(ctx, f.tenantID, f.owner(), r1.Lead.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Tasks) != 1 || d.Tasks[0].Kind != "call" || d.Tasks[0].AssigneeID != a1.UUID {
		t.Fatalf("qo'ng'iroq vazifasi kutilgan: %+v", d.Tasks)
	}

	t.Run("takroriy murojaat yangi lid ochmaydi", func(t *testing.T) {
		r, err := f.svc.CreateLead(ctx, f.tenantID, system, lead("Ali (qayta)", "+998901111111", "instagram"))
		if err != nil {
			t.Fatal(err)
		}
		if r.Created || r.Lead.ID != r1.Lead.ID {
			t.Fatalf("mavjud lidga qo'shilishi kerak edi: created=%v", r.Created)
		}
		d, _ := f.svc.GetLead(ctx, f.tenantID, f.owner(), r1.Lead.ID)
		if d.Activities[0].Type != "repeat_inquiry" || len(d.Tasks) != 2 {
			t.Fatalf("repeat_inquiry va yangi vazifa kutilgan: %s, %d vazifa", d.Activities[0].Type, len(d.Tasks))
		}
	})

	t.Run("qo'lda kiritilgan dublikat rad etiladi", func(t *testing.T) {
		_, err := f.svc.CreateLead(ctx, f.tenantID, f.owner(), lead("Ali", "901111111", "manual"))
		var dup *crm.DuplicateError
		if !errors.As(err, &dup) || dup.LeadID != r1.Lead.ID {
			t.Fatalf("DuplicateError kutilgan: %v", err)
		}
	})

	// Qaysi menejer qaysi lidni olganini aniqlaymiz.
	mine, mineLead, otherLead := f.seller(0), r1.Lead.ID, r2.Lead.ID
	if a1.UUID != f.sales[0] {
		mine = f.seller(1)
	}

	t.Run("menejer faqat o'z lidlarini ko'radi", func(t *testing.T) {
		rows, err := f.svc.ListLeads(ctx, f.tenantID, mine, crm.ListFilter{Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].ID != mineLead {
			t.Fatalf("faqat o'z lidi kutilgan, %d ta", len(rows))
		}
		if _, err := f.svc.GetLead(ctx, f.tenantID, mine, otherLead); !errors.Is(err, crm.ErrNotFound) {
			t.Fatalf("boshqa menejer lidi yashirin bo'lishi kerak: %v", err)
		}
		if _, err := f.svc.Assign(ctx, f.tenantID, mine, mineLead, f.sales[0]); !errors.Is(err, crm.ErrForbidden) {
			t.Fatalf("oddiy menejer qayta biriktira olmasligi kerak: %v", err)
		}
		all, _ := f.svc.ListLeads(ctx, f.tenantID, f.owner(), crm.ListFilter{Limit: 50})
		if len(all) != 2 {
			t.Fatalf("egasi hammasini ko'rishi kerak, %d ta", len(all))
		}
	})

	t.Run("menejer qo'lda kiritgan lid o'ziga biriktiriladi", func(t *testing.T) {
		r, err := f.svc.CreateLead(ctx, f.tenantID, mine, lead("Sardor", "90 333 33 33", "phone_call"))
		if err != nil {
			t.Fatal(err)
		}
		if r.Lead.AssignedTo.UUID != mine.UserID {
			t.Fatal("o'ziga biriktirilmadi")
		}
		d, _ := f.svc.GetLead(ctx, f.tenantID, mine, r.Lead.ID)
		if len(d.Tasks) != 0 {
			t.Fatal("o'zi kiritgan lid uchun vazifa yaratilmasligi kerak")
		}
	})

	t.Run("bosqichlar: rad etish sababi va o'quvchi bo'lish", func(t *testing.T) {
		_, err := f.svc.ChangeStage(ctx, f.tenantID, mine, mineLead, stageByKey(t, f, "lost"), "")
		var verr crm.ValidationError
		if !errors.As(err, &verr) || verr["lost_reason"] == "" {
			t.Fatalf("lost_reason talab qilinishi kerak: %v", err)
		}
		l, err := f.svc.ChangeStage(ctx, f.tenantID, mine, mineLead, stageByKey(t, f, "won"), "")
		if err != nil {
			t.Fatal(err)
		}
		if l.ConvertedAt == nil {
			t.Fatal("converted_at o'rnatilmadi")
		}
		d, _ := f.svc.GetLead(ctx, f.tenantID, mine, mineLead)
		if d.Lead.FirstResponseAt == nil {
			t.Fatal("first_response_at o'rnatilmadi")
		}
		for _, task := range d.Tasks {
			if task.Status == "open" {
				t.Fatal("yopilgan lidning ochiq vazifasi qoldi")
			}
		}
	})

	t.Run("manbalar hisoboti", func(t *testing.T) {
		rows, err := f.svc.SourceReport(ctx, f.tenantID, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		got := map[string][2]int32{}
		for _, r := range rows {
			got[r.Source] = [2]int32{r.Total, r.Won}
		}
		wonSource := "web_form"
		if mineLead == r2.Lead.ID {
			wonSource = "telegram"
		}
		if got["web_form"][0] != 1 || got["telegram"][0] != 1 || got["phone_call"][0] != 1 || got[wonSource][1] != 1 {
			t.Fatalf("hisobot noto'g'ri: %v", got)
		}
	})

	t.Run("boshqa markaz lidni ko'rmaydi", func(t *testing.T) {
		g := setup(t, 0)
		if _, err := g.svc.GetLead(ctx, g.tenantID, g.owner(), r1.Lead.ID); !errors.Is(err, crm.ErrNotFound) {
			t.Fatalf("boshqa markaz lidi ko'rinmasligi kerak: %v", err)
		}
	})
}

func TestNoSalesLeavesUnassigned(t *testing.T) {
	f := setup(t, 0)
	r, err := f.svc.CreateLead(context.Background(), f.tenantID, system, lead("Bekzod", "90 444 44 44", "web_form"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Lead.AssignedTo.Valid {
		t.Fatal("sotuv menejeri yo'q — lid biriktirilmasligi kerak")
	}
}

func TestPoolAndReassign(t *testing.T) {
	ctx := context.Background()
	f := setup(t, 2)
	op := func(i int) crm.Actor { return crm.Actor{UserID: f.sales[i], CanReceive: true} }

	if _, err := f.svc.SetSettings(ctx, f.tenantID, f.owner(), crm.Settings{Distribution: crm.DistributionPool}); err != nil {
		t.Fatal(err)
	}
	r, err := f.svc.CreateLead(ctx, f.tenantID, system, lead("Hovuz", "90 555 00 01", "instagram"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Lead.AssignedTo.Valid {
		t.Fatal("hovuz rejimida lid biriktirilmasligi kerak")
	}

	t.Run("operatorlar hovuzni ko'radi, faqat bittasi oladi", func(t *testing.T) {
		for i := range 2 {
			rows, err := f.svc.ListLeads(ctx, f.tenantID, op(i), crm.ListFilter{Limit: 50})
			if err != nil || len(rows) != 1 {
				t.Fatalf("operator %d hovuzni ko'rmadi: %d %v", i, len(rows), err)
			}
		}
		if _, err := f.svc.Claim(ctx, f.tenantID, op(0), r.Lead.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.Claim(ctx, f.tenantID, op(1), r.Lead.ID); !errors.Is(err, crm.ErrLeadTaken) {
			t.Fatalf("ikkinchi operator ololmasligi kerak: %v", err)
		}
		if rows, _ := f.svc.ListLeads(ctx, f.tenantID, op(1), crm.ListFilter{Limit: 50}); len(rows) != 0 {
			t.Fatal("olingan lid boshqa operatorga ko'rinmasligi kerak")
		}
		if _, err := f.svc.Claim(ctx, f.tenantID, crm.Actor{UserID: f.ownerID}, r.Lead.ID); !errors.Is(err, crm.ErrForbidden) {
			t.Fatalf("leads.receive siz olib bo'lmaydi: %v", err)
		}
	})

	t.Run("ishdan ketgan operator lidlari boshqasiga o'tadi", func(t *testing.T) {
		if _, err := f.svc.SetSettings(ctx, f.tenantID, f.owner(), crm.Settings{Distribution: crm.DistributionRoundRobin}); err != nil {
			t.Fatal(err)
		}
		var n int
		err := db.WithTenant(ctx, f.pool, f.tenantID, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "UPDATE users SET is_active = false WHERE id = $1", f.sales[0]); err != nil {
				return err
			}
			var err error
			n, err = f.svc.ReassignFrom(ctx, tx, f.tenantID, f.sales[0], f.ownerID)
			return err
		})
		if err != nil || n != 1 {
			t.Fatalf("qayta taqsimlash: n=%d err=%v", n, err)
		}
		d, err := f.svc.GetLead(ctx, f.tenantID, f.owner(), r.Lead.ID)
		if err != nil {
			t.Fatal(err)
		}
		if d.Lead.AssignedTo.UUID != f.sales[1] {
			t.Fatal("lid ikkinchi operatorga o'tmadi")
		}
		open := 0
		for _, tk := range d.Tasks {
			if tk.Status == "open" && tk.AssigneeID == f.sales[1] {
				open++
			}
		}
		if open != 1 {
			t.Fatalf("yangi operatorga qo'ng'iroq vazifasi kerak, %d", open)
		}
		// Endi avtomatik taqsimlash faqat faol operatorga.
		r2, err := f.svc.CreateLead(ctx, f.tenantID, system, lead("Yangi", "90 555 00 02", "web_form"))
		if err != nil || r2.Lead.AssignedTo.UUID != f.sales[1] {
			t.Fatalf("faolsiz operatorga lid tushmasligi kerak: %v", err)
		}
	})
}
