package comms

// Markaz boti (ota-ona/o'quvchi tomoni):
//   /start -> "telefon raqamingizni yuboring" tugmasi -> raqam o'quvchining (yoki ota-onaning)
//   telefoni bilan solishtiriladi -> bog'lanadi (bir chat — bir nechta farzand).
//   Menyu: Davomat (oxirgi darslar), To'lovlar (qarz + Click havola), Jadval.
//   Botni bloklasa — kontakt faolsizlanadi.

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/civil"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/telegram"
	"eduplatform/internal/platform/validate"
)

var botText = map[string]map[string]string{
	"uz": {
		"hello":     "Assalomu alaykum! <b>%s</b> botiga xush kelibsiz.\n\nFarzandingizning davomati, to'lovlari va dars jadvalini shu yerda ko'rasiz. Boshlash uchun pastdagi tugma orqali telefon raqamingizni yuboring.",
		"share":     "📱 Raqamni yuborish",
		"own":       "Iltimos, pastdagi tugma orqali o'z raqamingizni yuboring.",
		"notfound":  "Bu raqam (%s) markazda topilmadi. Ro'yxatdan o'tishda qaysi raqam yozilgan bo'lsa, o'sha raqamdan yozing yoki markazga murojaat qiling.",
		"linked":    "✅ Ulandi: %s\n\nEndi davomat va to'lovlar haqida xabarlar shu yerga keladi.",
		"att":       "📅 Davomat",
		"pay":       "💳 To'lovlar",
		"sched":     "🗓 Jadval",
		"menu":      "Kerakli bo'limni tanlang 👇",
		"noatt":     "Oxirgi 30 kunda davomat yo'q.",
		"nodebt":    "✅ Qarz yo'q.",
		"debt":      "Qarz: <b>%s so'm</b>",
		"credit":    "Balans (oldindan to'langan): %s so'm",
		"due":       "%s — %s so'm, muddat %s",
		"paylink":   "To'lash (Click)",
		"nosched":   "Faol guruh yo'q.",
		"present":   "keldi",
		"absent":    "kelmadi",
		"late":      "kechikdi",
		"excused":   "sababli",
		"notlinked": "Avval telefon raqamingizni yuboring.",
		"staff":     "✅ Xodim sifatida ulandingiz: %s\n\nVazifalar va ogohlantirishlar shu yerga keladi.",
		"staffonly": "Siz xodim sifatida ulangansiz — vazifalar va ogohlantirishlar shu yerga keladi. Batafsil — panelda.",
	},
	"ru": {
		"hello":     "Здравствуйте! Добро пожаловать в бот <b>%s</b>.\n\nЗдесь вы увидите посещаемость, оплаты и расписание ребёнка. Для начала отправьте свой номер телефона кнопкой ниже.",
		"share":     "📱 Отправить номер",
		"own":       "Пожалуйста, отправьте свой номер кнопкой ниже.",
		"notfound":  "Номер %s не найден в центре. Напишите с номера, указанного при записи, или обратитесь в центр.",
		"linked":    "✅ Подключено: %s\n\nТеперь уведомления о посещаемости и оплатах будут приходить сюда.",
		"att":       "📅 Посещаемость",
		"pay":       "💳 Оплаты",
		"sched":     "🗓 Расписание",
		"menu":      "Выберите раздел 👇",
		"noatt":     "За последние 30 дней посещаемости нет.",
		"nodebt":    "✅ Долгов нет.",
		"debt":      "Долг: <b>%s сум</b>",
		"credit":    "Баланс (предоплата): %s сум",
		"due":       "%s — %s сум, срок %s",
		"paylink":   "Оплатить (Click)",
		"nosched":   "Нет активных групп.",
		"present":   "был",
		"absent":    "не был",
		"late":      "опоздал",
		"excused":   "уваж.",
		"notlinked": "Сначала отправьте свой номер телефона.",
		"staff":     "✅ Подключено как сотрудник: %s\n\nЗадачи и уведомления будут приходить сюда.",
		"staffonly": "Вы подключены как сотрудник — задачи и уведомления приходят сюда. Подробнее — в панели.",
	},
}

