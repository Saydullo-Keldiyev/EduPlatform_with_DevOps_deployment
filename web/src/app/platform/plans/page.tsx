"use client";

import { Plus } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card, ErrorBox, Field, Input, Loader, Modal, PageHeader, Table, Td, cx } from "@/components/ui";
import { post, put, type List } from "@/lib/api";
import { money } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx } from "@/lib/i18n";
import { FEATURES, type Plan } from "@/lib/platform";
import type { Feature } from "@/lib/types";

type Form = { key: string; name: string; price: string; max_students: string; max_branches: string; features: Feature[]; is_active: boolean; position: number };
const empty: Form = { key: "", name: "", price: "", max_students: "", max_branches: "", features: [], is_active: true, position: 10 };

export default function PlansPage() {
  const { t } = useI18n();
  const tx = useTx();
  const res = useApi<List<Plan>>("/platform/plans");
  const [edit, setEdit] = useState<Plan | "new" | null>(null);
  return (
    <>
      <PageHeader title={t("pl.plans")} subtitle={t("pl.plansHint")} actions={<Button onClick={() => setEdit("new")}><Plus size={16} />{t("pl.newPlan")}</Button>} />
      <Card>
        <Loader {...res}>
          {(d) => (
            <Table head={[t("pl.plan"), t("pl.pricePerMonth"), t("pl.students"), t("pl.branches"), t("pl.modules"), ""]}>
              {d.items.map((p) => (
                <tr key={p.id} className={cx(!p.is_active && "opacity-50")}>
                  <Td><span className="font-medium">{p.name}</span> <span className="text-xs text-slate-400">{p.key}</span> {!p.is_active && <Badge>{t("pl.inactive")}</Badge>}</Td>
                  <Td>{money(p.price)}</Td>
                  <Td>{p.max_students ?? "∞"}</Td>
                  <Td>{p.max_branches ?? "∞"}</Td>
                  <Td><div className="flex flex-wrap gap-1">{p.features.map((f) => <Badge key={f} color="green">{tx(`pl.f.${f}`)}</Badge>)}</div></Td>
                  <Td><Button size="sm" variant="ghost" onClick={() => setEdit(p)}>{t("pl.edit")}</Button></Td>
                </tr>
              ))}
            </Table>
          )}
        </Loader>
      </Card>
      {edit && <PlanModal plan={edit === "new" ? null : edit} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); res.reload(); }} />}
    </>
  );
}

function PlanModal({ plan, onClose, onSaved }: { plan: Plan | null; onClose: () => void; onSaved: () => void }) {
  const { t } = useI18n();
  const tx = useTx();
  const [f, setF] = useState<Form>(plan ? {
    key: plan.key, name: plan.name, price: String(plan.price), max_students: plan.max_students?.toString() ?? "",
    max_branches: plan.max_branches?.toString() ?? "", features: plan.features, is_active: plan.is_active, position: plan.position,
  } : empty);
  const act = useAction();
  const e = act.error?.fields ?? {};
  const num = (s: string) => (s.trim() === "" ? null : Number(s));
  const digits = (s: string) => s.replace(/\D/g, "");
  const save = async () => {
    const body = { ...f, price: Number(f.price || 0), max_students: num(f.max_students), max_branches: num(f.max_branches) };
    if (await act.run(() => (plan ? put(`/platform/plans/${plan.id}`, body) : post("/platform/plans", body)))) onSaved();
  };
  const toggle = (k: Feature) => setF({ ...f, features: f.features.includes(k) ? f.features.filter((x) => x !== k) : [...f.features, k] });
  return (
    <Modal open onClose={onClose} title={plan ? t("pl.planTitle", { name: plan.name }) : t("pl.newPlan")} footer={<>
      <Button variant="secondary" onClick={onClose}>{t("pl.cancel")}</Button><Button busy={act.busy} onClick={save}>{t("pl.save")}</Button>
    </>}>
      <div className="space-y-3">
        <ErrorBox error={act.error && !Object.keys(e).length ? act.error : undefined} />
        <div className="grid grid-cols-2 gap-3">
          <Field label={t("pl.key")} error={e.key} hint={t("pl.keyHint")}><Input value={f.key} disabled={!!plan} onChange={(x) => setF({ ...f, key: x.target.value })} /></Field>
          <Field label={t("pl.name")} error={e.name}><Input value={f.name} onChange={(x) => setF({ ...f, name: x.target.value })} /></Field>
          <Field label={t("pl.monthlyPrice")} error={e.price}><Input inputMode="numeric" value={f.price} onChange={(x) => setF({ ...f, price: digits(x.target.value) })} /></Field>
          <Field label={t("pl.position")}><Input type="number" value={f.position} onChange={(x) => setF({ ...f, position: Number(x.target.value) })} /></Field>
          <Field label={t("pl.studentsLimitF")} error={e.max_students} hint={t("pl.unlimitedHint")}><Input inputMode="numeric" value={f.max_students} onChange={(x) => setF({ ...f, max_students: digits(x.target.value) })} /></Field>
          <Field label={t("pl.branchesLimitF")} error={e.max_branches} hint={t("pl.unlimitedHint")}><Input inputMode="numeric" value={f.max_branches} onChange={(x) => setF({ ...f, max_branches: digits(x.target.value) })} /></Field>
        </div>
        <div>
          <div className="mb-1 text-sm font-medium text-slate-700">{t("pl.modules")}</div>
          <div className="flex flex-wrap gap-3">
            {FEATURES.map((k) => (
              <label key={k} className="flex items-center gap-1.5 text-sm"><input type="checkbox" checked={f.features.includes(k)} onChange={() => toggle(k)} />{tx(`pl.f.${k}`)}</label>
            ))}
          </div>
        </div>
        <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.is_active} onChange={(x) => setF({ ...f, is_active: x.target.checked })} />{t("pl.selectable")}</label>
      </div>
    </Modal>
  );
}
