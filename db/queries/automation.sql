-- Avtomatlashtirish. Barcha so'rovlar edu_app (RLS) ulanishida, markaz konteksti bilan;
-- defense in depth uchun tenant_id = app_current_tenant() ham yozilgan.

-- name: GetAutomationSettings :one
SELECT * FROM automation_settings WHERE tenant_id = app_current_tenant();

-- name: UpsertAutomationSettings :one
INSERT INTO automation_settings (tenant_id, work_days, work_start, work_end)
VALUES (app_current_tenant(), sqlc.arg(work_days)::smallint[], sqlc.arg(work_start), sqlc.arg(work_end))
ON CONFLICT (tenant_id) DO UPDATE
SET work_days = EXCLUDED.work_days, work_start = EXCLUDED.work_start, work_end = EXCLUDED.work_end, updated_at = now()
RETURNING *;

-- name: ListAutomationRules :many
SELECT * FROM automation_rules WHERE tenant_id = app_current_tenant();

-- name: UpsertAutomationRule :exec
INSERT INTO automation_rules (tenant_id, key, enabled, params)
VALUES (app_current_tenant(), $1, $2, $3)
ON CONFLICT (tenant_id, key) DO UPDATE
SET enabled = EXCLUDED.enabled, params = EXCLUDED.params, updated_at = now();

-- name: ClaimAutomationRun :execrows
-- Qoida shu holat uchun hali ishlamagan bo'lsa — 1 qaytaradi (va belgilaydi).
INSERT INTO automation_runs (tenant_id, rule_key, dedupe_key)
VALUES (app_current_tenant(), $1, $2)
ON CONFLICT DO NOTHING;

-- name: UsersWithPermission :many
-- Huquqi bor faol xodimlar ('*' va 'modul.*' ham hisobga olinadi), eng eskisi birinchi.
SELECT DISTINCT u.id, u.full_name, u.locale, u.created_at
FROM users u
JOIN user_roles ur ON ur.user_id = u.id
JOIN role_permissions rp ON rp.role_id = ur.role_id
WHERE u.tenant_id = app_current_tenant() AND u.is_active
  AND rp.permission IN (sqlc.arg(perm)::text, '*', split_part(sqlc.arg(perm)::text, '.', 1) || '.*')
ORDER BY u.created_at;

-- name: UsersWithRole :many
SELECT DISTINCT u.id, u.full_name, u.locale, u.created_at
FROM users u
JOIN user_roles ur ON ur.user_id = u.id
JOIN roles r ON r.id = ur.role_id
WHERE u.tenant_id = app_current_tenant() AND u.is_active AND r.key = $1
ORDER BY u.created_at;

-- name: UnprocessedLeads :many
-- Hali hech kim bog'lanmagan ochiq lidlar (oxirgi 7 kun — qoida yoqilganda eski lidlar to'lqini bo'lmasin).
SELECT l.id, l.full_name, l.phone, l.source, l.assigned_to, l.created_at, u.full_name AS assignee_name
FROM leads l
JOIN pipeline_stages ps ON ps.id = l.stage_id
LEFT JOIN users u ON u.id = l.assigned_to
WHERE l.tenant_id = app_current_tenant() AND ps.kind = 'open'
  AND l.first_response_at IS NULL
  AND l.created_at > now() - interval '7 days'
  AND NOT EXISTS (SELECT 1 FROM automation_runs r
                  WHERE r.tenant_id = l.tenant_id AND r.rule_key = 'lead_unprocessed' AND r.dedupe_key = l.id::text)
ORDER BY l.created_at;

-- name: TrialLeadsBetween :many
-- Sinov darsi berilgan oraliqda bo'lgan ochiq lidlar.
SELECT l.id, l.full_name, l.phone, l.trial_at, l.assigned_to, l.course_interest
FROM leads l
JOIN pipeline_stages ps ON ps.id = l.stage_id
WHERE l.tenant_id = app_current_tenant() AND ps.kind = 'open'
  AND l.trial_at IS NOT NULL
  AND l.trial_at >= sqlc.arg(from_ts) AND l.trial_at < sqlc.arg(to_ts)
ORDER BY l.trial_at;

