package comms

// Integratsion test: soxta Telegram va Eskiz serverlari bilan to'liq oqim —
// botga ulanish, eventdan xabar, yuborish, bloklangan bot, SMS, xabarnoma, izolyatsiya.
// TEST_DATABASE_URL va TEST_WORKER_DATABASE_URL kerak.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/modules/academic"
	"eduplatform/internal/modules/crm"
	"eduplatform/internal/modules/tenancy"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/eskiz"
	"eduplatform/internal/platform/events"
	"eduplatform/internal/platform/secret"
	"eduplatform/internal/platform/telegram"
)

// fakeTelegram — Bot API'ning kerakli qismi. blocked chatlarga 403 qaytaradi.
type fakeTelegram struct {
	mu      sync.Mutex
	sent    []map[string]any
	blocked map[int64]bool
}

func (f *fakeTelegram) handler(w http.ResponseWriter, r *http.Request) {
	var p map[string]any
	_ = json.NewDecoder(r.Body).Decode(&p)
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	ok := func(result any) { _ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result}) }
	switch method {
	case "getMe":
		if !strings.Contains(r.URL.Path, "/botGOOD") {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 401, "description": "Unauthorized"})
			return
		}
		ok(map[string]any{"id": 777, "is_bot": true, "first_name": "Demo Bot", "username": "demo_markaz_bot"})
	case "sendMessage":
		chat := int64(p["chat_id"].(float64))
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.blocked[chat] {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 403, "description": "Forbidden: bot was blocked by the user"})
			return
		}
		f.sent = append(f.sent, p)
		ok(map[string]any{"message_id": len(f.sent), "chat": map[string]any{"id": chat}})
	default:
		ok(true)
	}
}

func (f *fakeTelegram) textsTo(chat int64) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, m := range f.sent {
		if int64(m["chat_id"].(float64)) == chat {
			out = append(out, m["text"].(string))
		}
	}
	return out
}

type fakeEskiz struct {
	mu   sync.Mutex
	sent []map[string]string
}

func (f *fakeEskiz) handler(w http.ResponseWriter, r *http.Request) {
	var p map[string]string
	_ = json.NewDecoder(r.Body).Decode(&p)
	switch r.URL.Path {
	case "/auth/login":
		if p["password"] != "eskiz-ok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"token": "T"}})
	case "/message/sms/send":
		f.mu.Lock()
		f.sent = append(f.sent, p)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "sms-1", "status": "waiting"})
	}
}

type fx struct {
	svc      *Service
	app, sys *pgxpool.Pool
	tg       *fakeTelegram
	es       *fakeEskiz
	tenantID uuid.UUID
	ownerID  uuid.UUID
	acad     *academic.Service
}