var weekdayShort = map[string][8]string{
	"uz": {"", "Du", "Se", "Ch", "Pa", "Ju", "Sh", "Ya"},
	"ru": {"", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"},
}

type botCtx struct {
	tenantID uuid.UUID
	name     string
	locale   string
	tz       string
	token    string
}

func (b botCtx) t(k string) string { return botText[b.locale][k] }

func (b botCtx) shareKeyboard() *telegram.ReplyMarkup {
	return telegram.Keyboard([]telegram.Button{{Text: b.t("share"), RequestContact: true}})
}

func (b botCtx) menuKeyboard() *telegram.ReplyMarkup {
	// Raqamni qayta yuborish — yangi farzand yoki xodim sifatida ulanish uchun.
	return telegram.Keyboard([]telegram.Button{{Text: b.t("att")}, {Text: b.t("pay")}}, []telegram.Button{{Text: b.t("sched")}},
		[]telegram.Button{{Text: b.t("share"), RequestContact: true}})
}

func (s *Service) reply(ctx context.Context, b botCtx, chat int64, text string, kb *telegram.ReplyMarkup) {
	if _, err := s.tg.SendMessage(ctx, b.token, chat, text, kb); err != nil {
		slog.Warn("bot reply", "tenant", b.tenantID, "chat", chat, "err", err)
	}
}

// HandleUpdate bitta Telegram yangilanishini qayta ishlaydi.
func (s *Service) HandleUpdate(ctx context.Context, tenantID uuid.UUID, u telegram.Update) error {
	ti, err := s.tenantInfo(ctx, tenantID)
	if err != nil {
		return err
	}
	b := botCtx{tenantID: tenantID, name: ti.name, locale: ti.locale, tz: ti.tz}
	if b.locale != "ru" {
		b.locale = "uz"
	}
	if err := s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		c, err := s.loadCreds(ctx, q, tenantID)
		b.token = c.telegramToken
		return err
	}); err != nil || b.token == "" {
		return err
	}

	if mu := u.MyChatMember; mu != nil {
		if mu.NewChatMember.Status == "kicked" {
			return s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error { return q.DeactivateChat(ctx, mu.Chat.ID) })
		}
		return nil
	}
	m := u.Message
	if m == nil || m.Chat.Type != "private" {
		return nil
	}
	chat := m.Chat.ID

	if m.Contact != nil {
		return s.linkContact(ctx, b, m)
	}

	var kids []dbq.ChatStudentsRow
	if err := s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		var err error
		kids, err = q.ChatStudents(ctx, chat)
		return err
	}); err != nil {
		return err
	}
	text := strings.TrimSpace(m.Text)
	if len(kids) == 0 {
		var staff bool
		_ = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
			staff, _ = q.IsStaffChat(ctx, chat)
			return nil
		})
		if staff {
			s.reply(ctx, b, chat, b.t("staffonly"), nil)
			return nil
		}
		if strings.HasPrefix(text, "/start") {
			s.reply(ctx, b, chat, fmt.Sprintf(b.t("hello"), html.EscapeString(b.name)), b.shareKeyboard())
		} else {
			s.reply(ctx, b, chat, b.t("notlinked"), b.shareKeyboard())
		}
		return nil
	}
	switch {
	case isButton(text, "att"):
		s.reply(ctx, b, chat, s.attendanceText(ctx, b, kids), b.menuKeyboard())
	case isButton(text, "pay"):
		s.reply(ctx, b, chat, s.paymentsText(ctx, b, kids), b.menuKeyboard())
	case isButton(text, "sched"):
		s.reply(ctx, b, chat, s.scheduleText(ctx, b, kids), b.menuKeyboard())
	default:
		names := make([]string, len(kids))
		for i, k := range kids {
			names[i] = html.EscapeString(k.FullName)
		}
		s.reply(ctx, b, chat, "<b>"+strings.Join(names, ", ")+"</b>\n"+b.t("menu"), b.menuKeyboard())
	}
	return nil
}

func isButton(text, key string) bool {
	return text == botText["uz"][key] || text == botText["ru"][key]
}

