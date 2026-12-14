// Package i18n foydalanuvchiga ko'rinadigan xabarlar (o'zbek lotin va rus).
// API xatolari doim barqaror `code` + tarjima qilingan `message` qaytaradi,
// frontend kodga tayanadi, matnni esa to'g'ridan-to'g'ri ko'rsatishi mumkin.
package i18n

import (
	"net/http"
	"strings"
)

type Locale string

const (
	UZ Locale = "uz"
	RU Locale = "ru"
)

func Parse(s string) (Locale, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "uz":
		return UZ, true
	case "ru":
		return RU, true
	}
	return "", false
}

// FromRequest: ?lang=, keyin Accept-Language, standart — o'zbek.
func FromRequest(r *http.Request) Locale {
	if l, ok := Parse(r.URL.Query().Get("lang")); ok {
		return l
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		base, _, _ := strings.Cut(tag, "-")
		if l, ok := Parse(base); ok {
			return l
		}
	}
	return UZ
}

var messages = map[string]map[Locale]string{
	"bad_request":            {UZ: "So'rov noto'g'ri", RU: "Некорректный запрос"},
	"validation_failed":      {UZ: "Ma'lumotlar to'liq yoki to'g'ri emas", RU: "Данные заполнены неверно"},
	"unauthorized":           {UZ: "Tizimga kiring", RU: "Требуется вход в систему"},
	"forbidden":              {UZ: "Bu amal uchun ruxsatingiz yo'q", RU: "Недостаточно прав для этого действия"},
	"not_found":              {UZ: "Topilmadi", RU: "Не найдено"},
	"internal":               {UZ: "Ichki xatolik. Birozdan keyin urinib ko'ring", RU: "Внутренняя ошибка. Попробуйте позже"},
	"too_many_requests":      {UZ: "Juda ko'p urinish. Keyinroq qayta urinib ko'ring", RU: "Слишком много попыток. Попробуйте позже"},
	"invalid_credentials":    {UZ: "Telefon raqam yoki parol noto'g'ri", RU: "Неверный номер телефона или пароль"},
	"invalid_admin_login":    {UZ: "Email yoki parol noto'g'ri", RU: "Неверный email или пароль"},
	"tenant_not_found":       {UZ: "O'quv markazi topilmadi", RU: "Учебный центр не найден"},
	"tenant_suspended":       {UZ: "Markaz kabineti vaqtincha to'xtatilgan", RU: "Кабинет центра временно приостановлен"},
	"feature_disabled":       {UZ: "Bu imkoniyat tarifingizga kirmaydi", RU: "Эта возможность не входит в ваш тариф"},
	"plan_limit":             {UZ: "Tarif limitiga yetdingiz: o'quvchilar soni", RU: "Достигнут лимит тарифа: количество учеников"},
	"subscription_expired":   {UZ: "Obuna muddati tugagan — avval to'lovni qayd eting", RU: "Срок подписки истёк — сначала внесите оплату"},
	"not_latest_payment":     {UZ: "Faqat oxirgi to'lovni bekor qilish mumkin", RU: "Отменить можно только последнюю оплату"},
	"meta_not_configured":    {UZ: "Meta ilovasi hali sozlanmagan (platforma)", RU: "Приложение Meta ещё не настроено (платформа)"},
	"meta_not_connected":     {UZ: "Avval \"Facebook bilan ulash\" tugmasini bosing", RU: "Сначала нажмите «Подключить Facebook»"},
	"meta_page_taken":        {UZ: "Bu sahifa boshqa markazga ulangan", RU: "Эта страница подключена к другому центру"},
	"meta_error":             {UZ: "Meta xatosi", RU: "Ошибка Meta"},
	"meta_bad_state":         {UZ: "Havola eskirgan, qaytadan ulaning", RU: "Ссылка устарела, подключитесь заново"},
	"branch_limit":           {UZ: "Tarif limitiga yetdingiz: filiallar soni", RU: "Достигнут лимит тарифа: количество филиалов"},
	"last_branch":            {UZ: "Oxirgi faol filialni o'chirib bo'lmaydi", RU: "Нельзя отключить последний активный филиал"},
	"already_cancelled":      {UZ: "To'lov allaqachon bekor qilingan", RU: "Оплата уже отменена"},
	"slug_taken":             {UZ: "Bu subdomen band", RU: "Этот поддомен занят"},
	"phone_taken":            {UZ: "Bu telefon raqam bilan xodim allaqachon bor", RU: "Сотрудник с этим номером уже существует"},
	"role_not_found":         {UZ: "Rol topilmadi", RU: "Роль не найдена"},
	"schedule_conflict":      {UZ: "Bu vaqtda xona yoki o'qituvchi band", RU: "В это время аудитория или преподаватель заняты"},
	"group_closed":           {UZ: "Guruh yopilgan, unga yozib bo'lmaydi", RU: "Группа закрыта для записи"},
	"group_full":             {UZ: "Guruhda bo'sh joy qolmagan", RU: "В группе нет свободных мест"},
	"student_inactive":       {UZ: "O'quvchi faol emas", RU: "Ученик неактивен"},
	"already_enrolled":       {UZ: "O'quvchi bu guruhda allaqachon bor", RU: "Ученик уже состоит в этой группе"},
	"enrollment_closed":      {UZ: "Bu a'zolik allaqachon yopilgan", RU: "Это участие уже закрыто"},
	"lead_already_student":   {UZ: "Bu liddan allaqachon o'quvchi yaratilgan", RU: "Из этого лида уже создан ученик"},
	"invoice_not_open":       {UZ: "Hisob-faktura yopilgan yoki bekor qilingan", RU: "Счёт уже оплачен или отменён"},
	"invoice_cancelled":      {UZ: "Hisob-faktura bekor qilingan", RU: "Счёт отменён"},
	"invoice_has_payments":   {UZ: "Hisob-fakturaga to'lov yozilgan, avval to'lovni bekor qiling", RU: "По счёту есть оплаты, сначала отмените оплату"},
	"online_payment":         {UZ: "Onlayn to'lovni faqat to'lov tizimi orqali qaytarish mumkin", RU: "Онлайн-платёж можно вернуть только через платёжную систему"},
	"click_not_configured":   {UZ: "Click ulanmagan", RU: "Click не подключён"},
	"lead_taken":             {UZ: "Bu lidni boshqa operator oldi", RU: "Этот лид уже взял другой оператор"},
	"role_protected":         {UZ: "Bu rolni o'zgartirib bo'lmaydi", RU: "Эту роль нельзя изменить"},
	"role_in_use":            {UZ: "Rol xodimlarga berilgan, avval ulardan oling", RU: "Роль назначена сотрудникам, сначала снимите её"},
	"last_owner":             {UZ: "Markazda kamida bitta faol egasi qolishi kerak", RU: "В центре должен остаться хотя бы один активный владелец"},
	"cannot_edit_self":       {UZ: "O'zingizni faolsizlantira yoki rollaringizni o'zgartira olmaysiz", RU: "Нельзя деактивировать себя или менять свои роли"},
	"channel_not_configured": {UZ: "Telegram bot yoki SMS ulanmagan", RU: "Telegram-бот или SMS не подключены"},
	"lead_exists":            {UZ: "Bu telefon raqam bilan ochiq lid allaqachon bor", RU: "Открытый лид с этим номером уже существует"},
}

func T(l Locale, key string) string {
	if m, ok := messages[key]; ok {
		if s, ok := m[l]; ok {
			return s
		}
		return m[UZ]
	}
	return key
}
