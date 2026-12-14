// Package validate umumiy kirish ma'lumotlarini tekshirish va normallashtirish.
package validate

import (
	"net/mail"
	"regexp"
	"strings"
)

var (
	slugRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}[a-z0-9]$`)
	phoneRe = regexp.MustCompile(`^\+[0-9]{9,15}$`)
)

// Phone raqamni +998XXXXXXXXX ko'rinishiga keltiradi.
// "90 123 45 67", "998901234567", "+998 (90) 123-45-67" — barchasi qabul qilinadi.
func Phone(s string) (string, bool) {
	var b strings.Builder
	for i, r := range strings.TrimSpace(s) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0:
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '(' || r == ')':
		default:
			return "", false
		}
	}
	p := b.String()
	switch {
	case strings.HasPrefix(p, "+"):
	case len(p) == 9:
		p = "+998" + p
	case strings.HasPrefix(p, "998") && len(p) == 12:
		p = "+" + p
	default:
		p = "+" + p
	}
	return p, phoneRe.MatchString(p)
}

func Slug(s string) bool { return slugRe.MatchString(s) }

func Email(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	a, err := mail.ParseAddress(s)
	return s, err == nil && a.Address == s
}

// Password: kamida 8 belgi, eng ko'pi 128 (argon2 ga juda katta kirish bermaslik uchun).
func Password(s string) bool { return len(s) >= 8 && len(s) <= 128 }

func NonEmpty(s string, max int) bool {
	s = strings.TrimSpace(s)
	return s != "" && len([]rune(s)) <= max
}
