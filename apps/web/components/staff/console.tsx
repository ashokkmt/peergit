"use client";

import { useEffect, useState, type FormEvent } from "react";
import {
  StaffGate,
  StaffNotice,
  StaffStatusBanner,
  staffButton,
  staffDanger,
  staffField,
  staffRequest,
  staffSecondary,
  type StaffSession,
} from "./access";

type Section = "overview" | "domains" | "departments" | "faculty";
type Department = { id: string; name: string; slug?: string };
type Campus = { id: string; name: string; departments: Department[] };
type Faculty = {
  id: string;
  display_name: string;
  email: string;
  title: string;
  department: string | null;
  status: string;
  coordinator: boolean;
  delivery: string;
};
type CollegeDomain = { domain: string; verified_at: string };

const ADMIN_SECTIONS: readonly [Section, string][] = [
  ["overview", "Overview"],
  ["domains", "Domains"],
  ["departments", "Departments"],
  ["faculty", "Faculty"],
];

function stateTone(status: string, delivery: string): string {
  const s = status.toLowerCase();
  const d = delivery.toLowerCase();
  if (d === "failed") return "border-danger/35 bg-danger/10 text-danger";
  if (s === "active") return "border-success/35 bg-success/10 text-success";
  if (s === "suspended" || s === "reset pending" || d === "queued") {
    return "border-warning/35 bg-warning/10 text-warning";
  }
  return "border-hairline bg-raised text-muted";
}

