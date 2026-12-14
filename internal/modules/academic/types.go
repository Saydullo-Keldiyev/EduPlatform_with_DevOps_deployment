package academic

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"eduplatform/internal/platform/civil"
)

var (
	ErrNotFound  = errors.New("academic: topilmadi")
	ErrForbidden = errors.New("academic: ruxsat yo'q")
)

// ValidationError maydon -> xato kodi.
type ValidationError map[string]string

func (v ValidationError) Error() string {
	return fmt.Sprintf("academic: validatsiya: %v", map[string]string(v))
}

// ConflictError — xona yoki o'qituvchi shu vaqtda band.
type ConflictError struct{ Items []Conflict }

type Conflict struct {
	GroupID   uuid.UUID `json:"group_id"`
	GroupName string    `json:"group_name"`
	Weekday   int16     `json:"weekday"`
	StartTime string    `json:"start_time"`
	EndTime   string    `json:"end_time"`
	Room      bool      `json:"room"`    // xona band
	Teacher   bool      `json:"teacher"` // o'qituvchi band
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("academic: jadval to'qnashuvi (%d)", len(e.Items))
}

// StateError — amal joriy holatda mumkin emas (masalan, yopilgan guruhga yozish).
type StateError struct{ Code string }

func (e *StateError) Error() string { return "academic: " + e.Code }

// Actor — amalni bajaruvchi xodim.
type Actor struct {
	UserID uuid.UUID
	// CanReadAll: groups.read_all — barcha guruhlar. Aks holda faqat o'zi o'qituvchi
	// bo'lgan guruhlar va ulardagi o'quvchilar.
	CanReadAll bool
	// CanReadAllLeads: liddan o'quvchiga o'tkazishda lidni ko'rish huquqi.
	CanReadAllLeads bool
	IP              string
}

func (a Actor) teacherScope() uuid.NullUUID {
	if a.CanReadAll {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: a.UserID, Valid: true}
}

// --- Vaqt va sana -------------------------------------------------------------

// Clock "HH:MM" ko'rinishidagi kun vaqti.
func parseClock(s string) (pgtype.Time, bool) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return pgtype.Time{}, false
	}
	return pgtype.Time{Microseconds: int64(t.Hour()*3600+t.Minute()*60) * 1e6, Valid: true}, true
}

func formatClock(t pgtype.Time) string {
	if !t.Valid {
		return ""
	}
	m := t.Microseconds / 6e7
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

// Date — kalendar sanasi, JSON'da "2026-11-20".
type Date = civil.Date

func datePtr(d *Date) *Date {
	if d == nil || d.IsZero() {
		return nil
	}
	v := *d
	return &v
}

func strPtr(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func nullUUID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func trim(s string) string { return strings.TrimSpace(s) }
