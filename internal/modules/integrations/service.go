// Package integrations — tashqi lid manbalari: Meta (Facebook/Instagram) Lead Ads va
// markaz sayti uchun tayyor forma. Meta lidlari webhook (prod) va zaxira so'rov orqali
// keladi; har bir lid bir marta qabul qilinadi (meta_leads).
package integrations

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/modules/crm"
	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
	"eduplatform/internal/platform/meta"
	"eduplatform/internal/platform/secret"
)

var (
	ErrNotConfigured = errors.New("integrations: Meta ilovasi sozlanmagan")
	ErrBadState      = errors.New("integrations: OAuth state yaroqsiz yoki eskirgan")
	ErrNoPending     = errors.New("integrations: avval Facebook bilan ulaning")
	ErrPageTaken     = errors.New("integrations: sahifa boshqa markazga ulangan")
	ErrNotFound      = errors.New("integrations: topilmadi")
)

// EventLeadgen — webhook'dan kelgan lid (outbox orqali worker qayta ishlaydi).
const EventLeadgen = "meta.leadgen"

type Options struct {
	RedirectURL string                   // OAuth qaytish manzili
	StateKey    string                   // OAuth state imzosi uchun (SECRET_KEY)
	PanelURL    func(slug string) string // markaz paneli manzili
	PollEvery   time.Duration            // zaxira so'rov oralig'i
}

type Actor struct {
	UserID uuid.UUID
	IP     string
}

type Service struct {
	pool *pgxpool.Pool // edu_app (RLS)
	sys  *pgxpool.Pool // edu_worker — faqat so'rov navbati (API'da nil)
	box  *secret.Box
	meta *meta.Client
	crm  *crm.Service
	opt  Options
	now  func() time.Time
}

func NewService(pool, sys *pgxpool.Pool, box *secret.Box, mc *meta.Client, crmSvc *crm.Service, opt Options) *Service {
	if opt.PollEvery == 0 {
		opt.PollEvery = 3 * time.Minute
	}
	return &Service{pool: pool, sys: sys, box: box, meta: mc, crm: crmSvc, opt: opt, now: time.Now}
}

func (s *Service) tx(ctx context.Context, tenantID uuid.UUID, fn func(tx pgx.Tx, q *dbq.Queries) error) error {
	return db.WithTenant(ctx, s.pool, tenantID, func(tx pgx.Tx) error { return fn(tx, dbq.New(tx)) })
}

// --- OAuth state -----------------------------------------------------------------

type statePayload struct {
	Tenant uuid.UUID `json:"t"`
	User   uuid.UUID `json:"u"`
	Slug   string    `json:"s"`
	Exp    int64     `json:"e"`
}

func (s *Service) sign(b []byte) []byte {
	m := hmac.New(sha256.New, []byte("meta-oauth-state:"+s.opt.StateKey))
	m.Write(b)
	return m.Sum(nil)
}

func (s *Service) makeState(p statePayload) string {
	b, _ := json.Marshal(p)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(b) + "." + enc.EncodeToString(s.sign(b))
}

func (s *Service) readState(state string) (statePayload, error) {
	var p statePayload
	body, sig, ok := strings.Cut(state, ".")
	enc := base64.RawURLEncoding
	b, err1 := enc.DecodeString(body)
	want, err2 := enc.DecodeString(sig)
	if !ok || err1 != nil || err2 != nil || !hmac.Equal(s.sign(b), want) || json.Unmarshal(b, &p) != nil {
		return p, ErrBadState
	}
	if s.now().Unix() > p.Exp {
		return p, ErrBadState
	}
	return p, nil
}

// ConnectURL — "Facebook bilan ulash" tugmasi uchun Meta OAuth manzili (15 daqiqa amal qiladi).
func (s *Service) ConnectURL(tenantID uuid.UUID, slug string, actor Actor) (string, error) {
	if !s.meta.Configured() {
		return "", ErrNotConfigured
	}
	st := s.makeState(statePayload{Tenant: tenantID, User: actor.UserID, Slug: slug, Exp: s.now().Add(15 * time.Minute).Unix()})
	return s.meta.AuthURL(s.opt.RedirectURL, st), nil
}

