"use client";

import { useEffect, useState, type FormEvent } from "react";
import { StaffGate, StaffNotice, StaffSignOut, staffButton, staffField, staffRequest, staffSecondary } from "./access";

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

function FacultyConsole({ csrf }: { csrf: string }) {
  const [campuses, setCampuses] = useState<Campus[]>();
  const [campusID, setCampusID] = useState("");
  const [faculty, setFaculty] = useState<Faculty[]>();
  const [domains, setDomains] = useState<CollegeDomain[]>();
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);
  const campus = campuses?.find((item) => item.id === campusID);

  useEffect(() => {
    let active = true;
    void staffRequest<{ items: Campus[] }>("/admin/faculty/catalog").then((data) => {
      if (!active) return;
      setCampuses(data?.items ?? []);
      setCampusID(data?.items[0]?.id ?? "");
    }).catch((problem: Error) => { if (active) setError(problem.message); });
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (!campusID) return;
    let active = true;
    setDomains(undefined);
    void staffRequest<{ items: CollegeDomain[] }>("/admin/domains?college_id=" + encodeURIComponent(campusID)).then((data) => {
      if (active) setDomains(data?.items ?? []);
    }).catch((problem: Error) => { if (active) setError(problem.message); });
    void staffRequest<{ items: Faculty[] }>("/admin/faculty?college_id=" + encodeURIComponent(campusID)).then((data) => {
      if (active) setFaculty(data?.items ?? []);
    }).catch((problem: Error) => { if (active) setError(problem.message); });
    return () => { active = false; };
  }, [campusID, revision]);

  async function save(operation: () => Promise<unknown>, message: string) {
    setError("");
    setStatus("");
    setBusy(true);
    try {
      await operation();
      setStatus(message);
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
    void save(() => staffRequest("/admin/faculty/" + member.id + "/actions", "POST", { action }, csrf), message);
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
      if (!data) throw new Error("Department was created, but faculty choices could not be refreshed.");
      setCampuses(data.items);
    }, "Department created. Faculty options are refreshed.");
  }

  return <main className="mx-auto grid w-full max-w-6xl gap-6 px-4 py-8 sm:px-8">
    <header className="flex flex-wrap items-start justify-between gap-3 border-b border-hairline pb-5">
      <div><h1 className="m-0 font-display text-3xl font-semibold">Faculty administration</h1>
        <p className="mb-0 mt-2 text-sm text-muted">Invite faculty and manage PBL coordinator access.</p></div>
      <StaffSignOut kind="admin" csrf={csrf} />
    </header>
    {error && <StaffNotice>{error}</StaffNotice>}
    {status && <p role="status" className="m-0 text-sm text-success">{status}</p>}
    {!campuses && !error && <p role="status" className="m-0 text-sm text-muted">Loading campuses…</p>}
    {campuses?.length === 0 && <p className="m-0 text-sm text-muted">Add an active campus before inviting faculty.</p>}
    {campus && <>
      <label className="grid max-w-sm gap-1 text-sm font-semibold">Campus
        <select className={staffField} value={campusID} disabled={busy} onChange={(event) => {
          setFaculty(undefined);
          setError("");
          setStatus("");
          setCampusID(event.target.value);
        }}>
          {campuses?.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
        </select>
      </label>
      <section className="grid gap-4 rounded-xl border border-hairline bg-surface p-5" aria-labelledby="domains-title">
        <div><h2 id="domains-title" className="m-0 font-display text-xl font-semibold">College email domains</h2>
          <p className="mb-0 mt-1 text-sm text-muted">Students can request campus verification only from domains listed here. Add domains authorized by your institution.</p></div>
        <ul className="m-0 flex flex-wrap gap-2 list-none p-0">{domains?.map((item) => <li key={item.domain} className="rounded-full border border-hairline bg-raised px-3 py-1 text-sm">{item.domain}</li>)}</ul>
        <form className="flex flex-wrap items-end gap-3" onSubmit={addDomain}>
          <label className="grid min-w-56 gap-1 text-sm font-medium">Domain<input className={staffField} name="domain" type="text" placeholder="college.edu" maxLength={253} required /></label>
          <button className={staffButton} disabled={busy}>Add domain</button>
        </form>
      </section>
      <section className="grid gap-4 rounded-xl border border-hairline bg-surface p-5" aria-labelledby="departments-title">
        <div><h2 id="departments-title" className="m-0 font-display text-xl font-semibold">Departments</h2>
          <p className="mb-0 mt-1 text-sm text-muted">Add a department for faculty accounts at {campus.name}.</p></div>
        <ul className="m-0 flex flex-wrap gap-2 list-none p-0">{campus.departments.map((item) => <li key={item.id} className="rounded-full border border-hairline bg-raised px-3 py-1 text-sm">{item.name}</li>)}</ul>
        <form className="flex flex-wrap items-end gap-3" onSubmit={addDepartment}>
          <label className="grid min-w-56 gap-1 text-sm font-medium">Department name<input className={staffField} name="name" minLength={2} maxLength={160} required /></label>
          <label className="grid min-w-48 gap-1 text-sm font-medium">Slug<input className={staffField} name="slug" pattern="[a-z0-9]+(-[a-z0-9]+)*" maxLength={160} required /></label>
          <button className={staffButton} disabled={busy}>Add department</button>
        </form>
      </section>
      {domains?.length ? <div className="grid items-start gap-6 lg:grid-cols-[minmax(16rem,1fr)_minmax(0,2fr)]">
        <section className="grid gap-4 rounded-xl border border-hairline bg-surface p-5" aria-labelledby="invite-title">
          <h2 id="invite-title" className="m-0 font-display text-xl font-semibold">Invite faculty</h2>
          <form key={campus.id} className="grid gap-3" onSubmit={create}>
            <label className="grid gap-1 text-sm font-medium">Full name<input className={staffField} name="display_name" maxLength={120} required /></label>
            <label className="grid gap-1 text-sm font-medium">Email address<input className={staffField} name="email" type="email" maxLength={254} required /></label>
            <label className="grid gap-1 text-sm font-medium">Academic title<input className={staffField} name="title" minLength={2} maxLength={120} required /></label>
            <label className="grid gap-1 text-sm font-medium">Department
              <select className={staffField} name="department_id" defaultValue="">
                <option value="">No department</option>
                {campus.departments.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
              </select>
            </label>
            <button className={staffButton} disabled={busy}>Send setup email</button>
          </form>
        </section>
        <section className="grid gap-4" aria-labelledby="faculty-title">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 id="faculty-title" className="m-0 font-display text-xl font-semibold">Faculty accounts</h2>
            <button className={staffSecondary} disabled={busy} onClick={() => { setError(""); setRevision((current) => current + 1); }}>Refresh accounts</button>
          </div>
          {!faculty && !error && <p role="status" className="m-0 text-sm text-muted">Loading accounts…</p>}
          {faculty?.length === 0 && <p className="m-0 text-sm text-muted">This campus has no faculty accounts yet.</p>}
          <ul className="m-0 list-none divide-y divide-hairline rounded-xl border-hairline bg-surface p-0 empty:hidden not-empty:border">
            {faculty?.map((member) => <li key={member.id} className="grid gap-3 p-4 sm:p-5">
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div className="grid min-w-0 gap-0.5">
                  <h3 className="m-0 text-base font-semibold">{member.display_name}</h3>
                  <p className="m-0 break-all text-sm text-muted">{member.email}</p>
                  <p className="m-0 text-sm text-muted">{[member.title, member.department].filter(Boolean).join(" · ")}</p>
                </div>
                <div className="grid gap-1 text-sm">
                  <span className="font-medium capitalize">{member.status}</span>
                  {member.delivery && <span className="text-muted">Email {member.delivery}</span>}
                  {member.coordinator && <span className="text-link">PBL coordinator</span>}
                </div>
              </div>
              <div className="flex flex-wrap gap-2">
                {member.status === "invited" && <button className={staffSecondary} disabled={busy} onClick={() => change(member, "resend_setup", "Setup email queued.")}>Resend setup</button>}
                {["active", "reset pending"].includes(member.status) && <>
                  <button className={staffSecondary} disabled={busy} onClick={() => change(member, "reset_password", "Password reset email queued.")}>Send password reset</button>
                  <button className={staffSecondary} disabled={busy} onClick={() => change(member, "suspend", "Faculty access suspended.")}>Suspend access</button>
                </>}
                {member.status === "suspended" && <button className={staffSecondary} disabled={busy} onClick={() => change(member, "reactivate", "Faculty access restored.")}>Reactivate access</button>}
                {(member.coordinator || member.status !== "suspended") && <button className={staffSecondary} disabled={busy}
                  onClick={() => change(member, member.coordinator ? "revoke_coordinator" : "grant_coordinator", member.coordinator ? "Coordinator access revoked." : "Coordinator access granted.")}>
                  {member.coordinator ? "Revoke PBL coordinator" : "Grant PBL coordinator"}
                </button>}
              </div>
            </li>)}
          </ul>
        </section>
      </div> : <p className="m-0 rounded-lg border border-hairline p-4 text-sm text-muted">Add at least one college email domain to finish administrator setup. Faculty management unlocks after a domain is configured.</p>}
    </>}
  </main>;
}

export function PlatformAdminConsole() {
  return <StaffGate kind="admin">{(csrf) => <FacultyConsole csrf={csrf} />}</StaffGate>;
}
