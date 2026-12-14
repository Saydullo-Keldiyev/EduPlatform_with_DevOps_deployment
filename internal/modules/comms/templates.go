package comms

import (
	"context"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
)

// Avtomatik xabar turlari (event bilan bir xil nom).
const (
	TplAttendanceAbsent = "attendance.absent"
	TplInvoiceIssued    = "invoice.issued"
	TplInvoiceOverdue   = "invoice.overdue"
	TplPaymentReceived  = "payment.received"
	TplLeadCreated      = "lead.created"
	TplTrialReminder    = "trial.reminder"
)

type Template struct {
	Key         string   `json:"key"`
	Locale      string   `json:"locale"`
	Body        string   `json:"body"`
	Telegram    bool     `json:"telegram"`     // ulangan ota-onalarga Telegram
	SMSFallback bool     `json:"sms_fallback"` // Telegram'da bo'lmasa — SMS
	Custom      bool     `json:"custom"`       // markaz o'zgartirgan
	Vars        []string `json:"vars"`         // ishlatish mumkin bo'lgan o'rinbosarlar
}

type defaultTpl struct {
	uz, ru      string
	telegram    bool
	smsFallback bool
	vars        []string
}

// Standart matnlar. SMS 160/70 belgiga sig'ishi uchun qisqa.
var defaults = map[string]defaultTpl{
	TplAttendanceAbsent: {
		uz:       "{student} bugun ({date}) {group} darsiga kelmadi. — {center}",
		ru:       "{student} сегодня ({date}) не пришёл(а) на урок {group}. — {center}",
		telegram: true, vars: []string{"student", "group", "date", "time", "center"},
	},
	TplInvoiceIssued: {
		uz:       "{student}: {month} oyi uchun to'lov {amount} so'm. Muddat: {due}. {pay_link} — {center}",
		ru:       "{student}: оплата за {month} — {amount} сум. Срок: {due}. {pay_link} — {center}",
		telegram: true, vars: []string{"student", "month", "amount", "due", "pay_link", "center"},
	},
	TplInvoiceOverdue: {
		uz:       "{student}: {amount} so'm to'lov muddati ({due}) o'tdi. Iltimos, to'lang. {pay_link} — {center}",
		ru:       "{student}: срок оплаты {amount} сум ({due}) истёк. Пожалуйста, оплатите. {pay_link} — {center}",
		telegram: true, smsFallback: true, vars: []string{"student", "amount", "due", "pay_link", "center"},
	},
	TplPaymentReceived: {
		uz:       "✅ To'lov qabul qilindi: {amount} so'm ({method}). {student}. Rahmat! — {center}",
		ru:       "✅ Оплата получена: {amount} сум ({method}). {student}. Спасибо! — {center}",
		telegram: true, vars: []string{"student", "amount", "method", "center"},
	},
	TplLeadCreated: {
		uz:       "Assalomu alaykum, {name}! {center}ga murojaatingiz qabul qilindi, tez orada bog'lanamiz.",
		ru:       "Здравствуйте, {name}! Ваша заявка в {center} принята, скоро свяжемся.",
		telegram: false, smsFallback: true, vars: []string{"name", "center"},
	},
	TplTrialReminder: {
		uz:       "{name}, ertaga ({date}) soat {time} da {center}da sinov darsingiz bor. Kutib qolamiz!",
		ru:       "{name}, завтра ({date}) в {time} у вас пробный урок в {center}. Ждём вас!",
		telegram: false, smsFallback: true, vars: []string{"name", "date", "time", "course", "center"},
	},
}

// TemplateKeys — panelda ko'rsatish tartibi.
var TemplateKeys = []string{TplAttendanceAbsent, TplInvoiceIssued, TplInvoiceOverdue, TplPaymentReceived, TplLeadCreated, TplTrialReminder}

func defaultTemplate(key, locale string) Template {
	d := defaults[key]
	body := d.uz
	if locale == "ru" {
		body = d.ru
	}
	return Template{Key: key, Locale: locale, Body: body, Telegram: d.telegram, SMSFallback: d.smsFallback, Vars: d.vars}
}

func template(ctx context.Context, q *dbq.Queries, key, locale string) (Template, error) {
	t := defaultTemplate(key, locale)
	row, err := q.GetTemplate(ctx, dbq.GetTemplateParams{Key: key, Locale: locale})
	if db.IsNotFound(err) {
		return t, nil
	}
	if err != nil {
		return t, err
	}
	t.Body, t.Telegram, t.SMSFallback, t.Custom = row.Body, row.Telegram, row.SmsFallback, true
	return t, nil
}

var spaces = regexp.MustCompile(`[ 	]{2,}`)

// render o'rinbosarlarni qo'yadi. Telegram HTML rejimida yuboriladi — butun matn
// ekranlanadi (shablon yoki qiymatdagi "<", "&" xabarni buzmasin).
// tgEscape — Telegram HTML rejimi faqat shu uch belgini ekranlashni talab qiladi;
// html.EscapeString apostrofni &#39; qilib, jurnalda o'qib bo'lmas matn qoldirardi.
var tgEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func render(body string, vars map[string]string, forHTML bool) string {
	pairs := make([]string, 0, len(vars)*2)
	for k, v := range vars {
		pairs = append(pairs, "{"+k+"}", v)
	}
	// Bo'sh o'rinbosar (masalan, to'lov havolasi yo'q) ortiqcha bo'sh joy qoldirmasin; qatorlar saqlanadi.
	out := strings.TrimSpace(spaces.ReplaceAllString(strings.NewReplacer(pairs...).Replace(body), " "))
	if forHTML {
		return tgEscape.Replace(out)
	}
	return out
}

func (s *Service) Templates(ctx context.Context, tenantID uuid.UUID) (out []Template, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		for _, k := range TemplateKeys {
			for _, l := range []string{"uz", "ru"} {
				t, err := template(ctx, q, k, l)
				if err != nil {
					return err
				}
				out = append(out, t)
			}
		}
		return nil
	})
	return out, err
}

type TemplateInput struct {
	Body        string `json:"body"`
	Telegram    bool   `json:"telegram"`
	SMSFallback bool   `json:"sms_fallback"`
	Reset       bool   `json:"reset"` // standart matnga qaytarish
}

func (s *Service) SetTemplate(ctx context.Context, tenantID uuid.UUID, key, locale string, in TemplateInput) (Template, error) {
	if _, ok := defaults[key]; !ok || (locale != "uz" && locale != "ru") {
		return Template{}, ErrNotFound
	}
	in.Body = strings.TrimSpace(in.Body)
	if !in.Reset && (in.Body == "" || len([]rune(in.Body)) > 1000) {
		return Template{}, ValidationError{"body": "required"}
	}
	var out Template
	err := s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		if in.Reset {
			if err := q.DeleteTemplate(ctx, dbq.DeleteTemplateParams{Key: key, Locale: locale}); err != nil {
				return err
			}
		} else if _, err := q.UpsertTemplate(ctx, dbq.UpsertTemplateParams{
			TenantID: tenantID, Key: key, Locale: locale, Body: in.Body, Telegram: in.Telegram, SmsFallback: in.SMSFallback,
		}); err != nil {
			return err
		}
		var err error
		out, err = template(ctx, q, key, locale)
		return err
	})
	return out, err
}
