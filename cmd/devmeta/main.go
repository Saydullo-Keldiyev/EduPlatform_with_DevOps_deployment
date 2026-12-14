// devmeta — FAQAT LOKAL SINOV UCHUN soxta Meta (Facebook) serveri: OAuth oynasi, Graph API'ning
// Lead Ads qismi va imzolangan webhook. Haqiqiy Meta ilovasi bo'lmaganda butun oqimni panelda
// sinash uchun. Ishga tushirish (API va worker'ni shu manzilga yo'naltirib):
//
//	META_APP_ID=dev META_APP_SECRET=dev-secret META_VERIFY_TOKEN=dev \
//	META_GRAPH_URL=http://localhost:8090 META_DIALOG_URL=http://localhost:8090/dialog/oauth
//	go run ./cmd/devmeta
//
// Yangi lid (webhook ham yuboriladi):
//
//	curl -X POST "http://localhost:8090/dev/lead?name=Ali&phone=901234567&platform=ig"
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type server struct {
	mu      sync.Mutex
	secret  string
	webhook string
	leads   []map[string]any
	seq     int
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	s := &server{secret: env("META_APP_SECRET", "dev-secret"), webhook: env("DEVMETA_WEBHOOK", "http://localhost:8080/api/v1/meta/webhook")}
	addr := env("DEVMETA_ADDR", "localhost:8090")
	log.Printf("devmeta (soxta Meta) %s da; webhook -> %s", addr, s.webhook)
	log.Fatal(http.ListenAndServe(addr, s))
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = r.ParseForm()
	js := func(v any) { w.Header().Set("Content-Type", "application/json"); _ = json.NewEncoder(w).Encode(v) }
	p := strings.TrimPrefix(r.URL.Path, "/")
	switch {
	case p == "dialog/oauth":
		// Haqiqiy Meta oynasi o'rniga darhol ruxsat berilgan deb qaytaramiz.
		u, err := url.Parse(r.Form.Get("redirect_uri"))
		if err != nil {
			http.Error(w, "redirect_uri", http.StatusBadRequest)
			return
		}
		q := u.Query()
		q.Set("code", "DEV-CODE")
		q.Set("state", r.Form.Get("state"))
		u.RawQuery = q.Encode()
		http.Redirect(w, r, u.String(), http.StatusFound)
	case p == "oauth/access_token":
		js(map[string]string{"access_token": "DEV-USER-TOKEN"})
	case p == "me":
		js(map[string]string{"name": "Dev Foydalanuvchi"})
	case p == "me/accounts":
		js(map[string]any{"data": []map[string]any{
			{"id": "900001", "name": "Demo O'quv Markazi", "access_token": "DEV-PAGE-1", "instagram_business_account": map[string]string{"username": "demo_markaz"}},
			{"id": "900002", "name": "Shaxsiy sahifa", "access_token": "DEV-PAGE-2"},
		}})
	case strings.HasSuffix(p, "/subscribed_apps"):
		js(map[string]bool{"success": true})
	case p == "900001/leadgen_forms":
		js(map[string]any{"data": []map[string]string{{"id": "700001", "name": "IELTS — yanvar oqimi", "status": "ACTIVE"}, {"id": "700002", "name": "Bolalar ingliz tili", "status": "ACTIVE"}}})
	case strings.HasSuffix(p, "/leadgen_forms"):
		js(map[string]any{"data": []any{}})
	case strings.HasSuffix(p, "/leads"):
		form := strings.TrimSuffix(p, "/leads")
		out := []map[string]any{}
		for _, l := range s.leads {
			if l["form_id"] == form {
				out = append(out, l)
			}
		}
		js(map[string]any{"data": out, "paging": map[string]any{}})
	case p == "dev/lead" && r.Method == http.MethodPost:
		s.seq++
		id := fmt.Sprintf("DEV-L%d-%d", time.Now().Unix(), s.seq)
		form := env2(r.Form.Get("form"), "700001")
		l := map[string]any{
			"id": id, "created_time": time.Now().UTC().Format("2006-01-02T15:04:05-0700"), "form_id": form,
			"platform": env2(r.Form.Get("platform"), "ig"), "campaign_name": "Dev kampaniya",
			"field_data": []map[string]any{
				{"name": "full_name", "values": []string{env2(r.Form.Get("name"), "Sinov Lid")}},
				{"name": "phone_number", "values": []string{env2(r.Form.Get("phone"), "901234567")}},
				{"name": "qulay_vaqt", "values": []string{"kechqurun"}},
			},
		}
		s.leads = append(s.leads, l)
		if r.Form.Get("webhook") != "0" {
			go s.sendWebhook(id, form)
		}
		js(map[string]string{"leadgen_id": id})
	default:
		for _, l := range s.leads {
			if l["id"] == p {
				js(l)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		js(map[string]any{"error": map[string]any{"message": "not found", "code": 100}})
	}
}

func env2(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func (s *server) sendWebhook(leadgenID, form string) {
	body, _ := json.Marshal(map[string]any{"object": "page", "entry": []map[string]any{{
		"id": "900001", "time": time.Now().Unix(),
		"changes": []map[string]any{{"field": "leadgen", "value": map[string]any{
			"leadgen_id": leadgenID, "page_id": "900001", "form_id": form, "created_time": time.Now().Unix(),
		}}},
	}}})
	m := hmac.New(sha256.New, []byte(s.secret))
	m.Write(body)
	req, _ := http.NewRequest(http.MethodPost, s.webhook, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(m.Sum(nil)))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("webhook: %v", err)
		return
	}
	res.Body.Close()
	log.Printf("webhook %s -> %d", leadgenID, res.StatusCode)
}
