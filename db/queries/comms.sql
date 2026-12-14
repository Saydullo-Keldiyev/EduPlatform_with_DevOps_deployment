-- Kanallar ----------------------------------------------------------------------

-- name: UpsertCommChannel :one
INSERT INTO comm_channels (tenant_id, channel, is_active, public_config, secret_enc, webhook_secret)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (tenant_id, channel) DO UPDATE
    SET is_active = EXCLUDED.is_active, public_config = EXCLUDED.public_config, secret_enc = EXCLUDED.secret_enc,
        webhook_secret = EXCLUDED.webhook_secret, last_update_id = 0, updated_at = now()
RETURNING *;

-- name: GetCommChannel :one
SELECT * FROM comm_channels WHERE channel = $1;

-- name: GetTelegramByWebhook :one
SELECT * FROM comm_channels WHERE channel = 'telegram' AND webhook_secret = $1;

-- name: SetLastUpdateID :exec
UPDATE comm_channels SET last_update_id = $2 WHERE channel = 'telegram' AND tenant_id = $1;

-- Worker (BYPASSRLS): barcha markazlarning faol Telegram botlari (long polling uchun).
-- name: ActiveTelegramChannels :many
SELECT c.*, t.slug, t.name AS tenant_name, t.default_locale
FROM comm_channels c JOIN tenants t ON t.id = c.tenant_id
WHERE c.channel = 'telegram' AND c.is_active AND t.status IN ('active', 'trial')
  AND tenant_has_feature(t.id, 'telegram');

-- Telegram kontaktlar -----------------------------------------------------------

-- Ota-ona yoki o'quvchi telefoni bo'yicha faol o'quvchilar.
-- name: StudentsByPhone :many
SELECT id, full_name, phone, parent_phone FROM students
WHERE status = 'active' AND (parent_phone = $1 OR phone = $1)
ORDER BY full_name;

-- name: UpsertTelegramContact :exec
INSERT INTO telegram_contacts (tenant_id, chat_id, student_id, relation, phone, tg_name)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (tenant_id, chat_id, student_id) DO UPDATE
    SET relation = EXCLUDED.relation, phone = EXCLUDED.phone, tg_name = EXCLUDED.tg_name, is_active = true, linked_at = now();

-- name: ChatStudents :many
SELECT s.id, s.full_name, c.relation
FROM telegram_contacts c JOIN students s ON s.id = c.student_id
WHERE c.chat_id = $1 AND c.is_active
ORDER BY s.full_name;

-- name: StudentChats :many
SELECT chat_id FROM telegram_contacts WHERE student_id = $1 AND is_active;

-- name: DeactivateChat :exec
UPDATE telegram_contacts SET is_active = false WHERE chat_id = $1;

-- name: CountStudentChats :one
SELECT count(*)::int FROM telegram_contacts WHERE student_id = $1 AND is_active;

-- Shablonlar ----------------------------------------------------------------------

-- name: ListTemplates :many
SELECT * FROM message_templates ORDER BY key, locale;

-- name: GetTemplate :one
SELECT * FROM message_templates WHERE key = $1 AND locale = $2;

-- name: UpsertTemplate :one
INSERT INTO message_templates (tenant_id, key, locale, body, telegram, sms_fallback)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (tenant_id, key, locale) DO UPDATE
    SET body = EXCLUDED.body, telegram = EXCLUDED.telegram, sms_fallback = EXCLUDED.sms_fallback, updated_at = now()
RETURNING *;

-- name: DeleteTemplate :exec
DELETE FROM message_templates WHERE key = $1 AND locale = $2;

-- Xabarlar ------------------------------------------------------------------------

-- name: InsertMessage :one
INSERT INTO messages (tenant_id, channel, recipient, student_id, lead_id, broadcast_id, template_key, body)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id;

-- Worker (BYPASSRLS): yuborishga navbatdagi xabarlar.
-- name: ClaimQueuedMessages :many
SELECT * FROM messages
WHERE status = 'queued' AND next_try_at <= now()
ORDER BY id
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: MarkMessageSent :exec
UPDATE messages SET status = 'sent', sent_at = now(), attempts = attempts + 1, provider_id = $2, error = NULL WHERE id = $1;

-- name: MarkMessageRetry :exec
UPDATE messages
SET attempts = attempts + 1, error = sqlc.arg(error),
    next_try_at = now() + make_interval(secs => sqlc.arg(backoff_secs)::int)
WHERE id = sqlc.arg(id);

-- name: MarkMessageFailed :exec
UPDATE messages SET status = 'failed', attempts = attempts + 1, error = $2 WHERE id = $1;

-- name: ListMessages :many
SELECT m.*, s.full_name AS student_name
FROM messages m
LEFT JOIN students s ON s.id = m.student_id
WHERE (sqlc.narg(status)::text IS NULL OR m.status = sqlc.narg(status))
  AND (sqlc.narg(channel)::text IS NULL OR m.channel = sqlc.narg(channel))
  AND (sqlc.narg(student_id)::uuid IS NULL OR m.student_id = sqlc.narg(student_id))
  AND (sqlc.narg(broadcast_id)::uuid IS NULL OR m.broadcast_id = sqlc.narg(broadcast_id))
ORDER BY m.id DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: MessageStats :many
SELECT channel, status, count(*)::int AS total
FROM messages
WHERE created_at >= sqlc.arg(since)
GROUP BY channel, status;

-- Xabarnomalar ----------------------------------------------------------------------

-- name: InsertBroadcast :one
INSERT INTO broadcasts (tenant_id, body, audience, use_sms, created_by)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: SetBroadcastTotal :exec
UPDATE broadcasts SET total = $2 WHERE id = $1;

-- name: ListBroadcasts :many
SELECT b.*,
       (SELECT count(*) FROM messages m WHERE m.broadcast_id = b.id AND m.status = 'sent')::int AS sent,
       (SELECT count(*) FROM messages m WHERE m.broadcast_id = b.id AND m.status = 'failed')::int AS failed
FROM broadcasts b
ORDER BY b.created_at DESC
LIMIT 50;

-- Auditoriya: faol o'quvchilar (guruhlar bo'yicha yoki hammasi; faqat qarzdorlar).
-- name: AudienceStudents :many
SELECT s.id, s.full_name, s.phone, s.parent_phone
FROM students s
WHERE s.status = 'active'
  AND (cardinality(sqlc.arg(group_ids)::uuid[]) = 0 OR EXISTS (
        SELECT 1 FROM enrollments e
        WHERE e.student_id = s.id AND e.status IN ('active', 'frozen') AND e.group_id = ANY (sqlc.arg(group_ids)::uuid[])))
  AND (NOT sqlc.arg(debtors_only)::bool OR EXISTS (
        SELECT 1 FROM invoices i WHERE i.student_id = s.id AND i.status = 'open' AND i.due_date < sqlc.arg(today)::date))
ORDER BY s.full_name;

-- Bot uchun: o'quvchining faol guruhlari va jadvali.
-- name: StudentSchedule :many
SELECT g.name AS group_name, gs.weekday, gs.start_time, gs.end_time, r.name AS room_name
FROM enrollments e
JOIN groups g ON g.id = e.group_id
JOIN group_schedules gs ON gs.group_id = g.id
LEFT JOIN rooms r ON r.id = coalesce(gs.room_id, g.room_id)
WHERE e.student_id = $1 AND e.status = 'active' AND g.status IN ('forming', 'active')
ORDER BY gs.weekday, gs.start_time;
