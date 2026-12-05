"use client";

import { useEffect, useState } from "react";
import { fetchSession, readApiEnvelope } from "@/lib/http";

type Choice = { id: string; label: string };
type Catalog = { courses: Choice[]; terms: Choice[] };
type Member = { name: string; roll_number: string; section: string };
type Registration = {
  team_id: string; title: string; confirmed: boolean; submitted_at: string;
  course_code: string; course: string; term: string; eligible_course_of_study: string;
  eligible_academic_year: number; eligible_semester: number | null; members: Member[];
};
type Page = { items: Registration[]; total: number; limit: number; offset: number };

const field = "min-h-10 min-w-0 w-full rounded-lg border border-control bg-canvas px-3 py-2 text-sm text-on-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link";
const button = "inline-flex min-h-10 cursor-pointer items-center justify-center rounded-lg border border-control bg-surface px-3.5 py-2 text-[13px] font-medium text-on-surface hover:bg-raised disabled:cursor-not-allowed disabled:opacity-55";
const primary = "inline-flex min-h-10 cursor-pointer items-center justify-center rounded-lg border border-primary bg-primary px-3.5 py-2 text-[13px] font-semibold text-on-primary hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-55";

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, { ...init, cache: "no-store" });
  if (res.status === 204) return undefined as T;
  const result = await readApiEnvelope<T>(res, "This PBL request could not be completed.");
  if (!res.ok || !result.data || result.error) throw new Error(result.error?.message ?? "This PBL request could not be completed.");
  return result.data;
}

function Select({ label, name, items }: { label: string; name: string; items: Choice[] }) {
  return <label className="grid min-w-0 gap-1.5 text-[13px] font-medium text-on-surface">{label}<select name={name} className={field} defaultValue=""><option value="">All</option>{items.map((item) => <option key={item.id} value={item.id}>{item.label}</option>)}</select></label>;
}

