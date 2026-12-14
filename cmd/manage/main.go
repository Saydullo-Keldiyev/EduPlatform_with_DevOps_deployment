// manage — ma'muriy buyruqlar:
//
//	manage migrate up|down|status|reset
//	manage create-superadmin -email a@b.uz -name "Ism" -password ...
//	manage seed-demo            (faqat dev: "demo" markazi, DEV_DEMO_* sozlamalaridan)
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	migrations "eduplatform/db"
	"eduplatform/internal/modules/tenancy"
	"eduplatform/internal/platform/auth"
	"eduplatform/internal/platform/config"
	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
	"eduplatform/internal/platform/validate"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "xato:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("buyruq kerak: migrate | create-superadmin | seed-demo")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()

	switch args[0] {
	case "migrate":
		return migrate(cfg, args[1:])
	case "create-superadmin":
		fs := flag.NewFlagSet("create-superadmin", flag.ExitOnError)
		email := fs.String("email", "", "email")
		name := fs.String("name", "", "to'liq ism")
		password := fs.String("password", "", "parol (kamida 8 belgi)")
		_ = fs.Parse(args[1:])
		return createSuperadmin(ctx, cfg, *email, *name, *password)
	case "seed-demo":
		if !cfg.IsDev() {
			return errors.New("seed-demo faqat APP_ENV=dev da")
		}
		if err := createSuperadmin(ctx, cfg, os.Getenv("DEV_SUPERADMIN_EMAIL"), "Dev SuperAdmin", os.Getenv("DEV_SUPERADMIN_PASSWORD")); err != nil {
			return err
		}
		return seedDemo(ctx, cfg)
	default:
		return fmt.Errorf("noma'lum buyruq %q", args[0])
	}
}

func migrate(cfg config.Config, args []string) error {
	if err := config.Require("MIGRATE_DATABASE_URL", cfg.MigrateDatabaseURL); err != nil {
		return err
	}
	cmd := "up"
	if len(args) > 0 {
		cmd = args[0]
	}
	if cmd == "reset" && !cfg.IsDev() {
		return errors.New("reset faqat APP_ENV=dev da")
	}
	sqlDB, err := sql.Open("pgx", cfg.MigrateDatabaseURL)
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	goose.SetBaseFS(migrations.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	return goose.RunContext(context.Background(), cmd, sqlDB, "migrations")
}

func createSuperadmin(ctx context.Context, cfg config.Config, email, name, password string) error {
	email, ok := validate.Email(email)
	if !ok {
		return errors.New("email noto'g'ri")
	}
	if !validate.Password(password) {
		return errors.New("parol kamida 8 belgi bo'lishi kerak")
	}
	if strings.TrimSpace(name) == "" {
		return errors.New("-name kerak")
	}
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	a, err := dbq.New(pool).UpsertPlatformAdmin(ctx, dbq.UpsertPlatformAdminParams{Email: email, FullName: name, PasswordHash: hash})
	if err != nil {
		return err
	}
	fmt.Println("SuperAdmin tayyor:", a.Email)
	return nil
}

func seedDemo(ctx context.Context, cfg config.Config) error {
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	var in tenancy.OnboardInput
	in.Slug, in.Name, in.Locale = "demo", "Demo o'quv markazi", "uz"
	in.Owner.FullName = "Demo Egasi"
	in.Owner.Phone = os.Getenv("DEV_DEMO_OWNER_PHONE")
	in.Owner.Password = os.Getenv("DEV_DEMO_OWNER_PASSWORD")
	if errs := in.Validate(); len(errs) > 0 {
		return fmt.Errorf("DEV_DEMO_* sozlamalari noto'g'ri: %v", errs)
	}
	res, err := tenancy.NewService(pool).Onboard(ctx, in, "")
	if errors.Is(err, tenancy.ErrSlugTaken) {
		fmt.Println("demo markazi allaqachon bor")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Println("demo markazi yaratildi:", res.Tenant.Slug, "egasi:", in.Owner.Phone)
	return nil
}
