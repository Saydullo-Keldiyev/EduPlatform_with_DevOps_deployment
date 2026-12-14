package integrations

// Integratsion test: soxta Meta Graph serveri bilan to'liq oqim — OAuth (state imzosi),
// sahifa ulash va webhook obunasi, imzolangan webhook -> outbox -> lid, zaxira so'rov,
// takrorlanmaslik, noto'g'ri telefon, yaroqsiz token, sahifa boshqa markazda, uzish,
// markazlar izolyatsiyasi. TEST_DATABASE_URL kerak.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/modules/crm"
	"eduplatform/internal/modules/tenancy"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
	"eduplatform/internal/platform/meta"
	"eduplatform/internal/platform/secret"
)

const appSecret = "test-app-secret"

// fakeGraph — Graph API'ning kerakli qismi.
type fakeGraph struct {
	mu         sync.Mutex
	leads      map[string][]map[string]any // form_id -> lidlar
	subscribed map[string]bool
	badToken   bool
	noProof    int
}

func (f *fakeGraph) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = r.ParseForm()
	tok := r.Form.Get("access_token")
	if tok != "" {
		m := hmac.New(sha256.New, []byte(appSecret))
		m.Write([]byte(tok))
		if r.Form.Get("appsecret_proof") != hex.EncodeToString(m.Sum(nil)) {
			f.noProof++
		}
	}
	js := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if f.badToken && strings.HasPrefix(tok, "PAGE") {
		w.WriteHeader(http.StatusBadRequest)
		js(map[string]any{"error": map[string]any{"message": "Error validating access token", "type": "OAuthException", "code": 190}})
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	switch {
	case p == "oauth/access_token" && r.Form.Get("code") == "GOOD":
		js(map[string]string{"access_token": "SHORT"})
	case p == "oauth/access_token" && r.Form.Get("fb_exchange_token") == "SHORT":
		js(map[string]string{"access_token": "USER-LONG"})
	case p == "oauth/access_token":
		w.WriteHeader(http.StatusBadRequest)
		js(map[string]any{"error": map[string]any{"message": "bad code", "code": 100}})
	case p == "me":
		js(map[string]string{"name": "Ali Valiyev"})
	case p == "me/accounts":
		js(map[string]any{"data": []map[string]any{
			{"id": "111", "name": "Demo Markaz", "access_token": "PAGE-111", "instagram_business_account": map[string]string{"username": "demo_markaz"}},
			{"id": "222", "name": "Boshqa Sahifa", "access_token": "PAGE-222"},
		}})
	case strings.HasSuffix(p, "/subscribed_apps"):
		f.subscribed[strings.TrimSuffix(p, "/subscribed_apps")] = r.Method == http.MethodPost
		js(map[string]bool{"success": true})
	case p == "111/leadgen_forms":
		js(map[string]any{"data": []map[string]string{{"id": "F1", "name": "IELTS kursi", "status": "ACTIVE"}, {"id": "F2", "name": "Eski forma", "status": "ARCHIVED"}}})
	case p == "222/leadgen_forms":
		js(map[string]any{"data": []map[string]string{}})
	case strings.HasSuffix(p, "/leads"):
		js(map[string]any{"data": f.leads[strings.TrimSuffix(p, "/leads")], "paging": map[string]any{}})
	default: // bitta lid: /{leadgen_id}
		for _, ls := range f.leads {
			for _, l := range ls {
				if l["id"] == p {
					js(l)
					return
				}
			}
		}
		w.WriteHeader(http.StatusNotFound)
		js(map[string]any{"error": map[string]any{"message": "not found", "code": 100}})
	}
}

func lead(id, platform, name, phone string, extra ...string) map[string]any {
	fd := []map[string]any{{"name": "full_name", "values": []string{name}}, {"name": "phone_number", "values": []string{phone}}}
	for i := 0; i+1 < len(extra); i += 2 {
		fd = append(fd, map[string]any{"name": extra[i], "values": []string{extra[i+1]}})
	}
	return map[string]any{"id": id, "created_time": "2026-11-25T10:00:00+0000", "form_id": "F1", "platform": platform,
		"campaign_name": "Kuzgi aksiya", "field_data": fd}
}

type fx struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *Service
	g    *fakeGraph
}

func setup(t *testing.T) *fx {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL o'rnatilmagan")
	}
	pool, err := db.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	g := &fakeGraph{leads: map[string][]map[string]any{}, subscribed: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(g.handler))
	t.Cleanup(srv.Close)
	box, _ := secret.New("ZGV2LW9ubHktc2VjcmV0LWtleS0zMi1ieXRlcy1vayE=")
	mc := meta.New(srv.URL, "https://facebook.test/dialog/oauth", "APPID", appSecret)
	svc := NewService(pool, nil, box, mc, crm.NewService(pool), Options{
		RedirectURL: "http://localhost:3100/api/v1/meta/oauth/callback", StateKey: "k",
		PanelURL: func(slug string) string { return "http://" + slug + ".localhost:3100" },
	})
	return &fx{t: t, pool: pool, svc: svc, g: g}
}

