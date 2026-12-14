package iam

// Rollar va xodimlarni boshqarish (RBAC). Himoya qoidalari:
//   - "Markaz egasi" (owner) rolini tahrirlab ham, o'chirib ham bo'lmaydi;
//   - markazda kamida bitta faol egasi qoladi;
//   - hech kim o'zida yo'q huquqni rolga yoki xodimga bera olmaydi;
//   - xodim o'zini faolsizlantira olmaydi va o'z rollarini o'zgartira olmaydi;
//   - egasini faqat egasi tahrirlaydi;
//   - faolsizlantirilgan xodimning ochiq lidlari qayta taqsimlanadi.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/tenant"
	"eduplatform/internal/platform/validate"
)

// LeadReassigner — CRM: ishdan ketgan xodimning lidlarini qayta taqsimlash.
type LeadReassigner interface {
	ReassignFrom(ctx context.Context, tx pgx.Tx, tenantID, userID, actorID uuid.UUID) (int, error)
}

var (
	errEscalation = errors.New("iam: o'zida yo'q huquqni berish")
	errNotFound   = errors.New("iam: topilmadi")
)

type stateError struct{ code string }

func (e *stateError) Error() string { return "iam: " + e.code }

// CanGrant: actor bu huquqni boshqaga bera oladimi — o'zida bo'lsa.
// Istisno: leads.receive (avtomatik lid olish) — bu imtiyoz emas, vazifa; barcha
// lidlarni boshqaradigan xodim (leads.read_all) operator tayinlay oladi.
func CanGrant(actor auth.Principal, perm string) bool {
	if actor.Can(perm) {
		return true
	}
	return perm == auth.PermLeadsReceive && actor.Can(auth.PermLeadsReadAll)
}

// checkGrant: actor rolning har bir huquqini bera olishi kerak.
func checkGrant(actor auth.Principal, perms []string) error {
	for _, p := range perms {
		if !CanGrant(actor, p) {
			return errEscalation
		}
	}
	return nil
}

// assignRoles xodimga rollarni beradi (eskilarini o'chirmaydi), huquqlarni tekshirib.
func assignRoles(ctx context.Context, q *dbq.Queries, tenantID, userID uuid.UUID, actor auth.Principal, roles []roleAssignment) error {
	for _, ra := range roles {
		role, err := q.GetRoleByKey(ctx, ra.Key)
		if db.IsNotFound(err) {
			return errRoleNotFound
		}
		if err != nil {
			return err
		}
		perms, err := q.RolePermissions(ctx, role.ID)
		if err != nil {
			return err
		}
		if err := checkGrant(actor, perms); err != nil {
			return err
		}
		branch := uuid.NullUUID{}
		if ra.BranchID != nil {
			branch = uuid.NullUUID{UUID: *ra.BranchID, Valid: true}
		}
		if err := q.AssignUserRole(ctx, dbq.AssignUserRoleParams{TenantID: tenantID, UserID: userID, RoleID: role.ID, BranchID: branch}); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) roleRoutes(r chi.Router) {
	manage := auth.Require(auth.PermRolesManage)
	r.With(auth.Require(auth.PermRolesManage, auth.PermUsersRead)).Get("/permissions", h.listPermissions)
	r.With(manage).Post("/roles", h.createRole)
	r.With(manage).Patch("/roles/{id}", h.updateRole)
	r.With(manage).Delete("/roles/{id}", h.deleteRole)
	r.With(auth.Require(auth.PermUsersWrite)).Patch("/users/{id}", h.updateUser)
	r.With(auth.Require(auth.PermUsersWrite)).Post("/users/{id}/password", h.setPassword)
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var st *stateError
	var verr validationErr
	switch {
	case errors.As(err, &verr):
		httpx.Validation(w, r, verr)
	case errors.As(err, &st):
		httpx.Error(w, r, http.StatusConflict, st.code)
	case errors.Is(err, errEscalation):
		httpx.Error(w, r, http.StatusForbidden, "forbidden")
	case errors.Is(err, errRoleNotFound):
		httpx.Error(w, r, http.StatusUnprocessableEntity, "role_not_found")
	case errors.Is(err, errNotFound):
		httpx.Error(w, r, http.StatusNotFound, "not_found")
	case db.IsFKViolation(err):
		httpx.Validation(w, r, map[string]string{"roles.branch_id": "invalid"})
	default:
		httpx.Internal(w, r, err)
	}
}

type validationErr map[string]string

func (v validationErr) Error() string { return "iam: validatsiya" }

func pathUUID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found")
	}
	return id, err == nil
}