-- name: AbsenceStreaks :many
-- Faol o'quvchilar: guruhdagi oxirgi N ta o'tilgan (belgilangan) darsning hammasida "kelmadi".
-- last_ok — undan oldingi oxirgi "keldi" sanasi: bitta ketma-ketlik uchun qoida bir marta ishlaydi.
WITH marks AS (
    SELECT e.id AS enrollment_id, e.student_id, e.group_id, a.status, l.lesson_date,
           row_number() OVER (PARTITION BY e.id ORDER BY l.lesson_date DESC, l.start_time DESC) AS rn,
           max(l.lesson_date) FILTER (WHERE a.status <> 'absent') OVER (PARTITION BY e.id) AS last_ok
    FROM enrollments e
    JOIN lessons l ON l.group_id = e.group_id AND l.status = 'held'
                  AND l.lesson_date >= e.joined_at AND l.lesson_date > current_date - 90
    JOIN attendance a ON a.lesson_id = l.id AND a.student_id = e.student_id
    WHERE e.tenant_id = app_current_tenant() AND e.status = 'active'
)
SELECT m.enrollment_id, m.student_id, m.group_id, s.full_name AS student_name, g.name AS group_name,
       coalesce(max(m.last_ok), '0001-01-01'::date)::date AS last_ok,
       max(m.lesson_date)::date AS last_absent
FROM marks m
JOIN students s ON s.id = m.student_id
JOIN groups g ON g.id = m.group_id
WHERE m.rn <= sqlc.arg(n)::int
GROUP BY m.enrollment_id, m.student_id, m.group_id, s.full_name, g.name
HAVING count(*) = sqlc.arg(n)::int AND bool_and(m.status = 'absent');

-- name: OverdueInvoicesSince :many
-- To'lanmagan, muddatidan kamida N kun o'tgan hisob-fakturalar (oxirgi 90 kun).
SELECT i.id, i.number, i.student_id, i.amount, i.paid_amount, i.due_date, s.full_name AS student_name, g.name AS group_name
FROM invoices i
JOIN students s ON s.id = i.student_id
JOIN groups g ON g.id = i.group_id
WHERE i.tenant_id = app_current_tenant() AND i.status = 'open' AND i.paid_amount < i.amount
  AND i.due_date <= sqlc.arg(due_before)::date AND i.due_date > sqlc.arg(due_before)::date - 90
  AND NOT EXISTS (SELECT 1 FROM automation_runs r
                  WHERE r.tenant_id = i.tenant_id AND r.rule_key = 'overdue_task' AND r.dedupe_key = i.id::text)
ORDER BY i.due_date;

-- name: CreateAutoTask :one
INSERT INTO tasks (tenant_id, lead_id, student_id, assignee_id, kind, title, due_at)
VALUES (app_current_tenant(), sqlc.narg(lead_id), sqlc.narg(student_id), sqlc.arg(assignee_id), sqlc.arg(kind), sqlc.arg(title), sqlc.arg(due_at))
RETURNING id;

-- name: InsertNotification :one
INSERT INTO notifications (tenant_id, user_id, kind, title, body, lead_id, student_id, task_id)
VALUES (app_current_tenant(), $1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListNotifications :many
SELECT * FROM notifications
WHERE user_id = $1 AND (NOT sqlc.arg(unread_only)::bool OR read_at IS NULL)
ORDER BY id DESC
LIMIT sqlc.arg(lim);

-- name: CountUnreadNotifications :one
SELECT count(*)::int FROM notifications WHERE user_id = $1 AND read_at IS NULL;

-- name: MarkNotificationsRead :exec
UPDATE notifications SET read_at = now()
WHERE user_id = $1 AND read_at IS NULL AND (sqlc.narg(ids)::bigint[] IS NULL OR id = ANY (sqlc.narg(ids)::bigint[]));

-- name: StaffByPhone :many
SELECT id, full_name FROM users WHERE tenant_id = app_current_tenant() AND phone = $1 AND is_active;

-- name: UpsertStaffTelegram :exec
INSERT INTO staff_telegram (tenant_id, user_id, chat_id, tg_name)
VALUES (app_current_tenant(), $1, $2, $3)
ON CONFLICT (tenant_id, user_id, chat_id) DO UPDATE SET is_active = true, tg_name = EXCLUDED.tg_name, linked_at = now();

-- name: StaffChats :many
SELECT chat_id FROM staff_telegram WHERE user_id = $1 AND is_active;

-- name: IsStaffChat :one
SELECT EXISTS (SELECT 1 FROM staff_telegram WHERE chat_id = $1 AND is_active);

-- name: DeactivateStaffChat :exec
UPDATE staff_telegram SET is_active = false WHERE chat_id = $1;

-- name: CountStaffChats :one
SELECT count(*)::int FROM staff_telegram WHERE user_id = $1 AND is_active;

-- name: BotUsername :one
-- Xodimga "botga ulaning" havolasi uchun (bot ulangan bo'lsa).
SELECT coalesce(public_config->>'username', '')::text FROM comm_channels WHERE channel = 'telegram' AND is_active;
