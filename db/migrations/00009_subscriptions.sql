-- +goose Up
-- Platforma obunasi: fiks tariflar (narx, limitlar, modullar), har markazning obunasi
-- (sinov / to'langan muddat, modul istisnolari) va qo'lda qayd etiladigan obuna to'lovlari.
-- Bu jadvallar platforma darajasida (RLS yo'q, tenants kabi); markaz tomonidagi so'rovlar
-- tenant_id bo'yicha aniq filtrlaydi.

CREATE TABLE plans (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    key          text NOT NULL UNIQUE CHECK (key ~ '^[a-z0-9_]{2,30}$'),
    name         text NOT NULL,
    price        bigint NOT NULL CHECK (price >= 0), -- oylik, so'm
    max_students int CHECK (max_students > 0),      -- NULL = cheklanmagan
    max_branches int CHECK (max_branches > 0),
    features     text[] NOT NULL DEFAULT '{}'
                 CHECK (features <@ ARRAY['telegram', 'sms', 'automation', 'online_payments']),
    is_active    boolean NOT NULL DEFAULT true,
    position     int NOT NULL DEFAULT 0,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

INSERT INTO plans (key, name, price, max_students, max_branches, features, position) VALUES
    ('start',    'Start',    300000,  100,  1,    '{telegram}', 1),
    ('standard', 'Standart', 600000,  300,  3,    '{telegram,sms,automation}', 2),
    ('pro',      'Pro',      1200000, NULL, NULL, '{telegram,sms,automation,online_payments}', 3);

CREATE TABLE subscriptions (
    tenant_id         uuid PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    plan_id           uuid NOT NULL REFERENCES plans (id),
    is_trial          boolean NOT NULL DEFAULT true,
    paid_until        date NOT NULL, -- shu kun oxirigacha ishlaydi; keyin 7 kun imtiyoz
    -- Tarifdan tashqari istisno: {"sms": true} — qo'shimcha ochilgan, {"automation": false} — yopilgan
    feature_overrides jsonb NOT NULL DEFAULT '{}',
    suspended_reason  text CHECK (suspended_reason IN ('unpaid', 'manual')),
    note              text,
    updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE subscription_payments (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    plan_id     uuid NOT NULL REFERENCES plans (id),
    amount      bigint NOT NULL CHECK (amount > 0),
    months      int NOT NULL CHECK (months BETWEEN 1 AND 36),
    method      text NOT NULL CHECK (method IN ('bank', 'cash', 'card', 'other')),
    paid_on     date NOT NULL,
    period_from date NOT NULL,
    period_to   date NOT NULL CHECK (period_to >= period_from),
    prev_paid_until date NOT NULL, -- bekor qilinganda qaytarish uchun
    note        text,
    created_by  uuid REFERENCES platform_admins (id) ON DELETE SET NULL,
    cancelled_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX subscription_payments_tenant_idx ON subscription_payments (tenant_id, created_at DESC);

-- Mavjud markazlar: 30 kunlik sinov, Pro tarifida.
INSERT INTO subscriptions (tenant_id, plan_id, is_trial, paid_until)
SELECT t.id, (SELECT id FROM plans WHERE key = 'pro'), true, current_date + 30 FROM tenants t;
UPDATE tenants SET status = 'trial' WHERE status = 'active';

-- Markazda modul ochiqmi: avval istisno, keyin tarif. Obuna bo'lmasa — false.
-- +goose StatementBegin
CREATE FUNCTION tenant_has_feature(t uuid, f text) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT coalesce((
        SELECT coalesce((s.feature_overrides ->> f)::boolean, f = ANY (p.features))
        FROM subscriptions s JOIN plans p ON p.id = s.plan_id
        WHERE s.tenant_id = t
    ), false)
$$;

-- +goose StatementEnd

-- SuperAdmin ro'yxati uchun markazlar bo'yicha foydalanish ko'rsatkichlari. View egasi
-- (migratsiya roli) huquqi bilan ishlaydi, ya'ni RLS'ni chetlab faqat sonlarni beradi.
-- Faqat platforma (SuperAdmin) kodidan chaqiriladi.
CREATE VIEW platform_tenant_usage AS
SELECT t.id AS tenant_id,
       (SELECT count(*)::int FROM students s WHERE s.tenant_id = t.id AND s.status = 'active') AS students,
       (SELECT count(*)::int FROM users u WHERE u.tenant_id = t.id AND u.is_active) AS staff,
       (SELECT count(*)::int FROM leads l WHERE l.tenant_id = t.id AND l.created_at > now() - interval '30 days') AS leads_30d,
       (SELECT count(*)::int FROM messages m WHERE m.tenant_id = t.id AND m.created_at > now() - interval '30 days') AS messages_30d,
       (SELECT max(u.last_login_at) FROM users u WHERE u.tenant_id = t.id) AS last_login_at
FROM tenants t;
REVOKE ALL ON platform_tenant_usage FROM PUBLIC;
GRANT SELECT ON platform_tenant_usage TO edu_app;

-- +goose Down
DROP VIEW IF EXISTS platform_tenant_usage;
DROP FUNCTION IF EXISTS tenant_has_feature(uuid, text);
DROP TABLE IF EXISTS subscription_payments, subscriptions, plans;
