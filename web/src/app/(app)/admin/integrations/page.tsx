"use client";

import { AlertTriangle, Check, Copy, Facebook, Globe, Instagram, RefreshCw, Unplug } from "lucide-react";
import { useSearchParams } from "next/navigation";
import { Suspense, useMemo, useState } from "react";
import { Badge, Button, Card, ErrorBox, Input, Loader, PageHeader, cx } from "@/components/ui";
import { del, get, post, put } from "@/lib/api";
import { dateTime } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx } from "@/lib/i18n";

type Form = { form_id: string; name: string; status: string; course: string | null };
type Page = {
  id: string; page_id: string; name: string; instagram: string | null; status: "active" | "token_invalid";
  last_error: string | null; last_polled_at: string | null; forms: Form[];
};
type Status = {
  configured: boolean;
  pending: { fb_user: string; pages: { id: string; name: string; instagram?: string }[] } | null;
  pages: Page[]; received: number; failed: number; last_at: string | null;
  errors: { leadgen_id: string; error: string; created_at: string }[];
  webform_url: string;
};

export default function Page() {
  return <Suspense><IntegrationsPage /></Suspense>;
}

function IntegrationsPage() {
  const { t } = useI18n();
  const tx = useTx();
  const msg = useSearchParams().get("meta");
  const res = useApi<Status>("/integrations");
  return (
    <>
      <PageHeader title={t("nav.integrations")} subtitle={t("int.subtitle")} />
      <Loader {...res}>
        {(d) => (
          <div className="space-y-4">
            {/* "Sahifani tanlang" — faqat tanlash kutilayotganda (ulangandan keyin yashirinadi). */}
            {msg && ["select", "cancelled", "error"].includes(msg) && (msg !== "select" || d.pending) && (
              <p className={cx("rounded-lg px-3 py-2 text-sm", msg === "error" ? "bg-rose-50 text-rose-800" : "bg-indigo-50 text-indigo-800")}>{tx(`int.msg.${msg}`)}</p>
            )}
            <MetaCard d={d} reload={res.reload} />
            <WebFormCard url={d.webform_url} />
          </div>
        )}
      </Loader>
    </>
  );
}

