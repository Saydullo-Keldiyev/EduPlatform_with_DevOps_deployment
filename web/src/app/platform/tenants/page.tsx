"use client";

import { Plus } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { Badge, Button, Card, ErrorBox, Field, Input, Loader, Modal, PageHeader, Select, Table, Td } from "@/components/ui";
import { post, type List } from "@/lib/api";
import { date, dateTime, money } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx } from "@/lib/i18n";
import { STATE_COLOR, type Plan, type PlatformTenant } from "@/lib/platform";

export default function TenantsPage() {
  const { t } = useI18n();
  const tx = useTx();
  const res = useApi<List<PlatformTenant>>("/platform/tenants");
  const [creating, setCreating] = useState(false);
  const [q, setQ] = useState("");
  return (
    <>
      <PageHeader title={t("pl.tenants")} actions={<Button onClick={() => setCreating(true)}><Plus size={16} />{t("pl.newTenant")}</Button>} />
      <div className="mb-3"><Input placeholder={t("pl.search")} value={q} onChange={(e) => setQ(e.target.value)} className="w-72" /></div>
      <Card>
        <Loader {...res} empty={(d) => d.items.length === 0}>
          {(d) => (
            <Table head={[t("pl.center"), t("pl.plan"), t("pl.state"), t("pl.until"), t("pl.students"), t("pl.staff"), t("pl.leads30"), t("pl.lastLogin")]}>
              {d.items.filter((x) => !q || `${x.name} ${x.slug}`.toLowerCase().includes(q.toLowerCase())).map((x) => (
                <tr key={x.id}>
                  <Td><Link href={`/platform/tenants/${x.id}`} className="font-medium text-indigo-700 hover:underline">{x.name}</Link><div className="text-xs text-slate-400">{x.slug}</div></Td>
                  <Td>{x.plan_name}<div className="text-xs text-slate-400">{t("pl.sum", { n: money(x.plan_price) })}</div></Td>
                  <Td><Badge color={STATE_COLOR[x.state]}>{tx(`pl.st.${x.state}`)}</Badge></Td>
                  <Td>{date(x.paid_until)}<div className="text-xs text-slate-400">{x.days_left >= 0 ? t("pl.daysLeft", { n: x.days_left }) : t("pl.daysOver", { n: -x.days_left })}</div></Td>
                  <Td>{x.students}</Td>
                  <Td>{x.staff}</Td>
                  <Td>{x.leads_30d}</Td>
                  <Td className="text-xs">{x.last_login_at ? dateTime(x.last_login_at) : "—"}</Td>
                </tr>
              ))}
            </Table>
          )}
        </Loader>
      </Card>
      <CreateTenant open={creating} onClose={() => setCreating(false)} onCreated={res.reload} />
    </>
  );
}

const blank = { name: "", slug: "", locale: "uz", plan_id: "", owner: { full_name: "", phone: "+998 ", password: "" } };

function CreateTenant({ open, onClose, onCreated }: { open: boolean; onClose: () => void; onCreated: () => void }) {
  const { t } = useI18n();
  const plans = useApi<List<Plan>>(open ? "/platform/plans" : null);
  const act = useAction();
  const [f, setF] = useState(blank);
  const e = act.error?.fields ?? {};
  const submit = async () => {
    if (await act.run(() => post("/platform/tenants", { ...f, plan_id: f.plan_id || null }))) {
      onCreated();
      onClose();
      setF(blank);
    }
  };
  return (
    <Modal open={open} onClose={onClose} title={t("pl.newTenantTitle")} footer={<>
      <Button variant="secondary" onClick={onClose}>{t("pl.cancel")}</Button>
      <Button busy={act.busy} onClick={submit}>{t("pl.create")}</Button>
    </>}>
      <div className="space-y-3">
        <ErrorBox error={act.error && !Object.keys(e).length ? act.error : undefined} />
        <Field label={t("pl.tenantName")} error={e.name}><Input value={f.name} onChange={(x) => setF({ ...f, name: x.target.value })} /></Field>
        <Field label={t("pl.slug")} error={e.slug} hint={t("pl.slugHint")}>
          <Input value={f.slug} onChange={(x) => setF({ ...f, slug: x.target.value.toLowerCase() })} />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label={t("pl.language")}><Select value={f.locale} onChange={(x) => setF({ ...f, locale: x.target.value })}><option value="uz">{t("pl.lang.uz")}</option><option value="ru">{t("pl.lang.ru")}</option></Select></Field>
          <Field label={t("pl.trialPlan")} error={e.plan_id}>
            <Select value={f.plan_id} onChange={(x) => setF({ ...f, plan_id: x.target.value })}>
              <option value="">{plans.data?.items.find((p) => p.key === "standard")?.name ?? "Standart"}</option>
              {plans.data?.items.filter((p) => p.is_active && p.key !== "standard").map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </Select>
          </Field>
        </div>
        <div className="border-t border-slate-100 pt-3 text-sm font-medium text-slate-700">{t("pl.owner")}</div>
        <Field label={t("pl.fullName")} error={e["owner.full_name"]}><Input value={f.owner.full_name} onChange={(x) => setF({ ...f, owner: { ...f.owner, full_name: x.target.value } })} /></Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label={t("pl.phone")} error={e["owner.phone"]}><Input value={f.owner.phone} onChange={(x) => setF({ ...f, owner: { ...f.owner, phone: x.target.value } })} /></Field>
          <Field label={t("pl.initialPassword")} error={e["owner.password"]}><Input type="password" autoComplete="new-password" value={f.owner.password} onChange={(x) => setF({ ...f, owner: { ...f.owner, password: x.target.value } })} /></Field>
        </div>
      </div>
    </Modal>
  );
}
