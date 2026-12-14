"use client";

import { Plus } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { GroupFormModal } from "@/components/GroupForm";
import { Badge, Button, Card, Loader, PageHeader, Select, Table, Td } from "@/components/ui";
import { qs, type List } from "@/lib/api";
import { date, money } from "@/lib/format";
import { useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Group } from "@/lib/types";

const statusColor = { forming: "amber", active: "green", finished: "indigo", archived: "gray" } as const;

export default function GroupsPage() {
  const { t } = useI18n();
  const s = useSession();
  const router = useRouter();
  const [status, setStatus] = useState("");
  const groups = useApi<List<Group>>(`/academic/groups${qs({ status, limit: 100 })}`);
  const [creating, setCreating] = useState(false);

  return (
    <>
      <PageHeader
        title={t("nav.groups")}
        actions={<>
          <Select value={status} onChange={(e) => setStatus(e.target.value)} className="w-40">
            <option value="">{t("common.all")}</option>
            {(["forming", "active", "finished", "archived"] as const).map((x) => <option key={x} value={x}>{t(`gs.${x}`)}</option>)}
          </Select>
          {s.can("groups.write") && <Button onClick={() => setCreating(true)}><Plus size={16} />{t("group.new")}</Button>}
        </>}
      />
      <Card>
        <Loader {...groups} empty={(d) => d.items.length === 0}>
          {(d) => (
            <Table head={[t("common.name"), t("group.teacher"), t("group.room"), t("group.students"), t("group.price"), t("group.start"), t("common.status")]}>
              {d.items.map((g) => (
                <tr key={g.id} className="hover:bg-slate-50">
                  <Td><Link href={`/admin/groups/${g.id}`} className="font-medium text-slate-900 hover:text-indigo-600">{g.name}</Link><div className="text-xs text-slate-400">{g.course_name}</div></Td>
                  <Td>{g.teacher_name ?? "—"}</Td>
                  <Td>{g.room_name ?? "—"}</Td>
                  <Td>{g.student_count}{g.capacity ? ` / ${g.capacity}` : ""}</Td>
                  <Td>{money(g.effective_price)}</Td>
                  <Td>{date(g.start_date)}</Td>
                  <Td><Badge color={statusColor[g.status]}>{t(`gs.${g.status}`)}</Badge></Td>
                </tr>
              ))}
            </Table>
          )}
        </Loader>
      </Card>
      {creating && <GroupFormModal onClose={() => setCreating(false)} onSaved={(g) => router.push(`/admin/groups/${g.id}`)} />}
    </>
  );
}
