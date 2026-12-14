"use client";

import { Plus } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { LeadPanel } from "@/components/LeadPanel";
import { Badge, Button, ErrorBox, Field, Input, Modal, PageHeader, Select, Spinner, Textarea, cx } from "@/components/ui";
import { ApiError, get, post, put, qs, type List } from "@/lib/api";
import { dateTime } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Lead, Stage, User } from "@/lib/types";

const SOURCES = ["manual", "phone_call", "web_form", "telegram", "instagram", "facebook", "referral", "other"];

export default function LeadsPage() {
  const { t } = useI18n();
  const tx = useTx();
  const s = useSession();
  const stages = useApi<List<Stage>>("/crm/stages");
  const [byStage, setByStage] = useState<Record<string, Lead[]>>({});
  const [q, setQ] = useState("");
  const [source, setSource] = useState("");
  const [showClosed, setShowClosed] = useState(false);
  const [openId, setOpenId] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [dragId, setDragId] = useState<string | null>(null);
  const [boardError, setBoardError] = useState<ApiError>();
  const settings = useApi<{ distribution: string }>("/crm/settings");
  const canClaim = s.can("leads.receive");

  const claim = async (id: string) => {
    try {
      await post(`/crm/leads/${id}/claim`);
      setBoardError(undefined);
      await reloadAll();
      setOpenId(id);
    } catch (e) {
      if (e instanceof ApiError) { setBoardError(e); await reloadAll(); }
    }
  };

  const columns = (stages.data?.items ?? []).filter((st) => showClosed || st.kind === "open");

  const loadLeads = useCallback(async () => {
    if (!stages.data) return;
    try {
      const res = await Promise.all(
        stages.data.items.map((st) => get<List<Lead>>(`/crm/leads${qs({ stage_id: st.id, q, source, limit: 100 })}`)),
      );
      setByStage(Object.fromEntries(stages.data.items.map((st, i) => [st.id, res[i].items])));
    } catch (e) {
      if (e instanceof ApiError) setBoardError(e);
    }
  }, [stages.data, q, source]);

  useEffect(() => {
    const h = setTimeout(loadLeads, 250);
    return () => clearTimeout(h);
  }, [loadLeads]);

  const reloadAll = async () => {
    await Promise.all([stages.reload(), loadLeads()]);
  };

  const drop = async (stageId: string) => {
    const id = dragId;
    setDragId(null);
    if (!id) return;
    const st = stages.data?.items.find((x) => x.id === stageId);
    if (st?.kind === "lost") {
      setOpenId(id); // sabab so'ralishi uchun kartani ochamiz
      return;
    }
    try {
      await post(`/crm/leads/${id}/stage`, { stage_id: stageId });
      setBoardError(undefined);
      await reloadAll();
    } catch (e) {
      if (e instanceof ApiError) setBoardError(e);
    }
  };

  return (
    <>
      <PageHeader
        title={t("nav.leads")}
        actions={<>
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("common.search")} className="w-48" />
          <Select value={source} onChange={(e) => setSource(e.target.value)} className="w-40">
            <option value="">{t("lead.source")}: {t("common.all")}</option>
            {SOURCES.map((x) => <option key={x} value={x}>{tx(`src.${x}`)}</option>)}
          </Select>
          <label className="flex items-center gap-1.5 text-sm text-slate-600">
            <input type="checkbox" checked={showClosed} onChange={(e) => setShowClosed(e.target.checked)} />
            {t("common.all")}
          </label>
          {settings.data && s.can("settings.manage") && (
            <Select
              className="w-48"
              value={settings.data.distribution}
              title={t("lead.distribution")}
              onChange={async (e) => {
                const v = await put<{ distribution: string }>("/crm/settings", { distribution: e.target.value }).catch(() => undefined);
                if (v) settings.setData(v);
              }}
            >
              {["round_robin", "pool"].map((d) => <option key={d} value={d}>{t("lead.distribution")}: {tx(`dist.${d}`)}</option>)}
            </Select>
          )}
          {s.can("leads.write") && <Button onClick={() => setCreating(true)}><Plus size={16} />{t("lead.new")}</Button>}
        </>}
      />
      <ErrorBox error={boardError ?? stages.error} />
      {!stages.data ? <Spinner /> : (
        <div className="-mx-4 flex gap-3 overflow-x-auto px-4 pb-4 sm:-mx-6 sm:px-6">
          {columns.map((st) => (
            <div
              key={st.id}
              onDragOver={(e) => e.preventDefault()}
              onDrop={() => drop(st.id)}
              className={cx("flex w-72 shrink-0 flex-col rounded-xl bg-slate-100/70", dragId && "ring-2 ring-indigo-100")}
            >
              <div className="flex items-center justify-between px-3 py-2.5">
                <div className="flex items-center gap-2 text-sm font-semibold text-slate-700">
                  <span className="h-2.5 w-2.5 rounded-full" style={{ background: st.color }} />
                  {st.name}
                </div>
                <span className="text-xs text-slate-500">{st.lead_count}</span>
              </div>
              <div className="flex min-h-24 flex-col gap-2 px-2 pb-2">
                {(byStage[st.id] ?? []).map((l) => (
                  <button
                    key={l.id}
                    draggable={s.can("leads.write")}
                    onDragStart={() => setDragId(l.id)}
                    onClick={() => setOpenId(l.id)}
                    className="rounded-lg border border-slate-200 bg-white p-3 text-left shadow-sm hover:border-indigo-300"
                  >
                    <div className="truncate text-sm font-medium text-slate-900">{l.full_name}</div>
                    <div className="text-xs text-slate-500">{l.phone}</div>
                    {l.course_interest && <div className="mt-1 truncate text-xs text-slate-600">{l.course_interest}</div>}
                    <div className="mt-2 flex items-center justify-between gap-2">
                      <Badge color="blue">{tx(`src.${l.source}`)}</Badge>
                      {!l.assigned_to && canClaim ? (
                        <span
                          role="button"
                          onClick={(e) => { e.stopPropagation(); void claim(l.id); }}
                          className="rounded-md bg-indigo-600 px-2 py-0.5 text-[11px] font-medium text-white hover:bg-indigo-700"
                        >
                          {t("lead.claim")}
                        </span>
                      ) : (
                        <span className="truncate text-[11px] text-slate-400">{l.assignee_name ?? t("lead.pool")}</span>
                      )}
                    </div>
                    {l.trial_at && <div className="mt-1.5 text-[11px] font-medium text-amber-700">{t("lead.trialAt")}: {dateTime(l.trial_at)}</div>}
                  </button>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}

      <LeadPanel id={openId} stages={stages.data?.items ?? []} onClose={() => setOpenId(null)} onChanged={reloadAll} />
      {creating && (
        <NewLeadModal
          onClose={() => setCreating(false)}
          onOpenExisting={(id) => { setCreating(false); setOpenId(id); }}
          onSaved={async (id) => { setCreating(false); await reloadAll(); setOpenId(id); }}
        />
      )}
    </>
  );
}

function NewLeadModal({ onClose, onSaved, onOpenExisting }: {
  onClose: () => void; onSaved: (id: string) => void; onOpenExisting: (id: string) => void;
}) {
  const { t } = useI18n();
  const tx = useTx();
  const s = useSession();
  const sales = useApi<List<User>>(s.can("leads.read_all") ? "/users?permission=leads.receive&active=1" : null);
  const [f, setF] = useState({ full_name: "", phone: "+998 ", source: "phone_call", course_interest: "", comment: "", assigned_to: "" });
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });
  const { busy, error, run } = useAction();
  const fe = error?.fields ?? {};
  const existing = error?.code === "lead_exists" ? (error.data.lead_id as string) : null;

  const submit = async () => {
    const body: Record<string, unknown> = { ...f };
    if (!f.assigned_to) delete body.assigned_to;
    const l = await run(() => post<Lead>("/crm/leads", body));
    if (l) onSaved(l.id);
  };

  return (
    <Modal
      open
      onClose={onClose}
      title={t("lead.new")}
      footer={<>
        <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
        <Button busy={busy} onClick={submit}>{t("common.save")}</Button>
      </>}
    >
      <div className="space-y-3">
        <Field label={t("common.fullName")} error={fe.full_name}><Input value={f.full_name} onChange={set("full_name")} autoFocus /></Field>
        <Field label={t("common.phone")} error={fe.phone}><Input value={f.phone} onChange={set("phone")} inputMode="tel" /></Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label={t("lead.source")}>
            <Select value={f.source} onChange={set("source")}>
              {SOURCES.map((x) => <option key={x} value={x}>{tx(`src.${x}`)}</option>)}
            </Select>
          </Field>
          {s.can("leads.read_all") && (
            <Field label={t("lead.assignee")}>
              <Select value={f.assigned_to} onChange={set("assigned_to")}>
                <option value="">{t("lead.autoAssign")}</option>
                {sales.data?.items.map((u) => <option key={u.id} value={u.id}>{u.full_name}</option>)}
              </Select>
            </Field>
          )}
        </div>
        <Field label={t("lead.course")}><Input value={f.course_interest} onChange={set("course_interest")} /></Field>
        <Field label={t("common.comment")}><Textarea value={f.comment} onChange={set("comment")} /></Field>
        {existing ? (
          <div className="flex items-center justify-between rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-800">
            {t("lead.exists")}
            <Button size="sm" variant="secondary" onClick={() => onOpenExisting(existing)}>{t("lead.openExisting")}</Button>
          </div>
        ) : error && !Object.keys(fe).length && <ErrorBox error={error} />}
      </div>
    </Modal>
  );
}
