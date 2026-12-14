-- +goose Up
-- Avtomatlashtirish: tayyor qoidalar (MVP) — markaz har birini yoqadi/o'chiradi va
-- muddatini sozlaydi. Vizual "trigger -> shart -> amal" konstruktori — v2.

-- Markazning ish vaqti. "Lid ishlanmadi" taymeri faqat shu oraliqda yuradi.
CREATE TABLE automation_settings (
    tenant_id  uuid PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    work_days  smallint[] NOT NULL DEFAULT '{1,2,3,4,5,6}', -- ISO: 1 = dushanba ... 7 = yakshanba
    work_start time NOT NULL DEFAULT '09:00',
    work_end   time NOT NULL DEFAULT '19:00',
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (work_end > work_start),
    CHECK (work_days <@ '{1,2,3,4,5,6,7}'::smallint[])
);

-- Qoida sozlamasi. Qator bo'lmasa — qoida yoqilgan, standart parametrlar bilan (kodda).
CREATE TABLE automation_rules (
    tenant_id  uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    key        text NOT NULL CHECK (key IN ('lead_unprocessed', 'trial_reminder', 'trial_followup', 'absence_streak', 'overdue_task')),
    enabled    boolean NOT NULL DEFAULT true,
    params     jsonb NOT NULL DEFAULT '{}',
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, key)
);

-- Qoida bitta holat uchun faqat bir marta ishlashi uchun jurnal (idempotentlik).
CREATE TABLE automation_runs (
    tenant_id  uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    rule_key   text NOT NULL,
    dedupe_key text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, rule_key, dedupe_key)
);

-- Xodimlarga panel bildirishnomalari (qo'ng'iroqcha).
CREATE TABLE notifications (
    id         bigserial PRIMARY KEY,
    tenant_id  uuid NOT NULL,
    user_id    uuid NOT NULL,
    kind       text NOT NULL,
    title      text NOT NULL,
    body       text,
    lead_id    uuid,
    student_id uuid,
    task_id    uuid,
    read_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX notifications_user_idx ON notifications (tenant_id, user_id, id DESC);
CREATE INDEX notifications_unread_idx ON notifications (tenant_id, user_id) WHERE read_at IS NULL;

-- Markaz botiga raqami bilan ulangan xodim: bildirishnomalar Telegram'ga ham keladi.
CREATE TABLE staff_telegram (
    tenant_id uuid NOT NULL,
    user_id   uuid NOT NULL,
    chat_id   bigint NOT NULL,
    tg_name   text,
    is_active boolean NOT NULL DEFAULT true,
    linked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, user_id, chat_id),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX staff_telegram_chat_idx ON staff_telegram (tenant_id, chat_id);

-- Vazifa o'quvchiga ham bog'lanishi mumkin (ketish xavfi, qarzdorlik).
ALTER TABLE tasks ADD COLUMN student_id uuid;
ALTER TABLE tasks ADD FOREIGN KEY (tenant_id, student_id) REFERENCES students (tenant_id, id) ON DELETE CASCADE;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['automation_settings','automation_rules','automation_runs','notifications','staff_telegram'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_current_tenant()) WITH CHECK (tenant_id = app_current_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE tasks DROP COLUMN IF EXISTS student_id;
DROP TABLE IF EXISTS staff_telegram, notifications, automation_runs, automation_rules, automation_settings;
