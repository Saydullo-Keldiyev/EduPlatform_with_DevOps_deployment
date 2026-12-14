"use client";

import { ArrowLeft, Plus } from "lucide-react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useEffect, useState } from "react";
import { EnrollmentActions, EnrollmentBadge } from "@/components/EnrollmentActions";
import { InvoiceTable, PayModal } from "@/components/FinanceDialogs";
import { Badge, Button, Card, ErrorBox, Field, Input, Loader, PageHeader, Select, Stat, Table, Tabs, Td, Textarea } from "@/components/ui";
import { patch, post, type List } from "@/lib/api";
import { date, dateTime, money } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Group, StudentAttendance, StudentDetail, StudentFinance } from "@/lib/types";

type Tab = "groups" | "finance" | "attendance" | "info";

export default function StudentPage() {
  const { id } = useParams<{ id: string }>();
  const { t } = useI18n();
  const s = useSession();
  const student = useApi<StudentDetail>(`/academic/students/${id}`);
  const [tab, setTab] = useState<Tab>("groups");
  const tabs: { value: Tab; label: string }[] = [
    { value: "groups", label: t("student.groups") },
    ...(s.can("payments.read") ? [{ value: "finance" as Tab, label: t("student.finance") }] : []),
    { value: "attendance", label: t("student.attendance") },
    { value: "info", label: t("student.info") },
  ];

  return (
    <>
      <Link href="/admin/students" className="mb-3 inline-flex items-center gap-1 text-sm text-slate-500 hover:text-slate-800"><ArrowLeft size={14} />{t("nav.students")}</Link>
      <Loader {...student}>
        {(st) => (
          <>
            <PageHeader
              title={<span className="flex items-center gap-2">{st.full_name}<Badge color={st.status === "active" ? "green" : "gray"}>{t(st.status === "active" ? "student.active" : "student.inactive")}</Badge></span>}
              subtitle={<>
                {[st.phone, st.parent_phone && `${t("student.parentPhone")}: ${st.parent_phone}`].filter(Boolean).join(" · ")}
                <TelegramBadge studentId={st.id} />
              </>}
            />
            <Tabs value={tab} onChange={setTab} items={tabs} />
            {tab === "groups" && <GroupsTab st={st} reload={student.reload} />}
            {tab === "finance" && <FinanceTab studentId={st.id} />}
            {tab === "attendance" && <AttendanceTab studentId={st.id} />}
            {tab === "info" && <InfoTab st={st} reload={student.reload} />}
          </>
        )}
      </Loader>
    </>
  );
}

function TelegramBadge({ studentId }: { studentId: string }) {
  const { t } = useI18n();
  const links = useApi<{ telegram_chats: number }>(`/comms/students/${studentId}`);
  if (!links.data) return null;
  return <span className="ml-2">{links.data.telegram_chats > 0
    ? <Badge color="blue">✈ {t("student.telegram")}{links.data.telegram_chats > 1 ? ` · ${links.data.telegram_chats}` : ""}</Badge>
    : <Badge>{t("student.noTelegram")}</Badge>}</span>;
}

function GroupsTab({ st, reload }: { st: StudentDetail; reload: () => void }) {
  const { t } = useI18n();
  const s = useSession();
  const [adding, setAdding] = useState(false);
  return (
    <Card title={t("student.groups")} actions={s.canAddStudents && st.status === "active" && (
      <Button size="sm" onClick={() => setAdding(true)}><Plus size={14} />{t("student.enrollTo")}</Button>
    )}>
      {st.enrollments.length === 0 ? <div className="px-4 py-8 text-center text-sm text-slate-400">{t("common.empty")}</div> : (
        <Table head={[t("nav.groups"), t("student.joinedAt"), t("common.status"), t("student.personalPrice"), ""]}>
          {st.enrollments.map((e) => (
            <tr key={e.id}>
              <Td><Link href={`/admin/groups/${e.group_id}`} className="font-medium text-slate-900 hover:text-indigo-600">{e.group_name}</Link><div className="text-xs text-slate-400">{e.course_name}</div></Td>
              <Td>{date(e.joined_at)}{e.left_at && <div className="text-xs text-slate-400">→ {date(e.left_at)}{e.leave_reason ? ` · ${e.leave_reason}` : ""}</div>}</Td>
              <Td><EnrollmentBadge e={e} /></Td>
              <Td>{e.monthly_price != null ? money(e.monthly_price) : "—"}</Td>
              <Td>{s.can("students.write") && <EnrollmentActions e={{ ...e, student_name: st.full_name }} onDone={reload} />}</Td>
            </tr>
          ))}
        </Table>
      )}
      {adding && <AddToGroup studentId={st.id} onClose={() => setAdding(false)} onDone={() => { setAdding(false); reload(); }} />}
    </Card>
  );
}

