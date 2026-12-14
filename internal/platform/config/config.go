// Package config ilova sozlamalarini muhit o'zgaruvchilaridan (va ixtiyoriy .env fayldan) o'qiydi.
package config

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"
)

type Config struct {
	Env        string // dev | prod
	HTTPAddr   string
	BaseDomain string // masalan: platforma.uz (dev: localhost)
	// Obuna to'lovi uchun platforma bilan bog'lanish (markaz panelida ko'rsatiladi)
	SupportContact string

	DatabaseURL        string // edu_app: RLS ga bo'ysunadi
	WorkerDatabaseURL  string // edu_worker: outbox uchun BYPASSRLS
	MigrateDatabaseURL string // edu_owner: faqat migratsiyalar

	RedisURL   string
	SessionTTL time.Duration

	SecretKey string // to'lov tizimlari kalitlarini shifrlash (base64, 32 bayt)

	TelegramMode   string // polling (dev) | webhook (prod)
	TelegramAPIURL string // bo'sh — https://api.telegram.org
	EskizAPIURL    string // bo'sh — https://notify.eskiz.uz/api

	// TenantURL — markaz panelining manzili, {slug} o'rniga subdomen:
	// dev: http://{slug}.localhost:3100, prod: https://{slug}.<BASE_DOMAIN>
	TenantURL string

	// Meta (Facebook/Instagram) Lead Ads — platformaning bitta ilovasi.
	MetaAppID       string
	MetaAppSecret   string
	MetaVerifyToken string // webhook tasdiqlash (Meta ilova sozlamasida ham shu qiymat)
	MetaRedirectURL string // OAuth qaytish manzili (Meta ilovada ro'yxatga olinadi)
	MetaGraphURL    string
	MetaDialogURL   string
}

// TenantPanelURL — markaz panelining to'liq manzili.
func (c Config) TenantPanelURL(slug string) string {
	return strings.ReplaceAll(c.TenantURL, "{slug}", slug)
}

func (c Config) IsDev() bool { return c.Env == "dev" }

// Load .env faylini (agar bo'lsa) yuklaydi, keyin sozlamalarni o'qiydi.
// Muhitda allaqachon bor o'zgaruvchilar .env tomonidan almashtirilmaydi.
func Load() (Config, error) {
	_ = loadDotEnv(".env")

	ttl, err := time.ParseDuration(get("SESSION_TTL", "720h"))
	if err != nil {
		return Config{}, fmt.Errorf("SESSION_TTL: %w", err)
	}
	c := Config{
		Env:                get("APP_ENV", "dev"),
		HTTPAddr:           get("HTTP_ADDR", ":8080"),
		BaseDomain:         strings.ToLower(get("BASE_DOMAIN", "localhost")),
		SupportContact:     get("PLATFORM_SUPPORT", ""),
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		WorkerDatabaseURL:  os.Getenv("WORKER_DATABASE_URL"),
		MigrateDatabaseURL: os.Getenv("MIGRATE_DATABASE_URL"),
		RedisURL:           get("REDIS_URL", "redis://localhost:6380/0"),
		SessionTTL:         ttl,
		SecretKey:          os.Getenv("SECRET_KEY"),
		TelegramAPIURL:     os.Getenv("TELEGRAM_API_URL"),
		EskizAPIURL:        os.Getenv("ESKIZ_API_URL"),
		MetaAppID:          os.Getenv("META_APP_ID"),
		MetaAppSecret:      os.Getenv("META_APP_SECRET"),
		MetaVerifyToken:    os.Getenv("META_VERIFY_TOKEN"),
		MetaGraphURL:       get("META_GRAPH_URL", "https://graph.facebook.com/v21.0"),
		MetaDialogURL:      get("META_DIALOG_URL", "https://www.facebook.com/v21.0/dialog/oauth"),
	}
	dev := c.Env == "dev"
	c.TenantURL = get("TENANT_URL", map[bool]string{true: "http://{slug}.localhost:3100", false: "https://{slug}." + c.BaseDomain}[dev])
	c.MetaRedirectURL = get("META_REDIRECT_URL", map[bool]string{
		true: "http://localhost:3100/api/v1/meta/oauth/callback", false: "https://" + c.BaseDomain + "/api/v1/meta/oauth/callback",
	}[dev])
	c.TelegramMode = get("TELEGRAM_MODE", map[bool]string{true: "polling", false: "webhook"}[c.Env == "dev"])
	if c.TelegramMode != "polling" && c.TelegramMode != "webhook" {
		return Config{}, fmt.Errorf("TELEGRAM_MODE polling yoki webhook bo'lishi kerak")
	}
	if c.Env != "dev" && c.Env != "prod" {
		return Config{}, fmt.Errorf("APP_ENV dev yoki prod bo'lishi kerak, %q berildi", c.Env)
	}
	return c, nil
}

// Require bo'sh qolmasligi kerak bo'lgan qiymatlarni tekshiradi.
func Require(pairs ...string) error {
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] == "" {
			return fmt.Errorf("%s o'rnatilmagan", pairs[i])
		}
	}
	return nil
}

func get(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, v)
		}
	}
	return sc.Err()
}
