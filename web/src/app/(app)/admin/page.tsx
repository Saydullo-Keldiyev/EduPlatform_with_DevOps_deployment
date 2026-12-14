"use client";

import Link from "next/link";
import { Card, PageHeader, Stat, Table, Td } from "@/components/ui";
import { qs, type List } from "@/lib/api";
import { dateTime, money } from "@/lib/format";
import { useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { CashReport, Debtor, Group, Stage, Task } from "@/lib/types";

export default function Dashboard() {
  const { t } = useI18n();
  const s = useSession();
  const stages = useApi<List<Stage>>(s.can("leads.read") ? "/crm/stages" : null);
  const tasks = useApi<List<Task>>(s.can("leads.read") ? `/crm/tasks${qs({ status: "open", assignee_id: s.user.id, limit: 10 })}` : null);
  const groups = useApi<List<Group>>(s.can("groups.read") ? "/academic/groups?status=active&limit=100" : null);
  const cash = useApi<CashReport>(s.can("reports.view") ? "/finance/reports/cash" : null);
  const debtors = useApi<List<Debtor>>(s.can("payments.read") ? "/finance/debtors?limit=8" : null);

  const openLeads = stages.data?.items.filter((x) => x.kind === "open").reduce((a, x) => a + x.lead_count, 0);
  const students = groups.data?.items.reduce((a, g) => a + g.student_count, 0);
  const debt = debtors.data?.items.reduce((a, d) => a + d.overdue_amount, 0);

  return (
    <>
      <PageHeader title={`${t("teacher.hello")}, ${s.user.full_name.split(" ")[0]}`} subtitle={s.tenant.name} />
      <div className="mb-6 grid grid-cols-2 gap-3 lg:grid-cols-4">
        {stages.data && <Stat label={t("dash.newLeads")} value={openLeads} />}
        {groups.data && <Stat label={t("dash.students")} value={students} />}
        {cash.data && <Stat label={t("dash.income")} value={`${money(cash.data.total_in)}`} tone="green" />}
        {debtors.data && <Stat label={t("dash.debt")} value={money(debt)} tone={debt ? "red" : undefined} />}
      </div>
      <div className="grid gap-4 lg:grid-cols-2">
        {tasks.data && (
          <Card title={t("dash.myTasks")} actions={<Link href="/admin/tasks" className="text-xs text-indigo-600">{t("common.more")}</Link>}>
            <ul className="divide-y divide-slate-100">
              {tasks.data.items.length === 0 && <li className="px-4 py-6 text-center text-sm text-slate-400">{t("common.empty")}</li>}
              {tasks.data.items.map((tk) => (
                <li key={tk.id} className="px-4 py-2.5 text-sm">
                  <div className="truncate font-medium">{tk.title}</div>
                  <div className={Date.parse(tk.due_at) < Date.now() ? "text-xs text-rose-600" : "text-xs text-slate-500"}>{dateTime(tk.due_at)}</div>
                </li>
              ))}
            </ul>
          </Card>
        )}
        {debtors.data && (
          <Card title={t("dash.debtors")} actions={<Link href="/admin/finance?tab=debtors" className="text-xs text-indigo-600">{t("common.more")}</Link>}>
            {debtors.data.items.length === 0 ? <div className="px-4 py-6 text-center text-sm text-slate-400">{t("common.empty")}</div> : (
              <Table head={[t("common.fullName"), t("fin.debt")]}>
                {debtors.data.items.map((d) => (
                  <tr key={d.student_id}>
                    <Td><Link href={`/admin/students/${d.student_id}`} className="font-medium text-slate-900 hover:text-indigo-600">{d.full_name}</Link><div className="text-xs text-slate-400">{d.groups}</div></Td>
                    <Td className="text-right font-medium text-rose-600">{money(d.overdue_amount)}</Td>
                  </tr>
                ))}
              </Table>
            )}
          </Card>
        )}
        {groups.data && (
          <Card title={t("dash.groups")} actions={<Link href="/admin/groups" className="text-xs text-indigo-600">{t("common.more")}</Link>}>
            <Table head={[t("common.name"), t("group.teacher"), t("group.students")]}>
              {groups.data.items.slice(0, 8).map((g) => (
                <tr key={g.id}>
                  <Td><Link href={`/admin/groups/${g.id}`} className="font-medium text-slate-900 hover:text-indigo-600">{g.name}</Link><div className="text-xs text-slate-400">{g.course_name}</div></Td>
                  <Td>{g.teacher_name ?? "—"}</Td>
                  <Td>{g.student_count}{g.capacity ? ` / ${g.capacity}` : ""}</Td>
                </tr>
              ))}
            </Table>
          </Card>
        )}
      </div>
    </>
  );
}
