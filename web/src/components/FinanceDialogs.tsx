"use client";

import { Copy } from "lucide-react";
import { useState } from "react";
import { get, post } from "@/lib/api";
import { date as fmtDate, money, monthLabel } from "@/lib/format";
import { useAction } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import type { Invoice } from "@/lib/types";
import { Badge, Button, ErrorBox, Field, Input, Modal, Select, Table, Td, Textarea } from "./ui";

export function InvoiceStatus({ inv }: { inv: Invoice }) {
  const { t } = useI18n();
  const overdue = inv.status === "open" && inv.due_date < new Date().toISOString().slice(0, 10);
  if (overdue) return <Badge color="red">{t("fin.overdue")}</Badge>;
  return <Badge color={inv.status === "paid" ? "green" : inv.status === "cancelled" ? "gray" : "amber"}>{t(`inv.${inv.status}`)}</Badge>;
}

/** To'lov qabul qilish: naqd / karta / o'tkazma. Hisob-faktura tanlansa — avval unga. */
export function PayModal({ studentId, invoice, onClose, onDone }: {
  studentId: string; invoice?: Invoice; onClose: () => void; onDone: () => void;
}) {
  const { t } = useI18n();
  const [amount, setAmount] = useState(invoice ? String(invoice.amount - invoice.paid_amount) : "");
  const [method, setMethod] = useState("cash");
  const [comment, setComment] = useState("");
  const { busy, error, run } = useAction();
  const fe = error?.fields ?? {};
  return (
    <Modal open onClose={onClose} title={invoice ? `${t("fin.pay")} · №${invoice.number}` : t("fin.pay")} footer={<>
      <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
      <Button busy={busy} onClick={async () => {
        if (await run(() => post("/finance/payments", {
          student_id: studentId, invoice_id: invoice?.id, amount: Number(amount), method, comment,
        }))) onDone();
      }}>{t("common.save")}</Button>
    </>}>
      <div className="space-y-3">
        <Field label={`${t("common.amount")}, ${t("common.sum")}`} error={fe.amount}>
          <Input autoFocus inputMode="numeric" value={amount} onChange={(e) => setAmount(e.target.value.replace(/\D/g, ""))} />
        </Field>
        <Field label={t("fin.method")} error={fe.method}>
          <Select value={method} onChange={(e) => setMethod(e.target.value)}>
            {["cash", "card", "transfer"].map((m) => <option key={m} value={m}>{t(`pm.${m}` as never)}</option>)}
          </Select>
        </Field>
        <Field label={t("common.comment")}><Input value={comment} onChange={(e) => setComment(e.target.value)} /></Field>
        {error && !Object.keys(fe).length && <ErrorBox error={error} />}
      </div>
    </Modal>
  );
}

/** Egasi: summani o'zgartirish (chegirma) yoki bekor qilish — sabab majburiy. */
export function AdjustModal({ invoice, mode, onClose, onDone }: {
  invoice: Invoice; mode: "adjust" | "cancel"; onClose: () => void; onDone: () => void;
}) {
  const { t } = useI18n();
  const [amount, setAmount] = useState(String(invoice.amount));
  const [reason, setReason] = useState("");
  const { busy, error, run } = useAction();
  const fe = error?.fields ?? {};
  return (
    <Modal open onClose={onClose} title={`${mode === "adjust" ? t("fin.adjust") : t("fin.cancelInvoice")} · №${invoice.number}`} footer={<>
      <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
      <Button variant={mode === "cancel" ? "danger" : "primary"} busy={busy} onClick={async () => {
        const body = mode === "adjust" ? { amount: Number(amount), reason } : { reason };
        if (await run(() => post(`/finance/invoices/${invoice.id}/${mode}`, body))) onDone();
      }}>{t("common.save")}</Button>
    </>}>
      <div className="space-y-3">
        {mode === "adjust" && (
          <Field label={`${t("common.amount")} (${money(invoice.base_amount)} → ?)`} error={fe.amount}>
            <Input autoFocus inputMode="numeric" value={amount} onChange={(e) => setAmount(e.target.value.replace(/\D/g, ""))} />
          </Field>
        )}
        <Field label={t("common.reason")} error={fe.reason}><Textarea value={reason} onChange={(e) => setReason(e.target.value)} /></Field>
        {error && !Object.keys(fe).length && <ErrorBox error={error} />}
      </div>
    </Modal>
  );
}

