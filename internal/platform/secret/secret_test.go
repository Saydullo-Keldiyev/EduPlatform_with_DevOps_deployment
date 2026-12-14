package secret

import (
	"bytes"
	"testing"
)

const testKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=" // 32 bayt

func TestSealOpen(t *testing.T) {
	b, err := New(testKey)
	if err != nil {
		t.Fatal(err)
	}
	s, err := b.Seal([]byte("click-secret"), []byte("tenant-a"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(s, []byte("click-secret")) {
		t.Fatal("ochiq matn shifrlanmagan")
	}
	got, err := b.Open(s, []byte("tenant-a"))
	if err != nil || string(got) != "click-secret" {
		t.Fatalf("ochish: %q %v", got, err)
	}
	if _, err := b.Open(s, []byte("tenant-b")); err == nil {
		t.Fatal("boshqa markaz konteksti bilan ochilmasligi kerak")
	}
	if _, err := New("qisqa"); err == nil {
		t.Fatal("noto'g'ri kalit rad etilishi kerak")
	}
}
