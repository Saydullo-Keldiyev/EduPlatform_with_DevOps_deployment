"use client";

import type { ReactNode } from "react";
import { ErrorBox, Spinner } from "@/components/ui";
import { useApi } from "@/lib/hooks";
import { SuspendedScreen } from "@/components/Subscription";
import { buildSession, SessionProvider } from "@/lib/session";
import type { Me } from "@/lib/types";

// Kirgan foydalanuvchi ma'lumoti (/auth/me) bo'lmaguncha ichki sahifalar chizilmaydi.
export default function AppLayout({ children }: { children: ReactNode }) {
  const { data, error } = useApi<Me>("/auth/me");
  if (error && error.status !== 401) {
    return <div className="mx-auto max-w-md p-6"><ErrorBox error={error} /></div>;
  }
  if (!data) return <Spinner />;
  const sub = data.subscription;
  return (
    <SessionProvider value={buildSession(data)}>
      {sub?.state === "suspended" ? <SuspendedScreen sub={sub} /> : children}
    </SessionProvider>
  );
}
