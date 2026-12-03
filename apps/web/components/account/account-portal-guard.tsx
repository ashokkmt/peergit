"use client";

import { useEffect, useState, type ReactNode } from "react";
import { fetchSession, readApiEnvelope } from "@/lib/http";
import { AccountNavigation } from "./account-navigation";

type PortalSession = {
  portal?: string;
  origins?: { student?: string; faculty?: string; admin?: string };
  user?: {
    display_name?: string;
    account_type?: string;
    college_name?: string;
    college_id?: string;
    faculty?: boolean;
    college_admin?: boolean;
    platform_admin?: boolean;
  };
};

export function AccountPortalGuard({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<PortalSession>();
  const [facultyDetails, setFacultyDetails] = useState<{ title?: string; department?: string | null }>();
  const [error, setError] = useState("");
  const user = session?.user;
  const faculty = user?.faculty === true;
  const admin = user?.college_admin === true || user?.platform_admin === true;

  useEffect(() => {
    let active = true;
    void fetchSession().then(async (response) => {
      const result = await readApiEnvelope<PortalSession>(response, "Account access could not load.");
      if (!response.ok) throw new Error(result.error?.message ?? "Account access could not load.");
      if (active) {
        setSession(result.data ?? {});
        if (result.data?.user?.faculty) {
          const profileResponse = await fetch("/api/v1/faculty/me", { cache: "no-store" });
          const profile = await readApiEnvelope<{ title?: string; department?: string | null }>(profileResponse, "Faculty profile could not load.");
          if (profileResponse.ok && active) setFacultyDetails(profile.data);
        }
      }
    }).catch((problem: Error) => { if (active) setError(problem.message); });
    return () => { active = false; };
  }, []);

  if (!session) return <p role={error ? "alert" : "status"} className="m-0 rounded-xl border border-hairline bg-surface p-5 text-sm text-muted">{error || "Checking account access…"}</p>;
  if (user && (faculty || admin)) {
    const role = faculty ? "Faculty" : user.platform_admin ? "PeerGit administrator" : "College administrator";
    const dashboard = faculty ? "/faculty" : "/admin";
    const origins = session.origins ?? {};
    const studentOrigin = origins.student ?? "https://localhost";
    const facultyOrigin = origins.faculty ?? "https://faculty.localhost";
    const adminOrigin = origins.admin ?? "https://admin.localhost";
    return <main id="account-main" className="min-w-0"><section className="grid gap-4 rounded-xl border border-hairline bg-surface p-5 sm:flex sm:items-center sm:justify-between" aria-labelledby="account-portal-title">
      <div className="min-w-0">
        <h1 id="account-portal-title" className="m-0 font-display text-2xl font-semibold">{user.display_name || "PeerGit account"}</h1>
        <p className="mb-0 mt-1 text-sm text-muted">{[role, user.college_name, facultyDetails?.title, facultyDetails?.department].filter(Boolean).join(" · ")}</p>
      </div>
      <nav aria-label="Account access" className="flex flex-wrap gap-3 text-sm">
        <a className="rounded-lg border border-primary bg-primary px-4 py-2 font-semibold text-on-primary" href={`${faculty ? facultyOrigin : adminOrigin}${dashboard}`}>Continue to dashboard</a>
        <a className="rounded-lg border border-control px-4 py-2 font-medium text-link hover:bg-raised" href={`${studentOrigin}/login`}>Switch to student</a>
        <a className="rounded-lg border border-control px-4 py-2 font-medium text-link hover:bg-raised" href={`${facultyOrigin}/faculty/login`}>Switch to faculty</a>
        <a className="rounded-lg border border-control px-4 py-2 font-medium text-link hover:bg-raised" href={`${adminOrigin}/admin/login`}>Switch to administrator</a>
      </nav>
    </section></main>;
  }
  if (!user) {
    const portal = session.portal ?? "student";
    const origin = session.origins?.[portal as "student" | "faculty" | "admin"] ?? "";
    const path = portal === "faculty" ? "/faculty/login" : portal === "admin" ? "/admin/login" : "/login";
    return <main id="account-main" className="min-w-0"><section className="grid gap-3 rounded-xl border border-hairline bg-surface p-5" aria-labelledby="account-signin-title">
      <h1 id="account-signin-title" className="m-0 font-display text-2xl font-semibold">Sign in to view this account</h1>
      <a className="w-fit rounded-lg border border-primary bg-primary px-4 py-2 font-semibold text-on-primary" href={`${origin}${path}`}>Sign in</a>
    </section></main>;
  }
  return <div className="grid grid-cols-1 gap-6 md:grid-cols-[240px_minmax(0,1fr)] md:gap-8"><AccountNavigation /><main id="account-main" className="min-w-0 flex flex-col gap-6">{children}</main></div>;
}