export function PBLRegistrations() {
  const [catalog, setCatalog] = useState<Catalog>();
  const [page, setPage] = useState<Page>();
  const [csrf, setCSRF] = useState("");
  const [query, setQuery] = useState("");
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const [loading, setLoading] = useState(true);
  const [confirming, setConfirming] = useState("");

  async function load(params = new URLSearchParams(query)) {
    setLoading(true); setError("");
    try { setPage(await request<Page>(`/api/v1/academic/pbl/registrations?${params}`)); }
    catch (reason) { setError(reason instanceof Error ? reason.message : "Could not load registrations."); }
    finally { setLoading(false); }
  }

  useEffect(() => {
    void Promise.all([
      fetchSession().then(async (res) => { const value = await readApiEnvelope<{ csrf_token?: string }>(res, "Sign in to continue."); setCSRF(value.data?.csrf_token ?? ""); }),
      request<Catalog>("/api/v1/academic/pbl/setup").then(setCatalog),
    ]).then(() => load(new URLSearchParams())).catch((reason: unknown) => { setError(reason instanceof Error ? reason.message : "Could not load registrations."); setLoading(false); });
  }, []);

  async function confirm(id: string) {
    setConfirming(id); setError(""); setStatus("");
    try {
      await request(`/api/v1/academic/pbl/teams/${id}/confirm`, { method: "PUT", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf }, body: "{}" });
      setStatus("Registration confirmed."); await load();
    } catch (reason) { setError(reason instanceof Error ? reason.message : "Could not confirm registration."); }
    finally { setConfirming(""); }
  }

  const pageButtons = page && <div className="flex gap-2">
    {page.offset > 0 && <button className={button} onClick={() => { const p = new URLSearchParams(query); p.set("offset", String(Math.max(0, page.offset - page.limit))); void load(p); }}>Previous page</button>}
    {page.total > page.offset + page.limit && <button className={button} onClick={() => { const p = new URLSearchParams(query); p.set("offset", String(page.offset + page.limit)); void load(p); }}>Next page</button>}
  </div>;

  return <main id="main-content" className="mx-auto grid w-full max-w-6xl gap-5 px-4 py-6 sm:px-6">
    <header className="flex flex-wrap items-end justify-between gap-4"><div><h1 className="m-0 font-display text-[clamp(1.5rem,2.5vw,2rem)] font-semibold leading-tight">PBL registrations</h1><p className="mb-0 mt-1 max-w-3xl text-sm leading-[21px] text-muted">Review submitted team details, confirm registrations, and search by student name or roll number.</p></div><button className={button} onClick={() => void load()} disabled={loading}>Refresh</button></header>
    {error && <p role="alert" className="m-0 rounded-xl border border-danger/40 bg-danger/10 px-4 py-3 text-sm text-danger">{error}</p>}
    {status && <p role="status" className="m-0 rounded-xl border border-success/40 bg-success/10 px-4 py-3 text-sm text-success">{status}</p>}
    {catalog && <form className="grid gap-3 rounded-2xl border border-hairline bg-surface p-4 sm:grid-cols-2 lg:grid-cols-5" onSubmit={(event) => {
      event.preventDefault(); const params = new URLSearchParams();
      for (const [key, value] of new FormData(event.currentTarget).entries()) if (String(value).trim()) params.set(key, String(value).trim());
      setQuery(params.toString()); void load(params);
    }}>
      <Select label="PBL subject" name="course_id" items={catalog.courses}/><Select label="Term" name="term_id" items={catalog.terms}/>
      <Select label="Year" name="year" items={Array.from({length:12},(_,i)=>({id:String(i+1),label:String(i+1)}))}/><Select label="Semester" name="semester" items={Array.from({length:24},(_,i)=>({id:String(i+1),label:String(i+1)}))}/>
      <label className="grid min-w-0 gap-1.5 text-[13px] font-medium text-on-surface">Search name or roll number<input name="q" maxLength={100} className={field} placeholder="e.g. 2318538"/></label><button className={primary} disabled={loading}>Apply filters</button>
    </form>}
    {page && <p className="m-0 text-sm text-muted">{page.total} registration{page.total === 1 ? "" : "s"}</p>}
    <div className="grid gap-4">{page?.items.map((item) => <section key={item.team_id} className="grid min-w-0 gap-3.5 rounded-2xl border border-hairline bg-surface p-5 sm:p-6">
      <div><h2 className="m-0 font-display text-lg font-semibold">{item.title}</h2><p className="mb-0 mt-1 text-xs leading-5 text-muted">{item.course_code} · {item.course} · {item.eligible_course_of_study} year {item.eligible_academic_year}{item.eligible_semester ? ` semester ${item.eligible_semester}` : ""} · {item.term}</p></div>
      <div className="flex flex-wrap items-center gap-2"><span className="rounded-full border border-hairline bg-raised px-2.5 py-0.5 text-xs font-semibold">{item.confirmed ? "Confirmed" : "Pending"}</span><span className="text-xs text-muted">Submitted {new Date(item.submitted_at).toLocaleString()}</span></div>
      <div className="overflow-x-auto rounded-xl border border-hairline"><table className="w-full min-w-[480px] border-collapse text-left text-sm"><thead className="bg-raised text-xs text-muted"><tr><th className="px-3 py-2">Student</th><th className="px-3 py-2">Roll number</th><th className="px-3 py-2">Section</th></tr></thead><tbody>{item.members.map((m) => <tr key={m.roll_number} className="border-t border-hairline"><td className="px-3 py-2.5 font-medium">{m.name}</td><td className="px-3 py-2.5 font-mono text-xs">{m.roll_number}</td><td className="px-3 py-2.5">{m.section}</td></tr>)}</tbody></table></div>
      {!item.confirmed && <button className={primary} onClick={() => void confirm(item.team_id)} disabled={!csrf || confirming === item.team_id}>{confirming === item.team_id ? "Confirming…" : "Confirm registration"}</button>}
    </section>)}</div>
    {!loading && page?.items.length === 0 && <p className="m-0 rounded-xl border border-hairline bg-surface p-4 text-sm text-muted">No registrations match these filters.</p>}{pageButtons}
  </main>;
}
