// Package automation — tayyor qoidalar (MVP): markaz har birini yoqadi/o'chiradi va
// muddatini sozlaydi. Worker har daqiqada har bir markaz uchun RunTenant ni chaqiradi;
// har bir qoida bitta holat uchun faqat bir marta ishlaydi (automation_runs).
package automation

import (
	"encoding/json"
	"time"
)

// Qoida kalitlari.
const (
	RuleLeadUnprocessed = "lead_unprocessed" // lid N daqiqa (ish vaqtida) ishlanmadi -> rahbarga ogohlantirish
	RuleTrialReminder   = "trial_reminder"   // sinov dars ertaga -> mijozga SMS (oldingi kun soat H da)
	RuleTrialFollowup   = "trial_followup"   // sinovdan N soat o'tdi, yozilmadi -> menejerga qo'ng'iroq vazifasi
	RuleAbsenceStreak   = "absence_streak"   // ketma-ket N dars qoldirdi -> administratorga "ketish xavfi"
	RuleOverdueTask     = "overdue_task"     // qarz muddatidan N kun o'tdi -> menejerga vazifa
)

// Params — qoida parametrlari: nom -> qiymat ("minutes", "hour", "hours", "count", "days").
type Params map[string]int

type ruleDef struct {
	Key      string
	Defaults Params
	Limits   map[string][2]int // parametr -> [min, max]
}

// Rules — panelda ko'rsatish tartibi bilan.
var Rules = []ruleDef{
	{RuleLeadUnprocessed, Params{"minutes": 15}, map[string][2]int{"minutes": {5, 480}}},
	{RuleTrialReminder, Params{"hour": 18}, map[string][2]int{"hour": {8, 22}}},
	{RuleTrialFollowup, Params{"hours": 24}, map[string][2]int{"hours": {1, 168}}},
	{RuleAbsenceStreak, Params{"count": 3}, map[string][2]int{"count": {2, 10}}},
	{RuleOverdueTask, Params{"days": 3}, map[string][2]int{"days": {1, 30}}},
}

func ruleByKey(key string) (ruleDef, bool) {
	for _, r := range Rules {
		if r.Key == key {
			return r, true
		}
	}
	return ruleDef{}, false
}

// merge — saqlangan parametrlar (to'g'ri oraliqdagilari) standartlar ustiga.
func (r ruleDef) merge(raw []byte) Params {
	p := Params{}
	for k, v := range r.Defaults {
		p[k] = v
	}
	var saved map[string]int
	if len(raw) > 0 && json.Unmarshal(raw, &saved) == nil {
		for k, lim := range r.Limits {
			if v, ok := saved[k]; ok && v >= lim[0] && v <= lim[1] {
				p[k] = v
			}
		}
	}
	return p
}

// clean — faqat shu qoidaning parametrlarini qoldiradi; berilmaganiga standart.
// Oraliqdan tashqari qiymat bo'lsa — maydon nomi va false.
func (r ruleDef) clean(in Params) (Params, string, bool) {
	out := Params{}
	for k, lim := range r.Limits {
		v, ok := in[k]
		if !ok {
			v = r.Defaults[k]
		}
		if v < lim[0] || v > lim[1] {
			return nil, k, false
		}
		out[k] = v
	}
	return out, "", true
}

// WorkHours — markazning ish vaqti (mahalliy vaqt bo'yicha).
type WorkHours struct {
	Days     map[time.Weekday]bool
	StartMin int // kun boshidan daqiqa: 09:00 -> 540
	EndMin   int
}

// DefaultWorkHours — dushanba-shanba 09:00-19:00.
func DefaultWorkHours() WorkHours {
	d := map[time.Weekday]bool{}
	for _, w := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday} {
		d[w] = true
	}
	return WorkHours{Days: d, StartMin: 9 * 60, EndMin: 19 * 60}
}

// WorkMinutes — [from, to) oralig'ida ish vaqtiga to'g'ri kelgan daqiqalar soni.
// Kechasi yoki dam olish kuni tushgan lid uchun taymer ish boshlanganda yura boshlaydi.
func WorkMinutes(from, to time.Time, loc *time.Location, wh WorkHours) int {
	if !to.After(from) || wh.EndMin <= wh.StartMin {
		return 0
	}
	from, to = from.In(loc), to.In(loc)
	day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	total := time.Duration(0)
	for i := 0; i < 62 && day.Before(to); i++ {
		if wh.Days[day.Weekday()] {
			s := day.Add(time.Duration(wh.StartMin) * time.Minute)
			e := day.Add(time.Duration(wh.EndMin) * time.Minute)
			if s.Before(from) {
				s = from
			}
			if e.After(to) {
				e = to
			}
			if e.After(s) {
				total += e.Sub(s)
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return int(total / time.Minute)
}
