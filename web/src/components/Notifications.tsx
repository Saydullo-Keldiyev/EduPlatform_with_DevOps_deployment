"use client";

import { Bell, Send } from "lucide-react";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";
import { get, post, type List } from "@/lib/api";
import { dateTime } from "@/lib/format";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { NotificationList, Stage } from "@/lib/types";
import { LeadPanel } from "./LeadPanel";
import { cx } from "./ui";

const POLL_MS = 60_000;

/** Qo'ng'iroqcha: avtomatlashtirish bildirishnomalari (har daqiqada yangilanadi). */
export function NotificationBell({ align = "left" }: { align?: "left" | "right" }) {
  const { t } = useI18n();
  const s = useSession();
  const router = useRouter();
  const [data, setData] = useState<NotificationList>();
  const [open, setOpen] = useState(false);
  const [lead, setLead] = useState<string | null>(null);
  const [stages, setStages] = useState<Stage[]>([]);
  const box = useRef<HTMLDivElement>(null);

  const load = useCallback(async () => {
    try {
      setData(await get<NotificationList>("/notifications?limit=30"));
    } catch {
      /* tarmoq xatosi — keyingi so'rovda */
    }
  }, []);

  useEffect(() => {
    void load();
    const id = setInterval(() => document.visibilityState === "visible" && void load(), POLL_MS);
    return () => clearInterval(id);
  }, [load]);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && setOpen(false);
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [open]);

  const markRead = async (ids?: number[]) => {
    await post("/notifications/read", { ids: ids ?? [] }).catch(() => undefined);
    await load();
  };

  const openItem = async (n: NotificationList["items"][number]) => {
    setOpen(false);
    if (!n.read_at) void markRead([n.id]);
    if (n.kind === "task" && s.can("leads.read")) {
      router.push("/admin/tasks");
    } else if (n.lead_id && s.can("leads.read")) {
      if (stages.length === 0) setStages((await get<List<Stage>>("/crm/stages").catch(() => ({ items: [] }))).items);
      setLead(n.lead_id);
    } else if (n.student_id && s.can("students.read")) {
      router.push(`/admin/students/${n.student_id}`);
    }
  };

  const unread = data?.unread ?? 0;
  return (
    <div className="relative" ref={box}>
      <button
        onClick={() => setOpen((o) => !o)}
        className="relative rounded-md p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-800"
        aria-label={t("notif.title")}
      >
        <Bell size={18} />
        {unread > 0 && (
          <span className="absolute -right-0.5 -top-0.5 min-w-4 rounded-full bg-rose-500 px-1 text-center text-[10px] font-semibold leading-4 text-white">
            {unread > 99 ? "99+" : unread}
          </span>
        )}
      </button>
      {open && (
        <div className={cx(
          "absolute z-50 mt-2 w-80 max-w-[calc(100vw-2rem)] overflow-hidden rounded-xl border border-slate-200 bg-white shadow-lg",
          align === "right" ? "right-0" : "left-0",
        )}>
          <div className="flex items-center justify-between border-b border-slate-100 px-4 py-2.5">
            <span className="text-sm font-semibold text-slate-900">{t("notif.title")}</span>
            {unread > 0 && (
              <button onClick={() => void markRead()} className="text-xs text-indigo-600 hover:underline">{t("notif.readAll")}</button>
            )}
          </div>
          <ul className="max-h-96 divide-y divide-slate-100 overflow-y-auto">
            {(data?.items ?? []).length === 0 && <li className="px-4 py-6 text-center text-sm text-slate-500">{t("notif.empty")}</li>}
            {data?.items.map((n) => (
              <li key={n.id}>
                <button onClick={() => void openItem(n)} className={cx("block w-full px-4 py-2.5 text-left hover:bg-slate-50", !n.read_at && "bg-indigo-50/50")}>
                  <div className="flex items-start gap-2">
                    {!n.read_at && <span className="mt-1.5 h-2 w-2 shrink-0 rounded-full bg-indigo-500" />}
                    <div className="min-w-0">
                      <div className="text-sm font-medium text-slate-900">{n.title}</div>
                      {n.body && <div className="mt-0.5 text-xs text-slate-600">{n.body}</div>}
                      <div className="mt-0.5 text-[11px] text-slate-400">{dateTime(n.created_at)}</div>
                    </div>
                  </div>
                </button>
              </li>
            ))}
          </ul>
          {data?.bot && (
            <div className="flex items-start gap-2 border-t border-slate-100 bg-slate-50 px-4 py-2.5 text-xs text-slate-600">
              <Send size={13} className="mt-0.5 shrink-0 text-sky-500" />
              {data.telegram_chats > 0 ? t("notif.tgOn") : (
                <a href={`https://t.me/${data.bot}`} target="_blank" rel="noreferrer" className="hover:underline">{t("notif.tgHint", { bot: data.bot })}</a>
              )}
            </div>
          )}
        </div>
      )}
      <LeadPanel id={lead} stages={stages} onClose={() => setLead(null)} onChanged={() => undefined} />
    </div>
  );
}
