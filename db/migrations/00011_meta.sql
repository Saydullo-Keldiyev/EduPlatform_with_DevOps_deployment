-- +goose Up
-- Meta (Facebook/Instagram) Lead Ads: markaz o'z sahifasini "Facebook bilan ulash" orqali
-- ulaydi; reklama formalaridan lidlar webhook (prod) va zaxira so'rov (har bir necha daqiqada)
-- orqali CRM'ga tushadi.

-- OAuth'dan keyin, sahifa tanlanguncha: foydalanuvchi tokeni (shifrlangan) va sahifalar ro'yxati.
CREATE TABLE meta_connections (
    tenant_id      uuid PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    user_token_enc bytea NOT NULL,
    fb_user_name   text,
    pages          jsonb NOT NULL DEFAULT '[]', -- [{id, name, instagram}] — tokensiz
    created_by     uuid,
    created_at     timestamptz NOT NULL DEFAULT now()
);

-- Ulangan sahifa. Token — sahifaning muddatsiz tokeni (shifrlangan, AAD = tenant_id).
CREATE TABLE meta_pages (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    page_id        text NOT NULL,
    name           text NOT NULL,
    instagram      text, -- bog'langan Instagram biznes akkaunti (username)
    token_enc      bytea NOT NULL,
    status         text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'token_invalid')),
    last_error     text,
    last_polled_at timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, page_id),
    UNIQUE (tenant_id, id)
);

-- Sahifaning lid formalari; har formaga kurs biriktirish mumkin (lidning "qiziqqan kursi").
CREATE TABLE meta_forms (
    tenant_id  uuid NOT NULL,
    page_id    uuid NOT NULL,
    form_id    text NOT NULL,
    name       text NOT NULL,
    status     text NOT NULL DEFAULT 'ACTIVE',
    course     text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, form_id),
    FOREIGN KEY (tenant_id, page_id) REFERENCES meta_pages (tenant_id, id) ON DELETE CASCADE
);

-- Qabul qilingan Meta lidlari: webhook va so'rov bir lidni ikki marta yaratmasin.
CREATE TABLE meta_leads (
    tenant_id  uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    leadgen_id text NOT NULL,
    form_id    text,
    lead_id    uuid,          -- yaratilgan CRM lid (xato bo'lsa NULL)
    error      text,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, leadgen_id)
);

-- Webhook marshruti: Meta faqat page_id yuboradi — qaysi markazga tegishli ekanini topish uchun
-- (RLS'siz, faqat ID'lar; token yo'q). Bitta sahifa faqat bitta markazga ulanadi.
CREATE TABLE meta_page_routes (
    page_id   text PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['meta_connections','meta_pages','meta_forms','meta_leads'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_current_tenant()) WITH CHECK (tenant_id = app_current_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE IF EXISTS meta_page_routes, meta_leads, meta_forms, meta_pages, meta_connections;
