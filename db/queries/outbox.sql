-- name: InsertOutboxEvent :one
INSERT INTO outbox (tenant_id, event_type, aggregate_id, payload)
VALUES ($1, $2, $3, $4)
RETURNING id;

-- Worker (edu_worker, BYPASSRLS) barcha markazlar eventlarini oladi.
-- name: ClaimOutboxBatch :many
SELECT * FROM outbox
WHERE processed_at IS NULL AND available_at <= now()
ORDER BY id
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxProcessed :exec
UPDATE outbox SET processed_at = now(), attempts = attempts + 1, last_error = NULL WHERE id = $1;

-- name: MarkOutboxRetry :exec
UPDATE outbox
SET attempts = attempts + 1,
    last_error = sqlc.arg(last_error),
    available_at = now() + make_interval(secs => sqlc.arg(backoff_secs)::int)
WHERE id = sqlc.arg(id);

-- Urinishlar tugadi: qayta ishlanmaydi, xato saqlanib qoladi (monitoring uchun).
-- name: MarkOutboxDead :exec
UPDATE outbox SET processed_at = now(), attempts = attempts + 1, last_error = @last_error WHERE id = @id;
