"use client";

import { Plus, Trash2 } from "lucide-react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useState } from "react";
import { InvoiceTable } from "@/components/FinanceDialogs";
import { Button, Card, ErrorBox, Field, Input, Loader, Modal, PageHeader, Select, Stat, Table, Tabs, Td } from "@/components/ui";
import { del, post, put, qs, type List } from "@/lib/api";
import { addDays, date, dateTime, daysBetween, money, monthLabel, monthStart, today } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { CashReport, ClickConfig, Debtor, Expense, FinanceSettings, Invoice, Payment } from "@/lib/types";

type Tab = "invoices" | "debtors" | "payments" | "expenses" | "cash" | "settings";

function FinancePage() {
  const { t } = useI18n();
  const s = useSession();
  const params = useSearchParams();
  const router = useRouter();
  const tab = (params.get("tab") as Tab) || "invoices";
  const setTab = (v: Tab) => router.replace(`/admin/finance?tab=${v}`);
  const items: { value: Tab; label: string }[] = [
    { value: "invoices", label: t("fin.invoices") },
    { value: "debtors", label: t("fin.debtors") },
    { value: "payments", label: t("fin.payments") },
    ...(s.can("expenses.manage") ? [{ value: "expenses" as Tab, label: t("fin.expenses") }] : []),
    ...(s.can("reports.view") ? [{ value: "cash" as Tab, label: t("fin.cash") }] : []),
    ...(s.can("settings.manage") ? [{ value: "settings" as Tab, label: t("fin.settings") }] : []),
  ];
  return (
    <>
      <PageHeader title={t("nav.finance")} />
      <Tabs value={tab} onChange={setTab} items={items} />
      {tab === "invoices" && <InvoicesTab />}
      {tab === "debtors" && <DebtorsTab />}
      {tab === "payments" && <PaymentsTab />}
      {tab === "expenses" && <ExpensesTab />}
      {tab === "cash" && <CashTab />}
      {tab === "settings" && <SettingsTab />}
    </>
  );
}

export default function Page() {
  return <Suspense><FinancePage /></Suspense>;
}

function InvoicesTab() {
  const { t, locale } = useI18n();
  const s = useSession();
  const [period, setPeriod] = useState(monthStart(today()));
  const [status, setStatus] = useState("");
  const [overdue, setOverdue] = useState(false);
  const inv = useApi<List<Invoice>>(`/finance/invoices${qs({ period, status, overdue, limit: 100 })}`);
  const act = useAction();
  const [result, setResult] = useState<string | null>(null);
  const months = Array.from({ length: 6 }, (_, i) => monthStart(addDays(monthStart(today()), -i * 28)));
  const total = inv.data?.items.reduce((a, x) => a + (x.status === "cancelled" ? 0 : x.amount), 0) ?? 0;
  const paid = inv.data?.items.reduce((a, x) => a + x.paid_amount, 0) ?? 0;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <Select value={period} onChange={(e) => setPeriod(e.target.value)} className="w-44">
          {[...new Set(months)].map((m) => <option key={m} value={m}>{monthLabel(m, locale)}</option>)}
        </Select>
        <Select value={status} onChange={(e) => setStatus(e.target.value)} className="w-36">
          <option value="">{t("common.all")}</option>
          {(["open", "paid", "cancelled"] as const).map((x) => <option key={x} value={x}>{t(`inv.${x}`)}</option>)}
        </Select>
        <label className="flex items-center gap-1.5 text-sm text-slate-600"><input type="checkbox" checked={overdue} onChange={(e) => setOverdue(e.target.checked)} />{t("fin.overdue")}</label>
        <div className="flex-1" />
        {result && <span className="text-sm text-emerald-600">{result}</span>}
        {s.can("invoices.manage") && (
          <Button variant="secondary" busy={act.busy} onClick={async () => {
            const r = await act.run(() => post<{ issued: number }>("/finance/invoices/generate", { period }));
            if (r) { setResult(`${t("fin.generated")}: ${r.issued}`); inv.reload(); }
          }}>{t("fin.generate")}</Button>
        )}
      </div>
      <ErrorBox error={act.error} />
      <div className="grid grid-cols-3 gap-3">
        <Stat label={t("common.total")} value={money(total)} />
        <Stat label={t("fin.paid")} value={money(paid)} tone="green" />
        <Stat label={t("fin.debt")} value={money(total - paid)} tone={total - paid ? "red" : undefined} />
      </div>
      <Card>
        <Loader {...inv} empty={(d) => d.items.length === 0}>
          {(d) => <InvoiceTable items={d.items} onChanged={inv.reload} showStudent />}
        </Loader>
      </Card>
    </div>
  );
}

