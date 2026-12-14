"use client";

import { useRouter } from "next/navigation";
import { useI18n, type Locale } from "@/lib/i18n";
import { cx } from "./ui";

export function LangSwitch({ className }: { className?: string }) {
  const { locale, setLocale } = useI18n();
  const router = useRouter();
  const set = (l: Locale) => {
    setLocale(l);
    router.refresh(); // server komponentlar ham yangi tilni olsin
  };
  return (
    <div className={cx("inline-flex rounded-lg border border-slate-200 bg-white p-0.5 text-xs font-medium", className)}>
      {(["uz", "ru"] as const).map((l) => (
        <button
          key={l}
          onClick={() => set(l)}
          className={cx("rounded-md px-2 py-1 uppercase", locale === l ? "bg-indigo-600 text-white" : "text-slate-500 hover:text-slate-800")}
        >
          {l}
        </button>
      ))}
    </div>
  );
}
