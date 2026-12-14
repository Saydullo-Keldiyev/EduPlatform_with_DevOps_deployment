package auth

import (
	"strings"
	"testing"
)

func TestPasswordHashVerify(t *testing.T) {
	h, err := HashPassword("to'g'ri-parol-123")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$") {
		t.Fatalf("kutilmagan format: %s", h)
	}
	if ok, err := VerifyPassword("to'g'ri-parol-123", h); err != nil || !ok {
		t.Fatalf("to'g'ri parol rad etildi: ok=%v err=%v", ok, err)
	}
	if ok, _ := VerifyPassword("noto'g'ri", h); ok {
		t.Fatal("noto'g'ri parol qabul qilindi")
	}
	h2, _ := HashPassword("to'g'ri-parol-123")
	if h == h2 {
		t.Fatal("tuz (salt) har safar yangi bo'lishi kerak")
	}
	if _, err := VerifyPassword("x", "buzilgan"); err == nil {
		t.Fatal("buzilgan xesh xato qaytarishi kerak")
	}
}

func TestCan(t *testing.T) {
	set := func(xs ...string) map[string]struct{} { return toSet(xs) }
	cases := []struct {
		perms []string
		perm  string
		want  bool
	}{
		{[]string{PermAll}, PermPaymentsWrite, true},
		{[]string{"leads.*"}, PermLeadsWrite, true},
		{[]string{"leads.*"}, PermPaymentsRead, false},
		{[]string{PermLeadsRead}, PermLeadsRead, true},
		{[]string{PermLeadsRead}, PermLeadsReadAll, false},
		{nil, PermUsersRead, false},
	}
	for _, c := range cases {
		if got := Can(set(c.perms...), c.perm); got != c.want {
			t.Errorf("Can(%v, %q) = %v, kutilgan %v", c.perms, c.perm, got, c.want)
		}
	}
}

func TestSystemRolesHaveOwner(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range SystemRoles {
		if seen[r.Key] {
			t.Fatalf("takroriy rol: %s", r.Key)
		}
		seen[r.Key] = true
	}
	if !seen[RoleOwner] {
		t.Fatal("owner roli bo'lishi shart")
	}
}
