package finance

import (
	"testing"

	"eduplatform/internal/platform/civil"
)

func dt(s string) civil.Date {
	d, err := civil.Parse(s)
	if err != nil {
		panic(err)
	}
	return d
}

// Noyabr 2026: 1-noyabr — yakshanba. Du/Cho/Ju (1,3,5) jadvalida 13 ta dars:
// Du: 2,9,16,23,30; Cho: 4,11,18,25; Ju: 6,13,20,27.
var mwf = []int16{1, 3, 5}

func base() Membership {
	return Membership{Price: 400_000, Joined: dt("2026-10-01"), GroupStart: dt("2026-09-01")}
}

func TestComputeFullMonth(t *testing.T) {
	c := Compute(dt("2026-11-01"), mwf, base(), 1000)
	if c.LessonsTotal != 13 || c.LessonsBilled != 13 || c.Amount != 400_000 {
		t.Fatalf("to'liq oy: %+v", c)
	}
}

func TestComputeJoinedMidMonth(t *testing.T) {
	m := base()
	m.Joined = dt("2026-11-18") // 18,20,23,25,27,30 = 6 dars
	c := Compute(dt("2026-11-01"), mwf, m, 1000)
	// 400000 * 6 / 13 = 184615.38 -> 185000
	if c.LessonsBilled != 6 || c.Amount != 185_000 {
		t.Fatalf("oy o'rtasi: %+v", c)
	}
	c = Compute(dt("2026-11-01"), mwf, m, 1)
	if c.Amount != 184_615 {
		t.Fatalf("1 so'mga yaxlitlash: %d", c.Amount)
	}
}

func TestComputeFreezeLeaveAndGroupBounds(t *testing.T) {
	m := base()
	m.FrozenFrom, m.FrozenUntil = ptr(dt("2026-11-09")), ptr(dt("2026-11-15")) // 9,11,13 chiqadi
	if c := Compute(dt("2026-11-01"), mwf, m, 1); c.LessonsBilled != 10 {
		t.Fatalf("muzlatish: %+v", c)
	}
	m = base()
	m.Left = ptr(dt("2026-11-11")) // 2,4,6,9 = 4 dars (11-dan boshlab yo'q)
	if c := Compute(dt("2026-11-01"), mwf, m, 1); c.LessonsBilled != 4 {
		t.Fatalf("chiqish: %+v", c)
	}
	m = base()
	m.GroupStart, m.Joined = dt("2026-11-16"), dt("2026-11-16") // guruh oy o'rtasida boshlandi: 16..30 = 7 dars
	if c := Compute(dt("2026-11-01"), mwf, m, 1); c.LessonsTotal != 13 || c.LessonsBilled != 7 {
		t.Fatalf("guruh boshlanishi: %+v", c)
	}
	m = base()
	m.FrozenFrom = ptr(dt("2026-10-20")) // muddatsiz muzlatish — butun oy
	if c := Compute(dt("2026-11-01"), mwf, m, 1000); c.Amount != 0 {
		t.Fatalf("butun oy muzlatilgan: %+v", c)
	}
}

func TestComputeNoSchedule(t *testing.T) {
	m := base()
	m.Joined = dt("2026-11-16") // 30 kundan 15 kun
	if c := Compute(dt("2026-11-01"), nil, m, 1000); c.Amount != 200_000 {
		t.Fatalf("jadvalsiz: %+v", c)
	}
}