// Callback — Meta'dan qaytish: token olinadi, sahifalar ro'yxati saqlanadi (tanlash uchun).
// Qaytaradi: brauzer yo'naltiriladigan panel manzili.
func (s *Service) Callback(ctx context.Context, code, state, oauthErr string) (string, error) {
	p, err := s.readState(state)
	if err != nil {
		return "", err
	}
	back := s.opt.PanelURL(p.Slug) + "/admin/integrations"
	if oauthErr != "" || code == "" {
		return back + "?meta=cancelled", nil
	}
	token, err := s.meta.ExchangeCode(ctx, code, s.opt.RedirectURL)
	if err != nil {
		slog.Warn("meta oauth exchange", "tenant", p.Tenant, "err", err)
		return back + "?meta=error", nil
	}
	name, _ := s.meta.MeName(ctx, token)
	pages, err := s.meta.Pages(ctx, token)
	if err != nil {
		slog.Warn("meta pages", "tenant", p.Tenant, "err", err)
		return back + "?meta=error", nil
	}
	for i := range pages {
		pages[i].AccessToken = "" // saqlanmaydi: tanlashda qayta olinadi
	}
	sealed, err := s.box.Seal([]byte(token), p.Tenant[:])
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(pages)
	err = s.tx(ctx, p.Tenant, func(tx pgx.Tx, q *dbq.Queries) error {
		if err := q.UpsertMetaConnection(ctx, dbq.UpsertMetaConnectionParams{
			UserTokenEnc: sealed, FbUserName: &name, Pages: raw, CreatedBy: uuid.NullUUID{UUID: p.User, Valid: true},
		}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{TenantID: p.Tenant, ActorID: p.User, Action: "oauth", Entity: "meta",
			Data: map[string]any{"fb_user": name, "pages": len(pages)}})
	})
	if err != nil {
		return "", err
	}
	return back + "?meta=select", nil
}

// --- Holat -----------------------------------------------------------------------

type PageView struct {
	dbq.MetaPage
	TokenEnc any            `json:"token_enc,omitempty"` // tashqariga chiqmaydi
	Forms    []dbq.MetaForm `json:"forms"`
}

type Status struct {
	Configured bool                      `json:"configured"`
	Pending    *Pending                  `json:"pending"`
	Pages      []PageView                `json:"pages"`
	Received   int32                     `json:"received"`
	Failed     int32                     `json:"failed"`
	LastAt     *time.Time                `json:"last_at"`
	Errors     []dbq.RecentMetaErrorsRow `json:"errors"`
	WebFormURL string                    `json:"webform_url"`
}

type Pending struct {
	FbUser string      `json:"fb_user"`
	Pages  []meta.Page `json:"pages"`
}

func (s *Service) Status(ctx context.Context, tenantID uuid.UUID, slug string) (out Status, err error) {
	out.Configured = s.meta.Configured()
	out.WebFormURL = s.opt.PanelURL(slug) + "/api/v1/public/leads"
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if c, err := q.GetMetaConnection(ctx); err == nil {
			p := &Pending{Pages: []meta.Page{}}
			if c.FbUserName != nil {
				p.FbUser = *c.FbUserName
			}
			_ = json.Unmarshal(c.Pages, &p.Pages)
			out.Pending = p
		} else if !db.IsNotFound(err) {
			return err
		}
		pages, err := q.ListMetaPages(ctx)
		if err != nil {
			return err
		}
		forms, err := q.ListMetaForms(ctx)
		if err != nil {
			return err
		}
		out.Pages = make([]PageView, 0, len(pages))
		for _, pg := range pages {
			v := PageView{MetaPage: pg, Forms: []dbq.MetaForm{}}
			v.MetaPage.TokenEnc = nil
			for _, f := range forms {
				if f.PageID == pg.ID {
					v.Forms = append(v.Forms, f)
				}
			}
			out.Pages = append(out.Pages, v)
		}
		st, err := q.MetaLeadStats(ctx)
		if err != nil {
			return err
		}
		out.Received, out.Failed = st.Received, st.Failed
		if st.LastAt.Unix() > 0 {
			t := st.LastAt
			out.LastAt = &t
		}
		out.Errors, err = q.RecentMetaErrors(ctx)
		return err
	})
	return out, err
}

// --- Sahifalarni ulash -----------------------------------------------------------

// ConnectPages — tanlangan sahifalarni ulaydi: token shifrlanadi, leadgen webhook'iga obuna,
// formalar ro'yxati olinadi. Vaqtinchalik ulanish (foydalanuvchi tokeni) o'chiriladi.
func (s *Service) ConnectPages(ctx context.Context, tenantID uuid.UUID, actor Actor, pageIDs []string) (int, error) {
	var userToken string
	if err := s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		c, err := q.GetMetaConnection(ctx)
		if db.IsNotFound(err) {
			return ErrNoPending
		}
		if err != nil {
			return err
		}
		plain, err := s.box.Open(c.UserTokenEnc, tenantID[:])
		userToken = string(plain)
		return err
	}); err != nil {
		return 0, err
	}
	pages, err := s.meta.Pages(ctx, userToken)
	if err != nil {
		return 0, err
	}
	want := map[string]bool{}
	for _, id := range pageIDs {
		want[id] = true
	}
	n := 0
	for _, pg := range pages {
		if !want[pg.ID] {
			continue
		}
		if err := s.connectPage(ctx, tenantID, actor, pg); err != nil {
			return n, err
		}
		n++
	}
	if n == 0 {
		return 0, ErrNotFound
	}
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error { return q.DeleteMetaConnection(ctx) })
	return n, err
}

