package iam

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/audit"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/httpx"
	"eduplatform/internal/platform/subscription"
	"eduplatform/internal/platform/tenant"
)

var errLastBranch = errors.New("iam: oxirgi faol filial")

type branchInput struct {
	Name     string  `json:"name"`
	Address  *string `json:"address"`
	IsActive *bool   `json:"is_active"`
}

func (in *branchInput) clean() map[string]string {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		return map[string]string{"name": "required"}
	}
	if in.Address != nil {
		a := strings.TrimSpace(*in.Address)
		if a == "" {
			in.Address = nil
		} else {
			in.Address = &a
		}
	}
	return nil
}

func (h *Handler) branchError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, subscription.ErrBranchLimit):
		httpx.Error(w, r, http.StatusConflict, "branch_limit")
	case errors.Is(err, errLastBranch):
		httpx.Error(w, r, http.StatusConflict, "last_branch")
	case db.IsNotFound(err):
		httpx.Error(w, r, http.StatusNotFound, "not_found")
	default:
		httpx.Internal(w, r, err)
	}
}

// createBranch — yangi filial; tarifdagi faol filiallar limitiga qarab.
func (h *Handler) createBranch(w http.ResponseWriter, r *http.Request) {
	var in branchInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if errs := in.clean(); errs != nil {
		httpx.Validation(w, r, errs)
		return
	}
	t := tenant.MustFromContext(r.Context())
	p, _ := auth.PrincipalFrom(r.Context())
	var out dbq.Branch
	err := db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if err := subscription.CheckBranchLimit(r.Context(), q, t.ID); err != nil {
			return err
		}
		var err error
		if out, err = q.CreateBranch(r.Context(), dbq.CreateBranchParams{TenantID: t.ID, Name: in.Name, Address: in.Address}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{TenantID: t.ID, ActorID: p.UserID, Action: "create", Entity: "branch",
			EntityID: out.ID.String(), Data: in, IP: audit.ClientIP(r)})
	})
	if err != nil {
		h.branchError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// updateBranch — nomi, manzili, faolligi. Qayta faollashtirish limitga kiradi;
// oxirgi faol filialni o'chirib bo'lmaydi.
func (h *Handler) updateBranch(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found")
		return
	}
	var in branchInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if errs := in.clean(); errs != nil {
		httpx.Validation(w, r, errs)
		return
	}
	t := tenant.MustFromContext(r.Context())
	p, _ := auth.PrincipalFrom(r.Context())
	var out dbq.Branch
	err = db.WithTenant(r.Context(), h.pool, t.ID, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := q.GetBranch(r.Context(), id)
		if err != nil {
			return err
		}
		active := cur.IsActive
		if in.IsActive != nil {
			active = *in.IsActive
		}
		switch {
		case !cur.IsActive && active:
			if err := subscription.CheckBranchLimit(r.Context(), q, t.ID); err != nil {
				return err
			}
		case cur.IsActive && !active:
			if n, err := q.CountActiveBranches(r.Context()); err != nil {
				return err
			} else if n <= 1 {
				return errLastBranch
			}
		}
		if out, err = q.UpdateBranch(r.Context(), dbq.UpdateBranchParams{ID: id, Name: in.Name, Address: in.Address, IsActive: active}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{TenantID: t.ID, ActorID: p.UserID, Action: "update", Entity: "branch",
			EntityID: id.String(), Data: in, IP: audit.ClientIP(r)})
	})
	if err != nil {
		h.branchError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
