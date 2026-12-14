"use client";

import { ArrowLeft, Ban, CheckCircle2 } from "lucide-react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useEffect, useState } from "react";
import { Badge, Button, Card, ErrorBox, Field, Input, Loader, PageHeader, Select, Stat, Table, Td, Textarea, cx } from "@/components/ui";
import { post, put, type List } from "@/lib/api";
import { date, dateTime, money, today } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx } from "@/lib/i18n";
import { FEATURES, METHODS, STATE_COLOR, type Plan, type TenantDetail } from "@/lib/platform";
import type { Feature } from "@/lib/types";

export default function TenantPage() {
  const { t } = useI18n();
  const { id } = useParams<{ id: string }>();
  const res = useApi<TenantDetail>(`/platform/tenants/${id}`);
  const plans = useApi<List<Plan>>("/platform/plans");
  return (
    <>
      <Link href="/platform/tenants" className="mb-3 inline-flex items-center gap-1 text-sm text-slate-500 hover:text-slate-800"><ArrowLeft size={15} />{t("pl.tenants")}</Link>
      <Loader {...res}>
        {(d) => <Detail d={d} plans={plans.data?.items ?? []} reload={res.reload} />}
      </Loader>
    </>
  );
}

function Detail({ d, plans, reload }: { d: TenantDetail; plans: Plan[]; reload: () => void }) {
  const { t } = useI18n();
  const tx = useTx();
  const s = d.subscription;
  const u = d.usage;
  const act = useAction();
  const suspended = s.state === "suspended";
  return (
    <>
      <PageHeader
        title={<span className="flex items-center gap-2">{d.tenant.name}<Badge color={STATE_COLOR[s.state]}>{tx(`pl.st.${s.state}`)}</Badge></span>}
        subtitle={`${d.tenant.slug} · ${t("pl.created", { d: date(d.tenant.created_at) })}`}
        actions={suspended ? (
          <Button variant="secondary" busy={act.busy} onClick={async () => { if (await act.run(() => post(`/platform/tenants/${d.tenant.id}/activate`))) reload(); }}>
            <CheckCircle2 size={16} />{t("pl.activate")}
          </Button>
        ) : (
          <Button variant="danger" busy={act.busy} onClick={async () => {
            if (confirm(t("pl.suspendConfirm", { name: d.tenant.name })) && await act.run(() => post(`/platform/tenants/${d.tenant.id}/suspend`))) reload();
          }}><Ban size={16} />{t("pl.suspend")}</Button>
        )}
      />
      <ErrorBox error={act.error} />
      <div className="mb-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Stat label={t("pl.plan")} value={`${s.plan_name}${s.is_trial ? t("pl.trialMark") : ""}`} />
        <Stat label={t("pl.until")} value={date(s.paid_until)} tone={s.days_left < 0 ? "red" : undefined} />
        <Stat label={t("pl.studentsLimit")} value={`${u?.students ?? 0} / ${s.max_students ?? "∞"}`} />
        <Stat label={t("pl.usage30")} value={`${u?.staff ?? 0} · ${u?.leads_30d ?? 0} · ${u?.messages_30d ?? 0}`} />
      </div>
      {s.state === "grace" && <p className="mb-4 rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-800">{t("pl.graceNote", { n: s.grace_left })}</p>}
      {suspended && s.suspended_reason && (
        <p className="mb-4 rounded-lg bg-rose-50 px-3 py-2 text-sm text-rose-800">{s.suspended_reason === "unpaid" ? t("pl.reasonUnpaid") : t("pl.reasonManual")}</p>
      )}
      <div className="grid gap-4 lg:grid-cols-2">
        <PaymentForm d={d} plans={plans} onDone={reload} />
        <SubscriptionForm d={d} plans={plans} onDone={reload} />
      </div>
      <Payments d={d} onDone={reload} />
      <p className="mt-3 text-xs text-slate-400">{t("pl.lastLogin")}: {u?.last_login_at ? dateTime(u.last_login_at) : "—"}</p>
    </>
  );
}

function PaymentForm({ d, plans, onDone }: { d: TenantDetail; plans: Plan[]; onDone: () => void }) {
  const { t } = useI18n();
  const tx = useTx();
  const [f, setF] = useState({ plan_id: d.subscription.plan_id, months: 1, amount: "", method: "bank", paid_on: today(), note: "" });
  const act = useAction();
  const e = act.error?.fields ?? {};
  const plan = plans.find((p) => p.id === f.plan_id);
  const auto = plan ? plan.price * f.months : 0;
  return (
    <Card title={t("pl.recordPayment")}>
      <div className="space-y-3 p-4">
        <div className="grid grid-cols-2 gap-3">
          <Field label={t("pl.plan")}><Select value={f.plan_id} onChange={(x) => setF({ ...f, plan_id: x.target.value })}>
            {plans.map((p) => <option key={p.id} value={p.id}>{p.name} — {money(p.price)}</option>)}
          </Select></Field>
          <Field label={t("pl.months")} error={e.months}><Input type="number" min={1} max={36} value={f.months} onChange={(x) => setF({ ...f, months: Number(x.target.value) })} /></Field>
          <Field label={t("pl.amount")} error={e.amount} hint={t("pl.amountHint", { n: money(auto) })}><Input inputMode="numeric" value={f.amount} onChange={(x) => setF({ ...f, amount: x.target.value.replace(/\D/g, "") })} /></Field>
          <Field label={t("pl.method")} error={e.method}><Select value={f.method} onChange={(x) => setF({ ...f, method: x.target.value })}>
            {METHODS.map((m) => <option key={m} value={m}>{tx(`pl.m.${m}`)}</option>)}
          </Select></Field>
          <Field label={t("pl.paidOn")} error={e.paid_on}><Input type="date" value={f.paid_on} onChange={(x) => setF({ ...f, paid_on: x.target.value })} /></Field>
        </div>
        <Field label={t("pl.note")}><Input value={f.note} onChange={(x) => setF({ ...f, note: x.target.value })} placeholder={t("pl.notePh")} /></Field>
        <ErrorBox error={act.error && !Object.keys(e).length ? act.error : undefined} />
        <div className="flex items-center justify-between gap-2">
          <span className="text-xs text-slate-500">
            {d.subscription.days_left < 0 ? t("pl.extendFromToday", { n: f.months }) : t("pl.extendFrom", { d: date(d.subscription.paid_until), n: f.months })}
          </span>
          <Button busy={act.busy} onClick={async () => {
            const out = await act.run(() => post(`/platform/tenants/${d.tenant.id}/payments`, {
              plan_id: f.plan_id, months: f.months, amount: Number(f.amount || 0), method: f.method, paid_on: f.paid_on, note: f.note,
            }));
            if (out) { setF({ ...f, amount: "", note: "" }); onDone(); }
          }}>{t("pl.record")}</Button>
        </div>
      </div>
    </Card>
  );
}

