-- name: GetTenantBySlug :one
SELECT * FROM tenants WHERE slug = $1;

-- name: GetTenant :one
SELECT * FROM tenants WHERE id = $1;

-- name: CreateTenant :one
INSERT INTO tenants (slug, name, status, default_locale)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListTenants :many
SELECT * FROM tenants ORDER BY created_at DESC LIMIT $1 OFFSET $2;

-- name: GetPlatformAdminByEmail :one
SELECT * FROM platform_admins WHERE email = $1;

-- name: GetPlatformAdmin :one
SELECT * FROM platform_admins WHERE id = $1;

-- name: UpsertPlatformAdmin :one
INSERT INTO platform_admins (email, full_name, password_hash)
VALUES ($1, $2, $3)
ON CONFLICT (email) DO UPDATE
    SET full_name = EXCLUDED.full_name, password_hash = EXCLUDED.password_hash, is_active = true
RETURNING *;
