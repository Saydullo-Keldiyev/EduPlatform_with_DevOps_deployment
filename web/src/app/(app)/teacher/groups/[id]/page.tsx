"use client";

import { ArrowLeft, ChevronLeft, ChevronRight } from "lucide-react";
import Link from "next/link";
import { useParams, useSearchParams } from "next/navigation";
import { Suspense, useState } from "react";
import { AttendanceEditor } from "@/components/Attendance";
import { LessonCalendar } from "@/components/Calendar";
import { Button, Input, Loader, Tabs } from "@/components/ui";
import { addDays, date, today } from "@/lib/format";
import { useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { GroupDetail } from "@/lib/types";

type Tab = "attendance" | "lessons" | "students";

function TeacherGroup() {
  const { id } = useParams<{ id: string }>();
  const params = useSearchParams();
  const { t } = useI18n();
  const s = useSession();
  const group = useApi<GroupDetail>(`/academic/groups/${id}`);
  const [day, setDay] = useState(params.get("date") ?? today());
  const [start, setStart] = useState<string | undefined>(params.get("start") ?? undefined);
  const [tab, setTab] = useState<Tab>("attendance");
  const [version, setVersion] = useState(0);
  const td = today();

  const go = (d: string) => { setDay(d); setStart(undefined); };

  return (
    <div>
      <Link href="/teacher" className="mb-3 inline-flex items-center gap-1 text-sm text-slate-500"><ArrowLeft size={14} />{t("common.back")}</Link>
      <Loader {...group}>
        {(g) => (
          <>
            <h1 className="text-lg font-semibold">{g.name}</h1>
            <p className="mb-4 text-sm text-slate-500">
              {g.course_name} · {g.room_name ?? "—"} · {g.schedule.map((sl) => `${t(`wd.${sl.weekday}` as never)} ${sl.start_time}`).join(", ")}
            </p>
            <Tabs value={tab} onChange={setTab} items={[
              { value: "attendance", label: t("att.title") },
              { value: "lessons", label: t("group.calendar") },
              { value: "students", label: `${t("group.students")} (${g.students.length})` },
            ]} />
            {tab === "attendance" && (
              <>
                <div className="mb-4 flex items-center gap-2">
                  <Button variant="secondary" size="sm" onClick={() => go(addDays(day, -1))}><ChevronLeft size={16} /></Button>
                  <Input type="date" value={day} max={td} onChange={(e) => e.target.value && go(e.target.value)} className="flex-1 text-center" />
                  <Button variant="secondary" size="sm" disabled={day >= td} onClick={() => go(addDays(day, 1))}><ChevronRight size={16} /></Button>
                </div>
                <AttendanceEditor
                  key={`${day}${start}${version}`}
                  groupId={g.id}
                  day={day}
                  startTime={start}
                  canMark={s.can("attendance.write") && day <= td}
                  onSaved={() => setVersion((v) => v)}
                />
              </>
            )}
            {tab === "lessons" && (
              <LessonCalendar groupId={g.id} onPick={(l) => { setDay(l.date); setStart(l.start_time); setTab("attendance"); setVersion((v) => v + 1); }} />
            )}
            {tab === "students" && (
              <ul className="divide-y divide-slate-100 rounded-xl border border-slate-200 bg-white">
                {g.students.map((e) => (
                  <li key={e.id} className="flex items-center justify-between px-4 py-3 text-sm">
                    <div>
                      <div className="font-medium">{e.student_name}</div>
                      <div className="text-xs text-slate-500">{t("student.joinedAt")}: {date(e.joined_at)}</div>
                    </div>
                    {(e.parent_phone || e.student_phone) && (
                      <a href={`tel:${e.parent_phone ?? e.student_phone}`} className="text-xs text-indigo-600">{e.parent_phone ?? e.student_phone}</a>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </>
        )}
      </Loader>
    </div>
  );
}

export default function Page() {
  return <Suspense><TeacherGroup /></Suspense>;
}