function FacultyConsole({
  csrf,
  user,
  section,
  onSelectSection,
}: {
  csrf: string;
  user: NonNullable<StaffSession["user"]>;
  section: Section;
  onSelectSection: (next: Section) => void;
}) {
  const [campuses, setCampuses] = useState<Campus[]>();
  const [campusID, setCampusID] = useState("");
  const [faculty, setFaculty] = useState<Faculty[]>();
  const [domains, setDomains] = useState<CollegeDomain[]>();
  const [query, setQuery] = useState("");
  const [pendingConfirm, setPendingConfirm] = useState<{
    member: Faculty;
    action: "suspend" | "revoke_coordinator";
  } | null>(null);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);

  const campus = campuses?.find((item) => item.id === campusID);

  useEffect(() => {
    let active = true;
    void staffRequest<{ items: Campus[] }>("/admin/faculty/catalog")
      .then((data) => {
        if (!active) return;
        setCampuses(data?.items ?? []);
        setCampusID(data?.items[0]?.id ?? "");
      })
      .catch((problem: Error) => {
        if (active) setError(problem.message);
      });
    return () => {
      active = false;
    };
  }, []);

  useEffect(() => {
    if (!campusID) return;
    let active = true;
    setDomains(undefined);
    void staffRequest<{ items: CollegeDomain[] }>(
      "/admin/domains?college_id=" + encodeURIComponent(campusID),
    )
      .then((data) => {
        if (active) setDomains(data?.items ?? []);
      })
      .catch((problem: Error) => {
        if (active) setError(problem.message);
      });

    void staffRequest<{ items: Faculty[] }>(
      "/admin/faculty?college_id=" + encodeURIComponent(campusID),
    )
      .then((data) => {
        if (active) setFaculty(data?.items ?? []);
      })
      .catch((problem: Error) => {
        if (active) setError(problem.message);
      });

    return () => {
      active = false;
    };
  }, [campusID, revision]);

  async function save(operation: () => Promise<unknown>, message: string) {
    setError("");
    setStatus("");
    setBusy(true);
    try {
      await operation();
      setStatus(message);
      setPendingConfirm(null);
      setRevision((current) => current + 1);
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : "Changes could not be saved.");
    } finally {
      setBusy(false);
    }
  }

  function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const values = Object.fromEntries(new FormData(form));
    void save(async () => {
      await staffRequest("/admin/faculty", "POST", { ...values, college_id: campusID }, csrf);
      form.reset();
    }, "Faculty account created. Setup email queued.");
  }

  function change(member: Faculty, action: string, message: string) {
    void save(
      () => staffRequest("/admin/faculty/" + member.id + "/actions", "POST", { action }, csrf),
      message,
    );
  }

  function addDomain(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const domain = String(new FormData(form).get("domain") ?? "");
    void save(async () => {
      await staffRequest("/admin/domains", "POST", { college_id: campusID, domain }, csrf);
      form.reset();
    }, "College domain added. Students can now verify with addresses from this domain.");
  }

  function addDepartment(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const values = Object.fromEntries(new FormData(form));
    void save(async () => {
      await staffRequest("/admin/departments", "POST", values, csrf);
      const data = await staffRequest<{ items: Campus[] }>("/admin/faculty/catalog");
      if (!data) {
        throw new Error("Department was created, but faculty choices could not be refreshed.");
      }
      setCampuses(data.items);
      form.reset();
    }, "Department created. Faculty options are refreshed.");
  }

  const normalizedQuery = query.trim().toLowerCase();
  const visibleFaculty = (faculty ?? []).filter((member) => {
    if (!normalizedQuery) return true;
    return [member.display_name, member.email, member.title, member.department ?? ""]
      .join(" ")
      .toLowerCase()
      .includes(normalizedQuery);
  });

  const queuedCount = (faculty ?? []).filter((m) => m.delivery === "queued").length;
  const failedCount = (faculty ?? []).filter((m) => m.delivery === "failed").length;
  const coordinatorCount = (faculty ?? []).filter((m) => m.coordinator).length;
  const recentQueue = (faculty ?? []).filter(
    (m) => m.status !== "active" || m.delivery === "failed" || m.delivery === "queued",
  );

  const pageHeading: Record<Section, { title: string; subtitle: string }> = {
    overview: {
      title: "Faculty administration",
      subtitle: `Finish campus setup and inspect recent staff delivery states${
        campus ? ` for ${campus.name}` : ""
      }.`,
    },
    domains: {
      title: "Authorized domains",
      subtitle: `Add and review student verification domains authorized by ${
        campus?.name ?? "this college"
      }.`,
    },
    departments: {
      title: "Campus departments",
      subtitle: `Organize faculty rosters and PBL offerings${
        campus ? ` for ${campus.name}` : ""
      }.`,
    },
    faculty: {
      title: "Faculty registry",
      subtitle: `Invite faculty, manage delivery and account state, and grant PBL coordinator access${
        campus ? ` for ${campus.name}` : ""
      }.`,
    },
  };

  return (
    <div className="grid gap-6">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          {section !== "overview" && (
            <button
              type="button"
              onClick={() => onSelectSection("overview")}
              className="mb-1.5 cursor-pointer border-0 bg-transparent p-0 text-xs font-medium text-link hover:underline"
            >
              ← Back to Overview
            </button>
          )}
          <h1 className="m-0 font-display text-[clamp(1.5rem,2.5vw,2rem)] font-semibold leading-[1.19] tracking-[-0.015em]">
            {pageHeading[section].title}
          </h1>
          <p className="mb-0 mt-1 text-sm leading-[21px] text-muted">
            {pageHeading[section].subtitle}
          </p>
        </div>

        <span className="inline-flex items-center gap-2 rounded-full border border-hairline bg-surface px-3.5 py-1.5 text-xs font-medium text-muted">
          <span
            className={`h-2 w-2 rounded-full ${user.mfa_verified ? "bg-success" : "bg-warning"}`}
            aria-hidden="true"
          />
          <span>{user.mfa_verified ? "MFA verified" : "Email OTP active · MFA optional"}</span>
        </span>
      </div>

      {error && <StaffNotice>{error}</StaffNotice>}
      {status && <StaffStatusBanner>{status}</StaffStatusBanner>}

      {!campuses && !error && (
        <p role="status" className="m-0 text-sm text-muted">
          Loading campuses…
        </p>
      )}
      {campuses?.length === 0 && (
        <p className="m-0 rounded-2xl border border-hairline bg-surface p-5 text-sm text-muted">
          Add an active campus before inviting faculty.
        </p>
      )}

      {campus && (
        <>
          {(campuses?.length ?? 0) > 1 && (
            <label className="grid max-w-sm gap-1.5 text-sm font-semibold">
              Campus
              <select
                className={staffField}
                value={campusID}
                disabled={busy}
                onChange={(event) => {
                  setFaculty(undefined);
                  setPendingConfirm(null);
                  setError("");
                  setStatus("");
                  setCampusID(event.target.value);
                }}
              >
                {campuses?.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.name}
                  </option>
                ))}
              </select>
            </label>
          )}

          {section === "overview" && (
            <>
              <section
                aria-labelledby="setup-heading"
                className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 sm:p-6"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h2 id="setup-heading" className="m-0 font-display text-lg font-semibold">
                    Campus setup
                  </h2>
                  <span className="text-xs font-medium text-muted">
                    Recommended order: domain → departments → faculty
                  </span>
                </div>

                <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
                  <button
                    type="button"
                    onClick={() => onSelectSection("domains")}
                    className="flex min-h-20 cursor-pointer items-start justify-between gap-3 rounded-xl border border-hairline bg-raised p-4 text-left transition-colors hover:border-link"
                  >
                    <div className="min-w-0">
                      <p className="m-0 text-[13px] font-semibold text-on-surface">
                        1. {domains?.length ? "Domain ready" : "Add domain"}
                      </p>
                      <p className="mb-0 mt-1 truncate font-mono text-xs text-muted">
                        {domains?.length
                          ? domains.map((d) => d.domain).join(", ")
                          : "Required before invitations"}
                      </p>
                    </div>
                    <span
                      className={`shrink-0 rounded-full border px-2 py-0.5 text-[11px] font-semibold ${
                        domains?.length
                          ? "border-success/35 bg-success/10 text-success"
                          : "border-warning/35 bg-warning/10 text-warning"
                      }`}
                    >
                      {domains?.length ? `${domains.length} active` : "Configure"}
                    </span>
                  </button>

                  <button
                    type="button"
                    onClick={() => onSelectSection("departments")}
                    className="flex min-h-20 cursor-pointer items-start justify-between gap-3 rounded-xl border border-hairline bg-raised p-4 text-left transition-colors hover:border-link"
                  >
                    <div className="min-w-0">
                      <p className="m-0 text-[13px] font-semibold text-on-surface">
                        2. Departments · {campus.departments.length}
                      </p>
                      <p className="mb-0 mt-1 truncate text-xs text-muted">
                        {campus.departments.length
                          ? campus.departments.map((d) => d.name).join(", ")
                          : "Optional before invites"}
                      </p>
                    </div>
                    <span className="shrink-0 rounded-full border border-hairline bg-surface px-2 py-0.5 text-[11px] font-medium text-muted">
                      {campus.departments.length ? "Configured" : "Optional"}
                    </span>
                  </button>

                  <button
                    type="button"
                    onClick={() => onSelectSection("faculty")}
                    className="flex min-h-20 cursor-pointer items-start justify-between gap-3 rounded-xl border border-hairline bg-raised p-4 text-left transition-colors hover:border-link"
                  >
                    <div className="min-w-0">
                      <p className="m-0 text-[13px] font-semibold text-on-surface">
                        3. Faculty invitations · {faculty?.length ?? 0}
                      </p>
                      <p
                        className={`mb-0 mt-1 text-xs ${
                          failedCount > 0
                            ? "text-danger"
                            : queuedCount > 0
                              ? "text-warning"
                              : "text-muted"
                        }`}
                      >
                        {failedCount > 0 || queuedCount > 0
                          ? `${queuedCount} queued · ${failedCount} failed`
                          : `${coordinatorCount} PBL coordinator${
                              coordinatorCount === 1 ? "" : "s"
                            }`}
                      </p>
                    </div>
                    <span className="shrink-0 rounded-full border border-hairline bg-surface px-2 py-0.5 text-[11px] font-medium text-link">
                      Open registry
                    </span>
                  </button>
                </div>
              </section>

              <section
                aria-labelledby="delivery-queue-heading"
                className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 sm:p-6"
              >
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div>
                    <h2
                      id="delivery-queue-heading"
                      className="m-0 font-display text-lg font-semibold"
                    >
                      Recent staff delivery &amp; setup queue
                    </h2>
                    <p className="mb-0 mt-1 text-xs text-muted">
                      {faculty
                        ? `${faculty.length} total accounts · ${recentQueue.length} pending or needing delivery follow-up`
                        : "Checking recent staff invitations and delivery states…"}
                    </p>
                  </div>
                  <button
                    type="button"
                    className={staffButton}
                    onClick={() => onSelectSection("faculty")}
                  >
                    Manage faculty &amp; invite
                  </button>
                </div>

                {recentQueue.length === 0 ? (
                  <p className="m-0 rounded-xl border border-dashed border-control bg-canvas p-4 text-sm text-muted">
                    {faculty?.length
                      ? "All faculty accounts are active with no pending setup or failed delivery."
                      : domains?.length
                        ? "No faculty invited yet. Open Faculty in the sidebar to send setup invitations."
                        : "Add an authorized email domain in Domains first, then invite faculty."}
                  </p>
                ) : (
                  <ul className="m-0 list-none divide-y divide-hairline rounded-xl border border-hairline bg-canvas p-0">
                    {recentQueue.map((member) => (
                      <li
                        key={member.id}
                        className="flex flex-wrap items-center justify-between gap-3 p-4"
                      >
                        <div className="min-w-0 grid gap-0.5">
                          <span className="text-sm font-semibold text-on-surface">
                            {member.display_name}
                          </span>
                          <span className="break-all font-mono text-xs text-muted">
                            {member.email} · {member.department || "Unassigned"}
                          </span>
                        </div>
                        <div className="flex flex-wrap items-center gap-2">
                          <span
                            className={`inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-semibold capitalize ${stateTone(
                              member.status,
                              member.delivery,
                            )}`}
                          >
                            {member.status}
                          </span>
                          {member.delivery && (
                            <span className="rounded-full border border-hairline bg-surface px-2 py-0.5 text-[11px] font-medium text-muted">
                              Email {member.delivery}
                            </span>
                          )}
                          {member.status === "invited" && (
                            <button
                              type="button"
                              className={
                                member.delivery === "failed" ? staffButton : staffSecondary
                              }
                              disabled={busy}
                              onClick={() =>
                                change(member, "resend_setup", "Setup email queued.")
                              }
                            >
                              Resend setup
                            </button>
                          )}
                          {member.status === "suspended" && (
                            <button
                              type="button"
                              className={staffSecondary}
                              disabled={busy}
                              onClick={() =>
                                change(member, "reactivate", "Faculty access restored.")
                              }
                            >
                              Reactivate access
                            </button>
                          )}
                        </div>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            </>
          )}

          {section === "domains" && (
            <section
              className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 sm:p-6"
              aria-labelledby="domains-title"
            >
              <div>
                <h2 id="domains-title" className="m-0 font-display text-lg font-semibold">
                  College email domains
                </h2>
                <p className="mb-0 mt-1 text-sm text-muted">
                  Adding a domain allows eligible addresses at {campus.name} to request campus
                  verification. It does not automatically verify existing users.
                </p>
              </div>

              {!domains ? (
                <p role="status" className="m-0 text-sm text-muted">
                  Loading authorized domains…
                </p>
              ) : domains.length === 0 ? (
                <p className="m-0 rounded-xl border border-dashed border-control bg-canvas p-4 text-sm text-muted">
                  No college domains are configured yet. Add an authorized domain below to unlock
                  faculty invitations.
                </p>
              ) : (
                <ul className="m-0 grid list-none divide-y divide-hairline rounded-xl border border-hairline bg-canvas p-0">
                  {domains.map((item) => (
                    <li
                      key={item.domain}
                      className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
                    >
                      <div className="min-w-0">
                        <p className="m-0 font-mono text-sm font-medium text-on-surface">
                          {item.domain}
                        </p>
                        {item.verified_at && (
                          <p className="m-0 text-xs text-muted">
                            Authorized · {new Date(item.verified_at).toLocaleDateString()}
                          </p>
                        )}
                      </div>
                      <span className="rounded-full border border-success/35 bg-success/10 px-2.5 py-0.5 text-xs font-semibold text-success">
                        Authorized
                      </span>
                    </li>
                  ))}
                </ul>
              )}

              <form
                className="flex flex-wrap items-end gap-3 border-t border-hairline pt-4"
                onSubmit={addDomain}
              >
                <label className="grid min-w-[220px] flex-1 gap-1.5 text-sm font-medium">
                  Domain
                  <input
                    className={`${staffField} font-mono`}
                    name="domain"
                    type="text"
                    placeholder="college.edu"
                    maxLength={253}
                    required
                  />
                </label>
                <button type="submit" className={staffButton} disabled={busy}>
                  Add domain
                </button>
              </form>
            </section>
          )}

          {section === "departments" && (
            <section
              className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 sm:p-6"
              aria-labelledby="departments-title"
            >
              <div>
                <h2 id="departments-title" className="m-0 font-display text-lg font-semibold">
                  Departments
                </h2>
                <p className="mb-0 mt-1 text-sm text-muted">
                  Organize faculty rosters and PBL offerings at {campus.name}. Department
                  assignment is optional when inviting faculty.
                </p>
              </div>

              {campus.departments.length === 0 ? (
                <p className="m-0 rounded-xl border border-dashed border-control bg-canvas p-4 text-sm text-muted">
                  No departments created yet. You can still invite faculty without assigning a
                  department.
                </p>
              ) : (
                <ul className="m-0 grid list-none divide-y divide-hairline rounded-xl border border-hairline bg-canvas p-0">
                  {campus.departments.map((item) => (
                    <li
                      key={item.id}
                      className="flex flex-wrap items-center justify-between gap-2 px-4 py-3"
                    >
                      <span className="text-sm font-medium text-on-surface">{item.name}</span>
                      {item.slug && (
                        <span className="font-mono text-xs text-muted">slug: {item.slug}</span>
                      )}
                    </li>
                  ))}
                </ul>
              )}

              <form
                className="grid grid-cols-1 items-end gap-3 border-t border-hairline pt-4 md:grid-cols-3"
                onSubmit={addDepartment}
              >
                <label className="grid gap-1.5 text-sm font-medium">
                  Department name
                  <input
                    className={staffField}
                    name="name"
                    minLength={2}
                    maxLength={160}
                    placeholder="Computer Science"
                    required
                  />
                </label>
                <label className="grid gap-1.5 text-sm font-medium">
                  Slug
                  <input
                    className={`${staffField} font-mono`}
                    name="slug"
                    pattern="[a-z0-9]+(-[a-z0-9]+)*"
                    maxLength={160}
                    placeholder="computer-science"
                    required
                  />
                </label>
                <button type="submit" className={staffButton} disabled={busy}>
                  Add department
                </button>
              </form>
            </section>
          )}

          {section === "faculty" &&
            (domains?.length ? (
              <div className="grid gap-6">
                <section
                  className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 sm:p-6"
                  aria-labelledby="faculty-title"
                >
                  <div className="flex flex-wrap items-center justify-between gap-3">
                    <div>
                      <h2 id="faculty-title" className="m-0 font-display text-lg font-semibold">
                        Faculty accounts
                      </h2>
                      <p className="mb-0 mt-1 text-xs text-muted">
                        {(faculty ?? []).length} account
                        {(faculty ?? []).length === 1 ? "" : "s"} on {campus.name} ·{" "}
                        {coordinatorCount} PBL coordinator{coordinatorCount === 1 ? "" : "s"}
                      </p>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <label className="grid">
                        <span className="sr-only">Search faculty</span>
                        <input
                          type="search"
                          value={query}
                          onChange={(e) => setQuery(e.target.value)}
                          placeholder="Search name or email…"
                          className="min-h-10 rounded-lg border border-control bg-canvas px-3 text-sm text-on-surface placeholder:text-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link"
                        />
                      </label>
                      <button
                        type="button"
                        className={staffSecondary}
                        disabled={busy}
                        onClick={() => {
                          setError("");
                          setRevision((current) => current + 1);
                        }}
                      >
                        Refresh accounts
                      </button>
                    </div>
                  </div>

                  {!faculty && !error && (
                    <p role="status" className="m-0 text-sm text-muted">
                      Loading accounts…
                    </p>
                  )}

                  {faculty && faculty.length === 0 && (
                    <p className="m-0 rounded-xl border border-dashed border-control bg-canvas p-4 text-sm text-muted">
                      This campus has no faculty accounts yet. Invite a faculty member below to
                      queue their one-time setup link.
                    </p>
                  )}

                  {faculty && faculty.length > 0 && visibleFaculty.length === 0 && (
                    <p className="m-0 text-sm text-muted">
                      No faculty accounts match “{query}”.
                    </p>
                  )}

                  {visibleFaculty.length > 0 && (
                    <div className="overflow-hidden rounded-xl border border-hairline bg-canvas">
                      <div
                        aria-hidden="true"
                        className="hidden border-b border-hairline bg-surface px-4 py-2.5 text-xs font-semibold text-muted md:grid md:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)_minmax(0,1.2fr)_minmax(0,0.9fr)] md:gap-4"
                      >
                        <span>Name &amp; email</span>
                        <span>Department</span>
                        <span>Delivery &amp; state</span>
                        <span>Role &amp; actions</span>
                      </div>

                      <ul className="m-0 list-none divide-y divide-hairline p-0">
                        {visibleFaculty.map((member) => {
                          const confirmingThis =
                            pendingConfirm?.member.id === member.id ? pendingConfirm.action : null;

                          return (
                            <li
                              key={member.id}
                              className="grid gap-3 p-4 md:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)_minmax(0,1.2fr)_minmax(0,0.9fr)] md:items-center md:gap-4"
                            >
                              <div className="min-w-0 grid gap-0.5">
                                <h3 className="m-0 text-sm font-semibold text-on-surface">
                                  {member.display_name}
                                </h3>
                                <p className="m-0 break-all font-mono text-xs text-muted">
                                  {member.email}
                                </p>
                                {member.title && (
                                  <p className="m-0 text-xs text-muted">{member.title}</p>
                                )}
                              </div>

                              <div className="min-w-0 text-sm text-on-surface">
                                <span className="mr-2 text-xs font-medium text-muted md:hidden">
                                  Department:
                                </span>
                                <span>{member.department || "Unassigned"}</span>
                              </div>

                              <div className="flex flex-wrap items-center gap-1.5">
                                <span
                                  className={`inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-semibold capitalize ${stateTone(
                                    member.status,
                                    member.delivery,
                                  )}`}
                                >
                                  {member.status}
                                </span>
                                {member.delivery && (
                                  <span className="rounded-full border border-hairline bg-surface px-2 py-0.5 text-[11px] font-medium text-muted">
                                    Email {member.delivery}
                                  </span>
                                )}
                                {member.coordinator && (
                                  <span className="rounded-full border border-link/35 bg-raised px-2 py-0.5 text-[11px] font-semibold text-link">
                                    PBL coordinator
                                  </span>
                                )}
                              </div>

                              <div className="flex flex-wrap gap-2">
                                {member.status === "invited" && (
                                  <button
                                    type="button"
                                    className={
                                      member.delivery === "failed" ? staffButton : staffSecondary
                                    }
                                    disabled={busy}
                                    onClick={() =>
                                      change(member, "resend_setup", "Setup email queued.")
                                    }
                                  >
                                    Resend setup
                                  </button>
                                )}
                                {["active", "reset pending"].includes(member.status) && (
                                  <>
                                    <button
                                      type="button"
                                      className={staffSecondary}
                                      disabled={busy}
                                      onClick={() =>
                                        change(
                                          member,
                                          "reset_password",
                                          "Password reset email queued.",
                                        )
                                      }
                                    >
                                      Send password reset
                                    </button>
                                    <button
                                      type="button"
                                      className={staffDanger}
                                      disabled={busy}
                                      onClick={() =>
                                        setPendingConfirm({ member, action: "suspend" })
                                      }
                                    >
                                      Suspend access
                                    </button>
                                  </>
                                )}
                                {member.status === "suspended" && (
                                  <button
                                    type="button"
                                    className={staffSecondary}
                                    disabled={busy}
                                    onClick={() =>
                                      change(member, "reactivate", "Faculty access restored.")
                                    }
                                  >
                                    Reactivate access
                                  </button>
                                )}
                                {(member.coordinator || member.status !== "suspended") && (
                                  <button
                                    type="button"
                                    className={staffSecondary}
                                    disabled={busy}
                                    onClick={() => {
                                      if (member.coordinator) {
                                        setPendingConfirm({
                                          member,
                                          action: "revoke_coordinator",
                                        });
                                      } else {
                                        change(
                                          member,
                                          "grant_coordinator",
                                          "Coordinator access granted.",
                                        );
                                      }
                                    }}
                                  >
                                    {member.coordinator
                                      ? "Revoke PBL coordinator"
                                      : "Grant PBL coordinator"}
                                  </button>
                                )}
                              </div>

                              {confirmingThis && (
                                <div className="rounded-xl border border-danger/35 bg-surface p-3.5 md:col-span-4">
                                  <p className="m-0 text-sm text-on-surface">
                                    {confirmingThis === "suspend"
                                      ? `Suspend ${member.display_name} (${member.email})? They will be unable to sign in until reactivated.`
                                      : `Revoke PBL coordinator access for ${member.display_name} (${member.email})? Existing team reviews remain, but coordinator setup unlocks only for active coordinators.`}
                                  </p>
                                  <div className="mt-2.5 flex flex-wrap gap-2">
                                    <button
                                      type="button"
                                      className={staffDanger}
                                      disabled={busy}
                                      onClick={() =>
                                        change(
                                          member,
                                          confirmingThis,
                                          confirmingThis === "suspend"
                                            ? "Faculty access suspended."
                                            : "Coordinator access revoked.",
                                        )
                                      }
                                    >
                                      {confirmingThis === "suspend"
                                        ? "Confirm suspension"
                                        : "Confirm revoke"}
                                    </button>
                                    <button
                                      type="button"
                                      className={staffSecondary}
                                      disabled={busy}
                                      onClick={() => setPendingConfirm(null)}
                                    >
                                      Cancel
                                    </button>
                                  </div>
                                </div>
                              )}
                            </li>
                          );
                        })}
                      </ul>
                    </div>
                  )}
                </section>

                <section
                  className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 sm:p-6"
                  aria-labelledby="invite-title"
                >
                  <div>
                    <h2 id="invite-title" className="m-0 font-display text-lg font-semibold">
                      Invite faculty
                    </h2>
                    <p className="mb-0 mt-1 text-sm text-muted">
                      Invites are scoped to {campus.name}. Recipients receive a one-time link to set
                      a password.
                    </p>
                  </div>

                  <form
                    key={campus.id}
                    className="grid grid-cols-1 items-end gap-4 md:grid-cols-2 lg:grid-cols-4"
                    onSubmit={create}
                  >
                    <label className="grid gap-1.5 text-sm font-medium">
                      Full name
                      <input
                        className={staffField}
                        name="display_name"
                        maxLength={120}
                        placeholder="Dr. Aisha Patel"
                        required
                      />
                    </label>
                    <label className="grid gap-1.5 text-sm font-medium">
                      Email address
                      <input
                        className={staffField}
                        name="email"
                        type="email"
                        maxLength={254}
                        placeholder="a.patel@college.edu"
                        required
                      />
                    </label>
                    <label className="grid gap-1.5 text-sm font-medium">
                      Academic title
                      <input
                        className={staffField}
                        name="title"
                        minLength={2}
                        maxLength={120}
                        placeholder="Assistant Professor"
                        required
                      />
                    </label>
                    {campus.departments.length > 0 ? (
                      <label className="grid gap-1.5 text-sm font-medium">
                        Department
                        <select className={staffField} name="department_id" defaultValue="">
                          <option value="">No department</option>
                          {campus.departments.map((item) => (
                            <option key={item.id} value={item.id}>
                              {item.name}
                            </option>
                          ))}
                        </select>
                      </label>
                    ) : (
                      <p className="m-0 self-center text-xs text-muted">
                        Department assignment is optional (none created yet).
                      </p>
                    )}

                    <div className="flex flex-wrap items-center justify-between gap-3 pt-1 md:col-span-2 lg:col-span-4">
                      <span className="text-xs text-muted">
                        Note: Queue acceptance records delivery state asynchronously.
                      </span>
                      <button type="submit" className={staffButton} disabled={busy}>
                        Send setup email
                      </button>
                    </div>
                  </form>
                </section>
              </div>
            ) : (
              <section className="grid gap-3 rounded-2xl border border-hairline bg-surface p-5 sm:p-6">
                <p className="m-0 text-sm text-muted">
                  Add at least one college email domain to finish administrator setup. Faculty
                  management unlocks after a domain is configured.
                </p>
                <button
                  type="button"
                  className={staffSecondary}
                  onClick={() => onSelectSection("domains")}
                >
                  Go to Domains
                </button>
              </section>
            ))}
        </>
      )}
    </div>
  );
}

export function PlatformAdminConsole() {
  const [section, setSection] = useState<Section>("overview");

  useEffect(() => {
    const param = new URLSearchParams(window.location.search).get("section");
    if (param === "domains" || param === "departments" || param === "faculty") {
      setSection(param);
    }
  }, []);

  function selectSection(next: Section) {
    setSection(next);
    const url = next === "overview" ? "/admin" : `/admin?section=${next}`;
    window.history.replaceState(null, "", url);
  }

  return (
    <StaffGate
      kind="admin"
      navItems={() => [
        ...ADMIN_SECTIONS.map(([id, label]) => ({
          id,
          label,
          active: section === id,
          onClick: () => selectSection(id),
        })),
        { id: "security", label: "Security", href: "/admin/settings", active: false },
      ]}
    >
      {(csrf, user) => (
        <FacultyConsole
          csrf={csrf}
          user={user}
          section={section}
          onSelectSection={selectSection}
        />
      )}
    </StaffGate>
  );
}
