// Ko'rinish formatlari (so'm, sana, vaqt). Markaz vaqt zonasi — Asia/Tashkent.

const TZ = "Asia/Tashkent";

export function money(n: number | null | undefined): string {
  if (n === null || n === undefined) return "—";
  return new Intl.NumberFormat("ru-RU").format(n).replace(/ /g, " ");
}

/** "2026-11-20" -> "20.11.2026" */
export function date(d: string | null | undefined): string {
  if (!d) return "—";
  const [y, m, day] = d.slice(0, 10).split("-");
  return `${day}.${m}.${y}`;
}

/** ISO vaqt -> "20.11.2026 14:05" (Toshkent) */
export function dateTime(iso: string | null | undefined): string {
  if (!iso) return "—";
  const d = new Date(iso);
  const p = new Intl.DateTimeFormat("ru-RU", {
    timeZone: TZ, day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit",
  }).format(d);
  return p.replace(",", "");
}

/** Toshkent vaqti bo'yicha bugungi sana "YYYY-MM-DD" */
export function today(): string {
  return new Intl.DateTimeFormat("en-CA", { timeZone: TZ }).format(new Date());
}

export function addDays(d: string, n: number): string {
  const x = new Date(`${d}T00:00:00Z`);
  x.setUTCDate(x.getUTCDate() + n);
  return x.toISOString().slice(0, 10);
}

export function monthStart(d: string): string {
  return `${d.slice(0, 7)}-01`;
}

/** ISO hafta kuni: 1 = dushanba ... 7 = yakshanba */
export function isoWeekday(d: string): number {
  const w = new Date(`${d}T00:00:00Z`).getUTCDay();
  return w === 0 ? 7 : w;
}

export function monthLabel(d: string, locale: "uz" | "ru"): string {
  const uz = ["Yanvar", "Fevral", "Mart", "Aprel", "May", "Iyun", "Iyul", "Avgust", "Sentabr", "Oktabr", "Noyabr", "Dekabr"];
  const ru = ["Январь", "Февраль", "Март", "Апрель", "Май", "Июнь", "Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь"];
  const m = Number(d.slice(5, 7)) - 1;
  return `${(locale === "ru" ? ru : uz)[m]} ${d.slice(0, 4)}`;
}

export function daysBetween(a: string, b: string): number {
  return Math.round((Date.parse(`${b}T00:00:00Z`) - Date.parse(`${a}T00:00:00Z`)) / 86400000);
}
