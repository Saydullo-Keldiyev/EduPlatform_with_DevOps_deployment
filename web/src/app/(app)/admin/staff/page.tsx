"use client";

import { Pencil, Plus } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card, ErrorBox, Field, Input, Loader, Modal, PageHeader, Select, Table, Td, cx } from "@/components/ui";
import { patch, post, qs, type List } from "@/lib/api";
import { dateTime } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Role, User } from "@/lib/types";

export default function StaffPage() {
  const { t } = useI18n();
  const s = useSession();
  const tx = useTx();
  const [role, setRole] = useState("");
  const users = useApi<List<User>>(`/users${qs({ role, limit: 100 })}`);
  const roles = useApi<List<Role>>("/roles");
  const [editing, setEditing] = useState<User | "new" | null>(null);
  const [note, setNote] = useState<string | null>(null);
  const roleName = (key: string) => {
    const r = roles.data?.items.find((x) => x.key === key);
    return r && !r.is_system ? r.name : tx(`role.${key}`);
  };

  return (
    <>
      <PageHeader
        title={t("nav.staff")}
        actions={s.can("users.write") && <Button onClick={() => setEditing("new")}><Plus size={16} />{t("staff.new")}</Button>}
      />
      <div className="mb-4 flex flex-wrap gap-1">
        {["", ...(roles.data?.items.map((r) => r.key) ?? [])].map((r) => (
          <button key={r} onClick={() => setRole(r)} className={cx("rounded-full px-3 py-1 text-xs font-medium", role === r ? "bg-indigo-600 text-white" : "bg-white text-slate-600 ring-1 ring-slate-200")}>
            {r ? roleName(r) : t("common.all")}
          </button>
        ))}
      </div>
      {note && <div className="mb-3 rounded-lg bg-emerald-50 px-3 py-2 text-sm text-emerald-700">{note}</div>}
      <Card>
        <Loader {...users} empty={(d) => d.items.length === 0}>
          {(d) => (
            <Table head={[t("common.fullName"), t("common.phone"), t("staff.roles"), t("staff.lastLogin"), t("common.status"), ""]}>
              {d.items.map((u) => (
                <tr key={u.id} className={u.is_active ? "" : "opacity-60"}>
                  <Td className="font-medium text-slate-900">{u.full_name}</Td>
                  <Td>{u.phone}</Td>
                  <Td><div className="flex flex-wrap gap-1">{u.roles?.map((r) => <Badge key={r} color="indigo">{roleName(r)}</Badge>)}</div></Td>
                  <Td className="text-slate-500">{dateTime(u.last_login_at)}</Td>
                  <Td><Badge color={u.is_active ? "green" : "gray"}>{u.is_active ? t("staff.active") : t("student.inactive")}</Badge></Td>
                  <Td>{s.can("users.write") && <Button size="sm" variant="ghost" onClick={() => setEditing(u)}><Pencil size={14} /></Button>}</Td>
                </tr>
              ))}
            </Table>
          )}
        </Loader>
      </Card>
      {editing && (
        <StaffModal
          user={editing === "new" ? undefined : editing}
          roles={roles.data?.items ?? []}
          roleName={roleName}
          onClose={() => setEditing(null)}
          onDone={(msg) => { setEditing(null); setNote(msg); users.reload(); roles.reload(); }}
        />
      )}
    </>
  );
}

function StaffModal({ user, roles, roleName, onClose, onDone }: {
  user?: User; roles: Role[]; roleName: (k: string) => string; onClose: () => void; onDone: (msg: string | null) => void;
}) {
  const { t } = useI18n();
  const s = useSession();
  const [f, setF] = useState({ full_name: user?.full_name ?? "", phone: user?.phone ?? "+998 ", password: "", locale: user?.locale ?? "uz", is_active: user?.is_active ?? true });
  const [sel, setSel] = useState<string[]>(user?.roles ?? ["teacher"]);
  const { busy, error, run } = useAction();
  const fe = error?.fields ?? {};
  const canRoles = s.can("users.write");
  const isSelf = user?.id === s.user.id;
  // Rol berish uchun rolning barcha huquqlari o'zida bo'lishi kerak (API ham tekshiradi).
  const grantable = (r: Role) => r.permissions.every((p) => s.canGrant(p));

  const submit = async () => {
    if (!user) {
      const ok = await run(() => post("/users", { full_name: f.full_name, phone: f.phone, password: f.password, locale: f.locale, roles: canRoles ? sel.map((key) => ({ key })) : [] }));
      if (ok) onDone(null);
      return;
    }
    const body: Record<string, unknown> = { full_name: f.full_name, locale: f.locale };
    if (!isSelf) {
      body.is_active = f.is_active;
      if (canRoles) body.roles = sel.map((key) => ({ key }));
    }
    const r = await run(() => patch<{ reassigned_leads: number }>(`/users/${user.id}`, body));
    if (!r) return;
    if (f.password && !(await run(() => post(`/users/${user.id}/password`, { password: f.password })))) return;
    onDone(r.reassigned_leads ? t("staff.reassigned", { n: r.reassigned_leads }) : null);
  };

  return (
    <Modal open onClose={onClose} title={user ? t("staff.edit") : t("staff.new")} footer={<>
      <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
      <Button busy={busy} onClick={submit}>{t("common.save")}</Button>
    </>}>
      <div className="space-y-3">
        <Field label={t("common.fullName")} error={fe.full_name}><Input value={f.full_name} onChange={(e) => setF({ ...f, full_name: e.target.value })} autoFocus /></Field>
        <Field label={t("common.phone")} error={fe.phone}><Input value={f.phone} inputMode="tel" disabled={!!user} onChange={(e) => setF({ ...f, phone: e.target.value })} /></Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label={user ? `${t("staff.resetPassword")} (${t("common.optional")})` : t("staff.password")} error={fe.password}>
            <Input type="password" autoComplete="new-password" value={f.password} onChange={(e) => setF({ ...f, password: e.target.value })} />
          </Field>
          <Field label={t("staff.locale")}>
            <Select value={f.locale} onChange={(e) => setF({ ...f, locale: e.target.value as "uz" | "ru" })}>
              <option value="uz">O&apos;zbekcha</option>
              <option value="ru">Русский</option>
            </Select>
          </Field>
        </div>
        {canRoles && !isSelf && (
          <div>
            <div className="mb-1.5 text-sm font-medium text-slate-700">{t("staff.roles")}</div>
            <div className="flex flex-wrap gap-2">
              {roles.map((r) => (
                <label key={r.id} className={cx("flex items-center gap-1.5 rounded-lg border border-slate-200 px-2.5 py-1.5 text-sm", !grantable(r) && "opacity-40")}>
                  <input type="checkbox" disabled={!grantable(r)} checked={sel.includes(r.key)} onChange={(e) => setSel(e.target.checked ? [...sel, r.key] : sel.filter((x) => x !== r.key))} />
                  {roleName(r.key)}
                </label>
              ))}
            </div>
          </div>
        )}
        {user && !isSelf && (
          <label className="flex items-center gap-2 rounded-lg border border-rose-200 bg-rose-50/50 px-3 py-2 text-sm text-rose-700">
            <input type="checkbox" checked={!f.is_active} onChange={(e) => setF({ ...f, is_active: !e.target.checked })} />
            {t("staff.deactivate")}
          </label>
        )}
        {error && !Object.keys(fe).length && <ErrorBox error={error} />}
      </div>
    </Modal>
  );
}
