// Package tenancy — yangi o'quv markazini ro'yxatdan o'tkazish (onboarding).
// Bitta tranzaksiyada: markaz, asosiy filial, tizim rollari, markaz egasi va event.
package tenancy

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/modules/crm"
	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
	"eduplatform/internal/platform/subscription"
	"eduplatform/internal/platform/tenant"
	"eduplatform/internal/platform/validate"
)

var (
	ErrSlugTaken    = errors.New("tenancy: slug band")
	ErrPlanNotFound = errors.New("tenancy: tarif topilmadi")
)

type OnboardInput struct {
	Slug       string     `json:"slug"`
	Name       string     `json:"name"`
	Locale     string     `json:"locale"`
	BranchName string     `json:"branch_name"`
	PlanID     *uuid.UUID `json:"plan_id"` // sinov qaysi tarifda; bo'sh — "standard"
	Owner      struct {
		FullName string `json:"full_name"`
		Phone    string `json:"phone"`
		Email    string `json:"email"`
		Password string `json:"password"`
	} `json:"owner"`
}

// Validate maydonlarni normallashtiradi va xatolar ro'yxatini qaytaradi (bo'sh — hammasi joyida).
func (in *OnboardInput) Validate() map[string]string {
	errs := map[string]string{}
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	if !validate.Slug(in.Slug) || tenant.Reserved[in.Slug] {
		errs["slug"] = "invalid"
	}
	in.Name = strings.TrimSpace(in.Name)
	if !validate.NonEmpty(in.Name, 200) {
		errs["name"] = "required"
	}
	if in.Locale == "" {
		in.Locale = "uz"
	}
	if in.Locale != "uz" && in.Locale != "ru" {
		errs["locale"] = "invalid"
	}
	in.BranchName = strings.TrimSpace(in.BranchName)
	if in.BranchName == "" {
		in.BranchName = map[string]string{"uz": "Asosiy filial", "ru": "Главный филиал"}[in.Locale]
	}
	in.Owner.FullName = strings.TrimSpace(in.Owner.FullName)
	if !validate.NonEmpty(in.Owner.FullName, 200) {
		errs["owner.full_name"] = "required"
	}
	if p, ok := validate.Phone(in.Owner.Phone); ok {
		in.Owner.Phone = p
	} else {
		errs["owner.phone"] = "invalid"
	}
	if in.Owner.Email != "" {
		if e, ok := validate.Email(in.Owner.Email); ok {
			in.Owner.Email = e
		} else {
			errs["owner.email"] = "invalid"
		}
	}
	if !validate.Password(in.Owner.Password) {
		errs["owner.password"] = "too_short"
	}
	return errs
}

type OnboardResult struct {
	Tenant   dbq.Tenant
	BranchID uuid.UUID
	OwnerID  uuid.UUID
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Onboard in.Validate() dan o'tgan ma'lumot bilan chaqiriladi.
func (s *Service) Onboard(ctx context.Context, in OnboardInput, actorIP string) (OnboardResult, error) {
	hash, err := auth.HashPassword(in.Owner.Password)
	if err != nil {
		return OnboardResult{}, err
	}
	var res OnboardResult
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		t, err := q.CreateTenant(ctx, dbq.CreateTenantParams{Slug: in.Slug, Name: in.Name, Status: "trial", DefaultLocale: in.Locale})
		if db.IsUniqueViolation(err) {
			return ErrSlugTaken
		}
		if err != nil {
			return err
		}
		res.Tenant = t

		// Shu tranzaksiyaning qolgan qismi yangi markaz kontekstida (RLS).
		if err := db.SetTenant(ctx, tx, t.ID); err != nil {
			return err
		}

		// Obuna: tanlangan tarifda 30 kunlik bepul sinov.
		var plan dbq.Plan
		if in.PlanID != nil {
			plan, err = q.GetPlan(ctx, *in.PlanID)
		} else {
			plan, err = q.GetPlanByKey(ctx, "standard")
		}
		if db.IsNotFound(err) {
			return ErrPlanNotFound
		}
		if err != nil {
			return err
		}
		if _, err := q.CreateSubscription(ctx, dbq.CreateSubscriptionParams{
			TenantID: t.ID, PlanID: plan.ID, PaidUntil: subscription.Today(time.Now()).AddDays(subscription.TrialDays),
		}); err != nil {
			return err
		}

		branch, err := q.CreateBranch(ctx, dbq.CreateBranchParams{TenantID: t.ID, Name: in.BranchName})
		if err != nil {
			return err
		}
		res.BranchID = branch.ID

		var ownerRoleID uuid.UUID
		for _, sr := range auth.SystemRoles {
			name := sr.NameUZ
			if in.Locale == "ru" {
				name = sr.NameRU
			}
			role, err := q.CreateRole(ctx, dbq.CreateRoleParams{TenantID: t.ID, Key: sr.Key, Name: name, IsSystem: true})
			if err != nil {
				return err
			}
			for _, p := range sr.Permissions {
				if err := q.AddRolePermission(ctx, dbq.AddRolePermissionParams{TenantID: t.ID, RoleID: role.ID, Permission: p}); err != nil {
					return err
				}
			}
			if sr.Key == auth.RoleOwner {
				ownerRoleID = role.ID
			}
		}

		if err := crm.SeedTenant(ctx, tx, t.ID, in.Locale); err != nil {
			return err
		}

		var email *string
		if in.Owner.Email != "" {
			email = &in.Owner.Email
		}
		owner, err := q.CreateUser(ctx, dbq.CreateUserParams{
			TenantID: t.ID, Phone: in.Owner.Phone, Email: email, FullName: in.Owner.FullName,
			PasswordHash: hash, Locale: in.Locale,
		})
		if err != nil {
			return err
		}
		res.OwnerID = owner.ID
		if err := q.AssignUserRole(ctx, dbq.AssignUserRoleParams{TenantID: t.ID, UserID: owner.ID, RoleID: ownerRoleID}); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			TenantID: t.ID, Action: "create", Entity: "tenant", EntityID: t.ID.String(),
			Data: map[string]any{"slug": t.Slug, "name": t.Name}, IP: actorIP,
		}); err != nil {
			return err
		}
		return events.Publish(ctx, tx, t.ID, events.TenantCreated, t.ID.String(), map[string]any{
			"slug": t.Slug, "name": t.Name, "owner_id": owner.ID,
		})
	})
	return res, err
}

func (s *Service) List(ctx context.Context, limit, offset int32) ([]dbq.Tenant, error) {
	return dbq.New(s.pool).ListTenants(ctx, dbq.ListTenantsParams{Limit: limit, Offset: offset})
}
