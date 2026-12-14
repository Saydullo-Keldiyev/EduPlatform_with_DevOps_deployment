"use client";

import { useRouter } from "next/navigation";
import { useEffect } from "react";
import { Spinner } from "@/components/ui";
import { useSession } from "@/lib/session";

// Rolga qarab panel: o'qituvchi — telefon uchun sodda panel, qolganlar — admin panel.
export default function Home() {
  const s = useSession();
  const router = useRouter();
  useEffect(() => {
    router.replace(s.isTeacherOnly ? "/teacher" : "/admin");
  }, [s.isTeacherOnly, router]);
  return <Spinner />;
}
