-- Platforma (SuperAdmin) va obuna. Jadvallar RLS'siz; markaz so'rovlari tenant_id bilan.

-- name: ListPlans :many
SELECT * FROM plans ORDER BY position, price;

-- name: GetPlan :one
SELECT * FROM plans WHERE id = $1;

-- name: GetPlanByKey :one
SELECT * FROM plans WHERE key = $1;

-- name: CreatePlan :one
INSERT INTO plans (key, name, price, max_students, max_branches, features, is_active, position)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: UpdatePlan :one
UPDATE plans
SET name = $2, price = $3, max_students = $4, max_branches = $5, features = $6, is_active = $7, position = $8, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: CreateSubscription :one
INSERT INTO subscriptions (tenant_id, plan_id, is_trial, paid_until)
VALUES ($1, $2, true, $3)
RETURNING *;

-- name: GetSubscription :one
SELECT s.*, p.key AS plan_key, p.name AS plan_name, p.price AS plan_price, p.max_students, p.max_branches, p.features AS plan_features,
       t.status AS tenant_status
FROM subscriptions s
JOIN plans p ON p.id = s.plan_id
JOIN tenants t ON t.id = s.tenant_id
WHERE s.tenant_id = $1;

-- name: GetSubscriptionForUpdate :one
SELECT * FROM subscriptions WHERE tenant_id = $1 FOR UPDATE;

-- name: UpdateSubscription :one
UPDATE subscriptions
SET plan_id = $2, is_trial = $3, paid_until = $4, feature_overrides = $5, suspended_reason = $6, note = $7, updated_at = now()
WHERE tenant_id = $1
RETURNING *;

-- name: SetTenantStatus :exec
UPDATE tenants SET status = $2, updated_at = now() WHERE id = $1;

-- name: InsertSubscriptionPayment :one
INSERT INTO subscription_payments (tenant_id, plan_id, amount, months, method, paid_on, period_from, period_to, prev_paid_until, note, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: ListSubscriptionPayments :many
SELECT sp.*, p.name AS plan_name, a.full_name AS created_by_name
FROM subscription_payments sp
JOIN plans p ON p.id = sp.plan_id
LEFT JOIN platform_admins a ON a.id = sp.created_by
WHERE sp.tenant_id = $1
ORDER BY sp.created_at DESC;

-- name: GetSubscriptionPayment :one
SELECT * FROM subscription_payments WHERE id = $1;

-- name: LatestSubscriptionPayment :one
SELECT * FROM subscription_payments WHERE tenant_id = $1 AND cancelled_at IS NULL ORDER BY created_at DESC LIMIT 1;

-- name: CancelSubscriptionPayment :exec
UPDATE subscription_payments SET cancelled_at = now() WHERE id = $1;

-- name: PlatformTenants :many
SELECT t.id, t.slug, t.name, t.status, t.created_at,
       s.plan_id, p.name AS plan_name, p.price AS plan_price, s.is_trial, s.paid_until, s.suspended_reason,
       u.students, u.staff, u.leads_30d, u.messages_30d, u.last_login_at
FROM tenants t
JOIN subscriptions s ON s.tenant_id = t.id
JOIN plans p ON p.id = s.plan_id
JOIN platform_tenant_usage u ON u.tenant_id = t.id
ORDER BY t.created_at DESC;

-- name: PaymentsSum :one
SELECT coalesce(sum(amount), 0)::bigint FROM subscription_payments
WHERE cancelled_at IS NULL AND paid_on >= sqlc.arg(from_date)::date AND paid_on < sqlc.arg(to_date)::date;

-- name: SubscriptionsToSuspend :many
-- Imtiyoz muddati (7 kun) ham tugagan, hali to'xtatilmagan markazlar.
SELECT s.tenant_id FROM subscriptions s JOIN tenants t ON t.id = s.tenant_id
WHERE t.status <> 'suspended' AND s.paid_until + 7 < sqlc.arg(today)::date;

-- name: TenantHasFeature :one
SELECT tenant_has_feature($1, $2)::boolean;

-- name: StudentLimit :one
-- Tarif bo'yicha faol o'quvchilar limiti va hozirgi soni (NULL limit — cheklanmagan).
SELECT p.max_students, (SELECT count(*)::int FROM students st WHERE st.tenant_id = s.tenant_id AND st.status = 'active') AS active
FROM subscriptions s JOIN plans p ON p.id = s.plan_id
WHERE s.tenant_id = $1;

-- name: SetSuspension :exec
UPDATE subscriptions SET suspended_reason = $2, updated_at = now() WHERE tenant_id = $1;

-- name: ClearSuspension :exec
UPDATE subscriptions SET suspended_reason = NULL, updated_at = now() WHERE tenant_id = $1;

-- name: BranchLimit :one
-- Tarif bo'yicha faol filiallar limiti (NULL — cheklanmagan).
SELECT p.max_branches FROM subscriptions s JOIN plans p ON p.id = s.plan_id WHERE s.tenant_id = $1;

-- name: GetPlatformSetting :one
SELECT value FROM platform_settings WHERE key = $1;

-- name: SetPlatformSetting :exec
INSERT INTO platform_settings (key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now();
