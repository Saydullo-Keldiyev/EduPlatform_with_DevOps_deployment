"use client";

import { Plus } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { StudentFormModal } from "@/components/StudentForm";
import { Badge, Button, Card, Input, Loader, PageHeader, Select, Table, Td } from "@/components/ui";
import { qs, type List } from "@/lib/api";
import { date } from "@/lib/format";
import { useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Group, Student } from "@/lib/types";

export default function StudentsPage() {
  const { t } = useI18n();
  const s = useSession();
  const router = useRouter();
  const [q, setQ] = useState("");
  const [status, setStatus] = useState("active");
  const [group, setGroup] = useState("");
  const groups = useApi<List<Group>>("/academic/groups?limit=100");
  const students = useApi<List<Student>>(`/academic/students${qs({ q, status, group_id: group, limit: 100 })}`);
  const [creating, setCreating] = useState(false);

  return (
    <>
      <PageHeader
        title={t("nav.students")}
        actions={<>
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("common.search")} className="w-52" />
          <Select value={group} onChange={(e) => setGroup(e.target.value)} className="w-44">
            <option value="">{t("nav.groups")}: {t("common.all")}</option>
            {groups.data?.items.map((g) => <option key={g.id} value={g.id}>{g.name}</option>)}
          </Select>
          <Select value={status} onChange={(e) => setStatus(e.target.value)} className="w-32">
            <option value="">{t("common.all")}</option>
            <option value="active">{t("student.active")}</option>
            <option value="inactive">{t("student.inactive")}</option>
          </Select>
          {s.canAddStudents && <Button onClick={() => setCreating(true)}><Plus size={16} />{t("student.new")}</Button>}
        </>}
      />
      <Card>
        <Loader {...students} empty={(d) => d.items.length === 0}>
          {(d) => (
            <Table head={[t("common.fullName"), t("common.phone"), t("student.parentPhone"), t("common.status"), t("common.date")]}>
              {d.items.map((st) => (
                <tr key={st.id} className="hover:bg-slate-50">
                  <Td>
                    <Link href={`/admin/students/${st.id}`} className="font-medium text-slate-900 hover:text-indigo-600">{st.full_name}</Link>
                    {st.lead_id && <span className="ml-2"><Badge color="indigo">{t("student.fromLead")}</Badge></span>}
                  </Td>
                  <Td>{st.phone ?? "—"}</Td>
                  <Td>{st.parent_phone ?? "—"}{st.parent_name && <div className="text-xs text-slate-400">{st.parent_name}</div>}</Td>
                  <Td><Badge color={st.status === "active" ? "green" : "gray"}>{t(st.status === "active" ? "student.active" : "student.inactive")}</Badge></Td>
                  <Td className="text-slate-500">{date(st.created_at)}</Td>
                </tr>
              ))}
            </Table>
          )}
        </Loader>
      </Card>
      {creating && <StudentFormModal open onClose={() => setCreating(false)} onSaved={(st) => router.push(`/admin/students/${st.id}`)} />}
    </>
  );
}