function DebtorsTab() {
  const { t } = useI18n();
  const debtors = useApi<List<Debtor>>("/finance/debtors?limit=100");
  const td = today();
  return (
    <Card>
      <Loader {...debtors} empty={(d) => d.items.length === 0}>
        {(d) => (
          <Table head={[t("common.fullName"), t("student.parentPhone"), t("nav.groups"), t("fin.debt"), t("fin.oldestDue")]}>
            {d.items.map((x) => (
              <tr key={x.student_id}>
                <Td><Link href={`/admin/students/${x.student_id}`} className="font-medium text-slate-900 hover:text-indigo-600">{x.full_name}</Link><div className="text-xs text-slate-400">{x.phone}</div></Td>
                <Td>{x.parent_phone ? <a href={`tel:${x.parent_phone}`} className="text-indigo-600">{x.parent_phone}</a> : "—"}</Td>
                <Td className="text-slate-500">{x.groups}</Td>
                <Td className="font-semibold text-rose-600">{money(x.overdue_amount)}</Td>
                <Td>{date(x.oldest_due_date)} <span className="text-xs text-rose-500">({daysBetween(x.oldest_due_date, td)} {t("fin.daysOverdue")})</span></Td>
              </tr>
            ))}
          </Table>
        )}
      </Loader>
    </Card>
  );
}

function PaymentsTab() {
  const { t } = useI18n();
  const [from, setFrom] = useState(monthStart(today()));
  const [to, setTo] = useState(addDays(today(), 1));
  const [method, setMethod] = useState("");
  const pays = useApi<List<Payment>>(`/finance/payments${qs({ from, to, method, limit: 100 })}`);
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end gap-2">
        <Field label={t("common.from")}><Input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label={t("common.to")}><Input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></Field>
        <Field label={t("fin.method")}>
          <Select value={method} onChange={(e) => setMethod(e.target.value)} className="w-36">
            <option value="">{t("common.all")}</option>
            {["cash", "card", "transfer", "click"].map((m) => <option key={m} value={m}>{t(`pm.${m}` as never)}</option>)}
          </Select>
        </Field>
      </div>
      <Card>
        <Loader {...pays} empty={(d) => d.items.length === 0}>
          {(d) => (
            <Table head={[t("fin.number"), t("common.date"), t("common.fullName"), t("common.amount"), t("fin.method"), t("common.comment")]}>
              {d.items.map((p) => (
                <tr key={p.id} className={p.status === "cancelled" ? "text-slate-400 line-through" : ""}>
                  <Td className="text-slate-400">{p.number}</Td>
                  <Td>{dateTime(p.paid_at)}</Td>
                  <Td><Link href={`/admin/students/${p.student_id}`} className="hover:text-indigo-600">{p.student_name}</Link></Td>
                  <Td className="font-medium">{money(p.amount)}</Td>
                  <Td>{t(`pm.${p.method}` as never)}</Td>
                  <Td className="text-xs text-slate-500">{p.comment}{p.received_by_name ? ` · ${p.received_by_name}` : ""}</Td>
                </tr>
              ))}
            </Table>
          )}
        </Loader>
      </Card>
    </div>
  );
}

function ExpensesTab() {
  const { t } = useI18n();
  const [from, setFrom] = useState(monthStart(today()));
  const [to, setTo] = useState(addDays(today(), 1));
  const ex = useApi<List<Expense>>(`/finance/expenses${qs({ from, to })}`);
  const [adding, setAdding] = useState(false);
  const act = useAction();
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end gap-2">
        <Field label={t("common.from")}><Input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label={t("common.to")}><Input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></Field>
        <div className="flex-1" />
        <Button onClick={() => setAdding(true)}><Plus size={16} />{t("common.add")}</Button>
      </div>
      <ErrorBox error={act.error} />
      <Card>
        <Loader {...ex} empty={(d) => d.items.length === 0}>
          {(d) => (
            <Table head={[t("common.date"), t("fin.category"), t("common.amount"), t("common.comment"), ""]}>
              {d.items.map((x) => (
                <tr key={x.id}>
                  <Td>{date(x.spent_on)}</Td>
                  <Td className="capitalize">{x.category}</Td>
                  <Td className="font-medium">{money(x.amount)}</Td>
                  <Td className="text-slate-500">{x.comment}</Td>
                  <Td><Button size="sm" variant="ghost" onClick={async () => {
                    if (confirm(t("common.delete") + "?") && await act.run(() => del(`/finance/expenses/${x.id}`))) ex.reload();
                  }}><Trash2 size={14} /></Button></Td>
                </tr>
              ))}
            </Table>
          )}
        </Loader>
      </Card>
      {adding && <ExpenseModal onClose={() => setAdding(false)} onDone={() => { setAdding(false); ex.reload(); }} />}
    </div>
  );
}

