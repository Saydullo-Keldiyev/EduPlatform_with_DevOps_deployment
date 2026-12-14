"use client";

import { Check } from "lucide-react";
import { useEffect, useState } from "react";
import { put, qs } from "@/lib/api";
import { date as fmtDate } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { AttendanceRow, AttendanceSheet } from "@/lib/types";
import { Badge, Button, Empty, ErrorBox, Input, Loader, cx } from "./ui";

type Status = NonNullable<AttendanceRow["status"]>;
const STATUSES: Status[] = ["present", "absent", "late", "excused"];
const tone: Record<Status, string> = {
  present: "bg-emerald-600 text-white border-emerald-600",
  absent: "bg-rose-600 text-white border-rose-600",
  late: "bg-amber-500 text-white border-amber-500",
  excused: "bg-sky-600 text-white border-sky-600",
};

/**
 * Bir kunlik davomat varag'i: har bir o'quvchiga holat (katta tugmalar — telefon uchun),
 * ixtiyoriy baho va izoh. Admin panel va o'qituvchi paneli ikkalasida ishlatiladi.
 */
export function AttendanceEditor({ groupId, day, startTime, canMark, onSaved }: {
  groupId: string; day: string; startTime?: string; canMark: boolean; onSaved?: () => void;
}) {
  const { t } = useI18n();
  const sheet = useApi<AttendanceSheet>(`/academic/groups/${groupId}/attendance/${day}${qs({ start_time: startTime })}`);
  const [rows, setRows] = useState<Record<string, { status: Status | null; score: string; comment: string }>>({});
  const [topic, setTopic] = useState("");
  const [saved, setSaved] = useState(false);
  const act = useAction();

  useEffect(() => {
    if (!sheet.data) return;
    setRows(Object.fromEntries(sheet.data.items.map((r) => [r.student_id, {
      status: r.status, score: r.score === null ? "" : String(r.score), comment: r.comment ?? "",
    }])));
    setTopic(sheet.data.lesson?.topic ?? "");
  }, [sheet.data]);

  const setRow = (id: string, patch: Partial<(typeof rows)[string]>) => {
    setSaved(false);
    setRows((r) => ({ ...r, [id]: { ...r[id], ...patch } }));
  };

  const save = async (cancelled = false) => {
    const d = sheet.data!;
    const items = cancelled ? [] : Object.entries(rows)
      .filter(([, r]) => r.status)
      .map(([id, r]) => ({ student_id: id, status: r.status, score: r.score === "" ? null : Number(r.score), comment: r.comment }));
    const res = await act.run(() => put<AttendanceSheet>(`/academic/groups/${groupId}/attendance/${day}`, {
      start_time: d.start_time, end_time: d.end_time, topic, cancelled, items,
    }));
    if (res) {
      sheet.setData(res);
      setSaved(true);
      onSaved?.();
    }
  };

  if (sheet.error?.code === "validation_failed" && sheet.error.fields.start_time) {
    return <Empty text={t("att.noLesson")} />;
  }

  return (
    <Loader {...sheet}>
      {(d) => (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center gap-2 text-sm text-slate-600">
            <span className="font-medium text-slate-900">{fmtDate(d.date)}</span>
            <span>{d.start_time}–{d.end_time}</span>
            {d.lesson && <Badge color={d.lesson.status === "cancelled" ? "red" : "green"}>{d.lesson.status === "cancelled" ? t("att.cancelled") : t("att.held")}</Badge>}
          </div>
          {d.items.length === 0 ? <Empty text={t("att.empty")} /> : (
            <>
              <Input value={topic} onChange={(e) => setTopic(e.target.value)} placeholder={t("att.topic")} disabled={!canMark} />
              {canMark && (
                <div className="flex justify-end">
                  <Button size="sm" variant="ghost" onClick={() => d.items.forEach((r) => setRow(r.student_id, { status: "present" }))}>
                    <Check size={14} />{t("att.allPresent")}
                  </Button>
                </div>
              )}
              <ul className="divide-y divide-slate-100 rounded-xl border border-slate-200 bg-white">
                {d.items.map((r) => {
                  const v = rows[r.student_id] ?? { status: null, score: "", comment: "" };
                  return (
                    <li key={r.student_id} className="space-y-2 p-3">
                      <div className="flex items-center justify-between gap-2">
                        <div className="min-w-0">
                          <div className="truncate text-sm font-medium text-slate-900">{r.full_name}</div>
                          <div className="text-xs text-slate-400">{r.parent_phone ?? r.phone}</div>
                        </div>
                        <Input
                          className="h-9 w-20 shrink-0 text-center"
                          inputMode="numeric"
                          placeholder={t("att.score")}
                          value={v.score}
                          disabled={!canMark}
                          onChange={(e) => setRow(r.student_id, { score: e.target.value.replace(/\D/g, "").slice(0, 3) })}
                        />
                      </div>
                      <div className="grid grid-cols-4 gap-1.5">
                        {STATUSES.map((st) => (
                          <button
                            key={st}
                            disabled={!canMark}
                            onClick={() => setRow(r.student_id, { status: st })}
                            className={cx(
                              "h-10 rounded-lg border text-xs font-medium sm:text-sm",
                              v.status === st ? tone[st] : "border-slate-200 bg-white text-slate-600 hover:bg-slate-50",
                            )}
                          >
                            {t(`att.${st}`)}
                          </button>
                        ))}
                      </div>
                    </li>
                  );
                })}
              </ul>
              <ErrorBox error={act.error} />
              {canMark && (
                <div className="sticky bottom-0 -mx-1 flex flex-wrap items-center justify-between gap-2 bg-white/90 px-1 py-2 backdrop-blur">
                  <Button variant="ghost" size="sm" busy={act.busy} onClick={() => save(true)}>{t("att.cancelled")}</Button>
                  <div className="flex items-center gap-2">
                    {saved && <span className="text-sm text-emerald-600">{t("common.saved")}</span>}
                    <Button busy={act.busy} onClick={() => save(false)}>{t("att.save")}</Button>
                  </div>
                </div>
              )}
            </>
          )}
        </div>
      )}
    </Loader>
  );
}
