package comms

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
	"eduplatform/internal/platform/subscription"
)

// Handlers — worker relay'iga ulanadigan event handlerlari.
func (s *Service) Handlers() map[string]events.Handler {
	return map[string]events.Handler{
		events.AttendanceAbsent:    s.onAttendanceAbsent,
		events.InvoiceIssued:       s.onInvoice(TplInvoiceIssued),
		events.InvoiceOverdue:      s.onInvoice(TplInvoiceOverdue),
		events.PaymentReceived:     s.onPaymentReceived,
		events.LeadCreated:         s.onLeadCreated,
		events.LeadTrialReminder:   s.onTrialReminder,
		events.NotificationCreated: s.onStaffNotification,
	}
}

type tenantInfo struct {
	name, locale, tz string
}

func (s *Service) tenantInfo(ctx context.Context, id uuid.UUID) (tenantInfo, error) {
	t, err := dbq.New(s.pool).GetTenant(ctx, id)
	return tenantInfo{name: t.Name, locale: t.DefaultLocale, tz: t.Timezone}, err
}

// notifyStudent o'quvchining Telegram'ga ulangan ota-onalariga (bo'lmasa — shablon
// ruxsat bersa SMS) xabarni navbatga qo'yadi. Qaytaradi: nechta xabar.
func (s *Service) notifyStudent(ctx context.Context, tenantID, studentID uuid.UUID, key string, vars map[string]string) (int, error) {
	ti, err := s.tenantInfo(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	vars["center"] = ti.name
	n := 0
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		tpl, err := template(ctx, q, key, ti.locale)
		if err != nil {
			return err
		}
		st, err := q.GetStudent(ctx, studentID)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, ok := vars["student"]; !ok {
			vars["student"] = st.FullName
		}
		tg, sms := s.activeChannels(ctx, q)
		if tpl.Telegram && tg {
			chats, err := q.StudentChats(ctx, studentID)
			if err != nil {
				return err
			}
			for _, c := range chats {
				if err := enqueue(ctx, q, tenantID, "telegram", strconv.FormatInt(c, 10), studentID, uuid.Nil, key, render(tpl.Body, vars, true)); err != nil {
					return err
				}
				n++
			}
		}
		if n == 0 && tpl.SMSFallback && sms {
			phone := st.ParentPhone
			if phone == nil {
				phone = st.Phone
			}
			if phone != nil {
				if err := enqueue(ctx, q, tenantID, "sms", *phone, studentID, uuid.Nil, key, render(tpl.Body, vars, false)); err != nil {
					return err
				}
				n++
			}
		}
		return nil
	})
	return n, err
}

// activeChannels — kanal ulangan, yoqilgan va markaz tarifida bor bo'lsa.
func (s *Service) activeChannels(ctx context.Context, q *dbq.Queries) (tg, sms bool) {
	if c, err := q.GetCommChannel(ctx, "telegram"); err == nil {
		tg = c.IsActive && subscription.Has(ctx, q, c.TenantID, subscription.FeatureTelegram)
	}
	if c, err := q.GetCommChannel(ctx, "sms"); err == nil {
		sms = c.IsActive && subscription.Has(ctx, q, c.TenantID, subscription.FeatureSMS)
	}
	return
}

func enqueue(ctx context.Context, q *dbq.Queries, tenantID uuid.UUID, channel, recipient string, studentID, leadID uuid.UUID, key, body string) error {
	k := key
	_, err := q.InsertMessage(ctx, dbq.InsertMessageParams{
		TenantID: tenantID, Channel: channel, Recipient: recipient,
		StudentID:   uuid.NullUUID{UUID: studentID, Valid: studentID != uuid.Nil},
		LeadID:      uuid.NullUUID{UUID: leadID, Valid: leadID != uuid.Nil},
		TemplateKey: &k, Body: body,
	})
	return err
}

func money(n int64) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func dmy(d civil.Date) string { return d.Format("02.01.2006") }

var monthNames = map[string][12]string{
	"uz": {"yanvar", "fevral", "mart", "aprel", "may", "iyun", "iyul", "avgust", "sentabr", "oktabr", "noyabr", "dekabr"},
	"ru": {"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"},
}