func (s *Service) linkContact(ctx context.Context, b botCtx, m *telegram.Message) error {
	chat := m.Chat.ID
	if m.From == nil || m.Contact.UserID != m.From.ID {
		s.reply(ctx, b, chat, b.t("own"), b.shareKeyboard()) // birovning kontaktini yuborib bo'lmaydi
		return nil
	}
	phone, ok := validate.Phone(m.Contact.PhoneNumber)
	if !ok {
		s.reply(ctx, b, chat, b.t("own"), b.shareKeyboard())
		return nil
	}
	var names, staffNames []string
	err := s.tx(ctx, b.tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		sts, err := q.StudentsByPhone(ctx, &phone)
		if err != nil {
			return err
		}
		tgName := strings.TrimSpace(m.From.FirstName + " " + m.From.LastName)
		// Xodim (raqami panelda yozilgan) — bildirishnomalar uchun.
		us, err := q.StaffByPhone(ctx, phone)
		if err != nil {
			return err
		}
		for _, u := range us {
			if err := q.UpsertStaffTelegram(ctx, dbq.UpsertStaffTelegramParams{UserID: u.ID, ChatID: chat, TgName: &tgName}); err != nil {
				return err
			}
			staffNames = append(staffNames, html.EscapeString(u.FullName))
		}
		for _, st := range sts {
			rel := "student"
			if st.ParentPhone != nil && *st.ParentPhone == phone {
				rel = "parent"
			}
			if err := q.UpsertTelegramContact(ctx, dbq.UpsertTelegramContactParams{
				TenantID: b.tenantID, ChatID: chat, StudentID: st.ID, Relation: rel, Phone: phone, TgName: &tgName,
			}); err != nil {
				return err
			}
			names = append(names, html.EscapeString(st.FullName))
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(staffNames) > 0 {
		s.reply(ctx, b, chat, fmt.Sprintf(b.t("staff"), strings.Join(staffNames, ", ")), nil)
	}
	if len(names) == 0 {
		if len(staffNames) == 0 {
			s.reply(ctx, b, chat, fmt.Sprintf(b.t("notfound"), phone), b.shareKeyboard())
		}
		return nil
	}
	s.reply(ctx, b, chat, fmt.Sprintf(b.t("linked"), strings.Join(names, ", ")), b.menuKeyboard())
	return nil
}

func (s *Service) attendanceText(ctx context.Context, b botCtx, kids []dbq.ChatStudentsRow) string {
	var sb strings.Builder
	today := civil.Today(b.tz, s.now())
	_ = s.tx(ctx, b.tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		for _, k := range kids {
			rows, err := q.StudentAttendance(ctx, dbq.StudentAttendanceParams{StudentID: k.ID, FromDate: today.AddDays(-30), ToDate: today.AddDays(1)})
			if err != nil {
				return err
			}
			fmt.Fprintf(&sb, "<b>%s</b>\n", html.EscapeString(k.FullName))
			if len(rows) == 0 {
				sb.WriteString(b.t("noatt") + "\n\n")
				continue
			}
			for i, r := range rows {
				if i == 10 {
					break
				}
				mark := map[string]string{"present": "✅", "absent": "❌", "late": "⏰", "excused": "🟦"}[r.Status]
				line := fmt.Sprintf("%s %s %s", r.LessonDate.Format("02.01"), mark, b.t(r.Status))
				if r.Score != nil {
					line += fmt.Sprintf(" · %d", *r.Score)
				}
				sb.WriteString(line + "\n")
			}
			sb.WriteString("\n")
		}
		return nil
	})
	return strings.TrimSpace(sb.String())
}

func (s *Service) paymentsText(ctx context.Context, b botCtx, kids []dbq.ChatStudentsRow) string {
	var sb strings.Builder
	today := civil.Today(b.tz, s.now())
	_ = s.tx(ctx, b.tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		for _, k := range kids {
			bal, err := q.StudentBalance(ctx, dbq.StudentBalanceParams{StudentID: k.ID, Today: today})
			if err != nil {
				return err
			}
			fmt.Fprintf(&sb, "<b>%s</b>\n", html.EscapeString(k.FullName))
			if bal.Debt == 0 {
				sb.WriteString(b.t("nodebt") + "\n")
			} else {
				sb.WriteString(fmt.Sprintf(b.t("debt"), money(bal.Debt)) + "\n")
				open := "open"
				invs, err := q.ListInvoices(ctx, dbq.ListInvoicesParams{StudentID: uuid.NullUUID{UUID: k.ID, Valid: true}, Status: &open, Today: today, Lim: 6})
				if err != nil {
					return err
				}
				for _, inv := range invs {
					month := monthNames[b.locale][inv.Period.Month()-1]
					sb.WriteString("• " + fmt.Sprintf(b.t("due"), month, money(inv.Amount-inv.PaidAmount), dmy(inv.DueDate)))
					if link := clickLink(ctx, q, dbq.Invoice{Number: inv.Number, Amount: inv.Amount, PaidAmount: inv.PaidAmount}); link != "" {
						fmt.Fprintf(&sb, " — <a href=\"%s\">%s</a>", html.EscapeString(link), b.t("paylink"))
					}
					sb.WriteString("\n")
				}
			}
			if bal.Credit > 0 {
				sb.WriteString(fmt.Sprintf(b.t("credit"), money(bal.Credit)) + "\n")
			}
			sb.WriteString("\n")
		}
		return nil
	})
	return strings.TrimSpace(sb.String())
}

