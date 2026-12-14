"use client";

import { ShieldCheck } from "lucide-react";
import { useState, type FormEvent } from "react";
import { LangSwitch } from "@/components/LangSwitch";
import { Button, ErrorBox, Field, Input } from "@/components/ui";
import { post } from "@/lib/api";
import { useAction } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";

export default function PlatformLogin() {
  const { t } = useI18n();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const { busy, error, run } = useAction();
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (await run(() => post("/platform/auth/login", { email, password }))) location.href = "/platform";
  };
  return (
    <main className="flex min-h-screen items-center justify-center bg-slate-900 px-4">
      <div className="w-full max-w-sm rounded-2xl bg-white p-6 shadow-xl">
        <div className="mb-5 flex items-center justify-between">
          <div className="flex items-center gap-2 text-slate-900"><ShieldCheck className="text-indigo-600" /><h1 className="text-lg font-semibold">SuperAdmin</h1></div>
          <LangSwitch />
        </div>
        <form onSubmit={submit} className="space-y-4">
          <Field label={t("pl.email")}><Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="username" autoFocus /></Field>
          <Field label={t("pl.password")}><Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" /></Field>
          <ErrorBox error={error} />
          <Button type="submit" busy={busy} className="w-full">{t("pl.login")}</Button>
        </form>
      </div>
    </main>
  );
}