func (h *Handler) listPermissions(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]any{"items": auth.Catalog})
}

func (h *Handler) listRoles(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	var roles []dbq.ListRolesWithStatsRow
	err := db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		var err error
		roles, err = dbq.New(tx).ListRolesWithStats(r.Context())
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": roles})
}

type roleInput struct {
	Name        *string  `json:"name"`
	Permissions []string `json:"permissions"`
}

// normPerms: katalogda bor, takrorsiz, tartiblangan.
func normPerms(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, p := range in {
		if !auth.InCatalog(p) {
			return nil, validationErr{"permissions": "invalid"}
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out, nil
}

func setRolePerms(ctx context.Context, q *dbq.Queries, tenantID, roleID uuid.UUID, perms []string) error {
	if err := q.ClearRolePermissions(ctx, roleID); err != nil {
		return err
	}
	for _, p := range perms {
		if err := q.AddRolePermission(ctx, dbq.AddRolePermissionParams{TenantID: tenantID, RoleID: roleID, Permission: p}); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) createRole(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	p, _ := auth.PrincipalFrom(r.Context())
	var in roleInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	var role dbq.Role
	err := func() error {
		if in.Name == nil || !validate.NonEmpty(*in.Name, 80) {
			return validationErr{"name": "required"}
		}
		perms, err := normPerms(in.Permissions)
		if err != nil {
			return err
		}
		if err := checkGrant(p, perms); err != nil {
			return err
		}
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		return db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			var err error
			role, err = q.CreateRole(r.Context(), dbq.CreateRoleParams{TenantID: t.ID, Key: "r_" + hex.EncodeToString(b), Name: strings.TrimSpace(*in.Name)})
			if err != nil {
				return err
			}
			if err := setRolePerms(r.Context(), q, t.ID, role.ID, perms); err != nil {
				return err
			}
			return audit.Record(r.Context(), tx, audit.Entry{TenantID: t.ID, ActorID: p.UserID, Action: "create", Entity: "role",
				EntityID: role.ID.String(), Data: map[string]any{"name": role.Name, "permissions": perms}, IP: audit.ClientIP(r)})
		})
	}()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, role)
}

func (h *Handler) updateRole(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	p, _ := auth.PrincipalFrom(r.Context())
	id, ok := pathUUID(w, r)
	var in roleInput
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	err := db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		role, err := q.GetRoleForUpdate(r.Context(), id)
		if db.IsNotFound(err) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if role.Key == auth.RoleOwner {
			return &stateError{"role_protected"}
		}
		data := map[string]any{}
		if in.Name != nil {
			if !validate.NonEmpty(*in.Name, 80) {
				return validationErr{"name": "required"}
			}
			if err := q.RenameRole(r.Context(), dbq.RenameRoleParams{ID: id, Name: strings.TrimSpace(*in.Name)}); err != nil {
				return err
			}
			data["name"] = *in.Name
		}
		if in.Permissions != nil {
			perms, err := normPerms(in.Permissions)
			if err != nil {
				return err
			}
			// Yangi va olib tashlanayotgan huquqlar ham actor'da bo'lishi kerak
			// (aks holda o'zidan yuqori rolni "kesib" qo'yishi mumkin).
			old, err := q.RolePermissions(r.Context(), id)
			if err != nil {
				return err
			}
			if err := checkGrant(p, append(perms, old...)); err != nil {
				return err
			}
			if err := setRolePerms(r.Context(), q, t.ID, id, perms); err != nil {
				return err
			}
			data["permissions"] = perms
		}
		return audit.Record(r.Context(), tx, audit.Entry{TenantID: t.ID, ActorID: p.UserID, Action: "update", Entity: "role",
			EntityID: id.String(), Data: data, IP: audit.ClientIP(r)})
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.listRoles(w, r)
}

