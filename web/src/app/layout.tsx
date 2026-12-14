import type { Metadata, Viewport } from "next";
import { cookies } from "next/headers";
import { I18nProvider, type Locale } from "@/lib/i18n";
import "./globals.css";

export const metadata: Metadata = {
  title: "EduPlatform",
  description: "O'quv markazlari uchun boshqaruv paneli",
};

export const viewport: Viewport = { width: "device-width", initialScale: 1 };

export default async function RootLayout({ children }: { children: React.ReactNode }) {
  const lang = (await cookies()).get("lang")?.value;
  const locale: Locale = lang === "ru" ? "ru" : "uz";
  return (
    <html lang={locale}>
      <body className="min-h-screen">
        <I18nProvider initial={locale}>{children}</I18nProvider>
      </body>
    </html>
  );
}