func (s *Service) onAttendanceAbsent(ctx context.Context, e events.Event) error {
	var p struct {
		StudentID   uuid.UUID `json:"student_id"`
		StudentName string    `json:"student_name"`
		GroupName   string    `json:"group_name"`
		LessonDate  string    `json:"lesson_date"`
		StartTime   string    `json:"start_time"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return err
	}
	d, _ := civil.Parse(p.LessonDate)
	_, err := s.notifyStudent(ctx, e.TenantID, p.StudentID, TplAttendanceAbsent, map[string]string{
		"student": p.StudentName, "group": p.GroupName, "date": dmy(d), "time": p.StartTime,
	})
	return err
}

func (s *Service) onInvoice(key string) events.Handler {
	return func(ctx context.Context, e events.Event) error {
		var p struct {
			InvoiceID uuid.UUID `json:"invoice_id"`
			StudentID uuid.UUID `json:"student_id"`
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return err
		}
		ti, err := s.tenantInfo(ctx, e.TenantID)
		if err != nil {
			return err
		}
		vars := map[string]string{}
		err = s.tx(ctx, e.TenantID, func(_ pgx.Tx, q *dbq.Queries) error {
			inv, err := q.GetInvoice(ctx, p.InvoiceID)
			if err != nil {
				return err
			}
			if inv.Status != "open" { // to'lab bo'lingan — xabar kerak emas
				vars = nil
				return nil
			}
			vars["amount"] = money(inv.Amount - inv.PaidAmount)
			vars["due"] = dmy(inv.DueDate)
			vars["month"] = monthNames[ti.locale][inv.Period.Month()-1]
			vars["pay_link"] = clickLink(ctx, q, inv)
			return nil
		})
		if err != nil || vars == nil {
			return err
		}
		_, err = s.notifyStudent(ctx, e.TenantID, p.StudentID, key, vars)
		return err
	}
}

// clickLink — markaz Click ulagan bo'lsa to'lov havolasi (faqat ochiq sozlamalar kerak).
func clickLink(ctx context.Context, q *dbq.Queries, inv dbq.Invoice) string {
	if !subscription.Has(ctx, q, inv.TenantID, subscription.FeatureOnlinePayments) {
		return ""
	}
	p, err := q.GetPaymentProvider(ctx, "click")
	if err != nil || !p.IsActive {
		return ""
	}
	var c struct {
		ServiceID  int64 `json:"service_id"`
		MerchantID int64 `json:"merchant_id"`
	}
	if json.Unmarshal(p.PublicConfig, &c) != nil || c.ServiceID == 0 {
		return ""
	}
	v := url.Values{}
	v.Set("service_id", strconv.FormatInt(c.ServiceID, 10))
	v.Set("merchant_id", strconv.FormatInt(c.MerchantID, 10))
	v.Set("amount", strconv.FormatInt(inv.Amount-inv.PaidAmount, 10))
	v.Set("transaction_param", strconv.FormatInt(inv.Number, 10))
	return "https://my.click.uz/services/pay?" + v.Encode()
}

var methodNames = map[string]map[string]string{
	"uz": {"cash": "naqd", "card": "karta", "transfer": "o'tkazma", "click": "Click", "payme": "Payme", "uzum": "Uzum"},
	"ru": {"cash": "наличные", "card": "карта", "transfer": "перевод", "click": "Click", "payme": "Payme", "uzum": "Uzum"},
}

func (s *Service) onPaymentReceived(ctx context.Context, e events.Event) error {
	var p struct {
		StudentID uuid.UUID `json:"student_id"`
		Amount    int64     `json:"amount"`
		Method    string    `json:"method"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return err
	}
	ti, err := s.tenantInfo(ctx, e.TenantID)
	if err != nil {
		return err
	}
	_, err = s.notifyStudent(ctx, e.TenantID, p.StudentID, TplPaymentReceived, map[string]string{
		"amount": money(p.Amount), "method": methodNames[ti.locale][p.Method],
	})
	return err
}

// Saytdan / reklamadan kelgan lidga "murojaatingiz qabul qilindi" SMS.
// Qo'lda kiritilgan yoki qo'ng'iroq orqali kelgan lidga yuborilmaydi.
var autoReplySources = map[string]bool{"web_form": true, "instagram": true, "facebook": true, "telegram": true}

func (s *Service) onLeadCreated(ctx context.Context, e events.Event) error {
	var p struct {
		LeadID uuid.UUID `json:"lead_id"`
		Source string    `json:"source"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return err
	}
	if !autoReplySources[p.Source] {
		return nil
	}
	ti, err := s.tenantInfo(ctx, e.TenantID)
	if err != nil {
		return err
	}
	return s.tx(ctx, e.TenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		tpl, err := template(ctx, q, TplLeadCreated, ti.locale)
		if err != nil || !tpl.SMSFallback {
			return err
		}
		if _, sms := s.activeChannels(ctx, q); !sms {
			return nil
		}
		l, err := q.GetLead(ctx, p.LeadID)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		first := strings.Fields(l.FullName)
		name := l.FullName
		if len(first) > 0 {
			name = first[0]
		}
		return enqueue(ctx, q, e.TenantID, "sms", l.Phone, uuid.Nil, l.ID, TplLeadCreated,
			render(tpl.Body, map[string]string{"name": name, "center": ti.name}, false))
	})
}
