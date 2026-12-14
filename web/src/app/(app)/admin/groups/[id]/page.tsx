"use client";

import { ArrowLeft, Pencil, Plus } from "lucide-react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useState } from "react";
import { AttendanceEditor } from "@/components/Attendance";
import { LessonCalendar } from "@/components/Calendar";
import { EnrollModal, EnrollmentActions, EnrollmentBadge } from "@/components/EnrollmentActions";
import { GroupFormModal, ScheduleModal } from "@/components/GroupForm";
import { Badge, Button, Card, Loader, Modal, PageHeader, Table, Td } from "@/components/ui";
import { date, money } from "@/lib/format";
import { useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { GroupDetail, LessonEntry } from "@/lib/types";

const statusColor = { forming: "amber", active: "green", finished: "indigo", archived: "gray" } as const;

export default function GroupPage() {
  const { id } = useParams<{ id: string }>();
  const { t } = useI18n();
  const s = useSession();
  const [closed, setClosed] = useState(false);
  const group = useApi<GroupDetail>(`/academic/groups/${id}${closed ? "?include_closed=1" : ""}`);
  const [editing, setEditing] = useState(false);
  const [editSchedule, setEditSchedule] = useState(false);
  const [enrolling, setEnrolling] = useState(false);
  const [lesson, setLesson] = useState<LessonEntry | null>(null);
  const [version, setVersion] = useState(0);

  return (
    <>
      <Link href="/admin/groups" className="mb-3 inline-flex items-center gap-1 text-sm text-slate-500 hover:text-slate-800"><ArrowLeft size={14} />{t("nav.groups")}</Link>
      <Loader {...group}>
        {(g) => (
          <>
            <PageHeader
              title={<span className="flex items-center gap-2">{g.name}<Badge color={statusColor[g.status]}>{t(`gs.${g.status}`)}</Badge></span>}
              subtitle={`${g.course_name} · ${g.teacher_name ?? t("group.noTeacher")} · ${g.room_name ?? "—"} · ${money(g.effective_price)} ${t("common.sum")}`}
              actions={s.can("groups.write") && <Button variant="secondary" onClick={() => setEditing(true)}><Pencil size={14} />{t("common.edit")}</Button>}
            />
            <div className="grid gap-4 lg:grid-cols-3">
              <div className="space-y-4 lg:col-span-2">
                <Card title={t("group.calendar")}>
                  <div className="p-4"><LessonCalendar groupId={g.id} version={version} onPick={setLesson} /></div>
                </Card>
                <Card
                  title={`${t("group.students")} (${g.student_count}${g.capacity ? ` / ${g.capacity}` : ""})`}
                  actions={<>
                    <label className="flex items-center gap-1 text-xs text-slate-500"><input type="checkbox" checked={closed} onChange={(e) => setClosed(e.target.checked)} />{t("common.all")}</label>
                    {s.canAddStudents && <Button size="sm" onClick={() => setEnrolling(true)}><Plus size={14} />{t("common.add")}</Button>}
                  </>}
                >
                  {g.students.length === 0 ? <div className="px-4 py-8 text-center text-sm text-slate-400">{t("common.empty")}</div> : (
                    <Table head={[t("common.fullName"), t("common.phone"), t("student.joinedAt"), t("common.status"), ""]}>
                      {g.students.map((e) => (
                        <tr key={e.id}>
                          <Td><Link href={`/admin/students/${e.student_id}`} className="font-medium text-slate-900 hover:text-indigo-600">{e.student_name}</Link>
                            {e.monthly_price != null && <div className="text-xs text-slate-400">{money(e.monthly_price)}</div>}</Td>
                          <Td>{e.student_phone ?? e.parent_phone ?? "—"}</Td>
                          <Td>{date(e.joined_at)}</Td>
                          <Td><EnrollmentBadge e={e} /></Td>
                          <Td>{s.can("students.write") && <EnrollmentActions e={e} onDone={group.reload} />}</Td>
                        </tr>
                      ))}
                    </Table>
                  )}
                </Card>
              </div>
              <div className="space-y-4">
                <Card title={t("group.schedule")} actions={s.can("groups.write") && <Button size="sm" variant="ghost" onClick={() => setEditSchedule(true)}><Pencil size={14} /></Button>}>
                  <ul className="divide-y divide-slate-100 text-sm">
                    {g.schedule.length === 0 && <li className="px-4 py-4 text-slate-400">{t("common.empty")}</li>}
                    {g.schedule.map((sl, i) => (
                      <li key={i} className="flex justify-between px-4 py-2.5"><span className="font-medium">{t(`wd.${sl.weekday}` as never)}</span><span>{sl.start_time}–{sl.end_time}</span></li>
                    ))}
                  </ul>
                </Card>
                <Card>
                  <dl className="grid grid-cols-2 gap-y-2 p-4 text-sm">
                    <dt className="text-slate-500">{t("group.start")}</dt><dd>{date(g.start_date)}</dd>
                    <dt className="text-slate-500">{t("group.end")}</dt><dd>{date(g.end_date)}</dd>
                    <dt className="text-slate-500">{t("group.price")}</dt><dd>{money(g.effective_price)}</dd>
                  </dl>
                </Card>
              </div>
            </div>
            {editing && <GroupFormModal group={g} onClose={() => setEditing(false)} onSaved={() => { setEditing(false); group.reload(); }} />}
            {editSchedule && <ScheduleModal group={g} value={g.schedule} onClose={() => setEditSchedule(false)} onSaved={() => { setEditSchedule(false); group.reload(); setVersion((v) => v + 1); }} />}
            {enrolling && <EnrollModal groupId={g.id} onClose={() => setEnrolling(false)} onDone={() => { setEnrolling(false); group.reload(); }} />}
            <Modal open={lesson !== null} onClose={() => setLesson(null)} title={`${t("att.title")} · ${g.name}`} wide>
              {lesson && <AttendanceEditor groupId={g.id} day={lesson.date} startTime={lesson.start_time} canMark={s.can("attendance.write")} onSaved={() => setVersion((v) => v + 1)} />}
            </Modal>
          </>
        )}
      </Loader>
    </>
  );
}