func (s *Service) connectPage(ctx context.Context, tenantID uuid.UUID, actor Actor, pg meta.Page) error {
	if err := s.meta.Subscribe(ctx, pg.ID, pg.AccessToken); err != nil {
		return fmt.Errorf("sahifa obunasi (%s): %w", pg.Name, err)
	}
	sealed, err := s.box.Seal([]byte(pg.AccessToken), tenantID[:])
	if err != nil {
		return err
	}
	var row dbq.MetaPage
	err = s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		// Marshrut: sahifa faqat bitta markazga.
		if owner, err := q.GetMetaRoute(ctx, pg.ID); err == nil && owner != tenantID {
			return ErrPageTaken
		} else if db.IsNotFound(err) {
			if err := q.AddMetaRoute(ctx, dbq.AddMetaRouteParams{PageID: pg.ID, TenantID: tenantID}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		var ig *string
		if pg.Instagram != "" {
			ig = &pg.Instagram
		}
		if row, err = q.UpsertMetaPage(ctx, dbq.UpsertMetaPageParams{PageID: pg.ID, Name: pg.Name, Instagram: ig, TokenEnc: sealed}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{TenantID: tenantID, ActorID: actor.UserID, Action: "connect", Entity: "meta_page",
			EntityID: row.ID.String(), Data: map[string]any{"page_id": pg.ID, "name": pg.Name, "instagram": pg.Instagram}, IP: actor.IP})
	})
	if err != nil {
		return err
	}
	return s.syncForms(ctx, tenantID, row, pg.AccessToken)
}

func (s *Service) syncForms(ctx context.Context, tenantID uuid.UUID, page dbq.MetaPage, token string) error {
	forms, err := s.meta.Forms(ctx, page.PageID, token)
	if err != nil {
		return err
	}
	return s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		for _, f := range forms {
			if err := q.UpsertMetaForm(ctx, dbq.UpsertMetaFormParams{PageID: page.ID, FormID: f.ID, Name: f.Name, Status: f.Status}); err != nil {
				return err
			}
		}
		return nil
	})
}

// DisconnectPage — webhook obunasini bekor qiladi va sahifani o'chiradi (qabul qilingan lidlar qoladi).
func (s *Service) DisconnectPage(ctx context.Context, tenantID uuid.UUID, actor Actor, id uuid.UUID) error {
	return s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		pg, err := q.GetMetaPage(ctx, id)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if plain, err := s.box.Open(pg.TokenEnc, tenantID[:]); err == nil {
			if err := s.meta.Unsubscribe(ctx, pg.PageID, string(plain)); err != nil {
				slog.Warn("meta unsubscribe", "page", pg.PageID, "err", err) // token yaroqsiz bo'lsa ham o'chiramiz
			}
		}
		if err := q.DeleteMetaPage(ctx, id); err != nil {
			return err
		}
		if err := q.DeleteMetaRoute(ctx, dbq.DeleteMetaRouteParams{PageID: pg.PageID, TenantID: tenantID}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{TenantID: tenantID, ActorID: actor.UserID, Action: "disconnect", Entity: "meta_page",
			EntityID: id.String(), Data: map[string]any{"page_id": pg.PageID}, IP: actor.IP})
	})
}

// CancelPending — sahifa tanlanmasdan bekor qilish (foydalanuvchi tokeni o'chiriladi).
func (s *Service) CancelPending(ctx context.Context, tenantID uuid.UUID) error {
	return s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error { return q.DeleteMetaConnection(ctx) })
}

// SetFormCourse — forma orqali kelgan lidlarga "qiziqqan kursi" qo'yiladi.
func (s *Service) SetFormCourse(ctx context.Context, tenantID uuid.UUID, formID, course string) error {
	course = strings.TrimSpace(course)
	var c *string
	if course != "" {
		c = &course
	}
	return s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if _, err := q.GetMetaForm(ctx, formID); db.IsNotFound(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		return q.SetMetaFormCourse(ctx, dbq.SetMetaFormCourseParams{FormID: formID, Course: c})
	})
}

// --- Lidlarni qabul qilish -------------------------------------------------------

