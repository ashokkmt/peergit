"use client";

import Link from "next/link";
import { FormEvent, useCallback, useEffect, useState } from "react";
import { readApiEnvelope } from "@/lib/http";

type Item = Record<string, string | number | boolean | undefined>;
type Data = { items?: Item[]; suppression_threshold?: number };
type TabKey = "all" | "reports" | "moderation" | "incidents" | "privacy";

type AuditEvent = {
  action?: string;
  state?: string;
  reason?: string;
  actor?: string;
  created_at?: string;
};

const TABS: readonly [TabKey, string][] = [
  ["all", "All queues"],
  ["reports", "Reports & exports"],
  ["moderation", "Moderation & appeals"],
  ["incidents", "Incidents"],
  ["privacy", "Privacy & support"],
];

const BADGE_TONES: Record<string, string> = {
  open: "border-warning/35 bg-warning/10 text-warning",
  pending: "border-warning/35 bg-warning/10 text-warning",
  moderate: "border-warning/35 bg-warning/10 text-warning",
  processing: "border-warning/35 bg-warning/10 text-warning",
  mitigating: "border-warning/35 bg-warning/10 text-warning",
  high: "border-danger/35 bg-danger/10 text-danger",
  critical: "border-danger/35 bg-danger/10 text-danger",
  rejected: "border-danger/35 bg-danger/10 text-danger",
  denied: "border-danger/35 bg-danger/10 text-danger",
  reversed: "border-danger/35 bg-danger/10 text-danger",
  approved: "border-success/35 bg-success/10 text-success",
  active: "border-success/35 bg-success/10 text-success",
  completed: "border-success/35 bg-success/10 text-success",
  resolved: "border-success/35 bg-success/10 text-success",
  upheld: "border-success/35 bg-success/10 text-success",
};

const btnSecondary =
  "inline-flex min-h-9 cursor-pointer items-center justify-center rounded-lg border border-control bg-surface px-3 py-1.5 text-[13px] font-medium text-on-surface hover:bg-raised disabled:cursor-not-allowed disabled:opacity-60";
const btnPrimary =
  "inline-flex min-h-9 cursor-pointer items-center justify-center rounded-lg bg-primary px-3 py-1.5 text-[13px] font-semibold text-on-primary hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60";
const btnDanger =
  "inline-flex min-h-9 cursor-pointer items-center justify-center rounded-lg border border-danger/40 bg-surface px-3 py-1.5 text-[13px] font-medium text-danger hover:bg-raised disabled:cursor-not-allowed disabled:opacity-60";
const inputClass =
  "min-h-10 w-full rounded-lg border border-control bg-canvas px-3 text-sm text-on-surface";

function rows(value: unknown): Item[] {
  if (!value || typeof value !== "object" || !("items" in value)) return [];
  const items = (value as Data).items;
  return Array.isArray(items) ? items : [];
}

function str(item: Item, key: string): string {
  return typeof item[key] === "string" ? (item[key] as string) : "";
}

function formatTime(raw: string): string {
  if (!raw) return "";
  const parsed = new Date(raw);
  return Number.isNaN(parsed.getTime()) ? raw : parsed.toLocaleString();
}

