package tenant

import (
	"net/http/httptest"
	"testing"
)

func TestSlugFromHost(t *testing.T) {
	r := &Resolver{baseDomain: "platforma.uz"}
	cases := map[string]string{
		"najot.platforma.uz":          "najot",
		"najot.platforma.uz:443":      "najot",
		"NAJOT.Platforma.UZ":          "najot",
		"platforma.uz":                "",
		"a.b.platforma.uz":            "",
		"najot.boshqa.uz":             "",
		"najot.platforma.uz.evil.com": "",
	}
	for host, want := range cases {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = host
		if got := r.Slug(req); got != want {
			t.Errorf("Slug(%q) = %q, kutilgan %q", host, got, want)
		}
	}
}

func TestDevHeaderOnlyInDev(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Host = "localhost:8080"
	req.Header.Set("X-Tenant", "demo")

	if got := (&Resolver{baseDomain: "localhost", dev: false}).Slug(req); got != "" {
		t.Errorf("prod rejimda X-Tenant e'tiborsiz qolishi kerak, %q olindi", got)
	}
	if got := (&Resolver{baseDomain: "localhost", dev: true}).Slug(req); got != "demo" {
		t.Errorf("dev rejimda X-Tenant ishlashi kerak, %q olindi", got)
	}
}
