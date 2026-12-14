-- +goose Up
-- Aloqa: har markazning o'z Telegram boti va Eskiz SMS akkaunti, ota-onalar Telegram
-- kontaktlari, xabar shablonlari, xabarlar navbati/jurnali va ommaviy xabarnomalar.

-- Markaz ulagan kanallar. Bot tokeni va Eskiz paroli shifrlangan (SECRET_KEY).
CREATE TABLE comm_channels (
    tenant_id     uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    channel       text NOT NULL CHECK (channel IN ('telegram', 'sms')),
    is_active     boolean NOT NULL DEFAULT true,
    public_config jsonb NOT NULL DEFAULT '{}',
    secret_enc    bytea NOT NULL,
    -- Telegram webhook yo'lidagi maxfiy qism va Telegram'ning secret_token sarlavhasi
    webhook_secret text,
    -- long polling (dev) uchun oxirgi qabul qilingan update_id
    last_update_id bigint NOT NULL DEFAULT 0,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, channel)
);
CREATE UNIQUE INDEX comm_channels_webhook_idx ON comm_channels (webhook_secret) WHERE webhook_secret IS NOT NULL;

-- Botga ulangan ota-ona (yoki o'quvchi). Bir chat — bir nechta farzand bo'lishi mumkin.
CREATE TABLE telegram_contacts (
    id         bigserial PRIMARY KEY,
    tenant_id  uuid NOT NULL,
    chat_id    bigint NOT NULL,
    student_id uuid NOT NULL,
    relation   text NOT NULL CHECK (relation IN ('parent', 'student')),
    phone      text NOT NULL,
    tg_name    text,
    is_active  boolean NOT NULL DEFAULT true, -- botni bloklasa — false
    linked_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, chat_id, student_id),
    FOREIGN KEY (tenant_id, student_id) REFERENCES students (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX telegram_contacts_student_idx ON telegram_contacts (tenant_id, student_id) WHERE is_active;

-- Shablonlar: qator bo'lmasa — standart matn (kodda). {student}, {amount} kabi o'rinbosarlar.
CREATE TABLE message_templates (
    tenant_id    uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    key          text NOT NULL,
    locale       text NOT NULL CHECK (locale IN ('uz', 'ru')),
    body         text NOT NULL CHECK (length(body) BETWEEN 1 AND 1000),
    telegram     boolean NOT NULL DEFAULT true,
    sms_fallback boolean NOT NULL DEFAULT false, -- Telegram'da bo'lmasa SMS
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, key, locale)
);

CREATE TABLE broadcasts (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    body       text NOT NULL,
    audience   jsonb NOT NULL,
    use_sms    boolean NOT NULL DEFAULT false,
    total      int NOT NULL DEFAULT 0,
    created_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id)
);

-- Xabarlar navbati va jurnali. Worker 'queued' larni yuboradi.
CREATE TABLE messages (
    id            bigserial PRIMARY KEY,
    tenant_id     uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    channel       text NOT NULL CHECK (channel IN ('telegram', 'sms')),
    recipient     text NOT NULL, -- chat_id yoki +998... telefon
    student_id    uuid,
    lead_id       uuid,
    broadcast_id  uuid,
    template_key  text,
    body          text NOT NULL,
    status        text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sent', 'failed')),
    attempts      int NOT NULL DEFAULT 0,
    error         text,
    provider_id   text,
    next_try_at   timestamptz NOT NULL DEFAULT now(),
    created_at    timestamptz NOT NULL DEFAULT now(),
    sent_at       timestamptz
);
CREATE INDEX messages_queue_idx ON messages (next_try_at, id) WHERE status = 'queued';
CREATE INDEX messages_tenant_idx ON messages (tenant_id, created_at DESC);
CREATE INDEX messages_student_idx ON messages (tenant_id, student_id, created_at DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['comm_channels','telegram_contacts','message_templates','broadcasts','messages'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_current_tenant()) WITH CHECK (tenant_id = app_current_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE IF EXISTS messages, broadcasts, message_templates, telegram_contacts, comm_channels;
