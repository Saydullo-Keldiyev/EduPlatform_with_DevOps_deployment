// Dev proksi: brauzer -> Next (/api/v1/...) -> Go API.
// Shu tufayli sessiya cookie'si panel bilan bir domenda turadi (CORS kerak emas).
// Markaz subdomendan aniqlanadi: demo.localhost:3000 -> X-Tenant: demo
// (Go API X-Tenant'ni faqat APP_ENV=dev da qabul qiladi). Prod'da /api ni nginx
// to'g'ridan-to'g'ri Go'ga yuboradi va Host sarlavhasi saqlanadi.
import type { NextRequest } from "next/server";

const API_URL = process.env.API_URL ?? "http://localhost:8080";
const DEV_TENANT = process.env.DEV_TENANT ?? "demo";

const passRequest = ["content-type", "accept-language", "authorization", "cookie"];
const dropResponse = ["content-encoding", "content-length", "transfer-encoding", "connection", "set-cookie"];

function tenantFromHost(host: string): string {
  const name = host.split(":")[0].toLowerCase();
  if (name.endsWith(".localhost")) return name.slice(0, -".localhost".length);
  if (name === "localhost" || name === "127.0.0.1") return DEV_TENANT;
  return "";
}

async function proxy(req: NextRequest, ctx: { params: Promise<{ path: string[] }> }) {
  const { path } = await ctx.params;
  const search = new URL(req.url).search;
  const target = `${API_URL}/api/v1/${path.map(encodeURIComponent).join("/")}${search}`;

  const headers = new Headers();
  for (const h of passRequest) {
    const v = req.headers.get(h);
    if (v) headers.set(h, v);
  }
  const host = req.headers.get("host") ?? "";
  const tenant = tenantFromHost(host);
  if (tenant) headers.set("x-tenant", tenant);
  headers.set("x-forwarded-host", host);
  headers.set("x-forwarded-for", req.headers.get("x-forwarded-for") ?? "127.0.0.1");

  const body = req.method === "GET" || req.method === "HEAD" ? undefined : await req.arrayBuffer();
  let res: Response;
  try {
    res = await fetch(target, { method: req.method, headers, body, redirect: "manual", cache: "no-store" });
  } catch {
    return Response.json({ error: { code: "api_unavailable", message: "API ishlamayapti" } }, { status: 502 });
  }

  const out = new Headers();
  res.headers.forEach((v, k) => {
    if (!dropResponse.includes(k)) out.set(k, v);
  });
  for (const c of res.headers.getSetCookie()) out.append("set-cookie", c);
  return new Response(res.status === 204 ? null : res.body, { status: res.status, headers: out });
}

export { proxy as GET, proxy as POST, proxy as PUT, proxy as PATCH, proxy as DELETE, proxy as OPTIONS };
