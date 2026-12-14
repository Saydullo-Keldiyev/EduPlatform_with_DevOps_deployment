-- Sozlamalar -------------------------------------------------------------------

-- name: GetFinanceSettings :one
SELECT * FROM finance_settings WHERE tenant_id = $1;

-- name: UpsertFinanceSettings :one
INSERT INTO finance_settings (tenant_id, billing_day, due_day, first_invoice_due_days, round_to)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id) DO UPDATE
    SET billing_day = EXCLUDED.billing_day, due_day = EXCLUDED.due_day,
        first_invoice_due_days = EXCLUDED.first_invoice_due_days, round_to = EXCLUDED.round_to, updated_at = now()
RETURNING *;

-- Hisob-faktura uchun ma'lumot -------------------------------------------------

-- Oy bilan kesishadigan a'zoliklar va ularning amaldagi narxi
-- (shaxsiy narx -> guruh narxi -> kurs narxi).
-- name: BillableEnrollments :many
SELECT e.id, e.tenant_id, e.group_id, e.student_id, e.status, e.joined_at, e.left_at,
       e.frozen_from, e.frozen_until, e.transferred_from,
       g.start_date AS group_start, g.end_date AS group_end,
       coalesce(e.monthly_price, g.monthly_price, c.monthly_price)::bigint AS price
FROM enrollments e
JOIN groups g ON g.id = e.group_id
JOIN courses c ON c.id = g.course_id
WHERE e.tenant_id = app_current_tenant() -- RLS'ga qo'shimcha: BYPASSRLS ulanishda ham faqat shu markaz
  AND e.joined_at <= sqlc.arg(period_end)::date
  AND (e.left_at IS NULL OR e.left_at > sqlc.arg(period_start)::date)
  AND (sqlc.narg(enrollment_id)::uuid IS NULL OR e.id = sqlc.narg(enrollment_id))
ORDER BY e.joined_at;

-- name: InvoiceExists :one
SELECT EXISTS (SELECT 1 FROM invoices WHERE enrollment_id = $1 AND period = $2);

-- name: InsertInvoice :one
INSERT INTO invoices (tenant_id, student_id, enrollment_id, group_id, period, kind, lessons_total,
                      lessons_billed, base_amount, amount, issued_on, due_date)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (enrollment_id, period) DO NOTHING
RETURNING *;

-- Hisob-fakturalar -------------------------------------------------------------

-- name: GetInvoice :one
SELECT * FROM invoices WHERE id = $1;

-- name: GetInvoiceForUpdate :one
SELECT * FROM invoices WHERE id = $1 FOR UPDATE;

-- name: GetInvoiceByNumberForUpdate :one
SELECT * FROM invoices WHERE number = $1 FOR UPDATE;

-- name: ListInvoices :many
SELECT i.*, s.full_name AS student_name, g.name AS group_name
FROM invoices i
JOIN students s ON s.id = i.student_id
JOIN groups g ON g.id = i.group_id
WHERE (sqlc.narg(student_id)::uuid IS NULL OR i.student_id = sqlc.narg(student_id))
  AND (sqlc.narg(status)::text IS NULL OR i.status = sqlc.narg(status))
  AND (sqlc.narg(period)::date IS NULL OR i.period = sqlc.narg(period))
  AND (NOT sqlc.arg(overdue_only)::bool OR (i.status = 'open' AND i.due_date < sqlc.arg(today)::date))
ORDER BY i.period DESC, s.full_name
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- O'quvchining ochiq hisob-fakturalari: eng eskisidan (to'lov shu tartibda taqsimlanadi).
-- name: OpenInvoicesForUpdate :many
SELECT * FROM invoices
WHERE student_id = $1 AND status = 'open'
ORDER BY period, issued_on, number
FOR UPDATE;

-- name: AddInvoicePaid :one
UPDATE invoices
SET paid_amount = paid_amount + sqlc.arg(delta),
    status = CASE WHEN paid_amount + sqlc.arg(delta) >= amount THEN 'paid' ELSE 'open' END,
    updated_at = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: AdjustInvoice :one
UPDATE invoices
SET amount = sqlc.arg(amount),
    status = CASE WHEN paid_amount >= sqlc.arg(amount) THEN 'paid' ELSE 'open' END,
    adjustment_reason = sqlc.arg(reason), adjusted_by = sqlc.arg(adjusted_by), updated_at = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: CancelInvoice :one
UPDATE invoices
SET status = 'cancelled', adjustment_reason = sqlc.arg(reason), adjusted_by = sqlc.arg(adjusted_by), updated_at = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- Muddati o'tgan, hali xabar berilmagan hisob-fakturalar.
-- name: NewlyOverdueInvoices :many
UPDATE invoices
SET overdue_notified_at = now()
WHERE tenant_id = app_current_tenant()
  AND status = 'open' AND due_date < sqlc.arg(today)::date AND overdue_notified_at IS NULL
RETURNING id, student_id, group_id, number, period, amount, paid_amount, due_date;

-- To'lovlar --------------------------------------------------------------------

-- name: InsertPayment :one
INSERT INTO payments (tenant_id, student_id, amount, method, provider_txn_id, paid_at, received_by, comment)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetPaymentForUpdate :one
SELECT * FROM payments WHERE id = $1 FOR UPDATE;

-- name: CancelPayment :one
UPDATE payments SET status = 'cancelled', cancelled_at = now(), cancel_reason = $2 WHERE id = $1 RETURNING *;

