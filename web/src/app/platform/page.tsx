"use client";

import { Check } from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
import { Badge, Button, Card, ErrorBox, Loader, PageHeader, Stat, Table, Td, Textarea } from "@/components/ui";
import { put, type List } from "@/lib/api";
import { date, money } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx } from "@/lib/i18n";
import { STATE_COLOR, type PlatformTenant, type Stats } from "@/lib/platform";

export default function PlatformDashboard() {
  const { t } = useI18n();
  const tx = useTx();
  const stats = useApi<Stats>("/platform/stats");
  const tenants = useApi<List<PlatformTenant>>("/platform/tenants");
  return (
    <>
      <PageHeader title={t("pl.dashboard")} />
      <Loader {...stats}>
        {(s) => (
          <div className="mb-6 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <Stat label={t("pl.tenantsStat", { a: s.by_state.active ?? 0, t: s.by_state.trial ?? 0 })} value={s.tenants} />
            <Stat label={t("pl.mrr")} value={t("pl.sum", { n: money(s.mrr) })} tone="green" />
            <Stat label={t("pl.paidMonth")} value={t("pl.sum", { n: money(s.paid_this_month) })} />
            <Stat label={t("pl.attentionStat")} value={`${s.by_state.grace ?? 0} / ${s.by_state.suspended ?? 0}`} tone={(s.by_state.grace ?? 0) > 0 ? "red" : undefined} />
          </div>
        )}
      </Loader>
      <Card title={t("pl.attention")}>
        <Loader {...tenants} empty={(d) => attention(d.items).length === 0}>
          {(d) => (
            <Table head={[t("pl.center"), t("pl.state"), t("pl.until"), t("pl.students")]}>
              {attention(d.items).map((x) => (
                <tr key={x.id}>
                  <Td><Link href={`/platform/tenants/${x.id}`} className="font-medium text-indigo-700 hover:underline">{x.name}</Link><div className="text-xs text-slate-400">{x.slug}</div></Td>
                  <Td><Badge color={STATE_COLOR[x.state]}>{tx(`pl.st.${x.state}`)}</Badge></Td>
                  <Td>{date(x.paid_until)}{x.state === "grace" && <span className="ml-1 text-xs text-rose-600">({t("pl.stopsIn", { n: x.grace_left })})</span>}</Td>
                  <Td>{x.students}</Td>
                </tr>
              ))}
            </Table>
          )}
        </Loader>
      </Card>
      <SupportSettings />
    </>
  );
}

function attention(items: PlatformTenant[]) {
  return items.filter((x) => x.state === "grace" || x.state === "suspended" || (x.state === "trial" && x.days_left <= 7));
}

/** Markazlarga ko'rinadigan bog'lanish ma'lumoti (Obuna sahifasi, to'xtatilgan kabinet). */
function SupportSettings() {
  const { t } = useI18n();
  const res = useApi<{ support: string }>("/platform/settings");
  const [v, setV] = useState("");
  const [saved, setSaved] = useState(false);
  const act = useAction();
  useEffect(() => {
    if (res.data) setV(res.data.support);
  }, [res.data]);
  return (
    <Card title={t("pl.support")} className="mt-4">
      <div className="space-y-3 p-4">
        <p className="text-sm text-slate-500">{t("pl.supportHint")}</p>
        <Textarea value={v} onChange={(e) => { setV(e.target.value); setSaved(false); }} placeholder="+998 90 000 00 00 · @support" />
        <ErrorBox error={act.error} />
        <div className="flex items-center justify-end gap-3">
          {saved && <span className="inline-flex items-center gap-1 text-sm text-emerald-600"><Check size={15} />{t("pl.saved")}</span>}
          <Button busy={act.busy} onClick={async () => { if (await act.run(() => put("/platform/settings", { support: v }))) setSaved(true); }}>{t("pl.save")}</Button>
        </div>
      </div>
    </Card>
  );
}
