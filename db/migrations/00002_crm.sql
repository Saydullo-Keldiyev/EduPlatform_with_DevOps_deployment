-- +goose Up

-- Voronka bosqichlari: har markaz o'zinikini sozlaydi.
-- kind: open — jarayonda, won — o'quvchi bo'ldi, lost — rad etildi.
CREATE TABLE pipeline_stages (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    key        text, -- tizim bosqichlari uchun barqaror kalit (new, trial, ...)
    name       text NOT NULL,
    kind       text NOT NULL DEFAULT 'open' CHECK (kind IN ('open', 'won', 'lost')),
    position   int NOT NULL,
    color      text NOT NULL DEFAULT '#64748b',
    is_active  boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, key),
    UNIQUE (tenant_id, id)
);

CREATE TABLE leads (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    branch_id         uuid,
    full_name         text NOT NULL,
    phone             text NOT NULL CHECK (phone ~ '^\+[0-9]{9,15}$'),
    email             text,
    source            text NOT NULL CHECK (source IN ('manual', 'web_form', 'telegram', 'instagram', 'facebook', 'phone_call', 'referral', 'other')),
    source_detail     text, -- forma nomi, utm_campaign va h.k.
    stage_id          uuid NOT NULL,
    assigned_to       uuid,
    assigned_at       timestamptz,
    course_interest   text,
    comment           text,
    trial_at          timestamptz,
    lost_reason       text,
    created_by        uuid,
    first_response_at timestamptz,
    stage_changed_at  timestamptz NOT NULL DEFAULT now(),
    converted_at      timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, stage_id) REFERENCES pipeline_stages (tenant_id, id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id) ON DELETE SET NULL (branch_id),
    FOREIGN KEY (tenant_id, assigned_to) REFERENCES users (tenant_id, id) ON DELETE SET NULL (assigned_to),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (created_by)
);
CREATE INDEX leads_stage_idx ON leads (tenant_id, stage_id, created_at DESC);
CREATE INDEX leads_assignee_idx ON leads (tenant_id, assigned_to, created_at DESC);
CREATE INDEX leads_phone_idx ON leads (tenant_id, phone);

-- Lid tarixi (timeline): yaratildi, bosqich o'zgardi, izoh, qo'ng'iroq...
CREATE TABLE lead_activities (
    id         bigserial PRIMARY KEY,
    tenant_id  uuid NOT NULL,
    lead_id    uuid NOT NULL,
    actor_id   uuid, -- NULL = tizim
    type       text NOT NULL CHECK (type IN ('created', 'stage_changed', 'assigned', 'comment', 'call', 'repeat_inquiry', 'updated')),
    body       text,
    data       jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, lead_id) REFERENCES leads (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX lead_activities_lead_idx ON lead_activities (tenant_id, lead_id, id DESC);

-- Vazifalar va eslatmalar (keyinchalik avtomatlashtirish ham shu yerga yozadi).
CREATE TABLE tasks (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    lead_id     uuid,
    assignee_id uuid NOT NULL,
    kind        text NOT NULL DEFAULT 'other' CHECK (kind IN ('call', 'follow_up', 'meeting', 'other')),
    title       text NOT NULL,
    due_at      timestamptz NOT NULL,
    status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done', 'cancelled')),
    created_by  uuid, -- NULL = tizim (avtomatik)
    done_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, lead_id) REFERENCES leads (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, assignee_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX tasks_assignee_open_idx ON tasks (tenant_id, assignee_id, due_at) WHERE status = 'open';
CREATE INDEX tasks_lead_idx ON tasks (tenant_id, lead_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['pipeline_stages','leads','lead_activities','tasks'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_current_tenant()) WITH CHECK (tenant_id = app_current_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Mavjud markazlar uchun standart voronka (yangilari onboarding'da oladi).
INSERT INTO pipeline_stages (tenant_id, key, name, kind, position, color)
SELECT t.id, s.key, CASE WHEN t.default_locale = 'ru' THEN s.name_ru ELSE s.name_uz END, s.kind, s.position, s.color
FROM tenants t
CROSS JOIN (VALUES
    ('new',       'Yangi',          'Новый',          'open', 10, '#3b82f6'),
    ('contacted', 'Aloqa qilindi',  'Связались',      'open', 20, '#8b5cf6'),
    ('trial',     'Sinov dars',     'Пробный урок',   'open', 30, '#f59e0b'),
    ('contract',  'Shartnoma',      'Договор',        'open', 40, '#06b6d4'),
    ('won',       'O''quvchi bo''ldi', 'Стал учеником', 'won',  50, '#22c55e'),
    ('lost',      'Rad etildi',     'Отказ',          'lost', 60, '#ef4444')
) AS s (key, name_uz, name_ru, kind, position, color);

-- +goose Down
DROP TABLE IF EXISTS tasks, lead_activities, leads, pipeline_stages;