// pageToken — sahifa va uning ochilgan tokeni.
func (s *Service) pageToken(ctx context.Context, tenantID uuid.UUID, find func(q *dbq.Queries) (dbq.MetaPage, error)) (dbq.MetaPage, string, error) {
	var pg dbq.MetaPage
	err := s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		var err error
		pg, err = find(q)
		return err
	})
	if err != nil {
		return pg, "", err
	}
	plain, err := s.box.Open(pg.TokenEnc, tenantID[:])
	return pg, string(plain), err
}

// markTokenError — token yaroqsiz bo'lsa sahifa holatini belgilaydi (panelda "qayta ulang").
func (s *Service) markTokenError(ctx context.Context, tenantID, pageRow uuid.UUID, err error) {
	if !meta.IsTokenError(err) {
		return
	}
	msg := err.Error()
	_ = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		return q.SetMetaPageStatus(ctx, dbq.SetMetaPageStatusParams{ID: pageRow, Status: "token_invalid", LastError: &msg})
	})
}

// OnLeadgen — webhook eventi (outbox): lidni Graph'dan olib CRM'ga yozadi.
func (s *Service) OnLeadgen(ctx context.Context, e events.Event) error {
	var ev meta.LeadgenEvent
	if err := json.Unmarshal(e.Payload, &ev); err != nil {
		return err
	}
	pg, token, err := s.pageToken(ctx, e.TenantID, func(q *dbq.Queries) (dbq.MetaPage, error) { return q.GetMetaPageByPageID(ctx, ev.PageID) })
	if db.IsNotFound(err) {
		return nil // sahifa uzilgan
	}
	if err != nil {
		return err
	}
	lead, err := s.meta.Lead(ctx, ev.LeadgenID, token)
	if err != nil {
		s.markTokenError(ctx, e.TenantID, pg.ID, err)
		if meta.IsTokenError(err) {
			return nil // qayta urinish foydasiz — so'rov ham to'xtaydi, panelda ko'rinadi
		}
		return err
	}
	if lead.FormID == "" {
		lead.FormID = ev.FormID
	}
	_, err = s.ingest(ctx, e.TenantID, lead)
	return err
}

// ingest — bitta Meta lidini CRM'ga yozadi (takror bo'lsa — hech narsa). true — yangi qabul qilindi.
func (s *Service) ingest(ctx context.Context, tenantID uuid.UUID, l meta.Lead) (bool, error) {
	var form dbq.MetaForm
	claimed := false
	err := s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		n, err := q.ClaimMetaLead(ctx, dbq.ClaimMetaLeadParams{LeadgenID: l.ID, FormID: strPtr(l.FormID)})
		if err != nil || n == 0 {
			return err
		}
		claimed = true
		if form, err = q.GetMetaForm(ctx, l.FormID); db.IsNotFound(err) {
			err = nil
		}
		return err
	})
	if err != nil || !claimed {
		return false, err
	}
	in := MapLead(l, form)
	var leadID uuid.NullUUID
	var failure *string
	if verr := in.Normalize(); verr != nil {
		msg := fmt.Sprintf("noto'g'ri ma'lumot: %v", map[string]string(verr))
		failure = &msg
	} else if res, err := s.crm.CreateLead(ctx, tenantID, crm.Actor{}, in); err != nil {
		msg := err.Error()
		failure = &msg
	} else {
		leadID = uuid.NullUUID{UUID: res.Lead.ID, Valid: true}
	}
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		return q.FinishMetaLead(ctx, dbq.FinishMetaLeadParams{LeadgenID: l.ID, LeadID: leadID, Error: failure})
	})
	return leadID.Valid, err
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// MapLead — Meta forma javoblari -> CRM lid. Standart savollar (ism, telefon, email) maydonlarga,
// qolganlari izohga. Instagram'dan kelgani "instagram", qolgani "facebook" manbasi.
func MapLead(l meta.Lead, form dbq.MetaForm) crm.CreateLeadInput {
	in := crm.CreateLeadInput{Source: "facebook"}
	if strings.EqualFold(l.Platform, "ig") || strings.EqualFold(l.Platform, "instagram") {
		in.Source = "instagram"
	}
	var first, last string
	var extra []string
	for _, f := range l.FieldData {
		v := strings.TrimSpace(strings.Join(f.Values, ", "))
		if v == "" {
			continue
		}
		switch strings.ToLower(f.Name) {
		case "full_name", "name":
			in.FullName = v
		case "first_name":
			first = v
		case "last_name":
			last = v
		case "phone_number", "phone":
			in.Phone = v
		case "email":
			in.Email = v
		default:
			extra = append(extra, strings.ReplaceAll(f.Name, "_", " ")+": "+v)
		}
	}
	if in.FullName == "" {
		in.FullName = strings.TrimSpace(first + " " + last)
	}
	if in.FullName == "" {
		in.FullName = "Instagram/Facebook lid"
	}
	detail := []string{}
	if form.Name != "" {
		detail = append(detail, form.Name)
	}
	if l.CampaignName != "" {
		detail = append(detail, l.CampaignName)
	} else if l.AdName != "" {
		detail = append(detail, l.AdName)
	}
	in.SourceDetail = strings.Join(detail, " · ")
	if form.Course != nil {
		in.CourseInterest = *form.Course
	}
	in.Comment = strings.Join(extra, "\n")
	return in
}

