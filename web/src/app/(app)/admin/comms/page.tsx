"use client";

import { Send } from "lucide-react";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useState } from "react";
import { Badge, Button, Card, ErrorBox, Field, Input, Loader, PageHeader, Select, Table, Tabs, Td, Textarea, cx } from "@/components/ui";
import { post, put, qs, type List } from "@/lib/api";
import { dateTime } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Group } from "@/lib/types";

type Tab = "broadcast" | "log" | "templates" | "settings";

type Channels = {
  telegram: { username: string; name: string; is_active: boolean; mode: string; link: string } | null;
  sms: { email: string; from: string; is_active: boolean } | null;
};
type Template = { key: string; locale: "uz" | "ru"; body: string; telegram: boolean; sms_fallback: boolean; custom: boolean; vars: string[] };
type Message = {
  id: number; channel: "telegram" | "sms"; recipient: string; student_name: string | null; template_key: string | null;
  body: string; status: "queued" | "sent" | "failed"; attempts: number; error: string | null; created_at: string; sent_at: string | null;
};
type BroadcastRow = { id: string; body: string; total: number; sent: number; failed: number; created_at: string };

function CommsPage() {
  const { t } = useI18n();
  const s = useSession();
  const params = useSearchParams();
  const router = useRouter();
  const tab = (params.get("tab") as Tab) || "broadcast";
  const items: { value: Tab; label: string }[] = [
    { value: "broadcast", label: t("com.broadcast") },
    { value: "log", label: t("com.log") },
    { value: "templates", label: t("com.templates") },
    ...(s.can("settings.manage") ? [{ value: "settings" as Tab, label: t("com.settings") }] : []),
  ];
  return (
    <>
      <PageHeader title={t("nav.comms")} />
      <Tabs value={tab} onChange={(v) => router.replace(`/admin/comms?tab=${v}`)} items={items} />
      {tab === "broadcast" && <BroadcastTab />}
      {tab === "log" && <LogTab />}
      {tab === "templates" && <TemplatesTab />}
      {tab === "settings" && <SettingsTab />}
    </>
  );
}

export default function Page() {
  return <Suspense><CommsPage /></Suspense>;
}

