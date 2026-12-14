"use client";

import { createContext, useContext, type ReactNode } from "react";
import type { Feature, Me } from "./types";

type Session = Me & {
  can: (perm: string) => boolean;
  /** Faqat o'qituvchi: davomat qila oladi, lekin markaz bo'yicha boshqaruv huquqi yo'q. */
  isTeacherOnly: boolean;
  /** O'quvchi qo'shish / guruhga yozish (operator ham). */
  canAddStudents: boolean;
  /** Bu huquqni boshqaga bera oladimi (API'dagi qoida bilan bir xil). */
  canGrant: (perm: string) => boolean;
  /** Modul markaz tarifida ochiqmi (obuna yo'q bo'lsa — ha, eski ma'lumot). */
  has: (feature: Feature) => boolean;
};

const SessionContext = createContext<Session | null>(null);

export function can(perms: string[], perm: string): boolean {
  if (perms.includes("*") || perms.includes(perm)) return true;
  const mod = perm.split(".")[0];
  return perms.includes(`${mod}.*`);
}

export function buildSession(me: Me): Session {
  const c = (p: string) => can(me.permissions, p);
  return {
    ...me,
    can: c,
    isTeacherOnly: c("attendance.write") && !c("groups.read_all") && !c("leads.read") && !c("payments.read"),
    canAddStudents: c("students.create") || c("students.write"),
    canGrant: (p: string) => c(p) || (p === "leads.receive" && c("leads.read_all")),
    has: (f: Feature) => !me.subscription || me.subscription.features.includes(f),
  };
}

export function SessionProvider({ value, children }: { value: Session; children: ReactNode }) {
  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

export function useSession(): Session {
  const s = useContext(SessionContext);
  if (!s) throw new Error("SessionProvider yo'q");
  return s;
}
