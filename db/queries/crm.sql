-- Voronka ---------------------------------------------------------------------

-- name: CreateStage :one
INSERT INTO pipeline_stages (tenant_id, key, name, kind, position, color)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListStages :many
SELECT * FROM pipeline_stages WHERE is_active ORDER BY position;

-- name: GetStage :one
SELECT * FROM pipeline_stages WHERE id = $1;

-- name: GetFirstOpenStage :one
SELECT * FROM pipeline_stages WHERE is_active AND kind = 'open' ORDER BY position LIMIT 1;

-- name: GetWonStage :one
SELECT * FROM pipeline_stages WHERE is_active AND kind = 'won' ORDER BY position LIMIT 1;

-- name: CountLeadsByStage :many
SELECT stage_id, count(*)::int AS total
FROM leads
WHERE (sqlc.narg(assignee)::uuid IS NULL OR assigned_to = sqlc.narg(assignee)
       OR (sqlc.arg(include_unassigned)::bool AND assigned_to IS NULL))
GROUP BY stage_id;

-- Lidlar ----------------------------------------------------------------------

-- name: CreateLead :one
INSERT INTO leads (tenant_id, branch_id, full_name, phone, email, source, source_detail, stage_id,
                   assigned_to, assigned_at, course_interest, comment, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, CASE WHEN $9::uuid IS NULL THEN NULL ELSE now() END, $10, $11, $12)
RETURNING *;

-- name: GetLead :one
SELECT * FROM leads WHERE id = $1;

-- name: GetLeadForUpdate :one
SELECT * FROM leads WHERE id = $1 FOR UPDATE;

-- Bir xil telefonli, hali yopilmagan lid (dublikat tekshiruvi).
-- name: FindOpenLeadByPhone :one
SELECT l.* FROM leads l
JOIN pipeline_stages s ON s.id = l.stage_id
WHERE l.phone = $1 AND s.kind = 'open'
ORDER BY l.created_at DESC
LIMIT 1;

-- name: ListLeads :many
SELECT l.*, u.full_name AS assignee_name, s.name AS stage_name, s.kind AS stage_kind
FROM leads l
JOIN pipeline_stages s ON s.id = l.stage_id
LEFT JOIN users u ON u.id = l.assigned_to
WHERE (sqlc.narg(assignee)::uuid IS NULL OR l.assigned_to = sqlc.narg(assignee)
       OR (sqlc.arg(include_unassigned)::bool AND l.assigned_to IS NULL))
  AND (sqlc.narg(stage_id)::uuid IS NULL OR l.stage_id = sqlc.narg(stage_id))
  AND (sqlc.narg(source)::text IS NULL OR l.source = sqlc.narg(source))
  AND (sqlc.narg(q)::text IS NULL
       OR l.full_name ILIKE '%' || sqlc.narg(q) || '%'
       OR l.phone LIKE '%' || sqlc.narg(q) || '%')
ORDER BY l.created_at DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: UpdateLead :one
UPDATE leads
SET full_name       = $2,
    phone           = $3,
    email           = $4,
    branch_id       = $5,
    course_interest = $6,
    comment         = $7,
    trial_at        = $8,
    updated_at      = now()
WHERE id = $1
RETURNING *;

-- name: SetLeadStage :one
UPDATE leads
SET stage_id         = sqlc.arg(stage_id),
    lost_reason      = sqlc.narg(lost_reason),
    stage_changed_at = now(),
    converted_at     = CASE WHEN sqlc.arg(won)::bool THEN coalesce(converted_at, now()) ELSE NULL END,
    updated_at       = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: AssignLead :one
UPDATE leads SET assigned_to = $2, assigned_at = now(), updated_at = now() WHERE id = $1 RETURNING *;

-- Hovuzdan olish: faqat hali hech kimga biriktirilmagan bo'lsa (poyga bo'lmaydi).
-- name: ClaimLead :one
UPDATE leads SET assigned_to = $2, assigned_at = now(), updated_at = now()
WHERE id = $1 AND assigned_to IS NULL
RETURNING *;

-- name: UnassignLead :exec
UPDATE leads SET assigned_to = NULL, assigned_at = NULL, updated_at = now() WHERE id = $1;

-- Xodimning ochiq (jarayondagi) lidlari — ishdan ketganda qayta taqsimlash uchun.
-- name: OpenLeadsOf :many
SELECT l.* FROM leads l
JOIN pipeline_stages s ON s.id = l.stage_id
WHERE l.assigned_to = $1 AND s.kind = 'open'
ORDER BY l.created_at
FOR UPDATE OF l;

