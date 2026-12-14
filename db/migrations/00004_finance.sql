-- +goose Up
-- Moliya: oylik hisob-fakturalar (proporsional), to'lovlar va ularni taqsimlash,
-- xarajatlar, onlayn to'lov tizimlari (Click) va ularning jurnali.
-- Summalar — so'mda, butun son.

-- Markaz moliya sozlamalari (qator bo'lmasa — standart qiymatlar).
CREATE TABLE finance_settings (
    tenant_id              uuid PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    billing_day            int NOT NULL DEFAULT 5 CHECK (billing_day BETWEEN 1 AND 28),
    due_day                int NOT NULL DEFAULT 10 CHECK (due_day BETWEEN 1 AND 28),
    first_invoice_due_days int NOT NULL DEFAULT 5 CHECK (first_invoice_due_days BETWEEN 0 AND 60),
    round_to               int NOT NULL DEFAULT 1000 CHECK (round_to IN (1, 100, 500, 1000)),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    CHECK (due_day >= billing_day)
);

CREATE SEQUENCE invoice_number_seq START 1001;
CREATE SEQUENCE payment_number_seq START 1001;

-- Hisob-faktura: bitta a'zolik (o'quvchi + guruh) uchun bitta oy.
CREATE TABLE invoices (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id           uuid NOT NULL,
    number              bigint NOT NULL DEFAULT nextval('invoice_number_seq') UNIQUE,
    student_id          uuid NOT NULL,
    enrollment_id       uuid NOT NULL,
    group_id            uuid NOT NULL,
    period              date NOT NULL CHECK (extract(day FROM period) = 1), -- oyning 1-kuni
    kind                text NOT NULL CHECK (kind IN ('monthly', 'first_month')),
    lessons_total       int NOT NULL CHECK (lessons_total >= 0), -- oydagi jami darslar (jadval bo'yicha)
    lessons_billed      int NOT NULL CHECK (lessons_billed >= 0), -- o'quvchi uchun hisoblangan darslar
    base_amount         bigint NOT NULL CHECK (base_amount >= 0), -- to'liq oylik narx
    amount              bigint NOT NULL CHECK (amount >= 0),      -- to'lanishi kerak (tuzatishdan keyin)
    paid_amount         bigint NOT NULL DEFAULT 0 CHECK (paid_amount >= 0),
    status              text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'paid', 'cancelled')),
    issued_on           date NOT NULL,
    due_date            date NOT NULL,
    adjustment_reason   text,
    adjusted_by         uuid,
    overdue_notified_at timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (paid_amount <= amount),
    UNIQUE (tenant_id, id),
    UNIQUE (enrollment_id, period),
    FOREIGN KEY (tenant_id, student_id) REFERENCES students (tenant_id, id),
    FOREIGN KEY (tenant_id, enrollment_id) REFERENCES enrollments (tenant_id, id),
    FOREIGN KEY (tenant_id, group_id) REFERENCES groups (tenant_id, id)
);
CREATE INDEX invoices_student_idx ON invoices (tenant_id, student_id, period);
CREATE INDEX invoices_open_idx ON invoices (tenant_id, due_date) WHERE status = 'open';

CREATE TABLE payments (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       uuid NOT NULL,
    number          bigint NOT NULL DEFAULT nextval('payment_number_seq') UNIQUE,
    student_id      uuid NOT NULL,
    amount          bigint NOT NULL CHECK (amount > 0),
    method          text NOT NULL CHECK (method IN ('cash', 'card', 'transfer', 'click', 'payme', 'uzum')),
    status          text NOT NULL DEFAULT 'completed' CHECK (status IN ('completed', 'cancelled')),
    provider_txn_id text, -- to'lov tizimidagi tranzaksiya ID (takroriy yozilmasligi uchun)
    paid_at         timestamptz NOT NULL DEFAULT now(),
    received_by     uuid,
    comment         text,
    cancelled_at    timestamptz,
    cancel_reason   text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, student_id) REFERENCES students (tenant_id, id)
);
CREATE UNIQUE INDEX payments_provider_txn_uniq ON payments (tenant_id, method, provider_txn_id) WHERE provider_txn_id IS NOT NULL;
CREATE INDEX payments_student_idx ON payments (tenant_id, student_id, paid_at DESC);
CREATE INDEX payments_paid_at_idx ON payments (tenant_id, paid_at);

-- Qaysi to'lov qaysi hisob-fakturani qancha yopdi. Taqsimlanmagan qoldiq — o'quvchi balansi.
CREATE TABLE payment_allocations (
    tenant_id  uuid NOT NULL,
    payment_id uuid NOT NULL,
    invoice_id uuid NOT NULL,
    amount     bigint NOT NULL CHECK (amount > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (payment_id, invoice_id),
    FOREIGN KEY (tenant_id, payment_id) REFERENCES payments (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices (tenant_id, id)
);
CREATE INDEX payment_allocations_invoice_idx ON payment_allocations (tenant_id, invoice_id);

CREATE TABLE expenses (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    branch_id  uuid,
    category   text NOT NULL,
    amount     bigint NOT NULL CHECK (amount > 0),
    spent_on   date NOT NULL,
    comment    text,
    created_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id) ON DELETE SET NULL (branch_id)
);
CREATE INDEX expenses_spent_idx ON expenses (tenant_id, spent_on);

-- Markaz ulagan onlayn to'lov tizimlari. Maxfiy kalit shifrlangan holda saqlanadi.
CREATE TABLE payment_providers (
    tenant_id     uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    provider      text NOT NULL CHECK (provider IN ('click', 'payme', 'uzum')),
    is_active     boolean NOT NULL DEFAULT true,
    public_config jsonb NOT NULL DEFAULT '{}',
    secret_enc    bytea NOT NULL,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, provider)
);

-- Click tranzaksiyalari holati (Prepare -> Complete / bekor).
CREATE TABLE click_transactions (
    id             bigserial PRIMARY KEY,
    tenant_id      uuid NOT NULL,
    click_trans_id bigint NOT NULL,
    invoice_id     uuid NOT NULL,
    amount         bigint NOT NULL,
    state          text NOT NULL DEFAULT 'prepared' CHECK (state IN ('prepared', 'completed', 'cancelled')),
    payment_id     uuid,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, click_trans_id),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices (tenant_id, id),
    FOREIGN KEY (tenant_id, payment_id) REFERENCES payments (tenant_id, id)
);

-- To'lov tizimlaridan kelgan har bir so'rov va bizning javob (nizolarni tekshirish uchun).
CREATE TABLE provider_callbacks (
    id         bigserial PRIMARY KEY,
    tenant_id  uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    provider   text NOT NULL,
    action     text NOT NULL,
    request    jsonb NOT NULL,
    response   jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX provider_callbacks_idx ON provider_callbacks (tenant_id, provider, created_at DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['finance_settings','invoices','payments','payment_allocations','expenses',
                           'payment_providers','click_transactions','provider_callbacks'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_current_tenant()) WITH CHECK (tenant_id = app_current_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT USAGE ON SEQUENCE invoice_number_seq, payment_number_seq TO edu_app, edu_worker;

-- +goose Down
DROP TABLE IF EXISTS provider_callbacks, click_transactions, payment_providers, expenses,
    payment_allocations, payments, invoices, finance_settings;
DROP SEQUENCE IF EXISTS invoice_number_seq, payment_number_seq;