func setup(t *testing.T) *fx {
	t.Helper()
	appURL, sysURL := os.Getenv("TEST_DATABASE_URL"), os.Getenv("TEST_WORKER_DATABASE_URL")
	if appURL == "" || sysURL == "" {
		t.Skip("TEST_DATABASE_URL / TEST_WORKER_DATABASE_URL o'rnatilmagan")
	}
	ctx := context.Background()
	app, err := db.Connect(ctx, appURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	sys, err := db.Connect(ctx, sysURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sys.Close)

	f := &fx{app: app, sys: sys, tg: &fakeTelegram{blocked: map[int64]bool{}}, es: &fakeEskiz{}}
	tgSrv := httptest.NewServer(http.HandlerFunc(f.tg.handler))
	t.Cleanup(tgSrv.Close)
	esSrv := httptest.NewServer(http.HandlerFunc(f.es.handler))
	t.Cleanup(esSrv.Close)

	b := make([]byte, 4)
	_, _ = rand.Read(b)
	var in tenancy.OnboardInput
	in.Slug, in.Name = "m-"+hex.EncodeToString(b), "Aloqa Markazi"
	in.Owner.FullName, in.Owner.Phone, in.Owner.Password = "Egasi", "+998901000000", "test-parol-123"
	if errs := in.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	res, err := tenancy.NewService(app).Onboard(ctx, in, "")
	if err != nil {
		t.Fatal(err)
	}
	f.tenantID, f.ownerID = res.Tenant.ID, res.OwnerID
	t.Cleanup(func() { _, _ = app.Exec(context.Background(), "DELETE FROM tenants WHERE id = $1", res.Tenant.ID) })

	box, _ := secret.New("ZGV2LW9ubHktc2VjcmV0LWtleS0zMi1ieXRlcy1vayE=")
	f.svc = NewService(app, sys, box, telegram.New(tgSrv.URL), eskiz.New(esSrv.URL), Options{TelegramMode: "polling"})
	f.acad = academic.NewService(app, crm.NewService(app))
	return f
}

func (f *fx) student(t *testing.T, name, parentPhone string) uuid.UUID {
	t.Helper()
	st, err := f.acad.CreateStudent(context.Background(), f.tenantID, "Asia/Tashkent", academic.Actor{UserID: f.ownerID, CanReadAll: true},
		academic.StudentInput{FullName: &name, ParentPhone: &parentPhone})
	if err != nil {
		t.Fatal(err)
	}
	return st.ID
}

func update(chat, from int64, text string, contactPhone string, contactUser int64) telegram.Update {
	m := &telegram.Message{From: &telegram.User{ID: from, FirstName: "Ota"}, Chat: telegram.Chat{ID: chat, Type: "private"}, Text: text}
	if contactPhone != "" {
		m.Contact = &telegram.Contact{PhoneNumber: contactPhone, UserID: contactUser}
	}
	return telegram.Update{Message: m}
}

func (f *fx) messages(t *testing.T) []dbq.ListMessagesRow {
	t.Helper()
	ms, err := f.svc.Messages(context.Background(), f.tenantID, MessageFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

func (f *fx) flush(t *testing.T) {
	t.Helper()
	for range 5 {
		n, err := f.svc.SendBatch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
}

func TestCommsFlow(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	actor := Actor{UserID: f.ownerID}
	ali := f.student(t, "Ali Valiyev", "90 111 22 33")
	bobur := f.student(t, "Bobur Valiyev", "+998901112233") // aka-uka: bitta ota-ona
	sardor := f.student(t, "Sardor Qodirov", "93 777 88 99")

	t.Run("noto'g'ri token rad etiladi, to'g'risi saqlanadi", func(t *testing.T) {
		if _, err := f.svc.SetTelegram(ctx, f.tenantID, "x", actor, TelegramInput{Token: "BAD"}); err != ErrInvalidToken {
			t.Fatalf("noto'g'ri token: %v", err)
		}
		ch, err := f.svc.SetTelegram(ctx, f.tenantID, "x", actor, TelegramInput{Token: "GOOD"})
		if err != nil || ch.Telegram == nil || ch.Telegram.Username != "demo_markaz_bot" {
			t.Fatalf("token: %+v %v", ch, err)
		}
	})

	t.Run("ota-ona raqam yuborib ulanadi (ikki farzand)", func(t *testing.T) {
		if err := f.svc.HandleUpdate(ctx, f.tenantID, update(501, 501, "/start", "", 0)); err != nil {
			t.Fatal(err)
		}
		if got := f.tg.textsTo(501); len(got) != 1 || !strings.Contains(got[0], "Aloqa Markazi") {
			t.Fatalf("salomlashish: %v", got)
		}
		// Birovning kontakti — rad.
		_ = f.svc.HandleUpdate(ctx, f.tenantID, update(501, 501, "", "998901112233", 999))
		if err := f.svc.HandleUpdate(ctx, f.tenantID, update(501, 501, "", "998901112233", 501)); err != nil {
			t.Fatal(err)
		}
		got := f.tg.textsTo(501)
		if last := got[len(got)-1]; !strings.Contains(last, "Ali Valiyev") || !strings.Contains(last, "Bobur Valiyev") {
			t.Fatalf("ulanish: %s", last)
		}
		if n, _ := f.svc.StudentLinks(ctx, f.tenantID, bobur); n != 1 {
			t.Fatal("Bobur ulanmadi")
		}
		_ = f.svc.HandleUpdate(ctx, f.tenantID, update(501, 501, "💳 To'lovlar", "", 0))
		if last := f.tg.textsTo(501); !strings.Contains(last[len(last)-1], "Qarz yo'q") {
			t.Fatalf("to'lovlar: %s", last[len(last)-1])
		}
		_ = f.svc.HandleUpdate(ctx, f.tenantID, update(600, 600, "", "998905550000", 600))
		if last := f.tg.textsTo(600); !strings.Contains(last[0], "topilmadi") {
			t.Fatalf("noma'lum raqam: %v", last)
		}
	})

	t.Run("davomat eventi -> Telegram xabar", func(t *testing.T) {
		p, _ := json.Marshal(map[string]any{"student_id": ali, "student_name": "Ali Valiyev", "group_name": "IELTS-1", "lesson_date": "2026-11-18", "start_time": "14:00"})
		if err := f.svc.Handlers()[events.AttendanceAbsent](ctx, events.Event{TenantID: f.tenantID, Type: events.AttendanceAbsent, Payload: p}); err != nil {
			t.Fatal(err)
		}
		// Sardor botga ulanmagan va SMS yoqilmagan — xabar yo'q.
		p2, _ := json.Marshal(map[string]any{"student_id": sardor, "student_name": "Sardor", "group_name": "G", "lesson_date": "2026-11-18"})
		_ = f.svc.Handlers()[events.AttendanceAbsent](ctx, events.Event{TenantID: f.tenantID, Payload: p2})
		f.flush(t)
		got := f.tg.textsTo(501)
		if last := got[len(got)-1]; !strings.Contains(last, "Ali Valiyev bugun (18.11.2026) IELTS-1 darsiga kelmadi") {
			t.Fatalf("davomat xabari: %s", last)
		}
		if ms := f.messages(t); len(ms) != 1 || ms[0].Status != "sent" {
			t.Fatalf("jurnal: %+v", ms)
		}
	})

	t.Run("SMS: Eskiz ulash va saytdan kelgan lidga avtomatik SMS", func(t *testing.T) {
		if _, err := f.svc.SetSMS(ctx, f.tenantID, actor, SMSInput{Email: "a@b.uz", Password: "wrong"}); err != ErrInvalidAccount {
			t.Fatalf("noto'g'ri parol: %v", err)
		}
		if _, err := f.svc.SetSMS(ctx, f.tenantID, actor, SMSInput{Email: "a@b.uz", Password: "eskiz-ok"}); err != nil {
			t.Fatal(err)
		}
		lead := crm.CreateLeadInput{FullName: "Nodira Karimova", Phone: "93 000 11 22", Source: "instagram"}
		_ = lead.Normalize()
		res, err := crm.NewService(f.app).CreateLead(ctx, f.tenantID, crm.Actor{}, lead)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := json.Marshal(map[string]any{"lead_id": res.Lead.ID, "source": "instagram"})
		if err := f.svc.Handlers()[events.LeadCreated](ctx, events.Event{TenantID: f.tenantID, Payload: p}); err != nil {
			t.Fatal(err)
		}
		f.flush(t)
		if len(f.es.sent) != 1 || f.es.sent[0]["mobile_phone"] != "998930001122" || !strings.Contains(f.es.sent[0]["message"], "Nodira") {
			t.Fatalf("SMS: %+v", f.es.sent)
		}
	})

	t.Run("xabarnoma: Telegram + SMS, aka-ukaga bitta SMS", func(t *testing.T) {
		before := len(f.es.sent)
		res, err := f.svc.Broadcast(ctx, f.tenantID, "Asia/Tashkent", actor, BroadcastInput{Body: "Ertaga dars bo'lmaydi <bayram>", UseSMS: true})
		if err != nil {
			t.Fatal(err)
		}
		// Ali va Bobur — bitta chat (2 xabar), Sardor — SMS.
		if res.Students != 3 || res.Telegram != 2 || res.SMS != 1 || res.Unreachable != 0 {
			t.Fatalf("xabarnoma: %+v", res)
		}
		f.flush(t)
		got := f.tg.textsTo(501)
		if last := got[len(got)-1]; !strings.Contains(last, "&lt;bayram&gt;") {
			t.Fatalf("HTML ekranlanmagan: %s", last)
		}
		if len(f.es.sent) != before+1 || f.es.sent[before]["mobile_phone"] != "998937778899" {
			t.Fatalf("xabarnoma SMS: %+v", f.es.sent[before:])
		}
	})

	t.Run("botni bloklagan ota-onaga boshqa yuborilmaydi", func(t *testing.T) {
		f.tg.blocked[501] = true
		p, _ := json.Marshal(map[string]any{"student_id": ali, "student_name": "Ali", "group_name": "G", "lesson_date": "2026-11-19"})
		_ = f.svc.Handlers()[events.AttendanceAbsent](ctx, events.Event{TenantID: f.tenantID, Payload: p})
		f.flush(t)
		if ms := f.messages(t); ms[0].Status != "failed" {
			t.Fatalf("bloklangan: %s", ms[0].Status)
		}
		if n, _ := f.svc.StudentLinks(ctx, f.tenantID, ali); n != 0 {
			t.Fatal("bloklangan chat faol qoldi")
		}
	})
}

// Boshqa markazning boti va kontaktlari ko'rinmaydi.
func TestCommsIsolation(t *testing.T) {
	ctx := context.Background()
	a, b := setup(t), setup(t)
	if _, err := a.svc.SetTelegram(ctx, a.tenantID, "a", Actor{UserID: a.ownerID}, TelegramInput{Token: "GOOD"}); err != nil {
		t.Fatal(err)
	}
	if ch, err := b.svc.Channels(ctx, b.tenantID); err != nil || ch.Telegram != nil {
		t.Fatalf("B markaz A ning botini ko'rmasligi kerak: %+v", ch)
	}
	// Bir xil telefonli o'quvchi faqat o'z markazida topiladi.
	a.student(t, "A o'quvchi", "90 999 00 01")
	b.student(t, "B o'quvchi", "90 999 00 01")
	_ = a.svc.HandleUpdate(ctx, a.tenantID, update(700, 700, "", "998909990001", 700))
	err := db.WithTenant(ctx, b.app, b.tenantID, func(tx pgx.Tx) error {
		kids, err := dbq.New(tx).ChatStudents(ctx, 700)
		if len(kids) != 0 {
			t.Errorf("B markazda chat 700 ulanmagan bo'lishi kerak, %d", len(kids))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Xodim (raqami panelda yozilgan) botga ulanadi va avtomatlashtirish bildirishnomasini
// Telegram'da oladi; ota-ona menyusi ko'rsatilmaydi.
func TestStaffTelegram(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	if _, err := f.svc.SetTelegram(ctx, f.tenantID, "x", Actor{UserID: f.ownerID}, TelegramInput{Token: "GOOD"}); err != nil {
		t.Fatal(err)
	}
	const chat = 5001
	// Egasining raqami — +998901000000 (setup).
	if err := f.svc.HandleUpdate(ctx, f.tenantID, update(chat, chat, "", "+998901000000", chat)); err != nil {
		t.Fatal(err)
	}
	if got := f.tg.textsTo(chat); len(got) != 1 || !strings.Contains(got[0], "Xodim sifatida ulandingiz") {
		t.Fatalf("ulanish javobi: %q", got)
	}
	if err := f.svc.HandleUpdate(ctx, f.tenantID, update(chat, chat, "salom", "", 0)); err != nil {
		t.Fatal(err)
	}
	if got := f.tg.textsTo(chat); len(got) != 2 || !strings.Contains(got[1], "xodim sifatida ulangansiz") {
		t.Fatalf("xodimga javob: %q", got)
	}
	p, _ := json.Marshal(map[string]any{"user_id": f.ownerID, "title": "Lid 15 daqiqadan beri ishlanmadi: <Ali>", "body": "Telefon: +998935550000."})
	if err := f.svc.Handlers()[events.NotificationCreated](ctx, events.Event{TenantID: f.tenantID, Payload: p}); err != nil {
		t.Fatal(err)
	}
	f.flush(t)
	got := f.tg.textsTo(chat)
	if len(got) != 3 || !strings.Contains(got[2], "<b>Lid 15 daqiqadan beri ishlanmadi: &lt;Ali&gt;</b>") {
		t.Fatalf("bildirishnoma: %q", got)
	}
	// Bot bloklansa — xodim chati ham o'chadi.
	f.tg.blocked[chat] = true
	_ = f.svc.Handlers()[events.NotificationCreated](ctx, events.Event{TenantID: f.tenantID, Payload: p})
	f.flush(t)
	var active bool
	_ = db.WithTenant(ctx, f.app, f.tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT is_active FROM staff_telegram WHERE chat_id = $1", chat).Scan(&active)
	})
	if active {
		t.Error("bloklangan xodim chati faol qoldi")
	}
}