func (s *Service) scheduleText(ctx context.Context, b botCtx, kids []dbq.ChatStudentsRow) string {
	var sb strings.Builder
	_ = s.tx(ctx, b.tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		for _, k := range kids {
			rows, err := q.StudentSchedule(ctx, k.ID)
			if err != nil {
				return err
			}
			fmt.Fprintf(&sb, "<b>%s</b>\n", html.EscapeString(k.FullName))
			if len(rows) == 0 {
				sb.WriteString(b.t("nosched") + "\n\n")
				continue
			}
			for _, r := range rows {
				room := ""
				if r.RoomName != nil {
					room = " · " + html.EscapeString(*r.RoomName)
				}
				fmt.Fprintf(&sb, "%s %s–%s · %s%s\n", weekdayShort[b.locale][r.Weekday], clock(r.StartTime.Microseconds), clock(r.EndTime.Microseconds), html.EscapeString(r.GroupName), room)
			}
			sb.WriteString("\n")
		}
		return nil
	})
	return strings.TrimSpace(sb.String())
}

func clock(us int64) string {
	m := us / 60_000_000
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

// RunPolling — dev muhit: barcha faol botlardan getUpdates bilan yangilanishlarni oladi
// (prod'da webhook ishlatiladi).
func (s *Service) RunPolling(ctx context.Context) {
	if s.opt.TelegramMode != "polling" || s.sys == nil {
		return
	}
	slog.Info("telegram polling started")
	for {
		chans, err := dbq.New(s.sys).ActiveTelegramChannels(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("telegram polling: channels", "err", err)
		}
		for _, c := range chans {
			plain, err := s.box.Open(c.SecretEnc, c.TenantID[:])
			if err != nil {
				continue
			}
			pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			ups, err := s.tg.GetUpdates(pctx, string(plain), c.LastUpdateID+1, 0)
			cancel()
			if err != nil {
				if ctx.Err() == nil {
					slog.Warn("telegram getUpdates", "tenant", c.Slug, "err", err)
				}
				continue
			}
			last := c.LastUpdateID
			for _, u := range ups {
				if err := s.HandleUpdate(ctx, c.TenantID, u); err != nil {
					slog.Error("telegram update", "tenant", c.Slug, "err", err)
				}
				last = max(last, u.UpdateID)
			}
			if last != c.LastUpdateID {
				_ = s.tx(ctx, c.TenantID, func(_ pgx.Tx, q *dbq.Queries) error {
					return q.SetLastUpdateID(ctx, dbq.SetLastUpdateIDParams{TenantID: c.TenantID, LastUpdateID: last})
				})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// WebhookTenant webhook yo'lidagi maxfiy qism shu markaz botiga tegishli ekanini tekshiradi.
func (s *Service) WebhookValid(ctx context.Context, tenantID uuid.UUID, secret string) bool {
	ok := false
	_ = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		c, err := q.GetTelegramByWebhook(ctx, &secret)
		ok = err == nil && c.IsActive
		if err != nil && !db.IsNotFound(err) {
			slog.Error("webhook lookup", "err", err)
		}
		return nil
	})
	return ok
}
