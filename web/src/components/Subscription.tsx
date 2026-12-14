"use client";

import { AlertTriangle, Check, Clock, GraduationCap, LogOut, X } from "lucide-react";
import Link from "next/link";
import { Badge, Card, Loader, Table, Td, cx } from "@/components/ui";
import { post } from "@/lib/api";
import { date, money } from "@/lib/format";
import { useApi } from "@/lib/hooks";
import { useI18n, useTx } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Feature, Subscription, TenantSubscription } from "@/lib/types";
import { LangSwitch } from "./LangSwitch";

const FEATURES: Feature[] = ["telegram", "sms", "automation", "online_payments"];
const stateColor = { trial: "blue", active: "green", grace: "amber", suspended: "red" } as const;

/** Panel tepasidagi ogohlantirish: sinov tugayapti, muddat yaqin yoki o'tgan. */
export function SubscriptionBanner() {
  const s = useSession();
  const { t } = useI18n();
  const sub = s.subscription;
  if (!sub) return null;
  let text = "";
  let tone: "amber" | "red" = "amber";
  if (sub.state === "grace") {
    text = t("sub.grace", { days: sub.grace_left });
    tone = "red";
  } else if (sub.state === "trial" && sub.days_left <= 7) {
    text = sub.days_left === 0 ? t("sub.trialEnded") : t("sub.trial", { days: sub.days_left });
  } else if (sub.state === "active" && sub.days_left <= 5) {
    text = t("sub.ending", { days: sub.days_left });
  }
  if (!text) return null;
  return (
    <div className={cx(
      "flex flex-wrap items-center gap-x-3 gap-y-1 border-b px-4 py-2 text-sm sm:px-6",
      tone === "red" ? "border-rose-200 bg-rose-50 text-rose-800" : "border-amber-200 bg-amber-50 text-amber-800",
    )}>
      <AlertTriangle size={16} className="shrink-0" />
      <span className="flex-1">{text}</span>
      {s.can("settings.manage") && <Link href="/admin/subscription" className="font-medium underline">{t("sub.more")}</Link>}
    </div>
  );
}

/** Obuna tafsilotlari: tarif, holat, limit, modullar, to'lov yo'riqnomasi va tarix. */
export function SubscriptionDetails({ data }: { data: TenantSubscription }) {
  const { t } = useI18n();
  const tx = useTx();
  const limit = data.max_students;
  const full = limit !== null && data.students >= limit;
  return (
    <div className="space-y-4">
      <div className="grid gap-4 md:grid-cols-3">
        <Card>
          <div className="p-4">
            <div className="text-xs font-medium uppercase text-slate-500">{t("sub.plan")}</div>
            <div className="mt-1 text-lg font-semibold text-slate-900">{data.plan_name}</div>
            <div className="text-sm text-slate-500">{money(data.plan_price)} {t("sub.perMonth")}</div>
          </div>
        </Card>
        <Card>
          <div className="p-4">
            <div className="text-xs font-medium uppercase text-slate-500">{t("sub.status")}</div>
            <div className="mt-1"><Badge color={stateColor[data.state]}>{tx(`sub.st.${data.state}`)}</Badge></div>
            <div className="mt-1 flex items-center gap-1 text-sm text-slate-500"><Clock size={13} />{t("sub.until")}: {date(data.paid_until)}</div>
          </div>
        </Card>
        <Card>
          <div className="p-4">
            <div className="text-xs font-medium uppercase text-slate-500">{t("sub.students")}</div>
            <div className={cx("mt-1 text-lg font-semibold", full ? "text-rose-600" : "text-slate-900")}>
              {data.students} / {limit ?? "∞"}
            </div>
            {limit !== null && (
              <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-slate-100">
                <div className={cx("h-full", full ? "bg-rose-500" : "bg-indigo-500")} style={{ width: `${Math.min(100, (data.students / limit) * 100)}%` }} />
              </div>
            )}
          </div>
        </Card>
      </div>

      <Card title={t("sub.features")}>
        <ul className="grid gap-2 p-4 sm:grid-cols-2">
          {FEATURES.map((f) => {
            const on = data.features.includes(f);
            return (
              <li key={f} className={cx("flex items-center gap-2 text-sm", on ? "text-slate-800" : "text-slate-400")}>
                {on ? <Check size={16} className="text-emerald-600" /> : <X size={16} />}
                {tx(`sub.f.${f}`)}
                {!on && <span className="text-xs">— {t("sub.notInPlan")}</span>}
              </li>
            );
          })}
        </ul>
      </Card>

      <PayInfo support={data.support} />

      {data.payments.length > 0 && (
        <Card title={t("sub.payments")}>
          <Table head={[t("common.date"), t("sub.plan"), t("sub.period"), t("common.amount")]}>
            {data.payments.map((p) => (
              <tr key={p.id} className={cx(p.cancelled_at && "text-slate-400 line-through")}>
                <Td>{date(p.paid_on)}</Td>
                <Td>{p.plan_name} · {tx(`pm.${p.method}`)}</Td>
                <Td>{date(p.period_from)} — {date(p.period_to)}</Td>
                <Td>{money(p.amount)}</Td>
              </tr>
            ))}
          </Table>
        </Card>
      )}
    </div>
  );
}

function PayInfo({ support }: { support: string }) {
  const { t } = useI18n();
  return (
    <div className="rounded-xl border border-indigo-100 bg-indigo-50/60 p-4 text-sm text-slate-700">
      <div className="mb-1 font-semibold text-slate-900">{t("sub.howToPay")}</div>
      <p>{t("sub.payText")}</p>
      {support && <p className="mt-2"><span className="text-slate-500">{t("sub.contact")}:</span> <b className="font-medium">{support}</b></p>}
    </div>
  );
}

/** To'xtatilgan markaz: panel o'rniga. Ega obuna ma'lumotini ko'radi, qolganlar — egaga murojaat. */
export function SuspendedScreen({ sub }: { sub: Subscription }) {
  const s = useSession();
  const { t } = useI18n();
  const owner = s.can("settings.manage");
  const res = useApi<TenantSubscription>(owner ? "/subscription" : null);
  const logout = async () => {
    await post("/auth/logout").catch(() => undefined);
    location.href = "/login";
  };
  return (
    <div className="min-h-screen bg-slate-50">
      <header className="border-b border-slate-200 bg-white">
        <div className="mx-auto flex h-14 max-w-4xl items-center justify-between px-4">
          <div className="flex items-center gap-2"><GraduationCap className="text-indigo-600" size={22} /><span className="text-sm font-semibold">{s.tenant.name}</span></div>
          <div className="flex items-center gap-2">
            <LangSwitch />
            <button onClick={logout} className="rounded-md p-1.5 text-slate-500 hover:bg-slate-100" aria-label={t("nav.logout")}><LogOut size={18} /></button>
          </div>
        </div>
      </header>
      <main className="mx-auto max-w-4xl space-y-4 px-4 py-8">
        <div className="rounded-xl border border-rose-200 bg-white p-5">
          <div className="flex items-center gap-2 text-rose-700"><AlertTriangle size={20} /><h1 className="text-lg font-semibold">{t("sub.suspendedTitle")}</h1></div>
          <p className="mt-2 text-sm text-slate-600">{sub.suspended_reason === "manual" ? t("sub.suspendedManual") : t("sub.suspendedUnpaid")}</p>
          {!owner && <p className="mt-2 text-sm font-medium text-slate-700">{t("sub.askOwner")}</p>}
        </div>
        {owner && <Loader {...res}>{(d) => <SubscriptionDetails data={d} />}</Loader>}
      </main>
    </div>
  );
}
