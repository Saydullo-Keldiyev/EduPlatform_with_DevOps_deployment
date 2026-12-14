"use client";

import { Check, MessageSquare, Phone } from "lucide-react";
import { useState } from "react";
import { patch, post, type List } from "@/lib/api";
import { dateTime } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { LeadDetail, Stage, User } from "@/lib/types";
import { StudentFormModal } from "./StudentForm";
import { Badge, Button, Drawer, ErrorBox, Field, Input, Loader, Modal, Select, Textarea, cx } from "./ui";

/** Lid kartasi: ma'lumot, bosqich, mas'ul, sinov dars, izohlar, vazifalar, tarix. */
export function LeadPanel({ id, stages, onClose, onChanged }: {
  id: string | null; stages: Stage[]; onClose: () => void; onChanged: () => void;
}) {
  const { t } = useI18n();
  const tx = useTx();
  const s = useSession();
  const detail = useApi<LeadDetail>(id ? `/crm/leads/${id}` : null);
  const sales = useApi<List<User>>(id && s.can("leads.read_all") ? "/users?permission=leads.receive&active=1" : null);
  const act = useAction();
  const [note, setNote] = useState("");
  const [noteType, setNoteType] = useState<"comment" | "call">("call");
  const [lostFor, setLostFor] = useState<string | null>(null);
  const [lostReason, setLostReason] = useState("");
  const [toStudent, setToStudent] = useState(false);

  const refresh = async () => {
    await detail.reload();
    onChanged();
  };
  const moveStage = async (stageId: string, reason = "") => {
    const ok = await act.run(() => post(`/crm/leads/${id}/stage`, { stage_id: stageId, lost_reason: reason }));
    if (ok) {
      setLostFor(null);
      setLostReason("");
      await refresh();
    }
  };
  const onStage = (stageId: string) => {
    const st = stages.find((x) => x.id === stageId);
    if (st?.kind === "lost") setLostFor(stageId);
    else void moveStage(stageId);
  };

  const lead = detail.data?.lead;
  const stage = stages.find((x) => x.id === lead?.stage_id);

  return (
    <Drawer
      open={id !== null}
      onClose={onClose}
      title={lead ? (
        <div>
          <div className="truncate text-lg font-semibold">{lead.full_name}</div>
          <a href={`tel:${lead.phone}`} className="inline-flex items-center gap-1 text-sm text-indigo-600"><Phone size={14} />{lead.phone}</a>
        </div>
      ) : t("common.loading")}
    >
      <Loader {...detail}>
        {(d) => (
          <div className="space-y-5">
            <ErrorBox error={act.error} />
            <div className="grid grid-cols-2 gap-3">
              <Field label={t("lead.stage")}>
                <Select value={d.lead.stage_id} onChange={(e) => onStage(e.target.value)} disabled={act.busy || !s.can("leads.write")}>
                  {stages.map((st) => <option key={st.id} value={st.id}>{st.name}</option>)}
                </Select>
              </Field>
              <Field label={t("lead.assignee")}>
                {s.can("leads.read_all") ? (
                  <Select
                    value={d.lead.assigned_to ?? ""}
                    disabled={act.busy}
                    onChange={async (e) => {
                      if (!e.target.value) return;
                      if (await act.run(() => post(`/crm/leads/${id}/assign`, { user_id: e.target.value }))) await refresh();
                    }}
                  >
                    <option value="">{t("lead.unassigned")}</option>
                    {sales.data?.items.map((u) => <option key={u.id} value={u.id}>{u.full_name}</option>)}
                    {d.lead.assigned_to && !sales.data?.items.some((u) => u.id === d.lead.assigned_to) && (
                      <option value={d.lead.assigned_to}>{t("lead.assignee")}</option>
                    )}
                  </Select>
                ) : !d.lead.assigned_to && s.can("leads.receive") ? (
                  <Button className="w-full" busy={act.busy} onClick={async () => {
                    if (await act.run(() => post(`/crm/leads/${id}/claim`))) await refresh();
                  }}>{t("lead.claim")}</Button>
                ) : <Input disabled value={d.lead.assigned_to === s.user.id ? s.user.full_name : t("lead.pool")} />}
              </Field>
            </div>

            <dl className="grid grid-cols-2 gap-x-4 gap-y-2 rounded-lg bg-slate-50 p-3 text-sm">
              <dt className="text-slate-500">{t("lead.source")}</dt>
              <dd>{tx(`src.${d.lead.source}`)}{d.lead.source_detail ? ` · ${d.lead.source_detail}` : ""}</dd>
              <dt className="text-slate-500">{t("lead.course")}</dt><dd>{d.lead.course_interest ?? "—"}</dd>
              <dt className="text-slate-500">{t("common.date")}</dt><dd>{dateTime(d.lead.created_at)}</dd>
              <dt className="text-slate-500">{t("lead.firstResponse")}</dt><dd>{dateTime(d.lead.first_response_at)}</dd>
              {d.lead.comment && <><dt className="text-slate-500">{t("common.comment")}</dt><dd className="whitespace-pre-wrap">{d.lead.comment}</dd></>}
              {d.lead.lost_reason && <><dt className="text-slate-500">{t("lead.lostReason")}</dt><dd>{d.lead.lost_reason}</dd></>}
            </dl>

            {s.can("leads.write") && stage?.kind === "open" && (
              <div className="flex flex-wrap items-end gap-2">
                <Field label={t("lead.trialAt")} className="flex-1">
                  <Input
                    type="datetime-local"
                    defaultValue={d.lead.trial_at ? toLocalInput(d.lead.trial_at) : ""}
                    onBlur={async (e) => {
                      const v = e.target.value;
                      if (!v) return;
                      if (await act.run(() => patch(`/crm/leads/${id}`, { trial_at: new Date(v).toISOString() }))) await refresh();
                    }}
                  />
                </Field>
                {s.canAddStudents && (
                  <Button variant="secondary" onClick={() => setToStudent(true)}>{t("lead.toStudent")}</Button>
                )}
              </div>
            )}

            {s.can("leads.write") && (
              <div className="space-y-2">
                <div className="flex gap-1">
                  {(["call", "comment"] as const).map((k) => (
                    <button key={k} onClick={() => setNoteType(k)} className={cx("inline-flex items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium", noteType === k ? "bg-indigo-50 text-indigo-700" : "text-slate-500 hover:bg-slate-100")}>
                      {k === "call" ? <Phone size={13} /> : <MessageSquare size={13} />}{k === "call" ? t("lead.call") : t("lead.note")}
                    </button>
                  ))}
                </div>
                <Textarea value={note} onChange={(e) => setNote(e.target.value)} placeholder={t("lead.addNote")} />
                <div className="flex justify-end">
                  <Button
                    size="sm"
                    busy={act.busy}
                    disabled={!note.trim()}
                    onClick={async () => {
                      if (await act.run(() => post(`/crm/leads/${id}/notes`, { type: noteType, body: note }))) {
                        setNote("");
                        await refresh();
                      }
                    }}
                  >
                    {t("common.save")}
                  </Button>
                </div>
              </div>
            )}

            {d.tasks.length > 0 && (
              <div>
                <h4 className="mb-2 text-sm font-semibold">{t("lead.tasks")}</h4>
                <ul className="space-y-1.5">
                  {d.tasks.map((tk) => (
                    <li key={tk.id} className="flex items-center justify-between gap-2 rounded-lg border border-slate-200 px-3 py-2 text-sm">
                      <div className={cx(tk.status !== "open" && "text-slate-400 line-through")}>
                        {tk.title}
                        <div className="text-xs text-slate-400">{dateTime(tk.due_at)}</div>
                      </div>
                      {tk.status === "open" && s.can("leads.write") && (
                        <Button size="sm" variant="secondary" onClick={async () => {
                          if (await act.run(() => post(`/crm/tasks/${tk.id}/complete`))) await refresh();
                        }}><Check size={14} />{t("task.done")}</Button>
                      )}
                    </li>
                  ))}
                </ul>
              </div>
            )}

            <div>
              <h4 className="mb-2 text-sm font-semibold">{t("lead.timeline")}</h4>
              <ol className="space-y-3 border-l border-slate-200 pl-4">
                {d.activities.map((a) => (
                  <li key={a.id} className="relative text-sm">
                    <span className="absolute -left-[21px] top-1.5 h-2 w-2 rounded-full bg-slate-300" />
                    <div className="flex flex-wrap items-center gap-x-2">
                      <Badge color={a.type === "call" ? "green" : a.type === "repeat_inquiry" ? "amber" : "gray"}>{tx(`act.${a.type}`)}</Badge>
                      <span className="text-xs text-slate-400">{dateTime(a.created_at)}{a.actor_name ? ` · ${a.actor_name}` : ""}</span>
                    </div>
                    {a.type === "stage_changed" && <div className="mt-0.5 text-slate-600">→ {stages.find((st) => st.id === (a.data as { to?: string })?.to)?.name}</div>}
                    {a.body && <p className="mt-0.5 whitespace-pre-wrap text-slate-700">{a.body}</p>}
                  </li>
                ))}
              </ol>
            </div>

            <Modal
              open={lostFor !== null}
              onClose={() => setLostFor(null)}
              title={t("lead.lostReason")}
              footer={<>
                <Button variant="secondary" onClick={() => setLostFor(null)}>{t("common.cancel")}</Button>
                <Button variant="danger" busy={act.busy} disabled={!lostReason.trim()} onClick={() => lostFor && moveStage(lostFor, lostReason)}>{t("common.save")}</Button>
              </>}
            >
              <Textarea autoFocus value={lostReason} onChange={(e) => setLostReason(e.target.value)} />
            </Modal>

            {toStudent && (
              <StudentFormModal
                open
                onClose={() => setToStudent(false)}
                lead={d.lead}
                onSaved={async () => {
                  setToStudent(false);
                  await refresh();
                }}
              />
            )}
          </div>
        )}
      </Loader>
    </Drawer>
  );
}

function toLocalInput(iso: string): string {
  const d = new Date(iso);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
