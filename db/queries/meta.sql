-- Meta Lead Ads. meta_page_routes — RLS'siz (webhook marshruti), qolganlari markaz kontekstida.

-- name: UpsertMetaConnection :exec
INSERT INTO meta_connections (tenant_id, user_token_enc, fb_user_name, pages, created_by)
VALUES (app_current_tenant(), $1, $2, $3, $4)
ON CONFLICT (tenant_id) DO UPDATE
SET user_token_enc = EXCLUDED.user_token_enc, fb_user_name = EXCLUDED.fb_user_name, pages = EXCLUDED.pages,
    created_by = EXCLUDED.created_by, created_at = now();

-- name: GetMetaConnection :one
SELECT * FROM meta_connections WHERE tenant_id = app_current_tenant();

-- name: DeleteMetaConnection :exec
DELETE FROM meta_connections WHERE tenant_id = app_current_tenant();

-- name: UpsertMetaPage :one
INSERT INTO meta_pages (tenant_id, page_id, name, instagram, token_enc)
VALUES (app_current_tenant(), $1, $2, $3, $4)
ON CONFLICT (tenant_id, page_id) DO UPDATE
SET name = EXCLUDED.name, instagram = EXCLUDED.instagram, token_enc = EXCLUDED.token_enc,
    status = 'active', last_error = NULL
RETURNING *;

-- name: ListMetaPages :many
SELECT * FROM meta_pages WHERE tenant_id = app_current_tenant() ORDER BY created_at;

-- name: GetMetaPage :one
SELECT * FROM meta_pages WHERE id = $1;

-- name: GetMetaPageByPageID :one
SELECT * FROM meta_pages WHERE page_id = $1;

-- name: DeleteMetaPage :exec
DELETE FROM meta_pages WHERE id = $1;

-- name: SetMetaPageStatus :exec
UPDATE meta_pages SET status = $2, last_error = $3 WHERE id = $1;

-- name: SetMetaPagePolled :exec
UPDATE meta_pages SET last_polled_at = $2, status = 'active', last_error = NULL WHERE id = $1;

-- name: UpsertMetaForm :exec
INSERT INTO meta_forms (tenant_id, page_id, form_id, name, status)
VALUES (app_current_tenant(), $1, $2, $3, $4)
ON CONFLICT (tenant_id, form_id) DO UPDATE SET name = EXCLUDED.name, status = EXCLUDED.status, updated_at = now();

-- name: ListMetaForms :many
SELECT * FROM meta_forms WHERE tenant_id = app_current_tenant() ORDER BY name;

-- name: GetMetaForm :one
SELECT * FROM meta_forms WHERE form_id = $1;

-- name: SetMetaFormCourse :exec
UPDATE meta_forms SET course = $2, updated_at = now() WHERE form_id = $1;

-- name: ClaimMetaLead :execrows
-- Lid hali qabul qilinmagan bo'lsa — 1 (va belgilaydi).
INSERT INTO meta_leads (tenant_id, leadgen_id, form_id) VALUES (app_current_tenant(), $1, $2)
ON CONFLICT DO NOTHING;

-- name: FinishMetaLead :exec
UPDATE meta_leads SET lead_id = $2, error = $3 WHERE leadgen_id = $1;

-- name: MetaLeadStats :one
SELECT count(*) FILTER (WHERE lead_id IS NOT NULL)::int AS received,
       count(*) FILTER (WHERE error IS NOT NULL)::int AS failed,
       coalesce(max(created_at), 'epoch')::timestamptz AS last_at
FROM meta_leads WHERE tenant_id = app_current_tenant();

-- name: RecentMetaErrors :many
SELECT leadgen_id, form_id, error, created_at FROM meta_leads
WHERE tenant_id = app_current_tenant() AND error IS NOT NULL ORDER BY created_at DESC LIMIT 10;

-- name: AddMetaRoute :exec
INSERT INTO meta_page_routes (page_id, tenant_id) VALUES ($1, $2);

-- name: GetMetaRoute :one
SELECT tenant_id FROM meta_page_routes WHERE page_id = $1;

-- name: DeleteMetaRoute :exec
DELETE FROM meta_page_routes WHERE page_id = $1 AND tenant_id = $2;

-- name: PollableMetaPages :many
-- Worker (BYPASSRLS): so'rov navbati yetgan faol sahifalar, faol markazlarda.
SELECT p.id, p.tenant_id FROM meta_pages p JOIN tenants t ON t.id = p.tenant_id
WHERE p.status = 'active' AND t.status IN ('active', 'trial')
  AND (p.last_polled_at IS NULL OR p.last_polled_at < now() - make_interval(secs => sqlc.arg(every_secs)::int))
ORDER BY p.last_polled_at NULLS FIRST
LIMIT 50;
