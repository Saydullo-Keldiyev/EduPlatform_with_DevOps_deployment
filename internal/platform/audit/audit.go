// Package audit — kim, qachon, nimani o'zgartirdi. Yozuv biznes o'zgarish bilan
// bitta tranzaksiyada qo'shiladi.
package audit

import (
	"context"
	"encoding/json"
	"net"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/db/dbq"
)

type Entry struct {
	TenantID uuid.UUID
	ActorID  uuid.UUID // uuid.Nil — tizim yoki SuperAdmin
	Action   string    // masalan: "create", "update", "login"
	Entity   string    // masalan: "user", "tenant"
	EntityID string
	Data     any
	IP       string
}

func Record(ctx context.Context, tx pgx.Tx, e Entry) error {
	data := []byte("{}")
	if e.Data != nil {
		b, err := json.Marshal(e.Data)
		if err != nil {
			return err
		}
		data = b
	}
	return dbq.New(tx).InsertAudit(ctx, dbq.InsertAuditParams{
		TenantID: e.TenantID,
		ActorID:  uuid.NullUUID{UUID: e.ActorID, Valid: e.ActorID != uuid.Nil},
		Action:   e.Action,
		Entity:   e.Entity,
		EntityID: strPtr(e.EntityID),
		Data:     data,
		Ip:       strPtr(e.IP),
	})
}

// ClientIP chi RealIP middleware'idan keyin r.RemoteAddr dan IP ni oladi.
func ClientIP(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