func (h *Handler) deleteRole(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	p, _ := auth.PrincipalFrom(r.Context())
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	err := db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		role, err := q.GetRoleForUpdate(r.Context(), id)
		if db.IsNotFound(err) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if role.IsSystem {
			return &stateError{"role_protected"}
		}
		n, err := q.CountRoleUsers(r.Context(), id)
		if err != nil {
			return err
		}
		if n > 0 {
			return &stateError{"role_in_use"}
		}
		if err := q.DeleteRole(r.Context(), id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{TenantID: t.ID, ActorID: p.UserID, Action: "delete", Entity: "role",
			EntityID: id.String(), Data: map[string]any{"name": role.Name}, IP: audit.ClientIP(r)})
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type userUpdate struct {
	FullName *string           `json:"full_name"`
	Locale   *string           `json:"locale"`
	IsActive *bool             `json:"is_active"`
	Roles    *[]roleAssignment `json:"roles"` // berilsa — rollar to'liq almashtiriladi
}

func hasRole(rows []dbq.GetUserRolesRow, key string) bool {
	for _, r := range rows {
		if r.Key == key {
			return true
		}
	}
	return false
}

func (h *Handler) updateUser(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	p, _ := auth.PrincipalFrom(r.Context())
	id, ok := pathUUID(w, r)
	var in userUpdate
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	reassigned := 0
	err := db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		u, err := q.GetUserForUpdate(r.Context(), id)
		if db.IsNotFound(err) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		current, err := q.GetUserRoles(r.Context(), id)
		if err != nil {
			return err
		}
		wasOwner := hasRole(current, auth.RoleOwner)
		if wasOwner && !p.Can(auth.PermAll) {
			return errEscalation // egasini faqat egasi tahrirlaydi
		}
		if id == p.UserID && ((in.IsActive != nil && !*in.IsActive) || in.Roles != nil) {
			return &stateError{"cannot_edit_self"}
		}

		prof := dbq.UpdateUserProfileParams{ID: id, FullName: u.FullName, Locale: u.Locale, IsActive: u.IsActive}
		if in.FullName != nil {
			if !validate.NonEmpty(*in.FullName, 200) {
				return validationErr{"full_name": "required"}
			}
			prof.FullName = strings.TrimSpace(*in.FullName)
		}
		if in.Locale != nil {
			if *in.Locale != "uz" && *in.Locale != "ru" {
				return validationErr{"locale": "invalid"}
			}
			prof.Locale = *in.Locale
		}
		if in.IsActive != nil {
			prof.IsActive = *in.IsActive
		}
		stillOwner := wasOwner
		if in.Roles != nil {
			// Olib tashlanayotgan rollar ham actor huquqlari doirasida bo'lsin.
			for _, cr := range current {
				role, err := q.GetRoleByKey(r.Context(), cr.Key)
				if err != nil {
					return err
				}
				perms, err := q.RolePermissions(r.Context(), role.ID)
				if err != nil {
					return err
				}
				if err := checkGrant(p, perms); err != nil {
					return err
				}
			}
			stillOwner = slices.ContainsFunc(*in.Roles, func(ra roleAssignment) bool { return ra.Key == auth.RoleOwner })
		}
		if wasOwner && (!stillOwner || !prof.IsActive) {
			n, err := q.CountOtherActiveOwners(r.Context(), id)
			if err != nil {
				return err
			}
			if n == 0 {
				return &stateError{"last_owner"}
			}
		}

		if _, err := q.UpdateUserProfile(r.Context(), prof); err != nil {
			return err
		}
		if in.Roles != nil {
			if err := q.ClearUserRoles(r.Context(), id); err != nil {
				return err
			}
			if err := assignRoles(r.Context(), q, t.ID, id, p, *in.Roles); err != nil {
				return err
			}
		}
		// Ishdan ketdi — ochiq lidlari boshqa operatorlarga (yoki hovuzga).
		if u.IsActive && !prof.IsActive && h.leads != nil {
			if reassigned, err = h.leads.ReassignFrom(r.Context(), tx, t.ID, id, p.UserID); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{TenantID: t.ID, ActorID: p.UserID, Action: "update", Entity: "user",
			EntityID: id.String(), Data: map[string]any{"changes": in, "reassigned_leads": reassigned}, IP: audit.ClientIP(r)})
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "reassigned_leads": reassigned})
}

func (h *Handler) setPassword(w http.ResponseWriter, r *http.Request) {
	t := tenant.MustFromContext(r.Context())
	p, _ := auth.PrincipalFrom(r.Context())
	id, ok := pathUUID(w, r)
	var in struct {
		Password string `json:"password"`
	}
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	if !validate.Password(in.Password) {
		httpx.Validation(w, r, map[string]string{"password": "too_short"})
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	err = db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := q.GetUserForUpdate(r.Context(), id); db.IsNotFound(err) {
			return errNotFound
		} else if err != nil {
			return err
		}
		roles, err := q.GetUserRoles(r.Context(), id)
		if err != nil {
			return err
		}
		if hasRole(roles, auth.RoleOwner) && !p.Can(auth.PermAll) {
			return errEscalation
		}
		if err := q.SetUserPassword(r.Context(), dbq.SetUserPasswordParams{ID: id, PasswordHash: hash}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{TenantID: t.ID, ActorID: p.UserID, Action: "reset_password", Entity: "user",
			EntityID: id.String(), IP: audit.ClientIP(r)})
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
