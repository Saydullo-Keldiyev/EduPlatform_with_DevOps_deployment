"use client";

import { ArrowRightLeft, Snowflake, UserMinus } from "lucide-react";
import { useState } from "react";
import { post, type List } from "@/lib/api";
import { date as fmtDate, today } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Enrollment, Group, Student } from "@/lib/types";
import { Badge, Button, ErrorBox, Field, Input, Modal, Select } from "./ui";

export function EnrollmentBadge({ e }: { e: Enrollment }) {
  const { t } = useI18n();
  const color = { active: "green", frozen: "blue", left: "gray", transferred: "gray", completed: "indigo" } as const;
  return (
    <Badge color={color[e.status]}>
      {t(`enr.${e.status}`)}{e.status === "frozen" && e.frozen_until ? ` · ${fmtDate(e.frozen_until)}` : ""}
    </Badge>
  );
}

type Kind = "freeze" | "leave" | "transfer";

/** A'zolik amallari: muzlatish / muzlatishni bekor qilish / chiqarish / ko'chirish. */
export function EnrollmentActions({ e, onDone }: { e: Enrollment; onDone: () => void }) {
  const { t } = useI18n();
  const [kind, setKind] = useState<Kind | null>(null);
  const act = useAction();
  if (e.status !== "active" && e.status !== "frozen") return null;
  return (
    <div className="flex flex-wrap justify-end gap-1">
      {e.status === "active" ? (
        <Button size="sm" variant="ghost" onClick={() => setKind("freeze")} title={t("enr.freeze")}><Snowflake size={14} /></Button>
      ) : (
        <Button size="sm" variant="ghost" busy={act.busy} onClick={async () => {
          if (await act.run(() => post(`/academic/enrollments/${e.id}/unfreeze`))) onDone();
        }}>{t("enr.unfreeze")}</Button>
      )}
      <Button size="sm" variant="ghost" onClick={() => setKind("transfer")} title={t("enr.transfer")}><ArrowRightLeft size={14} /></Button>
      <Button size="sm" variant="ghost" onClick={() => setKind("leave")} title={t("enr.leave")}><UserMinus size={14} /></Button>
      {kind && <EnrollmentDialog e={e} kind={kind} onClose={() => setKind(null)} onDone={() => { setKind(null); onDone(); }} />}
      <ErrorBox error={act.error} />
    </div>
  );
}

function EnrollmentDialog({ e, kind, onClose, onDone }: { e: Enrollment; kind: Kind; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const groups = useApi<List<Group>>(kind === "transfer" ? "/academic/groups?limit=100" : null);
  const [f, setF] = useState({ from: today(), until: "", date: today(), reason: "", to_group_id: "" });
  const set = (k: keyof typeof f) => (ev: { target: { value: string } }) => setF({ ...f, [k]: ev.target.value });
  const { busy, error, run } = useAction();
  const fe = error?.fields ?? {};
  const title = { freeze: t("enr.freeze"), leave: t("enr.leave"), transfer: t("enr.transfer") }[kind];

  const submit = async () => {
    const path = `/academic/enrollments/${e.id}/${kind}`;
    const body =
      kind === "freeze" ? { from: f.from, until: f.until || null }
      : kind === "leave" ? { date: f.date, reason: f.reason }
      : { to_group_id: f.to_group_id, date: f.date };
    if (await run(() => post(path, body))) onDone();
  };

  return (
    <Modal open onClose={onClose} title={`${title}${e.student_name ? `: ${e.student_name}` : ""}`} footer={<>
      <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
      <Button variant={kind === "leave" ? "danger" : "primary"} busy={busy} onClick={submit}>{t("common.save")}</Button>
    </>}>
      <div className="space-y-3">
        {kind === "freeze" && <>
          <Field label={t("common.from")} error={fe.from}><Input type="date" value={f.from} onChange={set("from")} /></Field>
          <Field label={`${t("common.to")} (${t("common.optional")})`} error={fe.until}><Input type="date" value={f.until} onChange={set("until")} /></Field>
        </>}
        {kind === "leave" && <>
          <Field label={t("common.date")} error={fe.date}><Input type="date" value={f.date} onChange={set("date")} /></Field>
          <Field label={t("common.reason")}><Input value={f.reason} onChange={set("reason")} /></Field>
        </>}
        {kind === "transfer" && <>
          <Field label={t("enr.toGroup")} error={fe.to_group_id}>
            <Select value={f.to_group_id} onChange={set("to_group_id")}>
              <option value="">—</option>
              {groups.data?.items.filter((g) => g.id !== e.group_id && (g.status === "active" || g.status === "forming"))
                .map((g) => <option key={g.id} value={g.id}>{g.name} · {g.course_name}</option>)}
            </Select>
          </Field>
          <Field label={t("common.date")} error={fe.date}><Input type="date" value={f.date} onChange={set("date")} /></Field>
        </>}
        {error && !Object.keys(fe).length && <ErrorBox error={error} />}
      </div>
    </Modal>
  );
}

/** Mavjud o'quvchini guruhga yozish (qidiruv bilan). */
export function EnrollModal({ groupId, onClose, onDone }: { groupId: string; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const [q, setQ] = useState("");
  const students = useApi<List<Student>>(`/academic/students?status=active&limit=20${q ? `&q=${encodeURIComponent(q)}` : ""}`);
  const [pick, setPick] = useState<Student | null>(null);
  const [joined, setJoined] = useState(today());
  const [price, setPrice] = useState("");
  const { busy, error, run } = useAction();
  return (
    <Modal open onClose={onClose} title={t("student.enrollTo")} footer={<>
      <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
      <Button disabled={!pick} busy={busy} onClick={async () => {
        if (await run(() => post(`/academic/groups/${groupId}/students`, {
          student_id: pick!.id, joined_at: joined, monthly_price: price ? Number(price) : undefined,
        }))) onDone();
      }}>{t("common.save")}</Button>
    </>}>
      <div className="space-y-3">
        <Input autoFocus value={q} onChange={(e) => { setQ(e.target.value); setPick(null); }} placeholder={t("common.search")} />
        <ul className="max-h-56 divide-y divide-slate-100 overflow-y-auto rounded-lg border border-slate-200">
          {students.data?.items.map((s) => (
            <li key={s.id}>
              <button onClick={() => setPick(s)} className={`w-full px-3 py-2 text-left text-sm ${pick?.id === s.id ? "bg-indigo-50" : "hover:bg-slate-50"}`}>
                <div className="font-medium">{s.full_name}</div>
                <div className="text-xs text-slate-500">{s.phone ?? s.parent_phone}</div>
              </button>
            </li>
          ))}
        </ul>
        <div className="grid grid-cols-2 gap-3">
          <Field label={t("student.joinedAt")}><Input type="date" value={joined} onChange={(e) => setJoined(e.target.value)} /></Field>
          <Field label={`${t("student.personalPrice")} (${t("common.optional")})`}><Input inputMode="numeric" value={price} onChange={(e) => setPrice(e.target.value.replace(/\D/g, ""))} /></Field>
        </div>
        <ErrorBox error={error} />
      </div>
    </Modal>
  );
}