-- name: InsertAllocation :exec
INSERT INTO payment_allocations (tenant_id, payment_id, invoice_id, amount) VALUES ($1, $2, $3, $4);

-- name: PaymentAllocations :many
SELECT * FROM payment_allocations WHERE payment_id = $1;

-- name: DeletePaymentAllocations :exec
DELETE FROM payment_allocations WHERE payment_id = $1;

-- Taqsimlanmagan qoldig'i bor to'lovlar (eng eskisidan) — o'quvchi balansi.
-- name: PaymentsWithCredit :many
SELECT p.id, (p.amount - coalesce((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = p.id), 0))::bigint AS remaining
FROM payments p
WHERE p.student_id = $1 AND p.status = 'completed'
  AND p.amount > coalesce((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = p.id), 0)
ORDER BY p.paid_at, p.number
FOR UPDATE OF p;

-- name: ListPayments :many
SELECT p.*, s.full_name AS student_name, u.full_name AS received_by_name
FROM payments p
JOIN students s ON s.id = p.student_id
LEFT JOIN users u ON u.id = p.received_by
WHERE (sqlc.narg(student_id)::uuid IS NULL OR p.student_id = sqlc.narg(student_id))
  AND (sqlc.narg(method)::text IS NULL OR p.method = sqlc.narg(method))
  AND p.paid_at >= sqlc.arg(from_ts) AND p.paid_at < sqlc.arg(to_ts)
ORDER BY p.paid_at DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: StudentBalance :one
SELECT
  coalesce((SELECT sum(i.amount - i.paid_amount) FROM invoices i WHERE i.student_id = $1 AND i.status = 'open'), 0)::bigint AS debt,
  coalesce((SELECT sum(i.amount - i.paid_amount) FROM invoices i WHERE i.student_id = $1 AND i.status = 'open' AND i.due_date < sqlc.arg(today)::date), 0)::bigint AS overdue,
  (coalesce((SELECT sum(p.amount) FROM payments p WHERE p.student_id = $1 AND p.status = 'completed'), 0)
    - coalesce((SELECT sum(a.amount) FROM payment_allocations a JOIN payments p ON p.id = a.payment_id
                WHERE p.student_id = $1 AND p.status = 'completed'), 0))::bigint AS credit;

-- Qarzdorlar: muddati o'tgan ochiq hisob-fakturasi bor o'quvchilar.
-- name: Debtors :many
SELECT s.id AS student_id, s.full_name, s.phone, s.parent_phone,
       sum(i.amount - i.paid_amount)::bigint AS overdue_amount,
       count(*)::int AS invoice_count,
       min(i.due_date)::date AS oldest_due_date,
       string_agg(DISTINCT g.name, ', ')::text AS groups
FROM invoices i
JOIN students s ON s.id = i.student_id
JOIN groups g ON g.id = i.group_id
WHERE i.status = 'open' AND i.due_date < sqlc.arg(today)::date
GROUP BY s.id
ORDER BY overdue_amount DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- Xarajatlar va kassa ---------------------------------------------------------

-- name: InsertExpense :one
INSERT INTO expenses (tenant_id, branch_id, category, amount, spent_on, comment, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListExpenses :many
SELECT * FROM expenses
WHERE spent_on >= sqlc.arg(from_date) AND spent_on < sqlc.arg(to_date)
  AND (sqlc.narg(category)::text IS NULL OR category = sqlc.narg(category))
ORDER BY spent_on DESC, created_at DESC;

-- name: DeleteExpense :one
DELETE FROM expenses WHERE id = $1 RETURNING *;

-- name: CashByMethod :many
SELECT method, count(*)::int AS count, sum(amount)::bigint AS total
FROM payments
WHERE status = 'completed' AND paid_at >= sqlc.arg(from_ts) AND paid_at < sqlc.arg(to_ts)
GROUP BY method
ORDER BY total DESC;

-- name: ExpensesByCategory :many
SELECT category, count(*)::int AS count, sum(amount)::bigint AS total
FROM expenses
WHERE spent_on >= sqlc.arg(from_date) AND spent_on < sqlc.arg(to_date)
GROUP BY category
ORDER BY total DESC;

-- Onlayn to'lov tizimlari -----------------------------------------------------

-- name: UpsertPaymentProvider :one
INSERT INTO payment_providers (tenant_id, provider, is_active, public_config, secret_enc)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id, provider) DO UPDATE
    SET is_active = EXCLUDED.is_active, public_config = EXCLUDED.public_config,
        secret_enc = EXCLUDED.secret_enc, updated_at = now()
RETURNING *;

-- name: GetPaymentProvider :one
SELECT * FROM payment_providers WHERE provider = $1;

-- name: GetClickTransaction :one
SELECT * FROM click_transactions WHERE click_trans_id = $1 FOR UPDATE;

-- name: InsertClickTransaction :one
INSERT INTO click_transactions (tenant_id, click_trans_id, invoice_id, amount)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: SetClickTransactionState :one
UPDATE click_transactions SET state = $2, payment_id = $3, updated_at = now() WHERE id = $1 RETURNING *;

-- name: LogProviderCallback :exec
INSERT INTO provider_callbacks (tenant_id, provider, action, request, response) VALUES ($1, $2, $3, $4, $5);

-- Worker uchun --------------------------------------------------------------------

-- name: ActiveTenants :many
SELECT id, timezone FROM tenants WHERE status IN ('active', 'trial') ORDER BY created_at;
