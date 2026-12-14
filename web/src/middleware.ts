import { NextResponse, type NextRequest } from "next/server";

// Sessiya cookie'si bo'lmasa — kirish sahifasiga. Cookie haqiqiyligini API tekshiradi
// (401 bo'lsa klient o'zi /login ga qaytaradi).
export function middleware(req: NextRequest) {
  if (req.cookies.get("sid")) return NextResponse.next();
  const url = req.nextUrl.clone();
  const platform = req.nextUrl.pathname.startsWith("/platform");
  if (platform && req.nextUrl.pathname === "/platform/login") return NextResponse.next();
  url.pathname = platform ? "/platform/login" : "/login"; // SuperAdmin — o'z kirish sahifasi
  url.search = req.nextUrl.pathname === "/" ? "" : `?next=${encodeURIComponent(req.nextUrl.pathname)}`;
  return NextResponse.redirect(url);
}

export const config = {
  matcher: ["/((?!api|_next|login|favicon.ico).*)"],
};
