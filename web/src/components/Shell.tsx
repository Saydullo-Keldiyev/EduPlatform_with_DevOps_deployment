"use client";

import {
  BookOpen, CalendarCheck, Send, ShieldCheck, ClipboardList, GraduationCap, LayoutDashboard, LogOut, Menu, Users, UserCog, Wallet, Filter, X, Zap, CreditCard, Building2, Plug,
} from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useState, type ReactNode } from "react";
import { post } from "@/lib/api";
import { useI18n, type TKey } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Feature } from "@/lib/types";
import { LangSwitch } from "./LangSwitch";
import { NotificationBell } from "./Notifications";
import { SubscriptionBanner } from "./Subscription";
import { cx } from "./ui";

type NavItem = { href: string; label: TKey; icon: typeof Users; perm?: string; feature?: Feature };

const adminNav: NavItem[] = [
  { href: "/admin", label: "nav.dashboard", icon: LayoutDashboard },
  { href: "/admin/leads", label: "nav.leads", icon: Filter, perm: "leads.read" },
  { href: "/admin/tasks", label: "nav.tasks", icon: ClipboardList, perm: "leads.read" },
  { href: "/admin/students", label: "nav.students", icon: GraduationCap, perm: "students.read" },
  { href: "/admin/groups", label: "nav.groups", icon: CalendarCheck, perm: "groups.read" },
  { href: "/admin/courses", label: "nav.courses", icon: BookOpen, perm: "groups.write" },
  { href: "/admin/finance", label: "nav.finance", icon: Wallet, perm: "payments.read" },
  { href: "/admin/comms", label: "nav.comms", icon: Send, perm: "messages.send" },
  { href: "/admin/integrations", label: "nav.integrations", icon: Plug, perm: "settings.manage" },
  { href: "/admin/automation", label: "nav.automation", icon: Zap, perm: "automation.manage", feature: "automation" },
  { href: "/admin/staff", label: "nav.staff", icon: UserCog, perm: "users.read" },
  { href: "/admin/roles", label: "nav.roles", icon: ShieldCheck, perm: "roles.manage" },
  { href: "/admin/branches", label: "nav.branches", icon: Building2, perm: "branches.manage" },
  { href: "/admin/subscription", label: "nav.subscription", icon: CreditCard, perm: "settings.manage" },
];

async function logout() {
  await post("/auth/logout").catch(() => undefined);
  location.href = "/login";
}

function UserBox() {
  const s = useSession();
  const { t } = useI18n();
  return (
    <div className="border-t border-slate-200 p-3">
      <div className="mb-2 truncate text-sm font-medium text-slate-800">{s.user.full_name}</div>
      <div className="flex items-center justify-between">
        <LangSwitch />
        <button onClick={logout} className="inline-flex items-center gap-1 text-xs text-slate-500 hover:text-rose-600">
          <LogOut size={14} /> {t("nav.logout")}
        </button>
      </div>
    </div>
  );
}

/** lg (1024px) va undan katta ekran — yon panel ko'rinadi. Qo'ng'iroqcha bitta joyda mount bo'ladi. */
function useDesktop() {
  const [desktop, setDesktop] = useState<boolean | null>(null);
  useEffect(() => {
    const m = window.matchMedia("(min-width: 1024px)");
    const on = () => setDesktop(m.matches);
    on();
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, []);
  return desktop;
}

export function AdminShell({ children }: { children: ReactNode }) {
  const s = useSession();
  const { t } = useI18n();
  const path = usePathname();
  const [open, setOpen] = useState(false);
  const desktop = useDesktop();
  const items = adminNav.filter((n) => (!n.perm || s.can(n.perm)) && (!n.feature || s.has(n.feature)));
  const active = (href: string) => (href === "/admin" ? path === "/admin" : path.startsWith(href));

  const nav = (
    <nav className="flex-1 space-y-0.5 overflow-y-auto p-3">
      {items.map((n) => (
        <Link
          key={n.href}
          href={n.href}
          onClick={() => setOpen(false)}
          className={cx(
            "flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm font-medium",
            active(n.href) ? "bg-indigo-50 text-indigo-700" : "text-slate-600 hover:bg-slate-100 hover:text-slate-900",
          )}
        >
          <n.icon size={18} /> {t(n.label)}
        </Link>
      ))}
    </nav>
  );
  const brand = (
    <div className="flex h-14 items-center gap-2 border-b border-slate-200 px-4">
      <GraduationCap className="text-indigo-600" size={22} />
      <div className="min-w-0">
        <div className="truncate text-sm font-semibold text-slate-900">{s.tenant.name}</div>
        <div className="text-[11px] text-slate-400">{t("app.name")}</div>
      </div>
    </div>
  );

  return (
    <div className="min-h-screen lg:pl-60">
      <aside className="fixed inset-y-0 left-0 z-30 hidden w-60 flex-col border-r border-slate-200 bg-white lg:flex">
        <div className="relative">
          {brand}
          {desktop === true && <div className="absolute right-2 top-3"><NotificationBell /></div>}
        </div>
        {nav}
        <UserBox />
      </aside>
      <header className="sticky top-0 z-30 flex h-14 items-center gap-3 border-b border-slate-200 bg-white px-4 lg:hidden">
        <button onClick={() => setOpen(true)} className="rounded-md p-1.5 text-slate-600 hover:bg-slate-100" aria-label="menu"><Menu size={20} /></button>
        <span className="min-w-0 flex-1 truncate text-sm font-semibold">{s.tenant.name}</span>
        {desktop === false && <NotificationBell align="right" />}
      </header>
      {open && (
        <div className="fixed inset-0 z-40 bg-slate-900/40 lg:hidden" onClick={() => setOpen(false)}>
          <aside className="flex h-full w-64 flex-col bg-white" onClick={(e) => e.stopPropagation()}>
            <div className="flex items-center justify-between pr-2">{brand}<button onClick={() => setOpen(false)}><X size={18} /></button></div>
            {nav}
            <UserBox />
          </aside>
        </div>
      )}
      <SubscriptionBanner />
      <main className="mx-auto max-w-7xl px-4 py-6 sm:px-6">{children}</main>
    </div>
  );
}

export function TeacherShell({ children }: { children: ReactNode }) {
  const s = useSession();
  const { t } = useI18n();
  return (
    <div className="min-h-screen">
      <header className="sticky top-0 z-30 border-b border-slate-200 bg-white">
        <div className="mx-auto flex h-14 max-w-2xl items-center justify-between gap-2 px-4">
          <Link href="/teacher" className="flex min-w-0 items-center gap-2">
            <GraduationCap className="text-indigo-600" size={22} />
            <div className="min-w-0">
              <div className="truncate text-sm font-semibold">{s.user.full_name}</div>
              <div className="truncate text-[11px] text-slate-400">{s.tenant.name}</div>
            </div>
          </Link>
          <div className="flex items-center gap-2">
            <NotificationBell align="right" />
            <LangSwitch />
            <button onClick={logout} className="rounded-md p-1.5 text-slate-500 hover:bg-slate-100" aria-label={t("nav.logout")}><LogOut size={18} /></button>
          </div>
        </div>
      </header>
      <main className="mx-auto max-w-2xl px-4 py-5">{children}</main>
    </div>
  );
}