function ExpenseModal({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const [f, setF] = useState({ category: "", amount: "", spent_on: today(), comment: "" });
  const { busy, error, run } = useAction();
  const fe = error?.fields ?? {};
  return (
    <Modal open onClose={onClose} title={t("fin.expenses")} footer={<>
      <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
      <Button busy={busy} onClick={async () => {
        if (await run(() => post("/finance/expenses", { ...f, amount: Number(f.amount) }))) onDone();
      }}>{t("common.save")}</Button>
    </>}>
      <div className="space-y-3">
        <Field label={t("fin.category")} error={fe.category}>
          <Input list="exp-cats" value={f.category} onChange={(e) => setF({ ...f, category: e.target.value })} autoFocus />
          <datalist id="exp-cats">{["ijara", "oylik", "reklama", "kommunal", "jihozlar", "boshqa"].map((c) => <option key={c} value={c} />)}</datalist>
        </Field>
        <Field label={`${t("common.amount")}, ${t("common.sum")}`} error={fe.amount}><Input inputMode="numeric" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value.replace(/\D/g, "") })} /></Field>
        <Field label={t("common.date")} error={fe.spent_on}><Input type="date" value={f.spent_on} onChange={(e) => setF({ ...f, spent_on: e.target.value })} /></Field>
        <Field label={t("common.comment")}><Input value={f.comment} onChange={(e) => setF({ ...f, comment: e.target.value })} /></Field>
        {error && !Object.keys(fe).length && <ErrorBox error={error} />}
      </div>
    </Modal>
  );
}

function CashTab() {
  const { t } = useI18n();
  const [from, setFrom] = useState(monthStart(today()));
  const [to, setTo] = useState(addDays(today(), 1));
  const rep = useApi<CashReport>(`/finance/reports/cash${qs({ from, to })}`);
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end gap-2">
        <Field label={t("common.from")}><Input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label={t("common.to")}><Input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></Field>
      </div>
      <Loader {...rep}>
        {(r) => (
          <>
            <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
              <Stat label={t("fin.income")} value={money(r.total_in)} tone="green" />
              <Stat label={t("fin.outcome")} value={money(r.total_out)} tone="red" />
              <Stat label={t("fin.net")} value={money(r.net)} />
              <Stat label={t("fin.cashInHand")} value={money(r.cash_in_hand)} />
            </div>
            <div className="grid gap-4 lg:grid-cols-2">
              <Card title={t("fin.income")}>
                <Table head={[t("fin.method"), "", t("common.amount")]}>
                  {r.income.map((x) => <tr key={x.method}><Td>{t(`pm.${x.method}` as never)}</Td><Td className="text-slate-400">{x.count}</Td><Td className="font-medium">{money(x.total)}</Td></tr>)}
                </Table>
              </Card>
              <Card title={t("fin.outcome")}>
                <Table head={[t("fin.category"), "", t("common.amount")]}>
                  {r.expenses.map((x) => <tr key={x.category}><Td className="capitalize">{x.category}</Td><Td className="text-slate-400">{x.count}</Td><Td className="font-medium">{money(x.total)}</Td></tr>)}
                </Table>
              </Card>
            </div>
          </>
        )}
      </Loader>
    </div>
  );
}

