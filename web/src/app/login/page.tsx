"use client";

import { GraduationCap } from "lucide-react";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useState, type FormEvent } from "react";
import { LangSwitch } from "@/components/LangSwitch";
import { Button, ErrorBox, Field, Input } from "@/components/ui";
import { post } from "@/lib/api";
import { useAction } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";

function LoginForm() {
  const { t } = useI18n();
  const router = useRouter();
  const next = useSearchParams().get("next");
  const [phone, setPhone] = useState("+998 ");
  const [password, setPassword] = useState("");
  const { busy, error, run } = useAction();

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const ok = await run(() => post("/auth/login", { phone, password }));
    // Ochiq yo'naltirishdan saqlanish: faqat ichki yo'llar.
    if (ok) router.replace(next && next.startsWith("/") && !next.startsWith("//") ? next : "/");
  };

  return (
    <form onSubmit={submit} className="space-y-4">
      <Field label={t("login.phone")}>
        <Input value={phone} onChange={(e) => setPhone(e.target.value)} inputMode="tel" autoComplete="username" autoFocus />
      </Field>
      <Field label={t("login.password")}>
        <Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" />
      </Field>
      <ErrorBox error={error} />
      <Button type="submit" busy={busy} className="w-full">{t("login.submit")}</Button>
    </form>
  );
}

export default function LoginPage() {
  const { t } = useI18n();
  return (
    <main className="flex min-h-screen items-center justify-center px-4">
      <div className="w-full max-w-sm">
        <div className="mb-6 flex items-center justify-between">
          <div className="flex items-center gap-2 text-indigo-700">
            <GraduationCap size={28} />
            <span className="text-lg font-semibold">{t("app.name")}</span>
          </div>
          <LangSwitch />
        </div>
        <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-sm">
          <h1 className="mb-5 text-lg font-semibold text-slate-900">{t("login.title")}</h1>
          <Suspense>
            <LoginForm />
          </Suspense>
        </div>
      </div>
    </main>
  );
}
