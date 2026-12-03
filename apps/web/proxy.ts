import { NextRequest, NextResponse } from "next/server";

export function proxy(request: NextRequest) {
  let host = request.nextUrl.hostname.toLowerCase();
  const portalHost = request.headers.get("X-PeerGit-Portal");
  if (portalHost) {
    try {
      host = new URL(`http://${portalHost}`).hostname.toLowerCase();
    } catch {
      return NextResponse.next();
    }
  }
  const path = request.nextUrl.pathname;
  const portal = path.startsWith("/faculty") ? "faculty" : path.startsWith("/admin") ? "admin" : "";
  if (!portal) return NextResponse.next();
  const targetOrigin = portal === "faculty" ? process.env.NEXT_PUBLIC_FACULTY_ORIGIN : process.env.NEXT_PUBLIC_ADMIN_ORIGIN;
  const targetHost = targetOrigin ? new URL(targetOrigin).hostname.toLowerCase() : `${portal}.localhost`;
  if (host === targetHost) return NextResponse.next();
  const studentHost = process.env.NEXT_PUBLIC_STUDENT_ORIGIN ? new URL(process.env.NEXT_PUBLIC_STUDENT_ORIGIN).hostname.toLowerCase() : "localhost";
  if (host === studentHost || host.endsWith(".localhost")) {
    const target = new URL(request.nextUrl.pathname + request.nextUrl.search, targetOrigin ?? `https://${portal}.localhost`);
    return NextResponse.redirect(target);
  }
  return NextResponse.next();
}

export const config = { matcher: ["/faculty/:path*", "/admin/:path*"] };
