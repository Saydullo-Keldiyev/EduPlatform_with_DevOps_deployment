// Package db PostgreSQL ulanishi va markaz (tenant) kontekstidagi tranzaksiyalar.
//
// Asosiy qoida: markaz ma'lumotiga tegadigan har qanday so'rov WithTenant ichida
// bajariladi. U tranzaksiya boshida app.tenant_id ni o'rnatadi va PostgreSQL RLS
// faqat shu markaz qatorlarini ko'rsatadi. WHERE tenant_id = ... unutilsa ham
// boshqa markaz ma'lumoti sizib chiqmaydi.
package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("db url: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db ping: %w", err)
	}
	return pool, nil
}

// WithTenant fn ni tenantID markazi kontekstidagi tranzaksiyada bajaradi.
// fn xato qaytarsa tranzaksiya bekor qilinadi.
func WithTenant(ctx context.Context, pool *pgxpool.Pool, tenantID uuid.UUID, fn func(pgx.Tx) error) error {
	if tenantID == uuid.Nil {
		return errors.New("db.WithTenant: tenantID bo'sh")
	}
	return Tx(ctx, pool, func(tx pgx.Tx) error {
		if err := SetTenant(ctx, tx, tenantID); err != nil {
			return err
		}
		return fn(tx)
	})
}

// SetTenant ochiq tranzaksiyani markaz kontekstiga o'tkazadi (tranzaksiya oxirigacha).
// Odatda WithTenant ishlatiladi; bu faqat markaz o'sha tranzaksiyada yaratilganda kerak.
func SetTenant(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) error {
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenantID.String()); err != nil {
		return fmt.Errorf("set tenant: %w", err)
	}
	return nil
}

// Tx markazga bog'lanmagan (platforma darajasidagi) tranzaksiya.
// RLS jadvallaridan bu yerda hech narsa ko'rinmaydi.
func Tx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // commit'dan keyin no-op
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func IsNotFound(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// IsUniqueViolation unique cheklov buzilganini bildiradi (ixtiyoriy: aniq cheklov nomi).
func IsUniqueViolation(err error, constraint ...string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return len(constraint) == 0 || pgErr.ConstraintName == constraint[0]
}

// IsFKViolation tashqi kalit cheklovi buzilganini bildiradi.
func IsFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
