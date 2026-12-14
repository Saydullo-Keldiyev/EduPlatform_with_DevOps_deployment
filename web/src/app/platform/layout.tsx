"use client";

import { Building2, Gauge, LogOut, Tags } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import type { ReactNode } from "react";
import { LangSwitch } from "@/components/LangSwitch";
import { Spinner, cx } from "@/components/ui";
import { post } from "@/lib/api";
import { useApi } from "@/lib/hooks";
import { useI18n, type TKey } from "@/lib/i18n";

type Admin = { id: string; email: string; full_name: string };

const nav: { href: string; label: TKey; icon: typeof Gauge }[] = [
  { href: "/platform", label: "pl.dashboard", icon: Gauge },
  { href: "/platform/tenants", label: "pl.tenants", icon: Building2 },
  { href: "/platform/plans", label: "pl.plans", icon: Tags },
];

// SuperAdmin paneli: subdomensiz (localhost:3100/platform), alohida sessiya.
export default function PlatformLayout({ children }: { children: ReactNode }) {
  const path = usePathname();
  if (path === "/platform/login") return <>{children}</>;
  return <Shell path={path}>{children}</Shell>;
}

function Shell({ path, children }: { path: string; children: ReactNode }) {
  const { t } = useI18n();
  const me = useApi<Admin>("/platform/auth/me");
  if (!me.data) return <Spinner />;
  const active = (h: string) => (h === "/platform" ? path === h : path.startsWith(h));
  const logout = async () => {
    await post("/platform/auth/logout").catch(() => undefined);
    location.href = "/platform/login";
  };
  return (
    <div className="min-h-screen bg-slate-50">
      <header className="sticky top-0 z-30 border-b border-slate-800 bg-slate-900 text-slate-100">
        <div className="mx-auto flex h-14 max-w-7xl items-center gap-4 px-4 sm:px-6">
          <span className="hidden text-sm font-semibold tracking-wide sm:block">EduPlatform · SuperAdmin</span>
          <nav className="flex flex-1 gap-1 overflow-x-auto">
            {nav.map((n) => (
              <Link key={n.href} href={n.href} className={cx(
                "inline-flex items-center gap-1.5 whitespace-nowrap rounded-md px-3 py-1.5 text-sm",
                active(n.href) ? "bg-slate-700 text-white" : "text-slate-300 hover:bg-slate-800",
              )}><n.icon size={16} />{t(n.label)}</Link>
            ))}
          </nav>
          <span className="hidden text-xs text-slate-400 md:block">{me.data.email}</span>
          <div className="rounded-md bg-white px-1"><LangSwitch /></div>
          <button onClick={logout} className="rounded-md p-1.5 text-slate-300 hover:bg-slate-800" aria-label={t("pl.logout")}><LogOut size={18} /></button>
        </div>
      </header>
      <main className="mx-auto max-w-7xl px-4 py-6 sm:px-6">{children}</main>
    </div>
  );
}