func (f *fx) tenant() (uuid.UUID, string) {
	f.t.Helper()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	var in tenancy.OnboardInput
	in.Slug, in.Name = "i-"+hex.EncodeToString(b), "Integratsiya"
	in.Owner.FullName, in.Owner.Phone, in.Owner.Password = "Egasi", "+998901000000", "test-parol-123"
	if errs := in.Validate(); len(errs) > 0 {
		f.t.Fatal(errs)
	}
	res, err := tenancy.NewService(f.pool).Onboard(context.Background(), in, "")
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() {
		if _, err := f.pool.Exec(context.Background(), "DELETE FROM tenants WHERE id = $1", res.Tenant.ID); err != nil {
			f.t.Errorf("sinov markazini o'chirish: %v", err)
		}
	})
	return res.Tenant.ID, res.Tenant.Slug
}

// oauth — "Facebook bilan ulash" va Meta'dan qaytish.
func (f *fx) oauth(id uuid.UUID, slug string) string {
	f.t.Helper()
	u, err := f.svc.ConnectURL(id, slug, Actor{})
	if err != nil {
		f.t.Fatal(err)
	}
	pu, _ := url.Parse(u)
	if pu.Query().Get("client_id") != "APPID" || !strings.Contains(pu.Query().Get("scope"), "leads_retrieval") {
		f.t.Fatalf("auth url: %s", u)
	}
	back, err := f.svc.Callback(context.Background(), "GOOD", pu.Query().Get("state"), "")
	if err != nil {
		f.t.Fatal(err)
	}
	return back
}

func (f *fx) leadsBy(id uuid.UUID, source string) []string {
	f.t.Helper()
	var out []string
	_ = db.WithTenant(context.Background(), f.pool, id, func(tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(),
			"SELECT full_name || '|' || phone || '|' || coalesce(course_interest,'') || '|' || coalesce(source_detail,'') || '|' || coalesce(comment,'') FROM leads WHERE source = $1 ORDER BY created_at", source)
		if err != nil {
			return err
		}
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			out = append(out, s)
		}
		return rows.Err()
	})
	return out
}

