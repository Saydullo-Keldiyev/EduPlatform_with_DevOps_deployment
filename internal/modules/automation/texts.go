package automation

import "fmt"

// Bildirishnoma va vazifa matnlari — qabul qiluvchi xodim tilida.
var texts = map[string]map[string]string{
	"uz": {
		"lead_unprocessed.title": "Lid %d daqiqadan beri ishlanmadi: %s",
		"lead_unprocessed.body":  "Telefon: %s. Mas'ul: %s.",
		"unassigned":             "biriktirilmagan",
		"trial_followup.title":   "Sinov darsidan keyin qo'ng'iroq: %s",
		"trial_followup.body":    "Sinov darsi %s da bo'lgan, lid hali guruhga yozilmagan.",
		"absence_streak.title":   "Ketish xavfi: %s (%s) — ketma-ket %d dars qoldirdi",
		"absence_streak.body":    "Oxirgi qoldirilgan dars: %s. Ota-ona bilan bog'laning.",
		"overdue_task.title":     "Qarzdorlik: %s (%s) — %s so'm",
		"overdue_task.body":      "To'lov muddati %s da tugagan (hisob-faktura №%d).",
		"task.new":               "Sizga yangi vazifa",
	},
	"ru": {
		"lead_unprocessed.title": "Лид не обработан %d мин: %s",
		"lead_unprocessed.body":  "Телефон: %s. Ответственный: %s.",
		"unassigned":             "не назначен",
		"trial_followup.title":   "Звонок после пробного урока: %s",
		"trial_followup.body":    "Пробный урок был %s, лид ещё не записан в группу.",
		"absence_streak.title":   "Риск ухода: %s (%s) — пропустил(а) %d урока подряд",
		"absence_streak.body":    "Последний пропуск: %s. Свяжитесь с родителями.",
		"overdue_task.title":     "Задолженность: %s (%s) — %s сум",
		"overdue_task.body":      "Срок оплаты истёк %s (счёт №%d).",
		"task.new":               "Новая задача для вас",
	},
}

func tr(locale, key string, args ...any) string {
	m, ok := texts[locale]
	if !ok {
		m = texts["uz"]
	}
	return fmt.Sprintf(m[key], args...)
}