function SettingsTab() {
  const { t } = useI18n();
  const settings = useApi<FinanceSettings>("/finance/settings");
  const click = useApi<ClickConfig>("/finance/providers/click");
  const [f, setF] = useState<FinanceSettings | null>(null);
  const [c, setC] = useState({ service_id: "", merchant_id: "", merchant_user_id: "", secret_key: "", is_active: true });
  const sAct = useAction();
  const cAct = useAction();
  const [savedS, setSavedS] = useState(false);
  const [savedC, setSavedC] = useState(false);

  useEffect(() => { if (settings.data) setF(settings.data); }, [settings.data]);
  useEffect(() => {
    if (click.data) setC({ service_id: String(click.data.service_id), merchant_id: String(click.data.merchant_id), merchant_user_id: String(click.data.merchant_user_id), secret_key: "", is_active: click.data.is_active });
  }, [click.data]);

  const num = (v: string) => Number(v.replace(/\D/g, "") || 0);
  const origin = typeof window !== "undefined" ? location.origin : "";

  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Card title={t("fin.settings")}>
        {f && (
          <div className="space-y-3 p-4">
            <div className="grid grid-cols-2 gap-3">
              <Field label={t("fin.billingDay")} error={sAct.error?.fields.billing_day}><Input inputMode="numeric" value={f.billing_day} onChange={(e) => setF({ ...f, billing_day: num(e.target.value) })} /></Field>
              <Field label={t("fin.dueDay")} error={sAct.error?.fields.due_day}><Input inputMode="numeric" value={f.due_day} onChange={(e) => setF({ ...f, due_day: num(e.target.value) })} /></Field>
              <Field label={t("fin.firstDue")} error={sAct.error?.fields.first_invoice_due_days}><Input inputMode="numeric" value={f.first_invoice_due_days} onChange={(e) => setF({ ...f, first_invoice_due_days: num(e.target.value) })} /></Field>
              <Field label={t("fin.roundTo")}>
                <Select value={f.round_to} onChange={(e) => setF({ ...f, round_to: Number(e.target.value) })}>
                  {[1, 100, 500, 1000].map((r) => <option key={r} value={r}>{money(r)}</option>)}
                </Select>
              </Field>
            </div>
            <div className="flex items-center justify-end gap-3">
              {savedS && <span className="text-sm text-emerald-600">{t("common.saved")}</span>}
              <Button busy={sAct.busy} onClick={async () => { setSavedS(false); if (await sAct.run(() => put("/finance/settings", f))) setSavedS(true); }}>{t("common.save")}</Button>
            </div>
          </div>
        )}
      </Card>
      <Card title={t("fin.click")}>
        <div className="space-y-3 p-4">
          <p className="text-xs text-slate-500">{t("fin.clickHint")}<br /><code className="text-slate-700">{origin}/api/v1/pay/click/prepare</code><br /><code className="text-slate-700">{origin}/api/v1/pay/click/complete</code></p>
          <div className="grid grid-cols-3 gap-3">
            <Field label="service_id" error={cAct.error?.fields.service_id}><Input inputMode="numeric" value={c.service_id} onChange={(e) => setC({ ...c, service_id: e.target.value })} /></Field>
            <Field label="merchant_id" error={cAct.error?.fields.merchant_id}><Input inputMode="numeric" value={c.merchant_id} onChange={(e) => setC({ ...c, merchant_id: e.target.value })} /></Field>
            <Field label="merchant_user_id" error={cAct.error?.fields.merchant_user_id}><Input inputMode="numeric" value={c.merchant_user_id} onChange={(e) => setC({ ...c, merchant_user_id: e.target.value })} /></Field>
          </div>
          <Field label="secret_key" hint={click.data?.has_secret ? t("fin.secretKeep") : undefined} error={cAct.error?.fields.secret_key}>
            <Input type="password" autoComplete="new-password" value={c.secret_key} onChange={(e) => setC({ ...c, secret_key: e.target.value })} />
          </Field>
          <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={c.is_active} onChange={(e) => setC({ ...c, is_active: e.target.checked })} />{t("student.active")}</label>
          <div className="flex items-center justify-end gap-3">
            {savedC && <span className="text-sm text-emerald-600">{t("common.saved")}</span>}
            <Button busy={cAct.busy} onClick={async () => {
              setSavedC(false);
              const r = await cAct.run(() => put("/finance/providers/click", {
                service_id: num(c.service_id), merchant_id: num(c.merchant_id), merchant_user_id: num(c.merchant_user_id),
                secret_key: c.secret_key, is_active: c.is_active,
              }));
              if (r) { setSavedC(true); setC({ ...c, secret_key: "" }); click.reload(); }
            }}>{t("common.save")}</Button>
          </div>
        </div>
      </Card>
    </div>
  );
}