/** Hisob-fakturalar jadvali amallar bilan (o'quvchi sahifasi va moliya bo'limi uchun). */
export function InvoiceTable({ items, onChanged, showStudent }: { items: Invoice[]; onChanged: () => void; showStudent?: boolean }) {
  const { t, locale } = useI18n();
  const s = useSession();
  const [pay, setPay] = useState<Invoice | null>(null);
  const [adj, setAdj] = useState<{ inv: Invoice; mode: "adjust" | "cancel" } | null>(null);
  const [copied, setCopied] = useState<string | null>(null);
  const act = useAction();

  const copyClick = async (inv: Invoice) => {
    const r = await act.run(() => get<{ url: string }>(`/finance/invoices/${inv.id}/click-link`));
    if (r) {
      await navigator.clipboard?.writeText(r.url).catch(() => undefined);
      setCopied(inv.id);
      setTimeout(() => setCopied(null), 2000);
    }
  };

  return (
    <>
      <ErrorBox error={act.error} />
      <Table head={[t("fin.number"), ...(showStudent ? [t("common.fullName")] : []), t("fin.period"), t("fin.lessons"), t("common.amount"), t("fin.paid"), t("fin.due"), t("common.status"), ""]}>
        {items.map((inv) => (
          <tr key={inv.id}>
            <Td className="text-slate-400">{inv.number}</Td>
            {showStudent && <Td><a href={`/admin/students/${inv.student_id}`} className="font-medium text-slate-900 hover:text-indigo-600">{inv.student_name}</a><div className="text-xs text-slate-400">{inv.group_name}</div></Td>}
            <Td>{monthLabel(inv.period, locale)}{!showStudent && <div className="text-xs text-slate-400">{inv.group_name}</div>}</Td>
            <Td>{inv.lessons_billed}/{inv.lessons_total}</Td>
            <Td className="font-medium">
              {money(inv.amount)}
              {inv.adjustment_reason && inv.amount !== inv.base_amount && <div className="text-xs text-slate-400 line-through">{money(inv.base_amount)}</div>}
              {inv.adjustment_reason && <div className="max-w-40 truncate text-xs text-slate-400" title={inv.adjustment_reason}>{inv.adjustment_reason}</div>}
            </Td>
            <Td>{money(inv.paid_amount)}</Td>
            <Td>{fmtDate(inv.due_date)}</Td>
            <Td><InvoiceStatus inv={inv} /></Td>
            <Td>
              <div className="flex justify-end gap-1">
                {inv.status === "open" && s.can("payments.write") && <Button size="sm" onClick={() => setPay(inv)}>{t("fin.pay")}</Button>}
                {inv.status === "open" && (
                  <Button size="sm" variant="ghost" title={t("fin.clickLink")} onClick={() => copyClick(inv)}>
                    <Copy size={14} />{copied === inv.id ? t("fin.copied") : "Click"}
                  </Button>
                )}
                {inv.status !== "cancelled" && s.can("invoices.adjust") && <>
                  <Button size="sm" variant="ghost" onClick={() => setAdj({ inv, mode: "adjust" })}>{t("common.edit")}</Button>
                  {inv.paid_amount === 0 && <Button size="sm" variant="ghost" onClick={() => setAdj({ inv, mode: "cancel" })}>{t("fin.cancelInvoice")}</Button>}
                </>}
              </div>
            </Td>
          </tr>
        ))}
      </Table>
      {pay && <PayModal studentId={pay.student_id} invoice={pay} onClose={() => setPay(null)} onDone={() => { setPay(null); onChanged(); }} />}
      {adj && <AdjustModal invoice={adj.inv} mode={adj.mode} onClose={() => setAdj(null)} onDone={() => { setAdj(null); onChanged(); }} />}
    </>
  );
}
