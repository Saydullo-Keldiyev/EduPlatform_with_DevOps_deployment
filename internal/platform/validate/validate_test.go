package validate

import "testing"

func TestPhone(t *testing.T) {
	ok := map[string]string{
		"901234567":           "+998901234567",
		"90 123 45 67":        "+998901234567",
		"998901234567":        "+998901234567",
		"+998 (90) 123-45-67": "+998901234567",
		"+7 701 123 45 67":    "+77011234567",
	}
	for in, want := range ok {
		got, valid := Phone(in)
		if !valid || got != want {
			t.Errorf("Phone(%q) = %q,%v; kutilgan %q", in, got, valid, want)
		}
	}
	for _, in := range []string{"", "abc", "12", "+998 90 123 45 67 x", "90+1234567"} {
		if _, valid := Phone(in); valid {
			t.Errorf("Phone(%q) rad etilishi kerak edi", in)
		}
	}
}

func TestSlug(t *testing.T) {
	for _, s := range []string{"najot", "it-park", "abc", "m1"} {
		if len(s) >= 3 && !Slug(s) {
			t.Errorf("Slug(%q) qabul qilinishi kerak", s)
		}
	}
	for _, s := range []string{"", "ab", "-abc", "abc-", "Abc", "a_b", "a.b"} {
		if Slug(s) {
			t.Errorf("Slug(%q) rad etilishi kerak", s)
		}
	}
}
