// Package meta — Facebook Graph API'ning Lead Ads uchun kerakli qismi: OAuth (sahifa ulash),
// sahifalar, leadgen webhook obunasi, lid formalari va lidlar. Har chaqiruvga
// appsecret_proof qo'shiladi (token o'g'irlansa ham ilova sirisiz ishlatib bo'lmaydi).
package meta

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Ilova so'raydigan ruxsatlar (Meta App Review'dan o'tishi kerak).
var Scopes = []string{"pages_show_list", "pages_read_engagement", "pages_manage_metadata", "pages_manage_ads", "leads_retrieval", "business_management"}

type Client struct {
	graph, dialog string
	appID, secret string
	http          *http.Client
}

func New(graphURL, dialogURL, appID, secret string) *Client {
	return &Client{
		graph: strings.TrimRight(graphURL, "/"), dialog: dialogURL, appID: appID, secret: secret,
		http: &http.Client{Timeout: 20 * time.Second},
	}
}

// Configured — ilova sozlanganmi (APP_ID va SECRET bor).
func (c *Client) Configured() bool { return c.appID != "" && c.secret != "" }

// Error — Graph API xatosi.
type Error struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    int    `json:"code"`
	Subcode int    `json:"error_subcode"`
}

func (e *Error) Error() string { return fmt.Sprintf("meta: %s (%d/%d)", e.Message, e.Code, e.Subcode) }

// IsTokenError — token muddati tugagan, bekor qilingan yoki ruxsat olib tashlangan.
func IsTokenError(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Code == 190 || e.Code == 102 || e.Code == 10 || (e.Code >= 200 && e.Code < 300))
}

func (c *Client) proof(token string) string {
	m := hmac.New(sha256.New, []byte(c.secret))
	m.Write([]byte(token))
	return hex.EncodeToString(m.Sum(nil))
}