func sign(body []byte) string {
	m := hmac.New(sha256.New, []byte(appSecret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func TestMetaFlow(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	id, slug := f.tenant()

	// OAuth: buzilgan state rad etiladi.
	if _, err := f.svc.Callback(ctx, "GOOD", "abc.def", ""); !errors.Is(err, ErrBadState) {
		t.Fatalf("buzilgan state: %v", err)
	}
	if back := f.oauth(id, slug); back != "http://"+slug+".localhost:3100/admin/integrations?meta=select" {
		t.Fatalf("qaytish: %s", back)
	}
	st, err := f.svc.Status(ctx, id, slug)
	if err != nil || st.Pending == nil || len(st.Pending.Pages) != 2 || st.Pending.FbUser != "Ali Valiyev" || st.Pending.Pages[0].AccessToken != "" {
		t.Fatalf("tanlash kutilmoqda: %+v %v", st.Pending, err)
	}

	// Sahifani ulash: webhook obunasi, formalar, vaqtinchalik ulanish o'chadi.
	if n, err := f.svc.ConnectPages(ctx, id, Actor{}, []string{"111"}); err != nil || n != 1 {
		t.Fatalf("ulash: %d %v", n, err)
	}
	st, _ = f.svc.Status(ctx, id, slug)
	if st.Pending != nil || len(st.Pages) != 1 || len(st.Pages[0].Forms) != 2 || *st.Pages[0].Instagram != "demo_markaz" || !f.g.subscribed["111"] {
		t.Fatalf("ulangan sahifa: %+v", st)
	}
	if b, _ := json.Marshal(st); strings.Contains(string(b), "token_enc") || strings.Contains(string(b), "PAGE-111") {
		t.Fatal("token tashqariga chiqdi")
	}
	if err := f.svc.SetFormCourse(ctx, id, "F1", "IELTS"); err != nil {
		t.Fatal(err)
	}

	// Webhook: imzo tekshiriladi, lid outbox orqali keladi.
	f.g.leads["F1"] = []map[string]any{lead("L1", "ig", "Malika Karimova", "90 123 45 67", "qaysi_vaqt_qulay", "kechqurun")}
	body := []byte(`{"object":"page","entry":[{"id":"111","time":1,"changes":[{"field":"leadgen","value":{"leadgen_id":"L1","page_id":"111","form_id":"F1","created_time":1}}]}]}`)
	if f.svc.meta.VerifySignature(body, "sha256=deadbeef") || !f.svc.meta.VerifySignature(body, sign(body)) {
		t.Fatal("imzo tekshiruvi")
	}
	if n, err := f.svc.Webhook(ctx, body); err != nil || n != 1 {
		t.Fatalf("webhook: %d %v", n, err)
	}
	var payload []byte
	_ = db.WithTenant(ctx, f.pool, id, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT payload FROM outbox WHERE event_type = $1 AND aggregate_id = 'L1'", EventLeadgen).Scan(&payload)
	})
	if err := f.svc.OnLeadgen(ctx, events.Event{TenantID: id, Type: EventLeadgen, Payload: payload}); err != nil {
		t.Fatal(err)
	}
	got := f.leadsBy(id, "instagram")
	if len(got) != 1 || got[0] != "Malika Karimova|+998901234567|IELTS|IELTS kursi · Kuzgi aksiya|qaysi vaqt qulay: kechqurun" {
		t.Fatalf("instagram lidi: %q", got)
	}

	// Zaxira so'rov: L1 takrorlanmaydi, L2 (Facebook) va noto'g'ri telefonli L3.
	f.g.leads["F1"] = append(f.g.leads["F1"], lead("L2", "fb", "Bobur Aliyev", "+998935550011"), lead("L3", "fb", "Xato Telefon", "12"))
	n, err := f.svc.SyncPage(ctx, id, st.Pages[0].ID)
	if err != nil || n != 1 {
		t.Fatalf("so'rov: %d %v", n, err)
	}
	if fb := f.leadsBy(id, "facebook"); len(fb) != 1 || !strings.HasPrefix(fb[0], "Bobur Aliyev|+998935550011") {
		t.Fatalf("facebook lidi: %q", fb)
	}
	if n, _ := f.svc.SyncPage(ctx, id, st.Pages[0].ID); n != 0 {
		t.Fatalf("takroriy so'rov yangi lid yaratdi: %d", n)
	}
	st, _ = f.svc.Status(ctx, id, slug)
	if st.Received != 2 || st.Failed != 1 || len(st.Errors) != 1 || st.Errors[0].LeadgenID != "L3" {
		t.Fatalf("hisob: %+v", st)
	}

	// Boshqa markaz shu sahifani ulay olmaydi va birinchisining lidlarini ko'rmaydi.
	id2, slug2 := f.tenant()
	f.oauth(id2, slug2)
	if _, err := f.svc.ConnectPages(ctx, id2, Actor{}, []string{"111"}); !errors.Is(err, ErrPageTaken) {
		t.Fatalf("band sahifa: %v", err)
	}
	if st2, _ := f.svc.Status(ctx, id2, slug2); len(st2.Pages) != 0 || st2.Received != 0 || len(f.leadsBy(id2, "instagram")) != 0 {
		t.Fatalf("izolyatsiya buzildi: %+v", st2)
	}

	// Token yaroqsiz — sahifa "qayta ulang" holatiga o'tadi.
	f.g.badToken = true
	if _, err := f.svc.SyncPage(ctx, id, st.Pages[0].ID); err == nil {
		t.Fatal("yaroqsiz token xato bermadi")
	}
	if st, _ = f.svc.Status(ctx, id, slug); st.Pages[0].Status != "token_invalid" {
		t.Fatalf("token holati: %s", st.Pages[0].Status)
	}
	f.g.badToken = false

	// Uzish: obuna bekor, marshrut o'chadi — endi ikkinchi markaz ulay oladi.
	if err := f.svc.DisconnectPage(ctx, id, Actor{}, st.Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	if f.g.subscribed["111"] {
		t.Error("obuna bekor qilinmadi")
	}
	if n, err := f.svc.ConnectPages(ctx, id2, Actor{}, []string{"111"}); err != nil || n != 1 {
		t.Fatalf("uzilgandan keyin boshqa markaz: %d %v", n, err)
	}
	if f.g.noProof != 0 {
		t.Errorf("appsecret_proof'siz so'rovlar: %d", f.g.noProof)
	}
}

func TestMapLead(t *testing.T) {
	l := meta.Lead{Platform: "fb", AdName: "Reklama 1", FieldData: []meta.Field{
		{Name: "first_name", Values: []string{"Ali"}}, {Name: "last_name", Values: []string{"Valiyev"}},
		{Name: "PHONE", Values: []string{"+998901112233"}}, {Name: "email", Values: []string{"a@b.uz"}},
	}}
	in := MapLead(l, dbq.MetaForm{})
	if in.FullName != "Ali Valiyev" || in.Phone != "+998901112233" || in.Email != "a@b.uz" || in.Source != "facebook" || in.SourceDetail != "Reklama 1" {
		t.Fatalf("%+v", in)
	}
	if in := MapLead(meta.Lead{Platform: "ig"}, dbq.MetaForm{}); in.FullName == "" || in.Source != "instagram" {
		t.Fatalf("bo'sh lid: %+v", in)
	}
}
