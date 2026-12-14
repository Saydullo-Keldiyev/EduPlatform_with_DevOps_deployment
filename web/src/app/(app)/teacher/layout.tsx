"use client";

import type { ReactNode } from "react";
import { TeacherShell } from "@/components/Shell";

export default function Layout({ children }: { children: ReactNode }) {
  return <TeacherShell>{children}</TeacherShell>;
}