function AddToGroup({ studentId, onClose, onDone }: { studentId: string; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const groups = useApi<List<Group>>("/academic/groups?limit=100");
  const [g, setG] = useState("");
  const [joined, setJoined] = useState(new Date().toISOString().slice(0, 10));
  const [price, setPrice] = useState("");
  const { busy, error, run } = useAction();
  return (
    <div className="border-t border-slate-100 p-4">
      <div className="grid gap-3 sm:grid-cols-4">
        <Field label={t("nav.groups")} className="sm:col-span-2">
          <Select value={g} onChange={(e) => setG(e.target.value)}>
            <option value="">—</option>
            {groups.data?.items.filter((x) => x.status === "active" || x.status === "forming")
              .map((x) => <option key={x.id} value={x.id}>{x.name} · {x.course_name} · {money(x.effective_price)}</option>)}
          </Select>
        </Field>
        <Field label={t("student.joinedAt")}><Input type="date" value={joined} onChange={(e) => setJoined(e.target.value)} /></Field>
        <Field label={`${t("student.personalPrice")} (${t("common.optional")})`}><Input inputMode="numeric" value={price} onChange={(e) => setPrice(e.target.value.replace(/\D/g, ""))} /></Field>
      </div>
      <div className="mt-3 flex items-center justify-end gap-2">
        <ErrorBox error={error} />
        <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
        <Button disabled={!g} busy={busy} onClick={async () => {
          if (await run(() => post(`/academic/groups/${g}/students`, { student_id: studentId, joined_at: joined, monthly_price: price ? Number(price) : undefined }))) onDone();
        }}>{t("common.save")}</Button>
      </div>
    </div>
  );
}

function FinanceTab({ studentId }: { studentId: string }) {
  const { t } = useI18n();
  const s = useSession();
  const fin = useApi<StudentFinance>(`/finance/students/${studentId}`);
  const [paying, setPaying] = useState(false);
  const act = useAction();
  return (
    <Loader {...fin}>
      {(f) => (
        <div className="space-y-4">
          <div className="grid grid-cols-3 gap-3">
            <Stat label={t("fin.debt")} value={money(f.debt)} tone={f.debt ? "red" : undefined} />
            <Stat label={t("fin.overdue")} value={money(f.overdue)} tone={f.overdue ? "red" : undefined} />
            <Stat label={t("fin.credit")} value={money(f.credit)} tone={f.credit ? "green" : undefined} />
          </div>
          <Card title={t("fin.invoices")} actions={s.can("payments.write") && <Button size="sm" onClick={() => setPaying(true)}>{t("fin.pay")}</Button>}>
            {f.invoices.length === 0 ? <div className="px-4 py-8 text-center text-sm text-slate-400">{t("common.empty")}</div>
              : <InvoiceTable items={f.invoices} onChanged={fin.reload} />}
          </Card>
          <Card title={t("fin.payments")}>
            <ErrorBox error={act.error} />
            {f.payments.length === 0 ? <div className="px-4 py-8 text-center text-sm text-slate-400">{t("common.empty")}</div> : (
              <Table head={[t("fin.number"), t("common.date"), t("common.amount"), t("fin.method"), t("common.comment"), ""]}>
                {f.payments.map((p) => (
                  <tr key={p.id} className={p.status === "cancelled" ? "text-slate-400 line-through" : ""}>
                    <Td className="text-slate-400">{p.number}</Td>
                    <Td>{dateTime(p.paid_at)}</Td>
                    <Td className="font-medium">{money(p.amount)}</Td>
                    <Td>{t(`pm.${p.method}` as never)}</Td>
                    <Td className="text-xs">{p.comment ?? ""}{p.received_by_name ? ` · ${p.received_by_name}` : ""}</Td>
                    <Td>{p.status === "completed" && ["cash", "card", "transfer"].includes(p.method) && s.can("invoices.adjust") && (
                      <Button size="sm" variant="ghost" busy={act.busy} onClick={async () => {
                        const reason = prompt(t("common.reason"));
                        if (reason && await act.run(() => post(`/finance/payments/${p.id}/cancel`, { reason }))) fin.reload();
                      }}>{t("fin.cancelPayment")}</Button>
                    )}</Td>
                  </tr>
                ))}
              </Table>
            )}
          </Card>
          {paying && <PayModal studentId={studentId} onClose={() => setPaying(false)} onDone={() => { setPaying(false); fin.reload(); }} />}
        </div>
      )}
    </Loader>
  );
}

function AttendanceTab({ studentId }: { studentId: string }) {
  const { t } = useI18n();
  const att = useApi<List<StudentAttendance>>(`/academic/students/${studentId}/attendance`);
  const color = { present: "green", absent: "red", late: "amber", excused: "blue" } as const;
  return (
    <Card>
      <Loader {...att} empty={(d) => d.items.length === 0}>
        {(d) => (
          <Table head={[t("common.date"), t("nav.groups"), t("common.status"), t("att.score"), t("att.topic")]}>
            {d.items.map((a, i) => (
              <tr key={i}>
                <Td>{date(a.lesson_date)}</Td>
                <Td>{a.group_name}</Td>
                <Td><Badge color={color[a.status as keyof typeof color] ?? "gray"}>{t(`att.${a.status}` as never)}</Badge></Td>
                <Td>{a.score ?? "—"}</Td>
                <Td className="text-slate-500">{a.topic ?? ""}{a.comment ? ` · ${a.comment}` : ""}</Td>
              </tr>
            ))}
          </Table>
        )}
      </Loader>
    </Card>
  );
}

function InfoTab({ st, reload }: { st: StudentDetail; reload: () => void }) {
  const { t } = useI18n();
  const s = useSession();
  const [f, setF] = useState({ full_name: "", phone: "", parent_name: "", parent_phone: "", birth_date: "", comment: "", status: "active" });
  useEffect(() => {
    setF({
      full_name: st.full_name, phone: st.phone ?? "", parent_name: st.parent_name ?? "", parent_phone: st.parent_phone ?? "",
      birth_date: st.birth_date ?? "", comment: st.comment ?? "", status: st.status,
    });
  }, [st]);
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });
  const { busy, error, run } = useAction();
  const [saved, setSaved] = useState(false);
  const fe = error?.fields ?? {};
  const ro = !s.can("students.write");
  return (
    <Card>
      <div className="grid gap-3 p-4 sm:grid-cols-2">
        <Field label={t("common.fullName")} error={fe.full_name}><Input value={f.full_name} onChange={set("full_name")} disabled={ro} /></Field>
        <Field label={t("common.phone")} error={fe.phone}><Input value={f.phone} onChange={set("phone")} disabled={ro} /></Field>
        <Field label={t("student.parentName")}><Input value={f.parent_name} onChange={set("parent_name")} disabled={ro} /></Field>
        <Field label={t("student.parentPhone")} error={fe.parent_phone}><Input value={f.parent_phone} onChange={set("parent_phone")} disabled={ro} /></Field>
        <Field label={t("student.birthDate")}><Input type="date" value={f.birth_date} onChange={set("birth_date")} disabled={ro} /></Field>
        <Field label={t("common.status")}>
          <Select value={f.status} onChange={set("status")} disabled={ro}>
            <option value="active">{t("student.active")}</option>
            <option value="inactive">{t("student.inactive")}</option>
          </Select>
        </Field>
        <Field label={t("common.comment")} className="sm:col-span-2"><Textarea value={f.comment} onChange={set("comment")} disabled={ro} /></Field>
      </div>
      {!ro && (
        <div className="flex items-center justify-end gap-3 border-t border-slate-100 px-4 py-3">
          {error && !Object.keys(fe).length && <ErrorBox error={error} />}
          {saved && <span className="text-sm text-emerald-600">{t("common.saved")}</span>}
          <Button busy={busy} onClick={async () => {
            setSaved(false);
            const body: Record<string, unknown> = { ...f };
            if (!f.birth_date) delete body.birth_date;
            if (await run(() => patch(`/academic/students/${st.id}`, body))) { setSaved(true); reload(); }
          }}>{t("common.save")}</Button>
        </div>
      )}
    </Card>
  );
}