function StatusBadge({ value }: { value: string }) {
  if (!value) return null;
  const tone = BADGE_TONES[value] ?? "border-hairline bg-raised text-muted";
  return (
    <span
      className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-semibold capitalize ${tone}`}
    >
      {value.replaceAll("_", " ")}
    </span>
  );
}

export function GovernancePage() {
  const [csrf, setCsrf] = useState("");
  const [tab, setTab] = useState<TabKey>("all");
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);

  const [summary, setSummary] = useState<Item[]>([]);
  const [cases, setCases] = useState<Item[]>([]);
  const [appeals, setAppeals] = useState<Item[]>([]);
  const [incidents, setIncidents] = useState<Item[]>([]);
  const [exportGrants, setExportGrants] = useState<Item[]>([]);
  const [deletionRequests, setDeletionRequests] = useState<Item[]>([]);
  const [supportGrants, setSupportGrants] = useState<Item[]>([]);

  const [caseEvents, setCaseEvents] = useState<Record<string, AuditEvent[]>>({});
  const [incidentEvents, setIncidentEvents] = useState<Record<string, AuditEvent[]>>({});
  const [supportResources, setSupportResources] = useState<
    Record<string, Record<string, string>>
  >({});

  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const sessionResponse = await fetch("/api/v1/session", { cache: "no-store" });
      const session = await readApiEnvelope<{ csrf_token?: string }>(
        sessionResponse,
        "Could not load session",
      );
      if (!sessionResponse.ok) {
        throw new Error(session.error?.message ?? "Sign in to view governance tools.");
      }
      setCsrf(session.data?.csrf_token ?? "");

      const [
        summaryResponse,
        caseResponse,
        appealResponse,
        incidentResponse,
        exportResponse,
        deletionResponse,
        supportResponse,
      ] = await Promise.all([
        fetch("/api/v1/campus/reports/summary", { cache: "no-store" }),
        fetch("/api/v1/admin/governance/cases", { cache: "no-store" }),
        fetch("/api/v1/admin/governance/appeals", { cache: "no-store" }),
        fetch("/api/v1/admin/governance/incidents", { cache: "no-store" }),
        fetch("/api/v1/campus/reports/export-grants", { cache: "no-store" }),
        fetch("/api/v1/admin/governance/privacy-requests", { cache: "no-store" }),
        fetch("/api/v1/admin/governance/support-grants", { cache: "no-store" }),
      ]);

      const [
        summaryData,
        caseData,
        appealData,
        incidentData,
        exportData,
        deletionData,
        supportData,
      ] = await Promise.all([
        readApiEnvelope<Data>(summaryResponse, "Could not load campus reports"),
        readApiEnvelope<Data>(caseResponse, "Could not load moderation cases"),
        readApiEnvelope<Data>(appealResponse, "Could not load appeals"),
        readApiEnvelope<Data>(incidentResponse, "Could not load incidents"),
        readApiEnvelope<Data>(exportResponse, "Could not load export requests"),
        readApiEnvelope<Data>(deletionResponse, "Could not load deletion requests"),
        readApiEnvelope<Data>(supportResponse, "Could not load support requests"),
      ]);

      if (!caseResponse.ok && caseResponse.status !== 403) {
        throw new Error(caseData.error?.message ?? "Could not load moderation cases");
      }
      if (!appealResponse.ok && appealResponse.status !== 403) {
        throw new Error(appealData.error?.message ?? "Could not load appeals");
      }
      if (!incidentResponse.ok && incidentResponse.status !== 403) {
        throw new Error(incidentData.error?.message ?? "Could not load incidents");
      }

      setSummary(rows(summaryData.data));
      setCases(rows(caseData.data));
      setAppeals(rows(appealData.data));
      setIncidents(rows(incidentData.data));
      setExportGrants(rows(exportData.data));
      setDeletionRequests(rows(deletionData.data));
      setSupportGrants(rows(supportData.data));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Governance data is unavailable.");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function mutate(path: string, method: string, body: unknown) {
    if (busy) return undefined;
    setBusy(true);
    setNotice("");
    setError("");
    try {
      const response = await fetch(`/api/v1${path}`, {
        method,
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
        body: JSON.stringify(body),
      });
      const result = await readApiEnvelope<{ id?: string }>(
        response,
        "Governance action failed",
      );
      if (!response.ok) {
        throw new Error(result.error?.message ?? "Governance action failed");
      }
      setNotice("Saved. The action was added to the audit history.");
      await load();
      return result.data;
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Governance action failed.");
      return undefined;
    } finally {
      setBusy(false);
    }
  }

  async function toggleCaseHistory(id: string) {
    if (caseEvents[id]) {
      setCaseEvents((prev) => {
        const next = { ...prev };
        delete next[id];
        return next;
      });
      return;
    }
    try {
      const response = await fetch(`/api/v1/governance/cases/${id}/events`, {
        cache: "no-store",
      });
      const data = await readApiEnvelope<{ items?: AuditEvent[] }>(
        response,
        "Could not load case history",
      );
      if (!response.ok) {
        throw new Error(data.error?.message ?? "Could not load case history");
      }
      setCaseEvents((prev) => ({ ...prev, [id]: data.data?.items ?? [] }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not load case history.");
    }
  }

  async function toggleIncidentHistory(id: string) {
    if (incidentEvents[id]) {
      setIncidentEvents((prev) => {
        const next = { ...prev };
        delete next[id];
        return next;
      });
      return;
    }
    try {
      const response = await fetch(`/api/v1/admin/governance/incidents/${id}/events`, {
        cache: "no-store",
      });
      const data = await readApiEnvelope<{ items?: AuditEvent[] }>(
        response,
        "Could not load incident timeline",
      );
      if (!response.ok) {
        throw new Error(data.error?.message ?? "Could not load incident timeline");
      }
      setIncidentEvents((prev) => ({ ...prev, [id]: data.data?.items ?? [] }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not load incident timeline.");
    }
  }

  async function inspectSupportResource(id: string) {
    if (supportResources[id]) {
      setSupportResources((prev) => {
        const next = { ...prev };
        delete next[id];
        return next;
      });
      return;
    }
    try {
      const response = await fetch(`/api/v1/admin/governance/support-grants/${id}/resource`, {
        cache: "no-store",
      });
      const data = await readApiEnvelope<Record<string, string>>(
        response,
        "Could not load granted resource",
      );
      if (!response.ok) {
        throw new Error(data.error?.message ?? "Could not load granted resource");
      }
      setSupportResources((prev) => ({ ...prev, [id]: data.data ?? {} }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not inspect support resource.");
    }
  }

  async function createIncident(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const element = event.currentTarget;
    const form = new FormData(element);
    const created = await mutate("/admin/governance/incidents", "POST", {
      title: form.get("title"),
      summary: form.get("summary"),
      severity: form.get("severity"),
      reason: form.get("reason"),
    });
    if (created) element.reset();
  }

  async function updateIncident(event: FormEvent<HTMLFormElement>, id: string) {
    event.preventDefault();
    const element = event.currentTarget;
    const form = new FormData(element);
    const updated = await mutate(`/admin/governance/incidents/${id}`, "PATCH", {
      state: form.get("state"),
      reason: form.get("reason"),
    });
    if (updated) {
      element.reset();
      if (incidentEvents[id]) {
        setIncidentEvents((prev) => {
          const next = { ...prev };
          delete next[id];
          return next;
        });
      }
    }
  }

  async function requestSupport(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const element = event.currentTarget;
    const form = new FormData(element);
    const result = await mutate("/admin/governance/support-grants", "POST", {
      resource_type: form.get("resource_type"),
      resource_id: form.get("resource_id"),
      reason: form.get("reason"),
    });
    if (result) element.reset();
  }

  const reportableCohorts = summary.filter((item) => !item.suppressed).length;
  const suppressedCohorts = summary.filter((item) => Boolean(item.suppressed)).length;
  const openCasesCount = cases.filter((item) =>
    ["open", "reviewing"].includes(str(item, "state")),
  ).length;
  const pendingAppealsCount = appeals.filter((item) => str(item, "state") === "pending").length;
  const activeIncidentsCount = incidents.filter(
    (item) => str(item, "state") !== "resolved",
  ).length;
  const pendingPrivacyAndAccess =
    deletionRequests.filter((item) => str(item, "state") !== "completed").length +
    supportGrants.filter((item) => ["pending", "active"].includes(str(item, "state"))).length +
    exportGrants.filter((item) => str(item, "state") === "pending").length;

  const showSection = (key: Exclude<TabKey, "all">) => tab === "all" || tab === key;

  return (
    <>
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          <div className="mb-1.5 flex flex-wrap items-center gap-1.5 text-xs font-medium text-muted">
            <Link className="text-link no-underline hover:underline" href="/campus/overview">
              Campus overview
            </Link>
            <span aria-hidden="true">/</span>
            <span>Governance &amp; reports</span>
          </div>
          <h1 className="m-0 font-display text-[clamp(1.5rem,2.5vw,2rem)] font-semibold leading-[1.19] tracking-[-0.015em]">
            Campus reports and safety
          </h1>
          <p className="mb-0 mt-1 max-w-3xl text-sm leading-[21px] text-muted">
            Review reports within your campus role, keep a reasoned case history, and inspect only
            aggregate cohort data. Small groups under five are suppressed.
          </p>
        </div>
        <button
          type="button"
          disabled={loading}
          onClick={() => void load()}
          className={btnSecondary}
        >
          {loading ? "Refreshing…" : "Refresh"}
        </button>
      </div>

      <section
        aria-label="Governance summary"
        className="grid grid-cols-1 gap-4 sm:grid-cols-2 min-[900px]:grid-cols-4"
      >
        <article className="min-w-0 rounded-2xl border border-hairline bg-surface p-5">
          <div className="text-[13px] font-medium text-muted">Reportable cohorts</div>
          <div className="mt-2 text-2xl font-bold tracking-[-0.02em] text-on-surface">
            {reportableCohorts}
          </div>
          <div className="mt-1 text-xs text-muted">
            {suppressedCohorts} suppressed (&lt;5 students)
          </div>
        </article>
        <article className="min-w-0 rounded-2xl border border-hairline bg-surface p-5">
          <div className="text-[13px] font-medium text-muted">Moderation &amp; appeals</div>
          <div
            className={`mt-2 text-2xl font-bold tracking-[-0.02em] ${
              openCasesCount + pendingAppealsCount > 0 ? "text-warning" : "text-on-surface"
            }`}
          >
            {openCasesCount + pendingAppealsCount}
          </div>
          <div className="mt-1 text-xs text-muted">
            {openCasesCount} cases · {pendingAppealsCount} appeals
          </div>
        </article>
        <article className="min-w-0 rounded-2xl border border-hairline bg-surface p-5">
          <div className="text-[13px] font-medium text-muted">Active incidents</div>
          <div
            className={`mt-2 text-2xl font-bold tracking-[-0.02em] ${
              activeIncidentsCount > 0 ? "text-danger" : "text-success"
            }`}
          >
            {activeIncidentsCount}
          </div>
          <div className="mt-1 text-xs text-muted">
            {incidents.length} total recorded
          </div>
        </article>
        <article className="min-w-0 rounded-2xl border border-hairline bg-surface p-5">
          <div className="text-[13px] font-medium text-muted">Privacy &amp; access queue</div>
          <div className="mt-2 text-2xl font-bold tracking-[-0.02em] text-on-surface">
            {pendingPrivacyAndAccess}
          </div>
          <div className="mt-1 text-xs text-muted">
            Deletions, exports &amp; support grants
          </div>
        </article>
      </section>

      <nav aria-label="Governance sections" className="flex flex-wrap gap-2">
        {TABS.map(([key, label]) => {
          const active = tab === key;
          return (
            <button
              key={key}
              type="button"
              onClick={() => setTab(key)}
              aria-pressed={active}
              className={`inline-flex min-h-9 cursor-pointer items-center rounded-lg border px-3 py-1.5 text-[13px] font-medium transition-colors ${
                active
                  ? "border-primary bg-primary text-on-primary"
                  : "border-hairline bg-surface text-muted hover:bg-raised hover:text-on-surface"
              }`}
            >
              {label}
            </button>
          );
        })}
      </nav>

      {error && (
        <div
          role="alert"
          className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-danger/35 bg-danger/10 p-3 text-sm text-danger"
        >
          <span>{error}</span>
          <button
            type="button"
            onClick={() => void load()}
            className="inline-flex min-h-8 cursor-pointer items-center rounded-lg border border-danger/40 bg-surface px-3 text-xs font-medium text-danger hover:bg-raised"
          >
            Retry
          </button>
        </div>
      )}

      {notice && (
        <p
          role="status"
          className="m-0 rounded-xl border border-success/35 bg-success/10 p-3 text-sm text-success"
        >
          {notice}
        </p>
      )}

      {showSection("reports") && (
        <>
          <section className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 md:p-6">
            <div>
              <h2 className="m-0 text-lg font-semibold">Cohort summary</h2>
              <p className="mb-0 mt-1 text-sm text-muted">
                Suppression threshold: five active students. No individual activity ranking is
                produced.
              </p>
            </div>

            {loading ? (
              <p className="m-0 text-sm text-muted">Loading cohort summary…</p>
            ) : summary.length === 0 ? (
              <p className="m-0 text-sm text-muted">No reportable cohort data is available.</p>
            ) : (
              <div className="overflow-x-auto rounded-xl border border-hairline">
                <table className="w-full min-w-[500px] border-collapse text-left text-sm">
                  <thead>
                    <tr className="border-b border-hairline bg-canvas text-xs font-semibold text-muted">
                      <th className="px-3.5 py-2.5">Cohort</th>
                      <th className="px-3.5 py-2.5">Students</th>
                      <th className="px-3.5 py-2.5">Projects</th>
                      <th className="px-3.5 py-2.5">PBL teams</th>
                    </tr>
                  </thead>
                  <tbody>
                    {summary.map((item) => (
                      <tr
                        key={str(item, "cohort_id")}
                        className="border-b border-hairline last:border-0"
                      >
                        <td className="px-3.5 py-2.5 font-medium">
                          {item.suppressed ? (
                            <span className="inline-flex items-center gap-2 text-muted">
                              <span>Suppressed group</span>
                              <StatusBadge value="suppressed" />
                            </span>
                          ) : (
                            str(item, "cohort")
                          )}
                        </td>
                        <td className="px-3.5 py-2.5">
                          {item.suppressed ? "—" : item.students}
                        </td>
                        <td className="px-3.5 py-2.5">
                          {item.suppressed ? "—" : item.projects}
                        </td>
                        <td className="px-3.5 py-2.5">
                          {item.suppressed ? "—" : item.pbl_teams}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            {summary.some((item) => !item.suppressed) && (
              <div className="grid gap-2.5 border-t border-hairline pt-4">
                <h3 className="m-0 text-sm font-semibold">Scoped CSV export approvals</h3>
                {summary
                  .filter((item) => !item.suppressed)
                  .map((item) => (
                    <div
                      key={str(item, "cohort_id")}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-hairline bg-canvas px-3.5 py-2.5 text-sm"
                    >
                      <span className="min-w-0 font-medium [overflow-wrap:anywhere]">
                        {str(item, "cohort")}
                      </span>
                      <button
                        type="button"
                        disabled={busy}
                        className={btnSecondary}
                        onClick={() =>
                          void mutate("/campus/reports/export-grants", "POST", {
                            scope_id: str(item, "cohort_id"),
                            purpose: `Campus planning report for ${str(item, "cohort")}`,
                          })
                        }
                      >
                        Request export
                      </button>
                    </div>
                  ))}
              </div>
            )}
          </section>

          <section className="grid gap-3 rounded-2xl border border-hairline bg-surface p-5 md:p-6">
            <div>
              <h2 className="m-0 text-lg font-semibold">Export requests and active grants</h2>
              <p className="mb-0 mt-1 text-sm text-muted">
                Approval requires a second administrator (separation of duties) and fresh MFA.
              </p>
            </div>
            {exportGrants.length === 0 ? (
              <p className="m-0 text-sm text-muted">No scoped export requests yet.</p>
            ) : (
              <div className="grid gap-2.5">
                {exportGrants.map((item) => {
                  const state = str(item, "state");
                  const expiresAt = str(item, "expires_at");
                  return (
                    <article
                      key={str(item, "id")}
                      className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-hairline bg-canvas p-3.5"
                    >
                      <div className="min-w-0 grid gap-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-sm font-medium text-on-surface [overflow-wrap:anywhere]">
                            {str(item, "purpose")}
                          </span>
                          <StatusBadge value={state} />
                        </div>
                        <span className="text-xs text-muted">
                          {state === "pending" && item.requested_by_me === true
                            ? "Waiting for a different administrator to review."
                            : expiresAt
                              ? `Grant expires ${formatTime(expiresAt)}`
                              : "Scoped institutional CSV grant"}
                        </span>
                      </div>

                      <div className="flex flex-wrap gap-2">
                        {state === "pending" && item.requested_by_me !== true && (
                          <>
                            <button
                              type="button"
                              disabled={busy}
                              className={btnPrimary}
                              onClick={() =>
                                void mutate(
                                  `/admin/campus/reports/export-grants/${str(item, "id")}/decision`,
                                  "POST",
                                  {
                                    decision: "approved",
                                    reason: "Approved for the stated campus planning purpose.",
                                  },
                                )
                              }
                            >
                              Approve
                            </button>
                            <button
                              type="button"
                              disabled={busy}
                              className={btnDanger}
                              onClick={() =>
                                void mutate(
                                  `/admin/campus/reports/export-grants/${str(item, "id")}/decision`,
                                  "POST",
                                  {
                                    decision: "rejected",
                                    reason: "The stated purpose does not meet campus policy.",
                                  },
                                )
                              }
                            >
                              Reject
                            </button>
                          </>
                        )}
                        {state === "approved" && (
                          <a
                            className="inline-flex min-h-9 items-center rounded-lg border border-control bg-surface px-3 py-1.5 text-[13px] font-medium text-link no-underline hover:bg-raised"
                            href={`/api/v1/campus/reports/export-grants/${encodeURIComponent(str(item, "id"))}.csv`}
                          >
                            Download CSV
                          </a>
                        )}
                      </div>
                    </article>
                  );
                })}
              </div>
            )}
          </section>
        </>
      )}

      {showSection("moderation") && (
        <>
          <section className="grid gap-3 rounded-2xl border border-hairline bg-surface p-5 md:p-6">
            <div>
              <h2 className="m-0 text-lg font-semibold">Moderation cases</h2>
              <p className="mb-0 mt-1 text-sm text-muted">
                Content reports include an append-only audit log and user appeal path.
              </p>
            </div>
            {cases.length === 0 ? (
              <p className="m-0 text-sm text-muted">
                No cases are available for this role. Moderation queue access requires a campus
                moderator or administrator with recent MFA.
              </p>
            ) : (
              <div className="grid gap-3">
                {cases.map((item) => {
                  const id = str(item, "id");
                  const state = str(item, "state");
                  const events = caseEvents[id];

                  return (
                    <article
                      key={id}
                      className="grid gap-3 rounded-xl border border-hairline bg-canvas p-4"
                    >
                      <div className="flex flex-wrap items-start justify-between gap-2">
                        <div className="min-w-0 grid gap-0.5">
                          <h3 className="m-0 text-sm font-semibold [overflow-wrap:anywhere]">
                            {str(item, "reason")} · {str(item, "subject")}
                          </h3>
                          <span className="text-xs text-muted">
                            Source: {str(item, "source_type")}
                            {str(item, "handle") ? ` · @${str(item, "handle")}` : ""}
                            {str(item, "created_at")
                              ? ` · ${formatTime(str(item, "created_at"))}`
                              : ""}
                          </span>
                        </div>
                        <StatusBadge value={state} />
                      </div>

                      <p className="m-0 whitespace-pre-wrap text-sm text-muted [overflow-wrap:anywhere]">
                        {str(item, "details") || "No reporter details."}
                      </p>

                      <div className="flex flex-wrap items-center gap-2">
                        {(state === "open" || state === "reviewing") && (
                          <>
                            <button
                              type="button"
                              disabled={busy}
                              className={btnSecondary}
                              onClick={() =>
                                void mutate(`/admin/governance/cases/${id}/decision`, "POST", {
                                  decision: "no_action",
                                  reason: "Reviewed under campus policy; no violation found.",
                                })
                              }
                            >
                              Dismiss report
                            </button>
                            <button
                              type="button"
                              disabled={busy}
                              className={btnDanger}
                              onClick={() =>
                                void mutate(`/admin/governance/cases/${id}/decision`, "POST", {
                                  decision: "hide_content",
                                  reason:
                                    "Content violates campus policy; appeal is available.",
                                })
                              }
                            >
                              Hide reported content
                            </button>
                          </>
                        )}
                        <button
                          type="button"
                          className={btnSecondary}
                          onClick={() => void toggleCaseHistory(id)}
                        >
                          {events ? "Hide audit history" : "View audit history"}
                        </button>
                      </div>

                      {events && (
                        <div className="grid gap-1.5 rounded-lg border border-hairline bg-surface p-3">
                          <div className="text-xs font-semibold text-on-surface">
                            Case audit timeline
                          </div>
                          {events.length === 0 ? (
                            <p className="m-0 text-xs text-muted">No recorded case events.</p>
                          ) : (
                            <ul className="m-0 grid list-none gap-1.5 p-0 text-xs text-muted">
                              {events.map((ev, index) => (
                                <li
                                  key={`${id}-ev-${index}`}
                                  className="flex flex-wrap items-baseline justify-between gap-2 border-b border-hairline pb-1 last:border-0 last:pb-0"
                                >
                                  <span>
                                    <strong className="text-on-surface">
                                      {ev.action ?? "event"}
                                    </strong>{" "}
                                    — {ev.reason}
                                  </span>
                                  <span>{formatTime(ev.created_at ?? "")}</span>
                                </li>
                              ))}
                            </ul>
                          )}
                        </div>
                      )}
                    </article>
                  );
                })}
              </div>
            )}
          </section>

          <section className="grid gap-3 rounded-2xl border border-hairline bg-surface p-5 md:p-6">
            <div>
              <h2 className="m-0 text-lg font-semibold">Appeals</h2>
              <p className="mb-0 mt-1 text-sm text-muted">
                Students can contest moderation outcomes; reversals automatically restore content.
              </p>
            </div>
            {appeals.length === 0 ? (
              <p className="m-0 text-sm text-muted">No appeals are awaiting review.</p>
            ) : (
              <div className="grid gap-3">
                {appeals.map((item) => {
                  const id = str(item, "id");
                  const state = str(item, "state");
                  return (
                    <article
                      key={id}
                      className="grid gap-2.5 rounded-xl border border-hairline bg-canvas p-4"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <h3 className="m-0 text-sm font-semibold">
                          Appeal by {str(item, "appellant")}
                        </h3>
                        <StatusBadge value={state} />
                      </div>
                      <p className="m-0 text-sm text-muted [overflow-wrap:anywhere]">
                        {str(item, "reason")}
                      </p>
                      {str(item, "review_reason") && (
                        <p className="m-0 text-xs text-muted">
                          Review note: {str(item, "review_reason")}
                        </p>
                      )}
                      {state === "pending" && (
                        <div className="flex flex-wrap gap-2">
                          <button
                            type="button"
                            disabled={busy}
                            className={btnSecondary}
                            onClick={() =>
                              void mutate(`/admin/governance/appeals/${id}/decision`, "POST", {
                                decision: "upheld",
                                reason: "The original decision is supported by the evidence.",
                              })
                            }
                          >
                            Uphold decision
                          </button>
                          <button
                            type="button"
                            disabled={busy}
                            className={btnPrimary}
                            onClick={() =>
                              void mutate(`/admin/governance/appeals/${id}/decision`, "POST", {
                                decision: "reversed",
                                reason:
                                  "Appeal evidence warrants restoring the reported content.",
                              })
                            }
                          >
                            Reverse and restore
                          </button>
                        </div>
                      )}
                    </article>
                  );
                })}
              </div>
            )}
          </section>
        </>
      )}

      {showSection("incidents") && (
        <section className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 md:p-6">
          <div>
            <h2 className="m-0 text-lg font-semibold">Campus incidents</h2>
            <p className="mb-0 mt-1 text-sm text-muted">
              Track service or safety incidents with severity and a short operational summary.
            </p>
          </div>

          <form className="grid gap-3 md:grid-cols-2" onSubmit={createIncident}>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Incident title
              <input
                required
                minLength={3}
                maxLength={160}
                name="title"
                className={inputClass}
              />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Severity
              <select name="severity" className={inputClass}>
                <option value="low">Low</option>
                <option value="moderate">Moderate</option>
                <option value="high">High</option>
                <option value="critical">Critical</option>
              </select>
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium md:col-span-2">
              Summary
              <textarea
                required
                minLength={3}
                maxLength={2000}
                name="summary"
                className="min-h-20 w-full rounded-lg border border-control bg-canvas px-3 py-2 text-sm text-on-surface"
              />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium md:col-span-2">
              Action reason
              <input
                required
                minLength={3}
                maxLength={1000}
                name="reason"
                className={inputClass}
              />
            </label>
            <div>
              <button disabled={busy} className={btnPrimary} type="submit">
                Record incident
              </button>
            </div>
          </form>

          {incidents.length === 0 ? (
            <p className="m-0 text-sm text-muted">No campus incidents recorded.</p>
          ) : (
            <div className="grid gap-2.5">
              {incidents.map((item) => {
                const id = str(item, "id");
                const state = str(item, "state");
                const severity = str(item, "severity");
                const events = incidentEvents[id];

                return (
                  <article
                    key={id}
                    className="grid gap-3 rounded-xl border border-hairline bg-canvas p-4"
                  >
                    <div className="flex flex-wrap items-start justify-between gap-2">
                      <div className="min-w-0 grid gap-1">
                        <h3 className="m-0 text-sm font-semibold [overflow-wrap:anywhere]">
                          {str(item, "title")}
                        </h3>
                        <p className="m-0 text-sm text-muted [overflow-wrap:anywhere]">
                          {str(item, "summary")}
                        </p>
                      </div>
                      <div className="flex flex-wrap items-center gap-1.5">
                        <StatusBadge value={severity} />
                        <StatusBadge value={state} />
                      </div>
                    </div>

                    <div className="flex flex-wrap items-center gap-2">
                      <button
                        type="button"
                        className={btnSecondary}
                        onClick={() => void toggleIncidentHistory(id)}
                      >
                        {events ? "Hide timeline" : "View timeline"}
                      </button>
                    </div>

                    {events && (
                      <div className="grid gap-1.5 rounded-lg border border-hairline bg-surface p-3">
                        <div className="text-xs font-semibold text-on-surface">
                          Incident update history
                        </div>
                        {events.length === 0 ? (
                          <p className="m-0 text-xs text-muted">No status updates recorded.</p>
                        ) : (
                          <ul className="m-0 grid list-none gap-1.5 p-0 text-xs text-muted">
                            {events.map((ev, index) => (
                              <li
                                key={`${id}-inc-${index}`}
                                className="flex flex-wrap items-baseline justify-between gap-2 border-b border-hairline pb-1 last:border-0 last:pb-0"
                              >
                                <span>
                                  <strong className="capitalize text-on-surface">
                                    {ev.state ?? "update"}
                                  </strong>{" "}
                                  ({ev.actor ?? "Campus staff"}) — {ev.reason}
                                </span>
                                <span>{formatTime(ev.created_at ?? "")}</span>
                              </li>
                            ))}
                          </ul>
                        )}
                      </div>
                    )}

                    {state !== "resolved" && (
                      <form
                        className="grid items-end gap-2 sm:grid-cols-[auto_1fr_auto]"
                        onSubmit={(event) => void updateIncident(event, id)}
                      >
                        <label className="grid gap-1 text-xs font-medium text-muted">
                          Next status
                          <select name="state" className={inputClass}>
                            <option value="mitigating">Mitigating</option>
                            <option value="resolved">Resolved</option>
                          </select>
                        </label>
                        <label className="grid gap-1 text-xs font-medium text-muted">
                          Status change reason
                          <input
                            name="reason"
                            required
                            minLength={3}
                            maxLength={1000}
                            placeholder="Reason for this status change"
                            className={inputClass}
                          />
                        </label>
                        <button type="submit" disabled={busy} className={btnSecondary}>
                          Save status
                        </button>
                      </form>
                    )}
                  </article>
                );
              })}
            </div>
          )}
        </section>
      )}

      {showSection("privacy") && (
        <>
          <section className="grid gap-3 rounded-2xl border border-hairline bg-surface p-5 md:p-6">
            <div>
              <h2 className="m-0 text-lg font-semibold">Privacy deletion review</h2>
              <p className="mb-0 mt-1 text-sm text-muted">
                Review retention holds, execute the deletion ledger, or replay it before
                reopening after backup restore.
              </p>
            </div>

            {deletionRequests.length === 0 ? (
              <p className="m-0 text-sm text-muted">No deletion requests awaiting review.</p>
            ) : (
              <div className="grid gap-2.5">
                {deletionRequests.map((item) => {
                  const id = str(item, "id");
                  const state = str(item, "state");
                  return (
                    <article
                      key={id}
                      className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-hairline bg-canvas p-3.5"
                    >
                      <div className="min-w-0 grid gap-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-sm font-medium text-on-surface [overflow-wrap:anywhere]">
                            {str(item, "reason") || "Account deletion request"}
                          </span>
                          <StatusBadge value={state} />
                        </div>
                        <span className="text-xs text-muted">
                          Submitted {formatTime(str(item, "created_at"))}
                          {str(item, "review_reason")
                            ? ` · ${str(item, "review_reason")}`
                            : ""}
                        </span>
                      </div>

                      <div className="flex flex-wrap gap-2">
                        {state === "pending" && (
                          <>
                            <button
                              type="button"
                              disabled={busy}
                              className={btnPrimary}
                              onClick={() =>
                                void mutate(
                                  `/admin/governance/privacy-requests/${id}/decision`,
                                  "POST",
                                  {
                                    decision: "approved",
                                    reason:
                                      "Approved. Transfer current ownership and execute the deletion ledger.",
                                  },
                                )
                              }
                            >
                              Approve
                            </button>
                            <button
                              type="button"
                              disabled={busy}
                              className={btnDanger}
                              onClick={() =>
                                void mutate(
                                  `/admin/governance/privacy-requests/${id}/decision`,
                                  "POST",
                                  {
                                    decision: "rejected",
                                    reason:
                                      "The request needs clarification before execution.",
                                  },
                                )
                              }
                            >
                              Reject
                            </button>
                          </>
                        )}
                        {["approved", "processing"].includes(state) && (
                          <button
                            type="button"
                            disabled={busy}
                            className={btnPrimary}
                            onClick={() =>
                              void mutate(
                                `/admin/governance/privacy-requests/${id}/execute`,
                                "POST",
                                {},
                              )
                            }
                          >
                            Run deletion ledger
                          </button>
                        )}
                        {state === "completed" && (
                          <button
                            type="button"
                            disabled={busy}
                            className={btnSecondary}
                            onClick={() => {
                              if (
                                window.confirm(
                                  "Reapply this deletion ledger before reopening access after a restore?",
                                )
                              ) {
                                void mutate(
                                  `/admin/governance/privacy-requests/${id}/replay`,
                                  "POST",
                                  {},
                                );
                              }
                            }}
                          >
                            Replay after restore
                          </button>
                        )}
                      </div>
                    </article>
                  );
                })}
              </div>
            )}
          </section>

          <section className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 md:p-6">
            <div>
              <h2 className="m-0 text-lg font-semibold">Time-limited support access</h2>
              <p className="mb-0 mt-1 text-sm text-muted">
                Every operator read requires a target resource UUID, reason, second-admin
                approval, and automatic expiration.
              </p>
            </div>

            <form
              className="grid items-end gap-3 md:grid-cols-[minmax(120px,1fr)_minmax(180px,1.2fr)_minmax(220px,2fr)_auto]"
              onSubmit={requestSupport}
            >
              <label className="grid gap-1 text-xs font-medium text-muted">
                Resource type
                <select name="resource_type" className={inputClass}>
                  <option value="case">Case</option>
                  <option value="incident">Incident</option>
                  <option value="account">Account</option>
                  <option value="export">Export</option>
                </select>
              </label>
              <label className="grid gap-1 text-xs font-medium text-muted">
                Resource UUID
                <input
                  name="resource_id"
                  required
                  minLength={36}
                  maxLength={36}
                  placeholder="00000000-0000-0000-0000-000000000000"
                  className={inputClass}
                />
              </label>
              <label className="grid gap-1 text-xs font-medium text-muted">
                Support reason
                <input
                  name="reason"
                  required
                  minLength={10}
                  maxLength={1000}
                  placeholder="Reason for scoped support access"
                  className={inputClass}
                />
              </label>
              <button type="submit" disabled={busy} className={btnPrimary}>
                Request
              </button>
            </form>

            {supportGrants.length === 0 ? (
              <p className="m-0 text-sm text-muted">No support access grants requested yet.</p>
            ) : (
              <div className="grid gap-2.5">
                {supportGrants.map((item) => {
                  const id = str(item, "id");
                  const state = str(item, "state");
                  const expiresAt = str(item, "expires_at");
                  const resourcePreview = supportResources[id];

                  return (
                    <article
                      key={id}
                      className="grid gap-2.5 rounded-xl border border-hairline bg-canvas p-3.5"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-3">
                        <div className="min-w-0 grid gap-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="text-sm font-medium capitalize text-on-surface">
                              {str(item, "resource_type")}
                            </span>
                            <StatusBadge value={state} />
                            <span className="font-mono text-xs text-muted [overflow-wrap:anywhere]">
                              {str(item, "resource_id")}
                            </span>
                          </div>
                          <span className="text-xs text-muted [overflow-wrap:anywhere]">
                            {str(item, "reason")}
                            {expiresAt ? ` · Expires ${formatTime(expiresAt)}` : ""}
                            {state === "pending" && item.requested_by_me === true
                              ? " · Waiting on a different administrator."
                              : ""}
                          </span>
                        </div>

                        <div className="flex flex-wrap gap-2">
                          {state === "pending" && item.requested_by_me !== true && (
                            <>
                              <button
                                type="button"
                                disabled={busy}
                                className={btnPrimary}
                                onClick={() =>
                                  void mutate(
                                    `/admin/governance/support-grants/${id}/decision`,
                                    "POST",
                                    {
                                      decision: "approved",
                                      hours: 2,
                                      reason:
                                        "Approved read-only access for the stated support task.",
                                    },
                                  )
                                }
                              >
                                Approve 2 hours
                              </button>
                              <button
                                type="button"
                                disabled={busy}
                                className={btnDanger}
                                onClick={() =>
                                  void mutate(
                                    `/admin/governance/support-grants/${id}/decision`,
                                    "POST",
                                    {
                                      decision: "denied",
                                      reason:
                                        "The requested access is not necessary for support.",
                                    },
                                  )
                                }
                              >
                                Deny
                              </button>
                            </>
                          )}
                          {state === "active" && item.requested_by_me === true && (
                            <button
                              type="button"
                              className={btnSecondary}
                              onClick={() => void inspectSupportResource(id)}
                            >
                              {resourcePreview ? "Hide resource" : "Inspect resource"}
                            </button>
                          )}
                        </div>
                      </div>

                      {resourcePreview && (
                        <dl className="m-0 grid gap-1 rounded-lg border border-hairline bg-surface p-3 text-xs sm:grid-cols-2">
                          {Object.entries(resourcePreview).map(([key, val]) => (
                            <div key={key} className="min-w-0">
                              <dt className="font-semibold text-on-surface">{key}</dt>
                              <dd className="m-0 text-muted [overflow-wrap:anywhere]">
                                {val || "—"}
                              </dd>
                            </div>
                          ))}
                        </dl>
                      )}
                    </article>
                  );
                })}
              </div>
            )}
          </section>
        </>
      )}
    </>
  );
}
