package db_test

// Integratsion test: markazlar ma'lumotini ajratish (RLS) haqiqiy PostgreSQL'da tekshiriladi.
// Yo'l xaritasidagi darvoza: "to'lovlar va markazlar ma'lumotini ajratish testlardan o'tdi".
//
//	TEST_DATABASE_URL        — edu_app (RLS ga bo'ysunadi)
//	TEST_WORKER_DATABASE_URL — edu_worker (outbox uchun)
// O'rnatilmagan bo'lsa test o'tkazib yuboriladi.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"eduplatform/internal/modules/tenancy"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/events"
)

func connect(t *testing.T, env string) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv(env)
	if url == "" {
		t.Skipf("%s o'rnatilmagan — integratsion test o'tkazib yuborildi", env)
	}
	pool, err := db.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func onboard(t *testing.T, pool *pgxpool.Pool, phone string) tenancy.OnboardResult {
	t.Helper()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	var in tenancy.OnboardInput
	in.Slug, in.Name = "t-"+hex.EncodeToString(b), "Test markaz"
	in.Owner.FullName, in.Owner.Phone, in.Owner.Password = "Egasi", phone, "test-parol-123"
	if errs := in.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	res, err := tenancy.NewService(pool).Onboard(context.Background(), in, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM tenants WHERE id = $1", res.Tenant.ID); err != nil {
			t.Errorf("tozalash: %v", err)
		}
	})
	return res
}

func TestTenantIsolation(t *testing.T) {
	ctx := context.Background()
	pool := connect(t, "TEST_DATABASE_URL")
	a := onboard(t, pool, "+998900000001")
	b := onboard(t, pool, "+998900000002")

	t.Run("markaz faqat o'z xodimlarini ko'radi", func(t *testing.T) {
		err := db.WithTenant(ctx, pool, a.Tenant.ID, func(tx pgx.Tx) error {
			users, err := dbq.New(tx).ListUsers(ctx, dbq.ListUsersParams{Lim: 100})
			if err != nil {
				return err
			}
			if len(users) != 1 || users[0].ID != a.OwnerID {
				t.Errorf("A markaz %d ta xodim ko'rdi, faqat o'z egasini ko'rishi kerak", len(users))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("boshqa markaz yozuvini ID bo'yicha ham ololmaydi", func(t *testing.T) {
		err := db.WithTenant(ctx, pool, a.Tenant.ID, func(tx pgx.Tx) error {
			_, err := dbq.New(tx).GetUser(ctx, b.OwnerID)
			return err
		})
		if !db.IsNotFound(err) {
			t.Fatalf("B egasi A kontekstida topilmasligi kerak, err=%v", err)
		}
	})

	t.Run("markaz konteksti yo'q — hech narsa ko'rinmaydi", func(t *testing.T) {
		err := db.Tx(ctx, pool, func(tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("kontekstsiz %d ta qator ko'rindi", n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("boshqa markaz nomidan yozib bo'lmaydi", func(t *testing.T) {
		err := db.WithTenant(ctx, pool, a.Tenant.ID, func(tx pgx.Tx) error {
			_, err := dbq.New(tx).CreateUser(ctx, dbq.CreateUserParams{
				TenantID: b.Tenant.ID, Phone: "+998900000099", FullName: "Bosqinchi", PasswordHash: "x", Locale: "uz",
			})
			return err
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("RLS WITH CHECK xatosi kutilgan (42501), olindi: %v", err)
		}
	})

	t.Run("WHERE siz UPDATE faqat o'z markaziga tegadi", func(t *testing.T) {
		err := db.WithTenant(ctx, pool, a.Tenant.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE users SET full_name = 'O''zgartirildi'")
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		err = db.WithTenant(ctx, pool, b.Tenant.ID, func(tx pgx.Tx) error {
			u, err := dbq.New(tx).GetUser(ctx, b.OwnerID)
			if err == nil && u.FullName != "Egasi" {
				t.Errorf("B markaz xodimi o'zgarib qoldi: %q", u.FullName)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("tizim rollari va egasi huquqlari yaratilgan", func(t *testing.T) {
		err := db.WithTenant(ctx, pool, a.Tenant.ID, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			roles, err := q.ListRoles(ctx)
			if err != nil {
				return err
			}
			if len(roles) != 6 { // owner, admin, sales_head, operator, teacher, cashier
				t.Errorf("6 ta tizim roli kutilgan, %d ta", len(roles))
			}
			perms, err := q.GetUserPermissions(ctx, a.OwnerID)
			if err != nil {
				return err
			}
			if len(perms) != 1 || perms[0] != "*" {
				t.Errorf("egasi huquqlari: %v", perms)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestOutboxRelay(t *testing.T) {
	ctx := context.Background()
	pool := connect(t, "TEST_DATABASE_URL")
	workerPool := connect(t, "TEST_WORKER_DATABASE_URL")
	a := onboard(t, pool, "+998900000003")

	relay := events.NewRelay(workerPool)
	var got []events.Event
	relay.On(events.TenantCreated, func(_ context.Context, e events.Event) error {
		if e.TenantID == a.Tenant.ID {
			got = append(got, e)
		}
		return nil
	})
	for {
		n, err := relay.ProcessBatch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	if len(got) != 1 {
		t.Fatalf("tenant.created eventi 1 marta kelishi kerak, %d marta keldi", len(got))
	}

	// Qayta ishlangan event ikkinchi marta berilmaydi.
	got = nil
	if _, err := relay.ProcessBatch(ctx); err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatal("event qayta yetkazildi")
	}
}
