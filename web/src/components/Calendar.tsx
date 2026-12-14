"use client";

import { ChevronLeft, ChevronRight } from "lucide-react";
import { useState } from "react";
import { qs, type List } from "@/lib/api";
import { addDays, monthLabel, monthStart, today } from "@/lib/format";
import { useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { LessonEntry } from "@/lib/types";
import { Button, Loader, cx } from "./ui";

/** Oy bo'yicha darslar ro'yxati: rejadagi, o'tilgan (keldi/kelmadi soni), bekor qilingan. */
export function LessonCalendar({ groupId, onPick, version }: {
  groupId: string; onPick: (l: LessonEntry) => void; version?: number;
}) {
  const { t, locale } = useI18n();
  const [month, setMonth] = useState(monthStart(today()));
  const next = monthStart(addDays(month, 32));
  const lessons = useApi<List<LessonEntry>>(`/academic/groups/${groupId}/lessons${qs({ from: month, to: next, v: version })}`);
  const td = today();

  return (
    <div>
      <div className="mb-3 flex items-center justify-between">
        <Button size="sm" variant="ghost" onClick={() => setMonth(monthStart(addDays(month, -1)))}><ChevronLeft size={16} /></Button>
        <span className="text-sm font-semibold">{monthLabel(month, locale)}</span>
        <Button size="sm" variant="ghost" onClick={() => setMonth(next)}><ChevronRight size={16} /></Button>
      </div>
      <Loader {...lessons} empty={(d) => d.items.length === 0}>
        {(d) => (
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
            {d.items.map((l) => {
              const future = l.date > td;
              return (
                <button
                  key={`${l.date}${l.start_time}`}
                  disabled={future}
                  onClick={() => onPick(l)}
                  className={cx(
                    "rounded-lg border p-2.5 text-left text-sm transition-colors disabled:cursor-default",
                    l.status === "held" ? "border-emerald-200 bg-emerald-50" : l.status === "cancelled" ? "border-rose-200 bg-rose-50" :
                      future ? "border-slate-200 bg-white opacity-60" : l.date === td ? "border-indigo-300 bg-indigo-50" : "border-amber-200 bg-amber-50",
                    !future && "hover:border-indigo-400",
                  )}
                >
                  <div className="font-medium">{l.date.slice(8)}.{l.date.slice(5, 7)} <span className="text-xs text-slate-500">{t(`wd.${new Date(`${l.date}T00:00:00Z`).getUTCDay() || 7}` as never)}</span></div>
                  <div className="text-xs text-slate-500">{l.start_time}–{l.end_time}</div>
                  <div className="mt-1 text-xs">
                    {l.status === "held" ? <span className="text-emerald-700">✓ {l.present} · ✗ {l.absent}</span>
                      : l.status === "cancelled" ? <span className="text-rose-700">{t("att.cancelled")}</span>
                      : future ? t("att.planned") : <span className="text-amber-700">{t("att.notMarked")}</span>}
                  </div>
                </button>
              );
            })}
          </div>
        )}
      </Loader>
    </div>
  );
}