// --- Zaxira so'rov (worker) --------------------------------------------------------

// SyncPage — sahifaning formalarini yangilaydi va oxirgi so'rovdan beri kelgan lidlarni oladi.
// Qaytaradi: nechta yangi lid qabul qilindi.
func (s *Service) SyncPage(ctx context.Context, tenantID, pageRow uuid.UUID) (int, error) {
	pg, token, err := s.pageToken(ctx, tenantID, func(q *dbq.Queries) (dbq.MetaPage, error) { return q.GetMetaPage(ctx, pageRow) })
	if err != nil {
		return 0, err
	}
	started := s.now()
	if err := s.syncForms(ctx, tenantID, pg, token); err != nil {
		s.markTokenError(ctx, tenantID, pg.ID, err)
		return 0, err
	}
	since := pg.CreatedAt.Add(-24 * time.Hour) // birinchi marta — ulanishdan bir kun oldingi lidlar ham
	if pg.LastPolledAt != nil {
		since = pg.LastPolledAt.Add(-10 * time.Minute) // ustma-ust: takrorlar meta_leads'da tashlanadi
	}
	var forms []dbq.MetaForm
	if err := s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		var err error
		forms, err = q.ListMetaForms(ctx)
		return err
	}); err != nil {
		return 0, err
	}
	n := 0
	for _, f := range forms {
		if f.PageID != pg.ID || !strings.EqualFold(f.Status, "ACTIVE") {
			continue
		}
		leads, err := s.meta.Leads(ctx, f.FormID, token, since)
		if err != nil {
			s.markTokenError(ctx, tenantID, pg.ID, err)
			return n, err
		}
		for _, l := range leads {
			if l.FormID == "" {
				l.FormID = f.FormID
			}
			ok, err := s.ingest(ctx, tenantID, l)
			if err != nil {
				return n, err
			}
			if ok {
				n++
			}
		}
	}
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		return q.SetMetaPagePolled(ctx, dbq.SetMetaPagePolledParams{ID: pg.ID, LastPolledAt: &started})
	})
	return n, err
}

// RunPolling — worker: navbati kelgan sahifalarni so'raydi (webhook o'tkazib yuborgan lidlar uchun).
func (s *Service) RunPolling(ctx context.Context) {
	if s.sys == nil || !s.meta.Configured() {
		return
	}
	slog.Info("meta polling started", "every", s.opt.PollEvery)
	for {
		pages, err := dbq.New(s.sys).PollableMetaPages(ctx, int32(s.opt.PollEvery.Seconds()))
		if err != nil && ctx.Err() == nil {
			slog.Error("meta polling: pages", "err", err)
		}
		for _, p := range pages {
			n, err := s.SyncPage(ctx, p.TenantID, p.ID)
			switch {
			case err != nil && ctx.Err() == nil:
				slog.Warn("meta polling", "tenant", p.TenantID, "page", p.ID, "err", err)
			case n > 0:
				slog.Info("meta polling: leads", "tenant", p.TenantID, "page", p.ID, "count", n)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

// --- Webhook -----------------------------------------------------------------------

// Webhook — imzosi tekshirilgan Meta webhook'i: har bir lid tegishli markazning outbox'iga.
// Tezkor javob uchun Graph so'rovi bu yerda emas, worker'da.
func (s *Service) Webhook(ctx context.Context, body []byte) (int, error) {
	evs, err := meta.ParseWebhook(body)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, ev := range evs {
		tenantID, err := dbq.New(s.pool).GetMetaRoute(ctx, ev.PageID)
		if db.IsNotFound(err) {
			continue // ulanmagan sahifa
		}
		if err != nil {
			return n, err
		}
		if err := s.tx(ctx, tenantID, func(tx pgx.Tx, _ *dbq.Queries) error {
			return events.Publish(ctx, tx, tenantID, EventLeadgen, ev.LeadgenID, ev)
		}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
