"use client";

import { Check, Info } from "lucide-react";
import { useEffect, useState } from "react";
import { Button, Card, ErrorBox, Field, Input, Loader, PageHeader, cx } from "@/components/ui";
import { put } from "@/lib/api";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx, type TKey } from "@/lib/i18n";
import type { AutomationSettings, RuleState } from "@/lib/types";

const WEEKDAYS = [1, 2, 3, 4, 5, 6, 7] as const;

export default function AutomationPage() {
  const { t } = useI18n();
  const res = useApi<AutomationSettings>("/automation/settings");
  return (
    <>
      <PageHeader title={t("nav.automation")} subtitle={t("auto.subtitle")} />
      <Loader {...res}>{(d) => <Editor initial={d} onSaved={(v) => res.setData(v)} />}</Loader>
    </>
  );
}

function Editor({ initial, onSaved }: { initial: AutomationSettings; onSaved: (v: AutomationSettings) => void }) {
  const { t } = useI18n();
  const tx = useTx();
  const [v, setV] = useState(initial);
  const [saved, setSaved] = useState(false);
  const act = useAction();
  const f = act.error?.fields ?? {};
  useEffect(() => setV(initial), [initial]);

  const dirty = JSON.stringify(v) !== JSON.stringify(initial);
  const toggleDay = (d: number) =>
    setV((p) => ({ ...p, work_days: p.work_days.includes(d) ? p.work_days.filter((x) => x !== d) : [...p.work_days, d].sort() }));
  const setRule = (key: string, patch: Partial<RuleState>) =>
    setV((p) => ({ ...p, rules: p.rules.map((r) => (r.key === key ? { ...r, ...patch } : r)) }));

  const save = async () => {
    setSaved(false);
    const out = await act.run(() => put<AutomationSettings>("/automation/settings", {
      work_days: v.work_days, work_start: v.work_start, work_end: v.work_end,
      rules: v.rules.map((r) => ({ key: r.key, enabled: r.enabled, params: r.params })),
    }));
    if (out) {
      onSaved(out);
      setSaved(true);
    }
  };

  return (
    <div className="space-y-4">
      <ErrorBox error={act.error} />
      <Card title={t("auto.workHours")}>
        <div className="space-y-4 p-4">
          <p className="text-sm text-slate-500">{t("auto.workHoursHint")}</p>
          <div className="flex flex-wrap gap-1.5">
            {WEEKDAYS.map((d) => (
              <button
                key={d}
                type="button"
                onClick={() => toggleDay(d)}
                className={cx(
                  "h-9 w-11 rounded-lg border text-sm font-medium",
                  v.work_days.includes(d) ? "border-indigo-500 bg-indigo-50 text-indigo-700" : "border-slate-300 text-slate-500 hover:bg-slate-50",
                )}
              >
                {t(`wd.${d}` as TKey)}
              </button>
            ))}
          </div>
          <div className="flex flex-wrap gap-3">
            <Field label={t("auto.from")} error={f.work_start} className="w-32">
              <Input type="time" value={v.work_start} onChange={(e) => setV({ ...v, work_start: e.target.value })} />
            </Field>
            <Field label={t("auto.to")} error={f.work_end} className="w-32">
              <Input type="time" value={v.work_end} onChange={(e) => setV({ ...v, work_end: e.target.value })} />
            </Field>
          </div>
        </div>
      </Card>

      <Card title={t("auto.rules")}>
        <ul className="divide-y divide-slate-100">
          {v.rules.map((r, i) => (
            <li key={r.key} className="flex flex-wrap items-start gap-4 px-4 py-4">
              <Toggle on={r.enabled} onChange={(on) => setRule(r.key, { enabled: on })} label={r.enabled ? t("auto.on") : t("auto.off")} />
              <div className={cx("min-w-0 flex-1", !r.enabled && "opacity-50")}>
                <div className="text-sm font-semibold text-slate-900">{tx(`auto.r.${r.key}`)}</div>
                <p className="mt-0.5 text-sm text-slate-600">{describe(tx(`auto.d.${r.key}`), r.params)}</p>
              </div>
              <div className="flex gap-2">
                {Object.entries(r.limits).map(([name, [min, max]]) => (
                  <Field key={name} label={tx(`auto.p.${name}`)} error={f[`rules.${i}.${name}`]} className="w-24">
                    <Input
                      type="number" min={min} max={max} disabled={!r.enabled}
                      value={r.params[name] ?? ""}
                      onChange={(e) => setRule(r.key, { params: { ...r.params, [name]: Number(e.target.value) } })}
                    />
                  </Field>
                ))}
              </div>
            </li>
          ))}
        </ul>
      </Card>

      <div className="flex items-start gap-2 rounded-lg bg-slate-50 px-4 py-3 text-sm text-slate-600">
        <Info size={16} className="mt-0.5 shrink-0 text-slate-400" />
        <span><b className="font-medium text-slate-700">{t("auto.alwaysOn")}:</b> {t("auto.builtIn")}</span>
      </div>

      <div className="flex items-center gap-3">
        <Button onClick={save} busy={act.busy} disabled={!dirty}>{t("common.save")}</Button>
        {saved && !dirty && <span className="inline-flex items-center gap-1 text-sm text-emerald-600"><Check size={15} />{t("auto.saved")}</span>}
      </div>
    </div>
  );
}

/** "{minutes} daqiqa" -> "15 daqiqa" */
function describe(text: string, params: Record<string, number>) {
  return Object.entries(params).reduce((s, [k, n]) => s.replace(`{${k}}`, String(n)), text);
}

function Toggle({ on, onChange, label }: { on: boolean; onChange: (v: boolean) => void; label: string }) {
  return (
    <button
      type="button" role="switch" aria-checked={on} aria-label={label} title={label}
      onClick={() => onChange(!on)}
      className={cx("relative mt-0.5 h-6 w-11 shrink-0 rounded-full transition-colors", on ? "bg-indigo-600" : "bg-slate-300")}
    >
      <span className={cx("absolute top-0.5 h-5 w-5 rounded-full bg-white shadow transition-all", on ? "left-[22px]" : "left-0.5")} />
    </button>
  );
}