-- name: GetCrmSettings :one
SELECT * FROM crm_settings WHERE tenant_id = $1;

-- name: UpsertCrmSettings :one
INSERT INTO crm_settings (tenant_id, distribution) VALUES ($1, $2)
ON CONFLICT (tenant_id) DO UPDATE SET distribution = EXCLUDED.distribution, updated_at = now()
RETURNING *;

-- name: MarkLeadFirstResponse :exec
UPDATE leads SET first_response_at = now() WHERE id = $1 AND first_response_at IS NULL;

-- Navbatdagi operator: eng uzoq vaqt lid olmagan, leads.receive huquqi aniq berilgan
-- faol xodim (round-robin). "*" (markaz egasi) avtomatik lid olmaydi.
-- name: NextOperator :one
SELECT u.id
FROM users u
WHERE u.is_active
  AND EXISTS (SELECT 1 FROM user_roles ur JOIN role_permissions rp ON rp.role_id = ur.role_id
              WHERE ur.user_id = u.id AND rp.permission = 'leads.receive')
ORDER BY (SELECT max(l.assigned_at) FROM leads l WHERE l.assigned_to = u.id) NULLS FIRST, u.created_at
LIMIT 1;

-- Bir markazda bir vaqtda kelgan lidlar bitta menejerga tushib qolmasligi uchun.
-- name: LockLeadAssignment :exec
SELECT pg_advisory_xact_lock(hashtext('lead-assign:' || app_current_tenant()::text));

-- name: UserHasPermission :one
SELECT EXISTS (
    SELECT 1 FROM users u
    JOIN user_roles ur ON ur.user_id = u.id
    JOIN role_permissions rp ON rp.role_id = ur.role_id
    WHERE u.id = $1 AND u.is_active AND rp.permission IN ('*', 'leads.*', sqlc.arg(permission)::text)
);

-- Tarix -----------------------------------------------------------------------

-- name: AddLeadActivity :one
INSERT INTO lead_activities (tenant_id, lead_id, actor_id, type, body, data)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListLeadActivities :many
SELECT a.*, u.full_name AS actor_name
FROM lead_activities a
LEFT JOIN users u ON u.id = a.actor_id
WHERE a.lead_id = $1
ORDER BY a.id DESC
LIMIT 200;

-- Vazifalar -------------------------------------------------------------------

-- name: CreateTask :one
INSERT INTO tasks (tenant_id, lead_id, assignee_id, kind, title, due_at, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetTask :one
SELECT * FROM tasks WHERE id = $1;

-- name: ListTasks :many
SELECT t.*, l.full_name AS lead_name, l.phone AS lead_phone, s.full_name AS student_name
FROM tasks t
LEFT JOIN leads l ON l.id = t.lead_id
LEFT JOIN students s ON s.id = t.student_id
WHERE (sqlc.narg(assignee)::uuid IS NULL OR t.assignee_id = sqlc.narg(assignee))
  AND (sqlc.narg(status)::text IS NULL OR t.status = sqlc.narg(status))
  AND (sqlc.narg(lead_id)::uuid IS NULL OR t.lead_id = sqlc.narg(lead_id))
ORDER BY t.due_at
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: SetTaskStatus :one
UPDATE tasks
SET status = $2, done_at = CASE WHEN $2 = 'done' THEN now() ELSE NULL END
WHERE id = $1
RETURNING *;

-- Lid yopilganda (o'quvchi/rad) unga tegishli ochiq vazifalar bekor qilinadi.
-- name: CancelOpenLeadTasks :exec
UPDATE tasks SET status = 'cancelled' WHERE lead_id = $1 AND status = 'open';

-- Hisobot ---------------------------------------------------------------------

-- name: LeadSourceReport :many
SELECT l.source,
       count(*)::int                                   AS total,
       count(*) FILTER (WHERE s.kind = 'won')::int     AS won,
       count(*) FILTER (WHERE s.kind = 'lost')::int    AS lost,
       count(*) FILTER (WHERE s.kind = 'open')::int    AS in_progress,
       coalesce(avg(extract(epoch FROM l.first_response_at - l.created_at)) FILTER (WHERE l.first_response_at IS NOT NULL), 0)::float8
           AS avg_first_response_secs
FROM leads l
JOIN pipeline_stages s ON s.id = l.stage_id
WHERE l.created_at >= sqlc.arg(from_ts) AND l.created_at < sqlc.arg(to_ts)
GROUP BY l.source
ORDER BY total DESC;
