"use client";

import { Pencil, Plus } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card, ErrorBox, Field, Input, Loader, Modal, PageHeader, Table, Td } from "@/components/ui";
import { patch, post, type List } from "@/lib/api";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Branch } from "@/lib/types";

export default function BranchesPage() {
  const { t } = useI18n();
  const s = useSession();
  const res = useApi<List<Branch>>("/branches");
  const [edit, setEdit] = useState<Branch | "new" | null>(null);
  const max = s.subscription?.max_branches ?? null;
  const activeN = res.data?.items.filter((b) => b.is_active).length ?? 0;
  return (
    <>
      <PageHeader
        title={t("nav.branches")}
        subtitle={max !== null ? t("branch.limit", { n: activeN, max }) : undefined}
        actions={<Button onClick={() => setEdit("new")} disabled={max !== null && activeN >= max}><Plus size={16} />{t("branch.new")}</Button>}
      />
      <Card>
        <Loader {...res}>
          {(d) => (
            <Table head={[t("common.name"), t("branch.address"), "", ""]}>
              {d.items.map((b) => (
                <tr key={b.id}>
                  <Td className="font-medium">{b.name}</Td>
                  <Td>{b.address ?? "—"}</Td>
                  <Td>{!b.is_active && <Badge>{t("auto.off")}</Badge>}</Td>
                  <Td><Button size="sm" variant="ghost" onClick={() => setEdit(b)}><Pencil size={14} /></Button></Td>
                </tr>
              ))}
            </Table>
          )}
        </Loader>
      </Card>
      <p className="mt-3 text-xs text-slate-500">{t("branch.inactiveHint")}</p>
      {edit && <BranchModal branch={edit === "new" ? undefined : edit} onClose={() => setEdit(null)} onDone={() => { setEdit(null); res.reload(); }} />}
    </>
  );
}

function BranchModal({ branch, onClose, onDone }: { branch?: Branch; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const [name, setName] = useState(branch?.name ?? "");
  const [address, setAddress] = useState(branch?.address ?? "");
  const [active, setActive] = useState(branch?.is_active ?? true);
  const { busy, error, run } = useAction();
  const fe = error?.fields ?? {};
  return (
    <Modal open onClose={onClose} title={branch ? branch.name : t("branch.new")} footer={<>
      <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
      <Button busy={busy} onClick={async () => {
        const body = { name, address, is_active: active };
        if (await run(() => (branch ? patch(`/branches/${branch.id}`, body) : post("/branches", body)))) onDone();
      }}>{t("common.save")}</Button>
    </>}>
      <div className="space-y-3">
        <Field label={t("common.name")} error={fe.name}><Input value={name} onChange={(e) => setName(e.target.value)} autoFocus /></Field>
        <Field label={t("branch.address")}><Input value={address} onChange={(e) => setAddress(e.target.value)} /></Field>
        {branch && <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)} />{t("student.active")}</label>}
        {error && !Object.keys(fe).length && <ErrorBox error={error} />}
      </div>
    </Modal>
  );
}
