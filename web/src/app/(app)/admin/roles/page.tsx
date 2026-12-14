"use client";

import { Lock, Plus, Trash2 } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Badge, Button, Card, ErrorBox, Field, Input, Loader, PageHeader, cx } from "@/components/ui";
import { del, patch, post, type List } from "@/lib/api";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n, useTx, type TKey } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Role } from "@/lib/types";

const MODULES: { key: TKey; prefixes: string[] }[] = [
  { key: "mod.leads", prefixes: ["leads."] },
  { key: "mod.students", prefixes: ["students."] },
  { key: "mod.groups", prefixes: ["groups.", "attendance."] },
  { key: "mod.finance", prefixes: ["payments.", "invoices.", "expenses."] },
  { key: "mod.other", prefixes: ["reports.", "messages.", "users.", "roles.", "settings."] },
];

/** Rollar va huquqlar: chapda rollar, o'ngda tanlangan rolning huquqlari jadvali. */
export default function RolesPage() {
  const { t } = useI18n();
  const tx = useTx();
  const s = useSession();
  const roles = useApi<List<Role>>("/roles");
  const catalog = useApi<List<string>>("/permissions");
  const [selected, setSelected] = useState<string | "new" | null>(null);
  const [name, setName] = useState("");
  const [perms, setPerms] = useState<string[]>([]);
  const [saved, setSaved] = useState(false);
  const act = useAction();

  const role = roles.data?.items.find((r) => r.id === selected);
  const locked = role?.key === "owner";
  const roleName = (r: Role) => (r.is_system ? tx(`role.${r.key}`) : r.name);

  useEffect(() => {
    if (selected === "new") { setName(""); setPerms([]); }
    else if (role) { setName(role.is_system ? roleName(role) : role.name); setPerms(role.permissions); }
    setSaved(false);
    act.setError(undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selected, role?.id]);

  useEffect(() => {
    if (!selected && roles.data?.items.length) setSelected(roles.data.items[0].id);
  }, [roles.data, selected]);

  const groups = useMemo(() => MODULES.map((m) => ({
    ...m, perms: (catalog.data?.items ?? []).filter((p) => m.prefixes.some((x) => p.startsWith(x))),
  })), [catalog.data]);

  const toggle = (p: string) => { setSaved(false); setPerms((x) => (x.includes(p) ? x.filter((y) => y !== p) : [...x, p])); };

  const save = async () => {
    if (selected === "new") {
      const r = await act.run(() => post<Role>("/roles", { name, permissions: perms }));
      if (r) { await roles.reload(); setSelected(r.id); setSaved(true); }
    } else if (role) {
      const body: Record<string, unknown> = { permissions: perms };
      if (!role.is_system) body.name = name;
      if (await act.run(() => patch(`/roles/${role.id}`, body))) { await roles.reload(); setSaved(true); }
    }
  };

  return (
    <>
      <PageHeader title={t("nav.roles")} subtitle={t("roles.hint")} actions={<Button onClick={() => setSelected("new")}><Plus size={16} />{t("roles.new")}</Button>} />
      <div className="grid gap-4 lg:grid-cols-3">
        <Card>
          <Loader {...roles}>
            {(d) => (
              <ul className="divide-y divide-slate-100">
                {d.items.map((r) => (
                  <li key={r.id}>
                    <button onClick={() => setSelected(r.id)} className={cx("flex w-full items-center justify-between gap-2 px-4 py-3 text-left", selected === r.id ? "bg-indigo-50" : "hover:bg-slate-50")}>
                      <div className="min-w-0">
                        <div className="truncate text-sm font-medium text-slate-900">{roleName(r)}</div>
                        <div className="text-xs text-slate-400">{r.user_count} {t("roles.users")}{r.is_system ? ` · ${t("roles.system")}` : ""}</div>
                      </div>
                      {r.key === "owner" && <Lock size={14} className="text-slate-400" />}
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </Loader>
        </Card>

        <Card className="lg:col-span-2">
          {!selected ? <div className="p-6 text-sm text-slate-400">{t("roles.select")}</div> : (
            <div className="space-y-4 p-4">
              <Field label={t("common.name")} error={act.error?.fields.name}>
                <Input value={name} onChange={(e) => setName(e.target.value)} disabled={role?.is_system} />
              </Field>
              {locked ? (
                <div className="flex items-center gap-2 rounded-lg bg-slate-50 p-3 text-sm text-slate-600"><Lock size={16} />{t("roles.protected")}</div>
              ) : (
                <div className="space-y-4">
                  {groups.map((g) => g.perms.length > 0 && (
                    <div key={g.key}>
                      <div className="mb-1.5 text-xs font-semibold uppercase tracking-wide text-slate-500">{t(g.key)}</div>
                      <div className="grid gap-1.5 sm:grid-cols-2">
                        {g.perms.map((p) => {
                          const allowed = s.canGrant(p);
                          return (
                            <label key={p} className={cx("flex items-start gap-2 rounded-lg border px-3 py-2 text-sm", perms.includes(p) ? "border-indigo-200 bg-indigo-50/60" : "border-slate-200", !allowed && "opacity-50")}>
                              <input type="checkbox" className="mt-0.5" checked={perms.includes(p)} disabled={!allowed} onChange={() => toggle(p)} />
                              <span>{tx(`perm.${p}`)}<span className="block text-[11px] text-slate-400">{p}</span></span>
                            </label>
                          );
                        })}
                      </div>
                    </div>
                  ))}
                </div>
              )}
              <ErrorBox error={act.error && !Object.keys(act.error.fields).length ? act.error : undefined} />
              {!locked && (
                <div className="flex items-center justify-between gap-2 border-t border-slate-100 pt-3">
                  <div>
                    {role && !role.is_system && (
                      <Button variant="ghost" disabled={role.user_count > 0} title={role.user_count > 0 ? t("roles.users") : ""} onClick={async () => {
                        if (confirm(`${t("common.delete")}: ${role.name}?`) && await act.run(() => del(`/roles/${role.id}`))) {
                          setSelected(null);
                          roles.reload();
                        }
                      }}><Trash2 size={14} />{t("common.delete")}</Button>
                    )}
                    {role?.is_system && <Badge>{t("roles.system")}</Badge>}
                  </div>
                  <div className="flex items-center gap-3">
                    {saved && <span className="text-sm text-emerald-600">{t("common.saved")}</span>}
                    <Button busy={act.busy} onClick={save}>{t("common.save")}</Button>
                  </div>
                </div>
              )}
            </div>
          )}
        </Card>
      </div>
    </>
  );
}
