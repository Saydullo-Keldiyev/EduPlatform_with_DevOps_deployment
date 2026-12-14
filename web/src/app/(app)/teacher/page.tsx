"use client";

import { CalendarCheck, ChevronRight, Users } from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
import { Badge, Empty, Spinner } from "@/components/ui";
import { get, qs, type List } from "@/lib/api";
import { addDays, date, today } from "@/lib/format";
import { useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Group, LessonEntry } from "@/lib/types";

type TodayLesson = LessonEntry & { group: Group };

// O'qituvchi bosh sahifasi: bugungi darslar (bir bosishda davomat) va guruhlar ro'yxati.
export default function TeacherHome() {
  const { t } = useI18n();
  const s = useSession();
  const groups = useApi<List<Group>>("/academic/groups?limit=100");
  const [lessons, setLessons] = useState<TodayLesson[] | null>(null);
  const td = today();

  useEffect(() => {
    if (!groups.data) return;
    const active = groups.data.items.filter((g) => g.status === "active" || g.status === "forming");
    Promise.all(active.map((g) =>
      get<List<LessonEntry>>(`/academic/groups/${g.id}/lessons${qs({ from: td, to: addDays(td, 1) })}`)
        .then((r) => r.items.map((l) => ({ ...l, group: g })))
        .catch(() => [] as TodayLesson[]),
    )).then((all) => setLessons(all.flat().sort((a, b) => a.start_time.localeCompare(b.start_time))));
  }, [groups.data, td]);

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-lg font-semibold">{t("teacher.hello")}, {s.user.full_name.split(" ")[0]}!</h1>
        <p className="text-sm text-slate-500">{date(td)}</p>
      </div>

      <section>
        <h2 className="mb-2 flex items-center gap-2 text-sm font-semibold text-slate-700"><CalendarCheck size={16} />{t("teacher.todayLessons")}</h2>
        {lessons === null ? <Spinner /> : lessons.length === 0 ? (
          <div className="rounded-xl border border-dashed border-slate-300 bg-white"><Empty text={t("teacher.noLessonsToday")} /></div>
        ) : (
          <div className="space-y-2">
            {lessons.map((l) => (
              <Link
                key={`${l.group.id}${l.start_time}`}
                href={`/teacher/groups/${l.group.id}?date=${l.date}&start=${l.start_time}`}
                className="flex items-center justify-between gap-3 rounded-xl border border-slate-200 bg-white p-4 active:bg-slate-50"
              >
                <div className="min-w-0">
                  <div className="text-lg font-semibold">{l.start_time}<span className="text-sm font-normal text-slate-400">–{l.end_time}</span></div>
                  <div className="truncate text-sm font-medium text-slate-800">{l.group.name}</div>
                  <div className="truncate text-xs text-slate-500">{l.group.course_name} · {l.group.room_name ?? "—"} · {l.group.student_count} <Users size={11} className="inline" /></div>
                </div>
                {l.status === "held" ? <Badge color="green">{t("teacher.marked")} ✓{l.present}</Badge>
                  : l.status === "cancelled" ? <Badge color="red">{t("att.cancelled")}</Badge>
                  : <span className="rounded-lg bg-indigo-600 px-3 py-2 text-sm font-medium text-white">{t("teacher.markNow")}</span>}
              </Link>
            ))}
          </div>
        )}
      </section>

      <section>
        <h2 className="mb-2 text-sm font-semibold text-slate-700">{t("nav.myGroups")}</h2>
        {!groups.data ? <Spinner /> : groups.data.items.length === 0 ? <Empty /> : (
          <ul className="divide-y divide-slate-100 rounded-xl border border-slate-200 bg-white">
            {groups.data.items.map((g) => (
              <li key={g.id}>
                <Link href={`/teacher/groups/${g.id}`} className="flex items-center justify-between gap-3 px-4 py-3 active:bg-slate-50">
                  <div className="min-w-0">
                    <div className="truncate text-sm font-medium">{g.name}</div>
                    <div className="truncate text-xs text-slate-500">{g.course_name} · {g.student_count} {t("group.students").toLowerCase()}</div>
                  </div>
                  <ChevronRight size={18} className="text-slate-400" />
                </Link>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}
