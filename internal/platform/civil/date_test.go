package civil

import (
	"encoding/json"
	"testing"
	"time"
)

func TestJSON(t *testing.T) {
	var v struct {
		A Date  `json:"a"`
		B *Date `json:"b"`
		C *Date `json:"c"`
	}
	if err := json.Unmarshal([]byte(`{"a":"2026-11-30","b":null,"c":"2026-01-02"}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A.String() != "2026-11-30" || v.B != nil || v.C.String() != "2026-01-02" {
		t.Fatalf("o'qish: %+v", v)
	}
	out, _ := json.Marshal(v)
	if string(out) != `{"a":"2026-11-30","b":null,"c":"2026-01-02"}` {
		t.Fatalf("yozish: %s", out)
	}
	if err := json.Unmarshal([]byte(`{"a":"30.11.2026"}`), &v); err == nil {
		t.Fatal("noto'g'ri format rad etilishi kerak")
	}
}

func TestTodayAndWeekday(t *testing.T) {
	// 2026-11-16 21:00 UTC — Toshkentda allaqachon 17-noyabr (seshanba).
	now := time.Date(2026, 11, 16, 21, 0, 0, 0, time.UTC)
	d := Today("Asia/Tashkent", now)
	if d.String() != "2026-11-17" || d.ISOWeekday() != 2 {
		t.Fatalf("bugun: %s, hafta kuni %d", d, d.ISOWeekday())
	}
	if New(2026, 11, 22).ISOWeekday() != 7 {
		t.Fatal("yakshanba 7 bo'lishi kerak")
	}
}