function BroadcastTab() {
  const { t } = useI18n();
  const groups = useApi<List<Group>>("/academic/groups?limit=100");
  const history = useApi<List<BroadcastRow>>("/comms/broadcasts");
  const [body, setBody] = useState("");
  const [sel, setSel] = useState<string[]>([]);
  const [debtors, setDebtors] = useState(false);
  const [useSms, setUseSms] = useState(false);
  const [result, setResult] = useState<string | null>(null);
  const { busy, error, run } = useAction();
  const active = groups.data?.items.filter((g) => g.status === "active" || g.status === "forming") ?? [];

  return (
    <div className="grid gap-4 lg:grid-cols-3">
      <Card className="lg:col-span-2">
        <div className="space-y-3 p-4">
          <Field label={t("com.text")} error={error?.fields.body}>
            <Textarea rows={5} value={body} onChange={(e) => setBody(e.target.value)} maxLength={1000} />
          </Field>
          <div>
            <div className="mb-1.5 text-sm font-medium text-slate-700">{t("com.audience")}</div>
            <div className="flex flex-wrap gap-1.5">
              <button onClick={() => setSel([])} className={cx("rounded-full px-3 py-1 text-xs font-medium", sel.length === 0 ? "bg-indigo-600 text-white" : "bg-white text-slate-600 ring-1 ring-slate-200")}>{t("com.allStudents")}</button>
              {active.map((g) => (
                <button key={g.id} onClick={() => setSel(sel.includes(g.id) ? sel.filter((x) => x !== g.id) : [...sel, g.id])}
                  className={cx("rounded-full px-3 py-1 text-xs font-medium", sel.includes(g.id) ? "bg-indigo-600 text-white" : "bg-white text-slate-600 ring-1 ring-slate-200")}>
                  {g.name}
                </button>
              ))}
            </div>
          </div>
          <div className="flex flex-wrap gap-4 text-sm">
            <label className="flex items-center gap-2"><input type="checkbox" checked={debtors} onChange={(e) => setDebtors(e.target.checked)} />{t("com.debtorsOnly")}</label>
            <label className="flex items-center gap-2"><input type="checkbox" checked={useSms} onChange={(e) => setUseSms(e.target.checked)} />{t("com.useSms")}</label>
          </div>
          {error && !Object.keys(error.fields).length && <ErrorBox error={error} />}
          {result && <div className="rounded-lg bg-emerald-50 px-3 py-2 text-sm text-emerald-700">{result}</div>}
          <div className="flex justify-end">
            <Button busy={busy} disabled={!body.trim()} onClick={async () => {
              setResult(null);
              const r = await run(() => post<{ telegram: number; sms: number; unreachable: number }>("/comms/broadcasts", {
                body, group_ids: sel, debtors_only: debtors, use_sms: useSms,
              }));
              if (r) {
                setResult(t("com.result", { tg: r.telegram, sms: r.sms, un: r.unreachable }));
                setBody("");
                history.reload();
              }
            }}><Send size={16} />{t("com.send")}</Button>
          </div>
        </div>
      </Card>
      <Card title={t("com.log")}>
        <Loader {...history} empty={(d) => d.items.length === 0}>
          {(d) => (
            <ul className="divide-y divide-slate-100">
              {d.items.map((b) => (
                <li key={b.id} className="px-4 py-3 text-sm">
                  <div className="line-clamp-2 text-slate-800">{b.body}</div>
                  <div className="mt-1 flex items-center gap-2 text-xs text-slate-500">
                    {dateTime(b.created_at)} · <span className="text-emerald-600">✓ {b.sent}</span>/{b.total}
                    {b.failed > 0 && <span className="text-rose-600">✗ {b.failed}</span>}
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Loader>
      </Card>
    </div>
  );
}

function LogTab() {
  const { t } = useI18n();
  const tx = useTx();
  const [status, setStatus] = useState("");
  const [channel, setChannel] = useState("");
  const msgs = useApi<List<Message>>(`/comms/messages${qs({ status, channel, limit: 100 })}`);
  const color = { queued: "amber", sent: "green", failed: "red" } as const;
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-2">
        <Select className="w-40" value={status} onChange={(e) => setStatus(e.target.value)}>
          <option value="">{t("common.status")}: {t("common.all")}</option>
          {(["queued", "sent", "failed"] as const).map((x) => <option key={x} value={x}>{t(`com.st.${x}`)}</option>)}
        </Select>
        <Select className="w-40" value={channel} onChange={(e) => setChannel(e.target.value)}>
          <option value="">{t("com.channel")}: {t("common.all")}</option>
          <option value="telegram">Telegram</option>
          <option value="sms">SMS</option>
        </Select>
        <Button variant="secondary" onClick={() => msgs.reload()}>↻</Button>
      </div>
      <Card>
        <Loader {...msgs} empty={(d) => d.items.length === 0}>
          {(d) => (
            <Table head={[t("common.date"), t("com.channel"), t("com.recipient"), t("com.text"), t("common.status")]}>
              {d.items.map((m) => (
                <tr key={m.id}>
                  <Td className="whitespace-nowrap text-slate-500">{dateTime(m.created_at)}</Td>
                  <Td><Badge color={m.channel === "telegram" ? "blue" : "indigo"}>{m.channel === "telegram" ? "Telegram" : "SMS"}</Badge></Td>
                  <Td>{m.student_name ?? m.recipient}<div className="text-xs text-slate-400">{m.template_key ? tx(`tpl.${m.template_key}`) : t("com.broadcast")}</div></Td>
                  <Td className="max-w-md"><div className="line-clamp-2 text-xs text-slate-600" dangerouslySetInnerHTML={{ __html: m.channel === "telegram" ? m.body : escapeHtml(m.body) }} /></Td>
                  <Td><Badge color={color[m.status]}>{t(`com.st.${m.status}`)}</Badge>{m.error && <div className="max-w-48 truncate text-xs text-rose-500" title={m.error}>{m.error}</div>}</Td>
                </tr>
              ))}
            </Table>
          )}
        </Loader>
      </Card>
    </div>
  );
}

// Telegram xabarlari serverda allaqachon HTML-ekranlangan; SMS — oddiy matn.
function escapeHtml(s: string) {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

function TemplatesTab() {
  const { t } = useI18n();
  const tx = useTx();
  const s = useSession();
  const tpls = useApi<List<Template>>("/comms/templates");
  const [locale, setLocale] = useState<"uz" | "ru">("uz");
  return (
    <div className="space-y-3">
      <div className="flex gap-1">
        {(["uz", "ru"] as const).map((l) => (
          <button key={l} onClick={() => setLocale(l)} className={cx("rounded-full px-3 py-1 text-xs font-medium uppercase", locale === l ? "bg-indigo-600 text-white" : "bg-white text-slate-600 ring-1 ring-slate-200")}>{l}</button>
        ))}
      </div>
      <Loader {...tpls}>
        {(d) => (
          <div className="grid gap-3 lg:grid-cols-2">
            {d.items.filter((x) => x.locale === locale).map((tp) => (
              <TemplateCard key={`${tp.key}${tp.locale}`} tpl={tp} title={tx(`tpl.${tp.key}`)} canEdit={s.can("settings.manage")} onSaved={tpls.reload} />
            ))}
          </div>
        )}
      </Loader>
    </div>
  );
}

function TemplateCard({ tpl, title, canEdit, onSaved }: { tpl: Template; title: string; canEdit: boolean; onSaved: () => void }) {
  const { t } = useI18n();
  const [f, setF] = useState(tpl);
  const [saved, setSaved] = useState(false);
  const { busy, error, run } = useAction();
  useEffect(() => setF(tpl), [tpl]);
  const sms = tpl.key === "lead.created";
  return (
    <Card title={<span className="flex items-center gap-2">{title}{tpl.custom && <Badge color="indigo">{t("com.custom")}</Badge>}</span>}>
      <div className="space-y-2 p-4">
        <Textarea rows={3} value={f.body} disabled={!canEdit} onChange={(e) => { setSaved(false); setF({ ...f, body: e.target.value }); }} />
        <div className="text-xs text-slate-500">{t("com.vars")}: {tpl.vars.map((v) => <code key={v} className="mr-1 rounded bg-slate-100 px-1">{`{${v}}`}</code>)}</div>
        <div className="flex flex-wrap gap-4 text-sm">
          {!sms && <label className="flex items-center gap-2"><input type="checkbox" disabled={!canEdit} checked={f.telegram} onChange={(e) => setF({ ...f, telegram: e.target.checked })} />{t("com.tgOn")}</label>}
          <label className="flex items-center gap-2"><input type="checkbox" disabled={!canEdit} checked={f.sms_fallback} onChange={(e) => setF({ ...f, sms_fallback: e.target.checked })} />{sms ? "SMS" : t("com.smsFallback")}</label>
        </div>
        <ErrorBox error={error} />
        {canEdit && (
          <div className="flex items-center justify-end gap-2">
            {saved && <span className="text-sm text-emerald-600">{t("common.saved")}</span>}
            {tpl.custom && <Button size="sm" variant="ghost" busy={busy} onClick={async () => {
              if (await run(() => put(`/comms/templates/${tpl.key}/${tpl.locale}`, { reset: true }))) onSaved();
            }}>{t("com.reset")}</Button>}
            <Button size="sm" busy={busy} onClick={async () => {
              if (await run(() => put(`/comms/templates/${tpl.key}/${tpl.locale}`, { body: f.body, telegram: f.telegram, sms_fallback: f.sms_fallback }))) { setSaved(true); onSaved(); }
            }}>{t("common.save")}</Button>
          </div>
        )}
      </div>
    </Card>
  );
}

function SettingsTab() {
  const { t } = useI18n();
  const s = useSession();
  const notInPlan = <p className="rounded-lg bg-amber-50 px-3 py-2 text-xs font-medium text-amber-800">{t("sub.notInPlan")}</p>;
  const ch = useApi<Channels>("/comms/channels");
  const [token, setToken] = useState("");
  const [tgActive, setTgActive] = useState(true);
  const [sms, setSms] = useState({ email: "", password: "", from: "4546", is_active: true });
  const [testPhone, setTestPhone] = useState("+998 ");
  const [note, setNote] = useState<string | null>(null);
  const tgAct = useAction();
  const smsAct = useAction();
  const testAct = useAction();

  useEffect(() => {
    if (ch.data?.telegram) setTgActive(ch.data.telegram.is_active);
    if (ch.data?.sms) setSms((x) => ({ ...x, email: ch.data!.sms!.email, from: ch.data!.sms!.from, is_active: ch.data!.sms!.is_active }));
  }, [ch.data]);

  return (
    <Loader {...ch}>
      {(c) => (
        <div className="grid gap-4 lg:grid-cols-2">
          <Card title={t("com.tg")} actions={<Badge color={c.telegram?.is_active ? "green" : "gray"}>{c.telegram?.is_active ? t("com.connected") : t("com.notConnected")}</Badge>}>
            <div className="space-y-3 p-4">
              <p className="text-xs text-slate-500">{t("com.tgHint")}</p>
              {!s.has("telegram") && notInPlan}
              {c.telegram && (
                <div className="rounded-lg bg-slate-50 p-3 text-sm">
                  <div className="font-medium">{c.telegram.name} · @{c.telegram.username}</div>
                  <div className="mt-1 text-xs text-slate-500">{t("com.botLink")}: <a className="text-indigo-600" href={c.telegram.link} target="_blank" rel="noreferrer">{c.telegram.link}</a></div>
                  <div className="text-xs text-slate-400">mode: {c.telegram.mode}</div>
                </div>
              )}
              <Field label={t("com.token")} hint={c.telegram ? t("com.tokenKeep") : undefined} error={tgAct.error?.fields.token}>
                <Input type="password" autoComplete="off" value={token} onChange={(e) => setToken(e.target.value)} placeholder="123456789:AA..." />
              </Field>
              <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={tgActive} onChange={(e) => setTgActive(e.target.checked)} />{t("student.active")}</label>
              {tgAct.error && !Object.keys(tgAct.error.fields).length && <ErrorBox error={tgAct.error} />}
              <div className="flex justify-end">
                <Button busy={tgAct.busy} onClick={async () => {
                  if (await tgAct.run(() => put("/comms/channels/telegram", { token, is_active: tgActive }))) { setToken(""); ch.reload(); }
                }}>{t("common.save")}</Button>
              </div>
            </div>
          </Card>
          <Card title={t("com.sms")} actions={<Badge color={c.sms?.is_active ? "green" : "gray"}>{c.sms?.is_active ? t("com.connected") : t("com.notConnected")}</Badge>}>
            <div className="space-y-3 p-4">
              <p className="text-xs text-slate-500">{t("com.smsHint")}</p>
              {!s.has("sms") && notInPlan}
              <div className="grid grid-cols-2 gap-3">
                <Field label="Email" error={smsAct.error?.fields.email}><Input value={sms.email} onChange={(e) => setSms({ ...sms, email: e.target.value })} /></Field>
                <Field label={t("com.from")}><Input value={sms.from} onChange={(e) => setSms({ ...sms, from: e.target.value })} /></Field>
              </div>
              <Field label={t("login.password")} hint={c.sms ? t("com.tokenKeep") : undefined} error={smsAct.error?.fields.password}>
                <Input type="password" autoComplete="new-password" value={sms.password} onChange={(e) => setSms({ ...sms, password: e.target.value })} />
              </Field>
              <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={sms.is_active} onChange={(e) => setSms({ ...sms, is_active: e.target.checked })} />{t("student.active")}</label>
              {smsAct.error && !Object.keys(smsAct.error.fields).length && <ErrorBox error={smsAct.error} />}
              <div className="flex justify-end">
                <Button busy={smsAct.busy} onClick={async () => {
                  if (await smsAct.run(() => put("/comms/channels/sms", sms))) { setSms({ ...sms, password: "" }); ch.reload(); }
                }}>{t("common.save")}</Button>
              </div>
              {c.sms && (
                <div className="flex items-end gap-2 border-t border-slate-100 pt-3">
                  <Field label={t("com.testSms")} className="flex-1"><Input value={testPhone} onChange={(e) => setTestPhone(e.target.value)} /></Field>
                  <Button variant="secondary" busy={testAct.busy} onClick={async () => {
                    setNote(null);
                    if (await testAct.run(() => post("/comms/channels/sms/test", { phone: testPhone, text: "This is test from Eskiz" }))) setNote(t("com.st.queued"));
                  }}>{t("com.send")}</Button>
                </div>
              )}
              {note && <div className="text-sm text-emerald-600">{note}</div>}
              <ErrorBox error={testAct.error} />
            </div>
          </Card>
        </div>
      )}
    </Loader>
  );
}
