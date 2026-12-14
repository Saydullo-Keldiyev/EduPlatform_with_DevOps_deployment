// Package civil — vaqt zonasisiz kalendar sanasi (PostgreSQL `date`).
//
// JSON'da "2026-11-30" ko'rinishida yoziladi va o'qiladi. pgx bilan to'g'ridan-to'g'ri
// ishlaydi (DateScanner / DateValuer), sqlc `date` ustunlarini shu turga moslaydi.
// Ichida UTC yarim tundagi time.Time saqlanadi, shuning uchun Before/After/Equal
// kabi time.Time metodlari to'g'ri ishlaydi.
package civil

import (
	"bytes"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

const layout = time.DateOnly

type Date struct{ time.Time }

// Of time.Time ning kalendar sanasini (o'z vaqt zonasida) oladi.
func Of(t time.Time) Date {
	y, m, d := t.Date()
	return Date{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

func New(y int, m time.Month, d int) Date { return Date{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)} }

func Parse(s string) (Date, error) {
	t, err := time.Parse(layout, s)
	if err != nil {
		return Date{}, fmt.Errorf("sana %q: YYYY-MM-DD kutilgan", s)
	}
	return Date{t}, nil
}

// Today berilgan IANA vaqt zonasidagi bugungi sana (noma'lum zona — UTC).
func Today(tz string, now time.Time) Date {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	return Of(now.In(loc))
}

func (d Date) String() string { return d.Format(layout) }

func (d Date) AddDays(n int) Date { return Date{d.AddDate(0, 0, n)} }

// ISOWeekday: 1 = dushanba ... 7 = yakshanba.
func (d Date) ISOWeekday() int16 {
	if wd := d.Weekday(); wd != time.Sunday {
		return int16(wd)
	}
	return 7
}

func (d Date) Before(o Date) bool { return d.Time.Before(o.Time) }
func (d Date) After(o Date) bool  { return d.Time.After(o.Time) }
func (d Date) Equal(o Date) bool  { return d.Time.Equal(o.Time) }

// Ptr nolga teng bo'lmagan sanaga ko'rsatkich (nol — nil).
func (d Date) Ptr() *Date {
	if d.IsZero() {
		return nil
	}
	return &d
}

func (d Date) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + d.String() + `"`), nil
}

func (d *Date) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) || bytes.Equal(b, []byte(`""`)) {
		*d = Date{}
		return nil
	}
	if len(b) < 2 || b[0] != '"' || b[len(b)-1] != '"' {
		return fmt.Errorf("sana satr bo'lishi kerak")
	}
	v, err := Parse(string(b[1 : len(b)-1]))
	if err != nil {
		return err
	}
	*d = v
	return nil
}

// ScanDate — pgx: bazadan o'qish.
func (d *Date) ScanDate(v pgtype.Date) error {
	if !v.Valid {
		*d = Date{}
		return nil
	}
	if v.InfinityModifier != pgtype.Finite {
		return fmt.Errorf("civil.Date: cheksiz sana qo'llab-quvvatlanmaydi")
	}
	*d = Of(v.Time)
	return nil
}

// DateValue — pgx: bazaga yozish.
func (d Date) DateValue() (pgtype.Date, error) {
	return pgtype.Date{Time: d.Time, Valid: true}, nil
}
