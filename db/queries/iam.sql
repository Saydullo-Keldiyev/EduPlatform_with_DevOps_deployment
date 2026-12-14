-- Barcha so'rovlar RLS ostida ishlaydi: app.tenant_id o'rnatilmagan bo'lsa natija bo'sh.

-- name: CreateBranch :one
INSERT INTO branches (tenant_id, name, address) VALUES ($1, $2, $3) RETURNING *;

-- name: ListBranches :many
SELECT * FROM branches ORDER BY created_at;

-- name: GetUserByPhone :one
SELECT * FROM users WHERE phone = $1;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: ListUsers :many
SELECT u.*,
       coalesce((SELECT array_agg(r.key ORDER BY r.key) FROM user_roles ur JOIN roles r ON r.id = ur.role_id
                 WHERE ur.user_id = u.id), '{}')::text[] AS role_keys
FROM users u
WHERE (sqlc.narg(role)::text IS NULL OR EXISTS (
          SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE ur.user_id = u.id AND r.key = sqlc.narg(role)))
  AND (sqlc.narg(permission)::text IS NULL OR EXISTS (
          SELECT 1 FROM user_roles ur JOIN role_permissions rp ON rp.role_id = ur.role_id
          WHERE ur.user_id = u.id AND rp.permission = sqlc.narg(permission)))
  AND (NOT sqlc.arg(active_only)::bool OR u.is_active)
ORDER BY u.full_name
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CreateUser :one
INSERT INTO users (tenant_id, phone, email, full_name, password_hash, locale)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: TouchUserLogin :exec
UPDATE users SET last_login_at = now() WHERE id = $1;

-- name: CreateRole :one
INSERT INTO roles (tenant_id, key, name, is_system) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: GetRoleByKey :one
SELECT * FROM roles WHERE key = $1;

-- name: ListRoles :many
SELECT * FROM roles ORDER BY is_system DESC, created_at;

-- name: AddRolePermission :exec
INSERT INTO role_permissions (tenant_id, role_id, permission)
VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: AssignUserRole :exec
INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: GetUserPermissions :many
SELECT DISTINCT rp.permission
FROM user_roles ur
JOIN role_permissions rp ON rp.role_id = ur.role_id
WHERE ur.user_id = $1;

-- name: GetUserRoles :many
SELECT r.key, r.name, ur.branch_id
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id = $1
ORDER BY r.key;

-- name: InsertAudit :exec
INSERT INTO audit_log (tenant_id, actor_id, action, entity, entity_id, data, ip)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- Rollar boshqaruvi ---------------------------------------------------------------

-- name: ListRolesWithStats :many
SELECT r.*,
       coalesce((SELECT array_agg(rp.permission ORDER BY rp.permission) FROM role_permissions rp WHERE rp.role_id = r.id), '{}')::text[] AS permissions,
       (SELECT count(*) FROM user_roles ur JOIN users u ON u.id = ur.user_id WHERE ur.role_id = r.id AND u.is_active)::int AS user_count
FROM roles r
ORDER BY r.is_system DESC, r.created_at;

-- name: GetRoleForUpdate :one
SELECT * FROM roles WHERE id = $1 FOR UPDATE;

-- name: RolePermissions :many
SELECT permission FROM role_permissions WHERE role_id = $1 ORDER BY permission;

-- name: RenameRole :exec
UPDATE roles SET name = $2 WHERE id = $1;

-- name: ClearRolePermissions :exec
DELETE FROM role_permissions WHERE role_id = $1;

-- name: CountRoleUsers :one
SELECT count(*)::int FROM user_roles WHERE role_id = $1;

-- name: DeleteRole :exec
DELETE FROM roles WHERE id = $1;

-- Xodimlar boshqaruvi -------------------------------------------------------------

-- name: GetUserForUpdate :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: UpdateUserProfile :one
UPDATE users SET full_name = $2, locale = $3, is_active = $4, updated_at = now() WHERE id = $1 RETURNING *;

-- name: SetUserPassword :exec
UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1;

-- name: ClearUserRoles :exec
DELETE FROM user_roles WHERE user_id = $1;

-- Boshqa faol markaz egalari soni (oxirgi egasini o'chirib qo'ymaslik uchun).
-- name: CountOtherActiveOwners :one
SELECT count(*)::int FROM users u
WHERE u.is_active AND u.id <> $1
  AND EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE ur.user_id = u.id AND r.key = 'owner');

-- name: GetBranch :one
SELECT * FROM branches WHERE id = $1;

-- name: UpdateBranch :one
UPDATE branches SET name = $2, address = $3, is_active = $4 WHERE id = $1 RETURNING *;

-- name: CountActiveBranches :one
SELECT count(*)::int FROM branches WHERE is_active;
