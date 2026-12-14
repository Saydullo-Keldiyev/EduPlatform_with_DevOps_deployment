"use client";

import { Check, GraduationCap, Phone } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { LeadPanel } from "@/components/LeadPanel";
import { Badge, Button, Card, ErrorBox, Loader, PageHeader, Tabs, cx } from "@/components/ui";
import { post, qs, type List } from "@/lib/api";
import { dateTime } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx } from "@/lib/i18n";
import type { Stage, Task } from "@/lib/types";

export default function TasksPage() {
  const { t } = useI18n();
  const tx = useTx();
  const [status, setStatus] = useState<"open" | "done">("open");
  const tasks = useApi<List<Task>>(`/crm/tasks${qs({ status, limit: 100 })}`);
  const stages = useApi<List<Stage>>("/crm/stages");
  const [lead, setLead] = useState<string | null>(null);
  const act = useAction();
  const now = Date.now();

  return (
    <>
      <PageHeader title={t("nav.tasks")} />
      <Tabs value={status} onChange={setStatus} items={[{ value: "open", label: t("task.open") }, { value: "done", label: t("task.done") }]} />
      <ErrorBox error={act.error} />
      <Card>
        <Loader {...tasks} empty={(d) => d.items.length === 0}>
          {(d) => (
            <ul className="divide-y divide-slate-100">
              {d.items.map((tk) => {
                const overdue = tk.status === "open" && Date.parse(tk.due_at) < now;
                return (
                  <li key={tk.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                    <button className="min-w-0 flex-1 text-left" onClick={() => tk.lead_id && setLead(tk.lead_id)}>
                      <div className="flex items-center gap-2">
                        <Badge color={tk.kind === "call" ? "green" : "gray"}>{tx(`task.kind.${tk.kind}`)}</Badge>
                        <span className="truncate text-sm font-medium text-slate-900">{tk.title}</span>
                      </div>
                      <div className={cx("mt-0.5 text-xs", overdue ? "font-medium text-rose-600" : "text-slate-500")}>
                        {overdue && `${t("task.overdue")} · `}{dateTime(tk.due_at)}
                        {tk.lead_phone && <span className="ml-2 inline-flex items-center gap-1 text-slate-500"><Phone size={11} />{tk.lead_phone}</span>}
                      </div>
                    </button>
                    {tk.student_id && (
                      <Link href={`/admin/students/${tk.student_id}`} className="inline-flex items-center gap-1 text-xs text-indigo-600 hover:underline">
                        <GraduationCap size={13} />{tk.student_name ?? t("task.student")}
                      </Link>
                    )}
                    {tk.status === "open" && (
                      <Button size="sm" variant="secondary" busy={act.busy} onClick={async () => {
                        if (await act.run(() => post(`/crm/tasks/${tk.id}/complete`))) await tasks.reload();
                      }}><Check size={14} />{t("task.done")}</Button>
                    )}
                  </li>
                );
              })}
            </ul>
          )}
        </Loader>
      </Card>
      <LeadPanel id={lead} stages={stages.data?.items ?? []} onClose={() => setLead(null)} onChanged={tasks.reload} />
    </>
  );
}
