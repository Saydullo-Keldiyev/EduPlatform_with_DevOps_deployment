package finance

import "eduplatform/internal/platform/civil"

// Charge — bitta a'zolik uchun bir oylik hisob.
type Charge struct {
	LessonsTotal  int32 // oydagi jami darslar (jadval bo'yicha, butun oy)
	LessonsBilled int32 // o'quvchi qatnashishi mumkin bo'lgan darslar
	BaseAmount    int64 // to'liq oylik narx
	Amount        int64 // hisoblangan summa
}

// Membership — hisob uchun kerakli a'zolik ma'lumotlari.
type Membership struct {
	Price       int64
	Joined      civil.Date
	Left        *civil.Date // shu kundan boshlab hisoblanmaydi
	FrozenFrom  *civil.Date
	FrozenUntil *civil.Date // nil — muddatsiz
	GroupStart  civil.Date
	GroupEnd    *civil.Date
}

func (m Membership) counts(d civil.Date) bool {
	switch {
	case d.Before(m.GroupStart), m.GroupEnd != nil && d.After(*m.GroupEnd):
		return false
	case d.Before(m.Joined), m.Left != nil && !d.Before(*m.Left):
		return false
	case m.FrozenFrom != nil && !d.Before(*m.FrozenFrom) && (m.FrozenUntil == nil || !d.After(*m.FrozenUntil)):
		return false
	}
	return true
}

func MonthStart(d civil.Date) civil.Date { return civil.New(d.Year(), d.Month(), 1) }

func MonthEnd(period civil.Date) civil.Date { return civil.Of(period.AddDate(0, 1, -1)) }

// Compute oylik narxni qolgan darslar soniga qarab proporsional hisoblaydi:
//
//	summa = narx × (o'quvchi darslari / oydagi jami darslar)
//
// Jami darslar butun oy jadvali bo'yicha sanaladi (guruh oy o'rtasida boshlansa ham),
// o'quvchi darslari — guruh muddati, qo'shilgan/chiqqan sana va muzlatish hisobga olingan.
// Jadval bo'lmasa — kunlar bo'yicha. Barcha darslarga qatnashsa — to'liq narx, aks holda
// roundTo ga yaxlitlanadi.
func Compute(period civil.Date, weekdays []int16, m Membership, roundTo int64) Charge {
	c := Charge{BaseAmount: m.Price}
	end := MonthEnd(period)
	perDay := map[int16]int32{}
	for _, wd := range weekdays {
		perDay[wd]++
	}
	byDays := len(weekdays) == 0
	for d := period; !d.After(end); d = d.AddDays(1) {
		n := perDay[d.ISOWeekday()]
		if byDays {
			n = 1
		}
		c.LessonsTotal += n
		if m.counts(d) {
			c.LessonsBilled += n
		}
	}
	switch {
	case c.LessonsTotal == 0 || c.LessonsBilled == 0:
		c.Amount = 0
	case c.LessonsBilled == c.LessonsTotal:
		c.Amount = m.Price
	default:
		c.Amount = roundHalfUp(m.Price*int64(c.LessonsBilled), int64(c.LessonsTotal), roundTo)
	}
	return c
}

// roundHalfUp: num/den ni roundTo ga yaxlitlaydi (0.5 — yuqoriga).
func roundHalfUp(num, den, roundTo int64) int64 {
	if roundTo < 1 {
		roundTo = 1
	}
	q := den * roundTo
	return (num*2 + q) / (2 * q) * roundTo
}

// dayOf period oyining day-kuni.
func dayOf(period civil.Date, day int32) civil.Date {
	return civil.New(period.Year(), period.Month(), int(day))
}

func maxDate(a, b civil.Date) civil.Date {
	if a.After(b) {
		return a
	}
	return b
}
