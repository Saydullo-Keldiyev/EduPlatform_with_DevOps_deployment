"use client";

import { useRouter } from "next/navigation";
import { useEffect, type ReactNode } from "react";
import { AdminShell } from "@/components/Shell";
import { useSession } from "@/lib/session";

export default function Layout({ children }: { children: ReactNode }) {
  const s = useSession();
  const router = useRouter();
  // O'qituvchi admin panelga kirsa — o'z paneliga (API baribir huquqni tekshiradi).
  useEffect(() => {
    if (s.isTeacherOnly) router.replace("/teacher");
  }, [s.isTeacherOnly, router]);
  if (s.isTeacherOnly) return null;
  return <AdminShell>{children}</AdminShell>;
}
