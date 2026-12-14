"use client";

import { useState } from "react";
import { post, type List } from "@/lib/api";
import { today } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Group, Lead, StudentDetail } from "@/lib/types";
import { Button, ErrorBox, Field, Input, Modal, Select, Textarea } from "./ui";

/**
 * Yangi o'quvchi: o'zi kelgan (walk-in) yoki liddan. Liddan bo'lsa ism va telefon
 * liddan olinadi va lid "O'quvchi bo'ldi" bosqichiga o'tadi. Darhol guruhga yozish mumkin.
 */
export function StudentFormModal({ open, onClose, onSaved, lead }: {
  open: boolean; onClose: () => void; onSaved: (s: StudentDetail) => void; lead?: Lead;
}) {
  const { t } = useI18n();
  const groups = useApi<List<Group>>(open ? "/academic/groups?limit=100" : null);
  const [f, setF] = useState({
    full_name: lead?.full_name ?? "", phone: lead?.phone ?? "", parent_name: "", parent_phone: "",
    birth_date: "", comment: "", group_id: "", joined_at: today(),
  });
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });
  const { busy, error, run } = useAction();
  const fe = error?.fields ?? {};

  const submit = async () => {
    const body: Record<string, unknown> = {
      full_name: f.full_name, phone: f.phone, parent_name: f.parent_name, parent_phone: f.parent_phone, comment: f.comment,
    };
    if (f.birth_date) body.birth_date = f.birth_date;
    if (lead) body.lead_id = lead.id;
    if (f.group_id) {
      body.group_id = f.group_id;
      body.joined_at = f.joined_at;
    }
    const s = await run(() => post<StudentDetail>("/academic/students", body));
    if (s) onSaved(s);
  };

  const openGroups = groups.data?.items.filter((g) => g.status === "forming" || g.status === "active") ?? [];

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={lead ? `${t("lead.toStudent")}: ${lead.full_name}` : t("student.new")}
      wide
      footer={<>
        <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
        <Button busy={busy} onClick={submit}>{t("common.save")}</Button>
      </>}
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t("common.fullName")} error={fe.full_name} className="sm:col-span-2">
          <Input value={f.full_name} onChange={set("full_name")} autoFocus />
        </Field>
        <Field label={t("common.phone")} error={fe.phone} hint={t("student.phoneHint")}>
          <Input value={f.phone} onChange={set("phone")} inputMode="tel" placeholder="+998 90 123 45 67" />
        </Field>
        <Field label={t("student.birthDate")} error={fe.birth_date}>
          <Input type="date" value={f.birth_date} onChange={set("birth_date")} />
        </Field>
        <Field label={t("student.parentName")}>
          <Input value={f.parent_name} onChange={set("parent_name")} />
        </Field>
        <Field label={t("student.parentPhone")} error={fe.parent_phone}>
          <Input value={f.parent_phone} onChange={set("parent_phone")} inputMode="tel" placeholder="+998 90 123 45 67" />
        </Field>
        <Field label={`${t("student.enrollTo")} (${t("common.optional")})`} error={fe.group_id}>
          <Select value={f.group_id} onChange={set("group_id")}>
            <option value="">—</option>
            {openGroups.map((g) => <option key={g.id} value={g.id}>{g.name} · {g.course_name}</option>)}
          </Select>
        </Field>
        {f.group_id && (
          <Field label={t("student.joinedAt")} error={fe.joined_at}>
            <Input type="date" value={f.joined_at} onChange={set("joined_at")} />
          </Field>
        )}
        <Field label={t("common.comment")} className="sm:col-span-2">
          <Textarea value={f.comment} onChange={set("comment")} />
        </Field>
      </div>
      {error && !Object.keys(fe).length && <div className="mt-3"><ErrorBox error={error} /></div>}
    </Modal>
  );
}