func (c *Client) do(ctx context.Context, method, path, token string, q url.Values, out any) error {
	if q == nil {
		q = url.Values{}
	}
	if token != "" {
		q.Set("access_token", token)
		q.Set("appsecret_proof", c.proof(token))
	}
	u := c.graph + path
	var body *strings.Reader
	if method == http.MethodGet || method == http.MethodDelete {
		u += "?" + q.Encode()
		body = strings.NewReader("")
	} else {
		body = strings.NewReader(q.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var raw struct {
		Error *Error `json:"error"`
	}
	dec := json.NewDecoder(res.Body)
	var buf json.RawMessage
	if err := dec.Decode(&buf); err != nil {
		return fmt.Errorf("meta %s: javob o'qilmadi (%d): %w", path, res.StatusCode, err)
	}
	if json.Unmarshal(buf, &raw) == nil && raw.Error != nil {
		return raw.Error
	}
	if res.StatusCode >= 300 {
		return &Error{Message: res.Status, Code: res.StatusCode}
	}
	if out != nil {
		return json.Unmarshal(buf, out)
	}
	return nil
}

// --- OAuth ---------------------------------------------------------------------

func (c *Client) AuthURL(redirect, state string) string {
	q := url.Values{
		"client_id": {c.appID}, "redirect_uri": {redirect}, "state": {state},
		"scope": {strings.Join(Scopes, ",")}, "response_type": {"code"},
	}
	return c.dialog + "?" + q.Encode()
}

// ExchangeCode — code -> qisqa muddatli foydalanuvchi tokeni -> uzoq muddatli (60 kun).
// Uzoq muddatli tokendan olingan sahifa tokenlari muddatsiz bo'ladi.
func (c *Client) ExchangeCode(ctx context.Context, code, redirect string) (string, error) {
	var short struct {
		AccessToken string `json:"access_token"`
	}
	if err := c.do(ctx, http.MethodGet, "/oauth/access_token", "", url.Values{
		"client_id": {c.appID}, "client_secret": {c.secret}, "redirect_uri": {redirect}, "code": {code},
	}, &short); err != nil {
		return "", err
	}
	var long struct {
		AccessToken string `json:"access_token"`
	}
	if err := c.do(ctx, http.MethodGet, "/oauth/access_token", "", url.Values{
		"grant_type": {"fb_exchange_token"}, "client_id": {c.appID}, "client_secret": {c.secret},
		"fb_exchange_token": {short.AccessToken},
	}, &long); err != nil {
		return "", err
	}
	return long.AccessToken, nil
}

func (c *Client) MeName(ctx context.Context, userToken string) (string, error) {
	var me struct {
		Name string `json:"name"`
	}
	err := c.do(ctx, http.MethodGet, "/me", userToken, url.Values{"fields": {"name"}}, &me)
	return me.Name, err
}

// --- Sahifalar -------------------------------------------------------------------

type Page struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	AccessToken string `json:"access_token,omitempty"`
	Instagram   string `json:"instagram,omitempty"`
}

// Pages — foydalanuvchi boshqaradigan sahifalar (sahifa tokenlari bilan).
func (c *Client) Pages(ctx context.Context, userToken string) ([]Page, error) {
	var res struct {
		Data []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			AccessToken string `json:"access_token"`
			IG          *struct {
				Username string `json:"username"`
			} `json:"instagram_business_account"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/me/accounts", userToken, url.Values{
		"fields": {"id,name,access_token,instagram_business_account{username}"}, "limit": {"100"},
	}, &res); err != nil {
		return nil, err
	}
	out := make([]Page, 0, len(res.Data))
	for _, p := range res.Data {
		pg := Page{ID: p.ID, Name: p.Name, AccessToken: p.AccessToken}
		if p.IG != nil {
			pg.Instagram = p.IG.Username
		}
		out = append(out, pg)
	}
	return out, nil
}

// Subscribe — sahifani ilovaning leadgen webhook'iga obuna qiladi.
func (c *Client) Subscribe(ctx context.Context, pageID, pageToken string) error {
	return c.do(ctx, http.MethodPost, "/"+pageID+"/subscribed_apps", pageToken, url.Values{"subscribed_fields": {"leadgen"}}, nil)
}

func (c *Client) Unsubscribe(ctx context.Context, pageID, pageToken string) error {
	return c.do(ctx, http.MethodDelete, "/"+pageID+"/subscribed_apps", pageToken, nil, nil)
}

// --- Formalar va lidlar ----------------------------------------------------------

type Form struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (c *Client) Forms(ctx context.Context, pageID, pageToken string) ([]Form, error) {
	var res struct {
		Data []Form `json:"data"`
	}
	err := c.do(ctx, http.MethodGet, "/"+pageID+"/leadgen_forms", pageToken, url.Values{"fields": {"id,name,status"}, "limit": {"100"}}, &res)
	return res.Data, err
}

type Field struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

type Lead struct {
	ID           string  `json:"id"`
	CreatedTime  string  `json:"created_time"`
	FormID       string  `json:"form_id"`
	Platform     string  `json:"platform"` // "ig" yoki "fb"
	AdName       string  `json:"ad_name"`
	CampaignName string  `json:"campaign_name"`
	FieldData    []Field `json:"field_data"`
}

const leadFields = "id,created_time,form_id,platform,ad_name,campaign_name,field_data"

func (c *Client) Lead(ctx context.Context, leadgenID, pageToken string) (Lead, error) {
	var l Lead
	err := c.do(ctx, http.MethodGet, "/"+leadgenID, pageToken, url.Values{"fields": {leadFields}}, &l)
	return l, err
}

// Leads — formaning since'dan keyingi lidlari (eng ko'pi 5 sahifa × 100).
func (c *Client) Leads(ctx context.Context, formID, pageToken string, since time.Time) ([]Lead, error) {
	filter := fmt.Sprintf(`[{"field":"time_created","operator":"GREATER_THAN","value":%d}]`, since.Unix())
	q := url.Values{"fields": {leadFields}, "limit": {"100"}, "filtering": {filter}}
	var out []Lead
	after := ""
	for range 5 {
		if after != "" {
			q.Set("after", after)
		}
		var res struct {
			Data   []Lead `json:"data"`
			Paging struct {
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
				Next string `json:"next"`
			} `json:"paging"`
		}
		if err := c.do(ctx, http.MethodGet, "/"+formID+"/leads", pageToken, q, &res); err != nil {
			return out, err
		}
		out = append(out, res.Data...)
		if res.Paging.Next == "" || res.Paging.Cursors.After == "" {
			break
		}
		after = res.Paging.Cursors.After
	}
	return out, nil
}

// --- Webhook ---------------------------------------------------------------------

// VerifySignature — X-Hub-Signature-256: "sha256=<hex>" (ilova siri bilan HMAC).
func (c *Client) VerifySignature(body []byte, header string) bool {
	sig, ok := strings.CutPrefix(header, "sha256=")
	if !ok || c.secret == "" {
		return false
	}
	want, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, []byte(c.secret))
	m.Write(body)
	return hmac.Equal(m.Sum(nil), want)
}

// LeadgenEvent — webhook'dagi bitta leadgen o'zgarishi.
type LeadgenEvent struct {
	LeadgenID string `json:"leadgen_id"`
	PageID    string `json:"page_id"`
	FormID    string `json:"form_id"`
}

// ParseWebhook — {"object":"page","entry":[{"changes":[{"field":"leadgen","value":{...}}]}]}.
func ParseWebhook(body []byte) ([]LeadgenEvent, error) {
	var p struct {
		Object string `json:"object"`
		Entry  []struct {
			ID      string `json:"id"`
			Changes []struct {
				Field string          `json:"field"`
				Value json.RawMessage `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, err
	}
	var out []LeadgenEvent
	for _, e := range p.Entry {
		for _, ch := range e.Changes {
			if ch.Field != "leadgen" {
				continue
			}
			var v struct {
				LeadgenID flexID `json:"leadgen_id"`
				PageID    flexID `json:"page_id"`
				FormID    flexID `json:"form_id"`
			}
			if json.Unmarshal(ch.Value, &v) != nil || v.LeadgenID == "" {
				continue
			}
			ev := LeadgenEvent{LeadgenID: string(v.LeadgenID), PageID: string(v.PageID), FormID: string(v.FormID)}
			if ev.PageID == "" {
				ev.PageID = e.ID
			}
			out = append(out, ev)
		}
	}
	return out, nil
}

// flexID — Meta ID'larni ba'zan satr, ba'zan son qilib yuboradi.
type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*f = flexID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = flexID(n.String())
	return nil
}

// ParseTime — Graph vaqti ("2026-11-25T10:00:00+0000").
func ParseTime(s string) time.Time {
	if t, err := time.Parse("2006-01-02T15:04:05-0700", s); err == nil {
		return t
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.Unix(n, 0)
	}
	return time.Time{}
}
