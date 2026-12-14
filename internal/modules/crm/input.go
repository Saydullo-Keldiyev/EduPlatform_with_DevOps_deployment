package crm

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/validate"
)

var Sources = map[string]bool{
	"manual": true, "web_form": true, "telegram": true, "instagram": true,
	"facebook": true, "phone_call": true, "referral": true, "other": true,
}

type CreateLeadInput struct {
	FullName       string     `json:"full_name"`
	Phone          string     `json:"phone"`
	Email          string     `json:"email"`
	Source         string     `json:"source"`
	SourceDetail   string     `json:"source_detail"`
	CourseInterest string     `json:"course_interest"`
	Comment        string     `json:"comment"`
	BranchID       *uuid.UUID `json:"branch_id"`
	AssignedTo     *uuid.UUID `json:"assigned_to"`
}

// Normalize maydonlarni tozalaydi va xatolarni qaytaradi (nil — hammasi joyida).
func (in *CreateLeadInput) Normalize() ValidationError {
	errs := ValidationError{}
	in.FullName = strings.TrimSpace(in.FullName)
	if !validate.NonEmpty(in.FullName, 200) {
		errs["full_name"] = "required"
	}
	if p, ok := validate.Phone(in.Phone); ok {
		in.Phone = p
	} else {
		errs["phone"] = "invalid"
	}
	if in.Email = strings.TrimSpace(in.Email); in.Email != "" {
		if e, ok := validate.Email(in.Email); ok {
			in.Email = e
		} else {
			errs["email"] = "invalid"
		}
	}
	if in.Source == "" {
		in.Source = "manual"
	}
	if !Sources[in.Source] {
		errs["source"] = "invalid"
	}
	in.SourceDetail = clip(in.SourceDetail, 200)
	in.CourseInterest = clip(in.CourseInterest, 200)
	in.Comment = clip(in.Comment, 2000)
	if len(errs) == 0 {
		return nil
	}
	return errs
}

// UpdateLeadInput — PATCH: faqat yuborilgan (nil bo'lmagan) maydonlar o'zgaradi.
// Bo'sh satr ixtiyoriy maydonni tozalaydi.
type UpdateLeadInput struct {
	FullName       *string    `json:"full_name"`
	Phone          *string    `json:"phone"`
	Email          *string    `json:"email"`
	CourseInterest *string    `json:"course_interest"`
	Comment        *string    `json:"comment"`
	BranchID       *uuid.UUID `json:"branch_id"`
	TrialAt        *time.Time `json:"trial_at"`
	ClearTrial     bool       `json:"clear_trial"`
}

func (in *UpdateLeadInput) Normalize() ValidationError {
	errs := ValidationError{}
	if in.FullName != nil {
		v := strings.TrimSpace(*in.FullName)
		if !validate.NonEmpty(v, 200) {
			errs["full_name"] = "required"
		}
		in.FullName = &v
	}
	if in.Phone != nil {
		if p, ok := validate.Phone(*in.Phone); ok {
			in.Phone = &p
		} else {
			errs["phone"] = "invalid"
		}
	}
	if in.Email != nil {
		v := strings.TrimSpace(*in.Email)
		if v != "" {
			e, ok := validate.Email(v)
			if !ok {
				errs["email"] = "invalid"
			}
			v = e
		}
		in.Email = &v
	}
	if in.CourseInterest != nil {
		v := clip(*in.CourseInterest, 200)
		in.CourseInterest = &v
	}
	if in.Comment != nil {
		v := clip(*in.Comment, 2000)
		in.Comment = &v
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}

// apply joriy lidga o'zgarishlarni qo'llaydi va o'zgargan maydonlar nomini qaytaradi.
func (in UpdateLeadInput) apply(l dbq.Lead) (dbq.UpdateLeadParams, []string) {
	p := dbq.UpdateLeadParams{
		ID: l.ID, FullName: l.FullName, Phone: l.Phone, Email: l.Email, BranchID: l.BranchID,
		CourseInterest: l.CourseInterest, Comment: l.Comment, TrialAt: l.TrialAt,
	}
	var changed []string
	if in.FullName != nil && *in.FullName != l.FullName {
		p.FullName, changed = *in.FullName, append(changed, "full_name")
	}
	if in.Phone != nil && *in.Phone != l.Phone {
		p.Phone, changed = *in.Phone, append(changed, "phone")
	}
	if in.Email != nil && deref(l.Email) != *in.Email {
		p.Email, changed = strPtr(*in.Email), append(changed, "email")
	}
	if in.CourseInterest != nil && deref(l.CourseInterest) != *in.CourseInterest {
		p.CourseInterest, changed = strPtr(*in.CourseInterest), append(changed, "course_interest")
	}
	if in.Comment != nil && deref(l.Comment) != *in.Comment {
		p.Comment, changed = strPtr(*in.Comment), append(changed, "comment")
	}
	if in.BranchID != nil && (!l.BranchID.Valid || l.BranchID.UUID != *in.BranchID) {
		p.BranchID, changed = uuid.NullUUID{UUID: *in.BranchID, Valid: true}, append(changed, "branch_id")
	}
	switch {
	case in.ClearTrial && l.TrialAt != nil:
		p.TrialAt, changed = nil, append(changed, "trial_at")
	case in.TrialAt != nil && (l.TrialAt == nil || !l.TrialAt.Equal(*in.TrialAt)):
		p.TrialAt, changed = in.TrialAt, append(changed, "trial_at")
	}
	return p, changed
}

type CreateTaskInput struct {
	LeadID     *uuid.UUID `json:"lead_id"`
	AssigneeID *uuid.UUID `json:"assignee_id"`
	Kind       string     `json:"kind"`
	Title      string     `json:"title"`
	DueAt      time.Time  `json:"due_at"`
}

func (in *CreateTaskInput) Normalize() ValidationError {
	errs := ValidationError{}
	in.Title = strings.TrimSpace(in.Title)
	if !validate.NonEmpty(in.Title, 300) {
		errs["title"] = "required"
	}
	if in.Kind == "" {
		in.Kind = "other"
	}
	switch in.Kind {
	case "call", "follow_up", "meeting", "other":
	default:
		errs["kind"] = "invalid"
	}
	if in.DueAt.IsZero() {
		errs["due_at"] = "required"
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}

func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nullUUID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func marshal(v map[string]any) ([]byte, error) {
	if v == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(v)
}
