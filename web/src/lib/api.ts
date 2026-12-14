// API bilan ishlash: barcha so'rovlar /api/v1 (Next proksi) orqali, cookie bilan.

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public fields: Record<string, string> = {},
    public data: Record<string, unknown> = {},
  ) {
    super(message);
  }
}

function lang(): string {
  if (typeof document === "undefined") return "uz";
  return document.cookie.match(/(?:^|; )lang=(uz|ru)/)?.[1] ?? "uz";
}

export async function api<T = unknown>(path: string, opts: { method?: string; body?: unknown } = {}): Promise<T> {
  const res = await fetch(`/api/v1${path}`, {
    method: opts.method ?? (opts.body !== undefined ? "POST" : "GET"),
    headers: {
      "Accept-Language": lang(),
      ...(opts.body !== undefined ? { "Content-Type": "application/json" } : {}),
    },
    body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
    credentials: "same-origin",
    cache: "no-store",
  });
  if (res.status === 204) return undefined as T;
  const json = await res.json().catch(() => ({}));
  if (!res.ok) {
    const e = json?.error ?? {};
    if (res.status === 401 && typeof window !== "undefined" && !location.pathname.startsWith("/login")) {
      const login = location.pathname.startsWith("/platform") ? "/platform/login" : "/login";
      if (location.pathname !== login) location.href = `${login}?next=${encodeURIComponent(location.pathname)}`;
    }
    const { error: _ignored, ...rest } = json ?? {};
    throw new ApiError(res.status, e.code ?? "error", e.message ?? res.statusText, e.fields ?? {}, rest);
  }
  return json as T;
}

export const get = <T>(path: string) => api<T>(path);
export const post = <T>(path: string, body: unknown = {}) => api<T>(path, { method: "POST", body });
export const put = <T>(path: string, body: unknown) => api<T>(path, { method: "PUT", body });
export const patch = <T>(path: string, body: unknown) => api<T>(path, { method: "PATCH", body });
export const del = <T>(path: string) => api<T>(path, { method: "DELETE" });

export type List<T> = { items: T[] };

/** Bo'sh qiymatlarsiz query string: qs({a: 1, b: ""}) -> "?a=1" */
export function qs(params: Record<string, string | number | boolean | null | undefined>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== "" && v !== false) p.set(k, String(v));
  }
  const s = p.toString();
  return s ? `?${s}` : "";
}