function SubscriptionForm({ d, plans, onDone }: { d: TenantDetail; plans: Plan[]; onDone: () => void }) {
  const { t } = useI18n();
  const tx = useTx();
  const [planID, setPlanID] = useState(d.subscription.plan_id);
  const [paidUntil, setPaidUntil] = useState(d.subscription.paid_until);
  const [ov, setOv] = useState(d.feature_overrides);
  const [note, setNote] = useState(d.note ?? "");
  const act = useAction();
  useEffect(() => {
    setPlanID(d.subscription.plan_id); setPaidUntil(d.subscription.paid_until); setOv(d.feature_overrides); setNote(d.note ?? "");
  }, [d]);
  const plan = plans.find((p) => p.id === planID);
  const cycle = (f: Feature) => {
    const next = { ...ov };
    if (next[f] === undefined) next[f] = !plan?.features.includes(f);
    else delete next[f];
    setOv(next);
  };
  return (
    <Card title={t("pl.subSettings")}>
      <div className="space-y-3 p-4">
        <div className="grid grid-cols-2 gap-3">
          <Field label={t("pl.plan")}><Select value={planID} onChange={(x) => setPlanID(x.target.value)}>
            {plans.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </Select></Field>
          <Field label={t("pl.manualUntil")} hint={t("pl.manualUntilHint")}><Input type="date" value={paidUntil} onChange={(x) => setPaidUntil(x.target.value)} /></Field>
        </div>
        <div>
          <div className="mb-1 text-sm font-medium text-slate-700">{t("pl.modules")} <span className="font-normal text-slate-400">{t("pl.modulesHint")}</span></div>
          <div className="flex flex-wrap gap-2">
            {FEATURES.map((f) => {
              const o = ov[f];
              const on = o ?? !!plan?.features.includes(f);
              return (
                <button key={f} type="button" onClick={() => cycle(f)} className={cx(
                  "rounded-full border px-3 py-1 text-xs font-medium",
                  on ? "border-emerald-300 bg-emerald-50 text-emerald-800" : "border-slate-300 text-slate-400",
                  o !== undefined && "ring-2 ring-amber-300",
                )}>{tx(`pl.f.${f}`)}{o !== undefined && " *"}</button>
              );
            })}
          </div>
          <p className="mt-1 text-xs text-slate-400">{t("pl.overrideNote")}</p>
        </div>
        <Field label={t("pl.internalNote")}><Textarea value={note} onChange={(x) => setNote(x.target.value)} /></Field>
        <ErrorBox error={act.error} />
        <div className="flex justify-end">
          <Button variant="secondary" busy={act.busy} onClick={async () => {
            if (await act.run(() => put(`/platform/tenants/${d.tenant.id}/subscription`, { plan_id: planID, paid_until: paidUntil, feature_overrides: ov, note }))) onDone();
          }}>{t("pl.save")}</Button>
        </div>
      </div>
    </Card>
  );
}

function Payments({ d, onDone }: { d: TenantDetail; onDone: () => void }) {
  const { t } = useI18n();
  const tx = useTx();
  const act = useAction();
  const latest = d.payments.find((p) => !p.cancelled_at);
  return (
    <Card title={t("pl.payments")} className="mt-4">
      <ErrorBox error={act.error} />
      {d.payments.length === 0 ? <p className="px-4 py-6 text-center text-sm text-slate-500">{t("pl.noPayments")}</p> : (
        <Table head={[t("pl.date"), t("pl.plan"), t("pl.period"), t("pl.amount"), t("pl.method"), t("pl.who"), ""]}>
          {d.payments.map((p) => (
            <tr key={p.id} className={cx(p.cancelled_at && "text-slate-400 line-through")}>
              <Td>{date(p.paid_on)}</Td>
              <Td>{p.plan_name} · {t("pl.monthsN", { n: p.months })}</Td>
              <Td>{date(p.period_from)} — {date(p.period_to)}</Td>
              <Td>{money(p.amount)}</Td>
              <Td>{tx(`pl.m.${p.method}`)}{p.note && <div className="text-xs text-slate-400">{p.note}</div>}</Td>
              <Td className="text-xs">{p.created_by_name ?? "—"}</Td>
              <Td>{latest?.id === p.id && (
                <Button size="sm" variant="ghost" busy={act.busy} onClick={async () => {
                  if (confirm(t("pl.cancelConfirm")) && await act.run(() => post(`/platform/payments/${p.id}/cancel`))) onDone();
                }}>{t("pl.cancelPayment")}</Button>
              )}</Td>
            </tr>
          ))}
        </Table>
      )}
    </Card>
  );
}