function MetaCard({ d, reload }: { d: Status; reload: () => void }) {
  const { t } = useI18n();
  const act = useAction();
  const connect = async () => {
    const r = await act.run(() => get<{ url: string }>("/integrations/meta/connect"));
    if (r) location.href = r.url;
  };
  return (
    <Card title={<span className="flex items-center gap-2"><Instagram size={18} className="text-pink-600" /><Facebook size={18} className="text-blue-600" />{t("int.meta")}</span>}
      actions={d.configured && !d.pending ? <Button size="sm" busy={act.busy} onClick={connect}>{t("int.connect")}</Button> : undefined}>
      <div className="space-y-4 p-4">
        <p className="text-sm text-slate-500">{t("int.metaHint")}</p>
        {!d.configured && <p className="rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-800">{t("int.notConfigured")}</p>}
        <ErrorBox error={act.error} />
        {d.pending && <PendingPages pending={d.pending} onDone={reload} />}
        {d.pages.map((p) => <PageRow key={p.id} p={p} onChanged={reload} onReconnect={connect} />)}
        {(d.received > 0 || d.failed > 0) && (
          <p className="text-xs text-slate-500">{t("int.stats", { n: d.received, f: d.failed })}{d.last_at && ` · ${dateTime(d.last_at)}`}</p>
        )}
        {d.errors.length > 0 && (
          <details className="text-sm">
            <summary className="cursor-pointer text-rose-700">{t("int.errors")} ({d.errors.length})</summary>
            <ul className="mt-2 space-y-1 text-xs text-slate-600">
              {d.errors.map((e) => <li key={e.leadgen_id}>{dateTime(e.created_at)} · #{e.leadgen_id} — {e.error}</li>)}
            </ul>
          </details>
        )}
      </div>
    </Card>
  );
}

function PendingPages({ pending, onDone }: { pending: NonNullable<Status["pending"]>; onDone: () => void }) {
  const { t } = useI18n();
  const [sel, setSel] = useState<string[]>(pending.pages.map((p) => p.id));
  const act = useAction();
  return (
    <div className="rounded-lg border border-indigo-200 bg-indigo-50/40 p-3">
      <div className="mb-2 text-sm font-medium text-slate-800">{t("int.selectPages", { user: pending.fb_user })}</div>
      {pending.pages.length === 0 ? <p className="text-sm text-slate-500">{t("int.noPages")}</p> : (
        <ul className="mb-3 space-y-1.5">
          {pending.pages.map((p) => (
            <li key={p.id}>
              <label className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={sel.includes(p.id)} onChange={(e) => setSel(e.target.checked ? [...sel, p.id] : sel.filter((x) => x !== p.id))} />
                <span className="font-medium">{p.name}</span>
                {p.instagram && <span className="inline-flex items-center gap-0.5 text-xs text-pink-700"><Instagram size={12} />@{p.instagram}</span>}
              </label>
            </li>
          ))}
        </ul>
      )}
      <ErrorBox error={act.error} />
      <div className="flex gap-2">
        <Button size="sm" busy={act.busy} disabled={sel.length === 0} onClick={async () => {
          if (await act.run(() => post("/integrations/meta/pages", { page_ids: sel }))) onDone();
        }}>{t("int.connectSelected")}</Button>
        <Button size="sm" variant="ghost" onClick={async () => { if (await act.run(() => del("/integrations/meta/pending"))) onDone(); }}>{t("common.cancel")}</Button>
      </div>
    </div>
  );
}

function PageRow({ p, onChanged, onReconnect }: { p: Page; onChanged: () => void; onReconnect: () => void }) {
  const { t } = useI18n();
  const act = useAction();
  const [synced, setSynced] = useState<number | null>(null);
  const bad = p.status === "token_invalid";
  return (
    <div className="rounded-lg border border-slate-200">
      <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-3 py-2">
        <Facebook size={16} className="text-blue-600" />
        <span className="font-medium text-slate-900">{p.name}</span>
        {p.instagram && <Badge color="indigo">@{p.instagram}</Badge>}
        {bad ? <Badge color="red">{t("int.tokenInvalid")}</Badge> : <Badge color="green">{t("com.connected")}</Badge>}
        <span className="flex-1" />
        {bad && <Button size="sm" onClick={onReconnect}>{t("int.reconnect")}</Button>}
        <Button size="sm" variant="secondary" busy={act.busy} onClick={async () => {
          const r = await act.run(() => post<{ received: number }>(`/integrations/meta/pages/${p.id}/sync`));
          if (r) { setSynced(r.received); onChanged(); }
        }}><RefreshCw size={14} />{t("int.syncNow")}</Button>
        <Button size="sm" variant="ghost" busy={act.busy} onClick={async () => {
          if (confirm(t("int.disconnectConfirm", { name: p.name })) && await act.run(() => del(`/integrations/meta/pages/${p.id}`))) onChanged();
        }}><Unplug size={14} />{t("int.disconnect")}</Button>
      </div>
      <div className="space-y-2 px-3 py-2">
        <ErrorBox error={act.error} />
        {synced !== null && <p className="text-xs text-emerald-700">{t("int.synced", { n: synced })}</p>}
        <div className="text-xs font-medium uppercase text-slate-500">{t("int.forms")}</div>
        {p.forms.length === 0 ? <p className="text-sm text-slate-500">{t("int.noForms")}</p> : (
          <ul className="divide-y divide-slate-100">
            {p.forms.map((f) => <FormRow key={f.form_id} f={f} />)}
          </ul>
        )}
        {p.last_polled_at && <p className="text-xs text-slate-400">{t("int.lastChecked", { t: dateTime(p.last_polled_at) })}</p>}
      </div>
    </div>
  );
}

function FormRow({ f }: { f: Form }) {
  const { t } = useI18n();
  const [course, setCourse] = useState(f.course ?? "");
  const [saved, setSaved] = useState(false);
  const act = useAction();
  const active = f.status.toUpperCase() === "ACTIVE";
  return (
    <li className={cx("flex flex-wrap items-center gap-3 py-2", !active && "opacity-50")}>
      <span className="min-w-0 flex-1 text-sm text-slate-800">{f.name} <span className="text-xs text-slate-400">{f.status.toLowerCase()}</span></span>
      <Input className="w-56" placeholder={t("int.formCourse")} value={course} onChange={(e) => { setCourse(e.target.value); setSaved(false); }}
        onBlur={async () => {
          if (course === (f.course ?? "")) return;
          if (await act.run(() => put(`/integrations/meta/forms/${f.form_id}`, { course }))) setSaved(true);
        }} />
      {saved && <Check size={16} className="text-emerald-600" />}
      {act.error && <AlertTriangle size={16} className="text-rose-600" />}
    </li>
  );
}

function WebFormCard({ url }: { url: string }) {
  const { t } = useI18n();
  const [copied, setCopied] = useState(false);
  const code = useMemo(() => snippet(url, {
    name: t("int.f.name"), phone: t("int.f.phone"), course: t("int.f.course"), submit: t("int.f.submit"), ok: t("int.f.ok"), fail: t("int.f.fail"),
  }), [url, t]);
  return (
    <Card title={<span className="flex items-center gap-2"><Globe size={18} className="text-slate-600" />{t("int.web")}</span>}
      actions={<Button size="sm" variant="secondary" onClick={async () => {
        await navigator.clipboard.writeText(code).catch(() => undefined);
        setCopied(true);
        setTimeout(() => setCopied(false), 2000);
      }}>{copied ? <Check size={14} /> : <Copy size={14} />}{copied ? t("int.copied") : t("int.copy")}</Button>}>
      <div className="space-y-3 p-4">
        <p className="text-sm text-slate-500">{t("int.webHint")}</p>
        <pre className="max-h-72 overflow-auto rounded-lg bg-slate-900 p-3 text-xs leading-relaxed text-slate-100"><code>{code}</code></pre>
        <p className="text-xs text-slate-500">{t("int.endpoint")}: <code className="rounded bg-slate-100 px-1">POST {url}</code> — <code>{"{ full_name, phone, course, comment, form, utm_source, utm_medium, utm_campaign }"}</code></p>
      </div>
    </Card>
  );
}

/** Saytga qo'yiladigan mustaqil forma: hech qanday kutubxonasiz, honeypot va UTM bilan. */
function snippet(url: string, l: { name: string; phone: string; course: string; submit: string; ok: string; fail: string }) {
  const esc = (s: string) => s.replace(/\\/g, "\\\\").replace(/'/g, "\\'");
  return `<form id="edu-lead-form" style="display:grid;gap:8px;max-width:360px">
  <input name="full_name" placeholder="${l.name}" required style="padding:10px;border:1px solid #ccc;border-radius:8px">
  <input name="phone" type="tel" placeholder="${l.phone}" required style="padding:10px;border:1px solid #ccc;border-radius:8px">
  <input name="course" placeholder="${l.course}" style="padding:10px;border:1px solid #ccc;border-radius:8px">
  <input name="website" tabindex="-1" autocomplete="off" aria-hidden="true" style="position:absolute;left:-9999px">
  <button type="submit" style="padding:10px;border:0;border-radius:8px;background:#4f46e5;color:#fff">${l.submit}</button>
  <p class="edu-msg" style="margin:0;font-size:14px"></p>
</form>
<script>
(function () {
  var f = document.getElementById('edu-lead-form'), q = new URLSearchParams(location.search);
  f.addEventListener('submit', function (e) {
    e.preventDefault();
    var d = Object.fromEntries(new FormData(f));
    ['utm_source', 'utm_medium', 'utm_campaign'].forEach(function (k) { if (q.get(k)) d[k] = q.get(k); });
    d.form = document.title;
    fetch('${url}', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(d) })
      .then(function (r) {
        f.querySelector('.edu-msg').textContent = r.ok ? '${esc(l.ok)}' : '${esc(l.fail)}';
        if (r.ok) f.reset();
      })
      .catch(function () { f.querySelector('.edu-msg').textContent = '${esc(l.fail)}'; });
  });
})();
</script>`;
}
