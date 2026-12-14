"use client";

import { useEffect } from "react";
import { type List } from "@/lib/api";
import { useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Branch } from "@/lib/types";
import { Field, Select } from "./ui";

/** Faol filiallar ikkitadan ko'p bo'lsagina ko'rinadi (bitta bo'lsa — server o'zi tanlaydi). */
export function BranchSelect({ value, onChange, error }: { value: string; onChange: (id: string) => void; error?: string }) {
  const { t } = useI18n();
  const res = useApi<List<Branch>>("/branches");
  const active = (res.data?.items ?? []).filter((b) => b.is_active);
  useEffect(() => {
    if (!value && active.length > 1) onChange(active[0].id);
  }, [value, active, onChange]);
  if (active.length <= 1) return null;
  return (
    <Field label={t("branch.title")} error={error}>
      <Select value={value} onChange={(e) => onChange(e.target.value)}>
        {active.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
      </Select>
    </Field>
  );
}
