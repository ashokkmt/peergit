"use client";

import { useCallback, useEffect, useState } from "react";
import { fetchSession, readApiEnvelope } from "@/lib/http";

type EventItem = {
  id: string;
  title: string;
  summary: string;
  starts_at: string;
  ends_at: string;
  registration_closes_at: string;
  submission_deadline: string;
  capacity: number;
  team_min: number;
  team_max: number;
};

type ManagedEvent = {
  id: string;
  title: string;
  state: string;
  starts_at: string;
  organization: string;
};

type Detail = EventItem & {
  description: string;
  registered_count: number;
  is_organizer: boolean;
  registration_state: string;
  team_id: string;
  state: string;
  results_published_at?: string;
};

type Organization = { id: string; name: string };
type Submission = {
  id: string;
  received_at: string;
  on_time: boolean;
  verification_state: string;
  receipt_sha256: string;
  result_label: string;
  result_feedback?: string;
};
type Track = { id: string; name: string; description?: string; capacity?: number | null };
type Session = { csrf_token?: string };

const primaryBtn =
  "inline-flex min-h-10 cursor-pointer items-center justify-center rounded-lg border border-primary bg-primary px-4 py-2 text-[13px] font-semibold text-on-primary no-underline whitespace-nowrap hover:opacity-90 transition-opacity duration-100 disabled:cursor-not-allowed disabled:opacity-55";
const secondaryBtn =
  "inline-flex min-h-10 cursor-pointer items-center justify-center rounded-lg border border-control bg-surface px-3.5 py-2 text-[13px] font-medium text-on-surface no-underline whitespace-nowrap hover:bg-raised transition-colors duration-100 disabled:cursor-not-allowed disabled:opacity-55";
const dangerBtn =
  "inline-flex min-h-10 cursor-pointer items-center justify-center rounded-lg border border-danger/40 bg-surface px-3.5 py-2 text-[13px] font-medium text-danger no-underline whitespace-nowrap hover:bg-raised transition-colors duration-100 disabled:cursor-not-allowed disabled:opacity-55";
const inputClass =
  "min-h-10 w-full rounded-lg border border-control bg-canvas px-3 py-2 text-sm text-on-surface placeholder:text-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link";
const fieldLabel = "grid gap-1.5 text-[13px] font-medium text-on-surface";

function stateTone(raw: string): string {
  const value = raw.toLowerCase();
  if (["published", "registered", "verified", "on time"].includes(value)) {
    return "border-success/35 bg-success/10 text-success";
  }
  if (["draft", "waitlisted", "pending", "late"].includes(value)) {
    return "border-warning/35 bg-warning/10 text-warning";
  }
  if (["failed", "cancelled"].includes(value)) {
    return "border-danger/35 bg-danger/10 text-danger";
  }
  return "border-hairline bg-raised text-muted";
}

function Pill({ label }: { label: string }) {
  return (
    <span
      className={`inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium capitalize ${stateTone(label)}`}
    >
      {label}
    </span>
  );
}

function formatDateTime(iso: string): string {
  if (!iso) return "—";
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? iso : date.toLocaleString();
}

async function api<T>(path: string, csrf?: string, body?: unknown): Promise<T> {
  const response = await fetch(path, {
    method: body === undefined ? "GET" : "POST",
    cache: "no-store",
    headers: {
      "Content-Type": "application/json",
      ...(csrf ? { "X-CSRF-Token": csrf } : {}),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const envelope = await readApiEnvelope<T>(response, `Request failed (${response.status}).`);
  if (!response.ok || envelope.error) {
    throw new Error(envelope.error?.message ?? `Request failed (${response.status}).`);
  }
  return envelope.data as T;
}

export function EventsPage() {
  const [session, setSession] = useState<Session>({});
  const [items, setItems] = useState<EventItem[]>([]);
  const [managed, setManaged] = useState<ManagedEvent[]>([]);
  const [organizations, setOrganizations] = useState<Organization[]>([]);
  const [selected, setSelected] = useState<Detail | null>(null);
  const [submissions, setSubmissions] = useState<Submission[]>([]);
  const [tracks, setTracks] = useState<Track[]>([]);
  const [resultLabels, setResultLabels] = useState<Record<string, string>>({});
  const [resultFeedback, setResultFeedback] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);

  const [teamName, setTeamName] = useState("");
  const [joinCode, setJoinCode] = useState("");
  const [trackID, setTrackID] = useState("");
  const [newJoinCode, setNewJoinCode] = useState("");
  const [summary, setSummary] = useState("");
  const [projectURL, setProjectURL] = useState("");
  const [demoURL, setDemoURL] = useState("");

  const [showCreateForm, setShowCreateForm] = useState(false);
  const [orgID, setOrgID] = useState("");
  const [title, setTitle] = useState("");
  const [eventSummary, setEventSummary] = useState("");
  const [eventDescription, setEventDescription] = useState("");
  const [starts, setStarts] = useState("");
  const [capacity, setCapacity] = useState("100");
  const [teamMax, setTeamMax] = useState("5");

  const [trackName, setTrackName] = useState("");
  const [trackDesc, setTrackDesc] = useState("");
  const [trackCap, setTrackCap] = useState("");

  const timeZone =
    typeof Intl !== "undefined"
      ? Intl.DateTimeFormat().resolvedOptions().timeZone
      : "Local time";

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [eventsRes, orgRes, managedRes] = await Promise.allSettled([
        api<{ items: EventItem[] }>("/api/v1/events"),
        api<{ items: Organization[] }>("/api/v1/events/organizations"),
        api<{ items: ManagedEvent[] }>("/api/v1/events/manage"),
      ]);
      if (eventsRes.status === "rejected") {
        throw eventsRes.reason;
      }
      setItems(eventsRes.value.items ?? []);
      if (orgRes.status === "fulfilled") setOrganizations(orgRes.value.items ?? []);
      if (managedRes.status === "fulfilled") setManaged(managedRes.value.items ?? []);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Events could not be loaded.");
    } finally {
      setLoading(false);
    }
  }, []);

  async function open(id: string) {
    setError("");
    try {
      const value = await api<Detail>(`/api/v1/events/${id}`);
      setSelected(value);
      setTrackID("");
      const trackRows = await api<{ items: Track[] }>(`/api/v1/events/${id}/tracks`);
      setTracks(trackRows.items ?? []);
      const rows =
        value.is_organizer || value.team_id
          ? await api<{ items: Submission[] }>(`/api/v1/events/${id}/submissions`)
          : { items: [] };
      setSubmissions(rows.items ?? []);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Event could not be opened.");
    }
  }

  useEffect(() => {
    void fetchSession()
      .then((r) => (r.ok ? r.json() : {}))
      .then((v: { data?: Session }) => setSession(v.data ?? {}))
      .catch(() => {});
    void load();
  }, [load]);

  async function act(action: () => Promise<unknown>, successNote?: string) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await action();
      if (successNote) setNotice(successNote);
      if (selected) await open(selected.id);
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Action failed.");
    } finally {
      setBusy(false);
    }
  }

  async function createEvent() {
    const start = new Date(starts);
    const end = new Date(start.getTime() + 2 * 60 * 60 * 1000);
    const created = await api<{ id: string }>("/api/v1/events", session.csrf_token, {
      organization_id: orgID,
      title,
      summary: eventSummary,
      description: eventDescription,
      starts_at: start.toISOString(),
      ends_at: end.toISOString(),
      registration_opens_at: new Date().toISOString(),
      registration_closes_at: new Date(start.getTime() - 60 * 60 * 1000).toISOString(),
      team_deadline: start.toISOString(),
      submission_deadline: new Date(end.getTime() - 30 * 60 * 1000).toISOString(),
      capacity: Math.max(1, Math.min(5000, Number(capacity) || 100)),
      team_min: 1,
      team_max: Math.max(1, Math.min(20, Number(teamMax) || 5)),
    });
    setTitle("");
    setEventSummary("");
    setEventDescription("");
    setShowCreateForm(false);
    await open(created.id);
  }

  async function addTrack() {
    if (!selected) return;
    await api(`/api/v1/events/${selected.id}/tracks`, session.csrf_token, {
      name: trackName.trim(),
      description: trackDesc.trim(),
      capacity: trackCap ? Number(trackCap) : null,
    });
    setTrackName("");
    setTrackDesc("");
    setTrackCap("");
  }

  async function submitReceipt() {
    if (!selected) return;
    const response = await fetch(`/api/v1/events/${selected.id}/submissions`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-CSRF-Token": session.csrf_token ?? "",
        "Idempotency-Key": crypto.randomUUID(),
      },
      body: JSON.stringify({
        summary,
        ...(projectURL.trim() ? { project_url: projectURL.trim() } : {}),
        ...(demoURL.trim() ? { demo_url: demoURL.trim() } : {}),
      }),
    });
    const envelope = await readApiEnvelope(response, "Submission failed.");
    if (!response.ok) throw new Error(envelope.error?.message ?? "Submission failed.");
    setSummary("");
    setProjectURL("");
    setDemoURL("");
  }

  return (
    <div className="grid gap-6">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <p className="mb-1.5 mt-0 text-xs font-semibold tracking-[0.02em] text-link">
            Campus activities
          </p>
          <h1 className="m-0 font-display text-[clamp(1.5rem,2.5vw,2rem)] font-semibold leading-[1.19] tracking-[-0.015em]">
            Events
          </h1>
          <p className="mb-0 mt-1.5 max-w-[65ch] text-sm leading-[21px] text-muted">
            Register for campus events, form teams, and submit idempotent project receipts. Event
            submissions do not capture repository snapshots or grant academic PBL access.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {organizations.length > 0 && (
            <button
              type="button"
              className={showCreateForm ? secondaryBtn : primaryBtn}
              onClick={() => setShowCreateForm((openForm) => !openForm)}
            >
              {showCreateForm ? "Close event form" : "+ New draft event"}
            </button>
          )}
          <button
            type="button"
            className={secondaryBtn}
            disabled={loading || busy}
            onClick={() => void (selected ? open(selected.id) : load())}
          >
            Refresh
          </button>
        </div>
      </header>

      {error && (
        <div
          role="alert"
          className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-danger/35 bg-danger/10 p-4 text-sm font-medium text-danger"
        >
          <span>{error}</span>
          <div className="flex flex-wrap items-center gap-2">
            <a className={secondaryBtn} href="/login">
              Sign in
            </a>
            <button className={secondaryBtn} onClick={() => void load()} type="button">
              Retry
            </button>
          </div>
        </div>
      )}

      {notice && (
        <p
          role="status"
          className="m-0 rounded-xl border border-success/35 bg-success/10 p-4 text-sm font-medium text-success"
        >
          {notice}
        </p>
      )}

      {organizations.length > 0 && showCreateForm && (
        <section
          className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 md:p-6"
          aria-label="Create draft event"
        >
          <div>
            <h2 className="m-0 text-lg font-semibold">Create draft event</h2>
            <p className="mb-0 mt-1 text-[13px] text-muted">
              Draft events remain private to organization managers so you can add tracks before
              publishing. Deadlines are checked by the server against {timeZone}.
            </p>
          </div>

          <div className="grid gap-3 md:grid-cols-2">
            <label className={fieldLabel}>
              Organization
              <select
                value={orgID}
                onChange={(e) => setOrgID(e.target.value)}
                className={inputClass}
              >
                <option value="">Choose organization</option>
                {organizations.map((org) => (
                  <option key={org.id} value={org.id}>
                    {org.name}
                  </option>
                ))}
              </select>
            </label>

            <label className={fieldLabel}>
              Event title
              <input
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                maxLength={160}
                placeholder="Spring Campus Hackathon"
                className={inputClass}
              />
            </label>

            <label className={fieldLabel}>
              Summary
              <input
                value={eventSummary}
                onChange={(e) => setEventSummary(e.target.value)}
                maxLength={500}
                placeholder="One-line overview of format, eligibility, and goals."
                className={inputClass}
              />
            </label>

            <label className={fieldLabel}>
              Starts at ({timeZone})
              <input
                type="datetime-local"
                value={starts}
                onChange={(e) => setStarts(e.target.value)}
                className={inputClass}
              />
            </label>

            <label className={fieldLabel}>
              Capacity (seats)
              <input
                type="number"
                min={1}
                max={5000}
                value={capacity}
                onChange={(e) => setCapacity(e.target.value)}
                className={inputClass}
              />
            </label>

            <label className={fieldLabel}>
              Max team size
              <input
                type="number"
                min={1}
                max={20}
                value={teamMax}
                onChange={(e) => setTeamMax(e.target.value)}
                className={inputClass}
              />
            </label>
          </div>

          <label className={fieldLabel}>
            Detailed description (optional)
            <textarea
              value={eventDescription}
              onChange={(e) => setEventDescription(e.target.value)}
              maxLength={4000}
              placeholder="Schedule notes, judging criteria, or track details."
              className="min-h-20 w-full resize-y rounded-lg border border-control bg-canvas p-3 text-sm text-on-surface"
            />
          </label>

          <div className="flex flex-wrap items-center justify-between gap-3">
            <span className="text-xs text-muted">
              Defaults to a 2-hour window with submission closing 30 minutes before end.
            </span>
            <button
              type="button"
              disabled={busy || !orgID || !title.trim() || !eventSummary.trim() || !starts}
              className={primaryBtn}
              onClick={() => void act(createEvent, "Draft event created.")}
            >
              Create draft event
            </button>
          </div>
        </section>
      )}

      {selected ? (
        <section
          className="grid gap-5 rounded-2xl border border-hairline bg-surface p-5 md:p-6"
          aria-labelledby="event-title"
        >
          <div className="flex flex-wrap items-start justify-between gap-3 border-b border-hairline pb-4">
            <div className="grid gap-2">
              <button
                type="button"
                className="cursor-pointer justify-self-start border-0 bg-transparent p-0 text-sm font-medium text-link hover:underline"
                onClick={() => setSelected(null)}
              >
                ← All events
              </button>
              <div className="flex flex-wrap items-center gap-2.5">
                <h2 id="event-title" className="m-0 font-display text-2xl font-semibold">
                  {selected.title}
                </h2>
                <Pill label={selected.state} />
              </div>
              <p className="m-0 max-w-3xl text-sm leading-6 text-muted">{selected.summary}</p>
              {selected.description && (
                <p className="m-0 max-w-3xl whitespace-pre-wrap text-sm leading-6 text-on-surface">
                  {selected.description}
                </p>
              )}
            </div>
          </div>

          <dl className="m-0 grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-5">
            <div className="rounded-xl border border-hairline bg-canvas p-3.5">
              <dt className="text-xs font-medium text-muted">Starts ({timeZone})</dt>
              <dd className="mx-0 mt-1 text-sm font-medium">
                {formatDateTime(selected.starts_at)}
              </dd>
            </div>
            <div className="rounded-xl border border-hairline bg-canvas p-3.5">
              <dt className="text-xs font-medium text-muted">Registration closes</dt>
              <dd className="mx-0 mt-1 text-sm font-medium">
                {formatDateTime(selected.registration_closes_at)}
              </dd>
            </div>
            <div className="rounded-xl border border-hairline bg-canvas p-3.5">
              <dt className="text-xs font-medium text-muted">Capacity</dt>
              <dd className="mx-0 mt-1 text-sm font-medium tabular-nums">
                {selected.registered_count} of {selected.capacity} seats filled
              </dd>
            </div>
            <div className="rounded-xl border border-hairline bg-canvas p-3.5">
              <dt className="text-xs font-medium text-muted">Team size</dt>
              <dd className="mx-0 mt-1 text-sm font-medium tabular-nums">
                {selected.team_min}–{selected.team_max} members
              </dd>
            </div>
            <div className="rounded-xl border border-hairline bg-canvas p-3.5">
              <dt className="text-xs font-medium text-muted">Submission deadline</dt>
              <dd className="mx-0 mt-1 text-sm font-medium">
                {formatDateTime(selected.submission_deadline)}
              </dd>
            </div>
          </dl>

          {tracks.length > 0 && (
            <div className="grid gap-2">
              <h3 className="m-0 text-sm font-semibold">Event tracks</h3>
              <div className="flex flex-wrap gap-2">
                {tracks.map((track) => (
                  <span
                    key={track.id}
                    className="inline-flex items-center gap-2 rounded-xl border border-hairline bg-raised px-3 py-1.5 text-xs"
                  >
                    <strong>{track.name}</strong>
                    {track.capacity ? (
                      <span className="text-muted">({track.capacity} seats)</span>
                    ) : null}
                    {track.description && <span className="text-muted">· {track.description}</span>}
                  </span>
                ))}
              </div>
            </div>
          )}

          {selected.is_organizer ? (
            <div className="grid gap-5 border-t border-hairline pt-5">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <h3 className="m-0 text-lg font-semibold">Organizer console</h3>
                  <p className="mb-0 mt-0.5 text-xs text-muted">
                    Manage draft tracks, publish when ready, review submission receipts, and export
                    participant rosters.
                  </p>
                </div>
                <div className="flex flex-wrap gap-2">
                  <a
                    className={secondaryBtn}
                    href={`/api/v1/events/${selected.id}/exports/participants.csv`}
                  >
                    Export participants CSV
                  </a>
                  {selected.state === "draft" && (
                    <button
                      type="button"
                      disabled={busy}
                      className={primaryBtn}
                      onClick={() =>
                        void act(
                          () => api(`/api/v1/events/${selected.id}/publish`, session.csrf_token, {}),
                          "Event published.",
                        )
                      }
                    >
                      Publish event
                    </button>
                  )}
                  {!selected.results_published_at && selected.state === "published" && (
                    <button
                      type="button"
                      disabled={busy}
                      className={secondaryBtn}
                      onClick={() =>
                        void act(
                          () =>
                            api(
                              `/api/v1/events/${selected.id}/results/publish`,
                              session.csrf_token,
                              {},
                            ),
                          "Results published.",
                        )
                      }
                    >
                      Publish results
                    </button>
                  )}
                </div>
              </div>

              {selected.state === "draft" && (
                <div className="grid gap-3 rounded-xl border border-hairline bg-canvas p-4">
                  <h4 className="m-0 text-sm font-semibold">Add track before publishing</h4>
                  <div className="grid gap-3 sm:grid-cols-[1fr_1fr_140px_auto] sm:items-end">
                    <label className={fieldLabel}>
                      Track name
                      <input
                        value={trackName}
                        onChange={(e) => setTrackName(e.target.value)}
                        placeholder="Accessibility & Civic"
                        className={inputClass}
                      />
                    </label>
                    <label className={fieldLabel}>
                      Description (optional)
                      <input
                        value={trackDesc}
                        onChange={(e) => setTrackDesc(e.target.value)}
                        placeholder="Hardware, transit, or web track"
                        className={inputClass}
                      />
                    </label>
                    <label className={fieldLabel}>
                      Seat limit
                      <input
                        type="number"
                        min={1}
                        value={trackCap}
                        onChange={(e) => setTrackCap(e.target.value)}
                        placeholder="Optional"
                        className={inputClass}
                      />
                    </label>
                    <button
                      type="button"
                      disabled={busy || !trackName.trim()}
                      className={secondaryBtn}
                      onClick={() => void act(addTrack, "Track added.")}
                    >
                      Add track
                    </button>
                  </div>
                </div>
              )}

              <div className="grid gap-3">
                <h4 className="m-0 text-base font-semibold">Submissions ({submissions.length})</h4>
                {submissions.length === 0 ? (
                  <p className="m-0 rounded-xl border border-dashed border-control bg-canvas p-5 text-sm text-muted">
                    No event submissions yet.
                  </p>
                ) : (
                  submissions.map((row) => (
                    <article
                      key={row.id}
                      className="grid gap-3 rounded-xl border border-hairline bg-canvas p-4"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="font-mono text-xs text-on-surface">
                          Receipt {row.receipt_sha256.slice(0, 16)}…
                        </span>
                        <div className="flex flex-wrap items-center gap-1.5">
                          <Pill label={row.on_time ? "On time" : "Late"} />
                          <Pill label={row.verification_state} />
                        </div>
                      </div>
                      <span className="text-xs text-muted">
                        Received {formatDateTime(row.received_at)}
                      </span>
                      {row.verification_state === "failed" && (
                        <div>
                          <button
                            type="button"
                            disabled={busy}
                            className={secondaryBtn}
                            onClick={() =>
                              void act(
                                () =>
                                  api(
                                    `/api/v1/events/${selected.id}/submissions/${row.id}/retry`,
                                    session.csrf_token,
                                    {},
                                  ),
                                "Verification queued for retry.",
                              )
                            }
                          >
                            Retry verification
                          </button>
                        </div>
                      )}
                      {row.verification_state === "verified" && !selected.results_published_at && (
                        <div className="grid gap-2 border-t border-hairline pt-3 sm:grid-cols-[200px_1fr_auto] sm:items-end">
                          <label className={fieldLabel}>
                            Result label
                            <input
                              value={resultLabels[row.id] ?? row.result_label}
                              onChange={(e) =>
                                setResultLabels({ ...resultLabels, [row.id]: e.target.value })
                              }
                              placeholder="Winner, Finalist, Honorable"
                              className={inputClass}
                            />
                          </label>
                          <label className={fieldLabel}>
                            Reviewer feedback (optional)
                            <input
                              value={resultFeedback[row.id] ?? row.result_feedback ?? ""}
                              onChange={(e) =>
                                setResultFeedback({ ...resultFeedback, [row.id]: e.target.value })
                              }
                              placeholder="Short judges feedback"
                              className={inputClass}
                            />
                          </label>
                          <button
                            type="button"
                            disabled={busy || !(resultLabels[row.id] ?? row.result_label).trim()}
                            className={secondaryBtn}
                            onClick={() =>
                              void act(
                                () =>
                                  api(
                                    `/api/v1/events/${selected.id}/submissions/${row.id}/result`,
                                    session.csrf_token,
                                    {
                                      label: resultLabels[row.id] ?? row.result_label,
                                      feedback:
                                        resultFeedback[row.id] ?? row.result_feedback ?? "",
                                    },
                                  ),
                                "Result saved.",
                              )
                            }
                          >
                            Save result
                          </button>
                        </div>
                      )}
                      {row.result_label && (
                        <p className="m-0 text-sm font-semibold text-success">
                          Outcome: {row.result_label}
                          {row.result_feedback ? ` — ${row.result_feedback}` : ""}
                        </p>
                      )}
                    </article>
                  ))
                )}
              </div>
            </div>
          ) : (
            <div className="grid gap-5 border-t border-hairline pt-5">
              <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-hairline bg-canvas p-4">
                <div className="flex flex-wrap items-center gap-2.5">
                  <span className="text-sm font-medium">Registration status:</span>
                  <Pill label={selected.registration_state} />
                  {selected.team_id && (
                    <span className="inline-flex items-center rounded-full border border-link/35 bg-link/10 px-2.5 py-0.5 text-xs font-medium text-link">
                      Team formed
                    </span>
                  )}
                </div>

                {selected.registration_state !== "none" && !selected.team_id && (
                  <button
                    type="button"
                    disabled={busy}
                    className={secondaryBtn}
                    onClick={() =>
                      void act(
                        () =>
                          api(
                            `/api/v1/events/${selected.id}/registrations/cancel`,
                            session.csrf_token,
                            {},
                          ),
                        "Registration cancelled.",
                      )
                    }
                  >
                    Cancel registration
                  </button>
                )}
              </div>

              {selected.registration_state === "none" && (
                <div className="grid gap-3 rounded-xl border border-hairline bg-canvas p-4 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-end">
                  {tracks.length > 0 ? (
                    <label className={fieldLabel}>
                      Choose track
                      <select
                        value={trackID}
                        onChange={(e) => setTrackID(e.target.value)}
                        className={inputClass}
                      >
                        <option value="">Select track</option>
                        {tracks.map((track) => (
                          <option key={track.id} value={track.id}>
                            {track.name}
                          </option>
                        ))}
                      </select>
                    </label>
                  ) : (
                    <p className="m-0 text-sm text-muted">
                      Seats are assigned immediately if available, or waitlisted in order of
                      registration.
                    </p>
                  )}
                  <button
                    type="button"
                    disabled={busy || (tracks.length > 0 && !trackID)}
                    className={primaryBtn}
                    onClick={() =>
                      void act(
                        () =>
                          api(
                            `/api/v1/events/${selected.id}/registrations`,
                            session.csrf_token,
                            { track_id: trackID },
                          ),
                        "Registration submitted.",
                      )
                    }
                  >
                    Register for event
                  </button>
                </div>
              )}

              {selected.registration_state !== "none" && (
                <div className="grid gap-3 rounded-xl border border-hairline bg-canvas p-4">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <h3 className="m-0 text-base font-semibold">Team formation</h3>
                    {selected.team_id && (
                      <button
                        type="button"
                        disabled={busy}
                        className={dangerBtn}
                        onClick={() =>
                          void act(
                            () =>
                              api(
                                `/api/v1/events/${selected.id}/teams/leave`,
                                session.csrf_token,
                                {},
                              ),
                            "You left the event team.",
                          )
                        }
                      >
                        Leave team
                      </button>
                    )}
                  </div>

                  {!selected.team_id && (
                    <div className="grid gap-4 md:grid-cols-2">
                      <div className="grid gap-2.5">
                        <label className={fieldLabel}>
                          New team name
                          <input
                            value={teamName}
                            onChange={(e) => setTeamName(e.target.value)}
                            placeholder="Campus Transit Team"
                            maxLength={100}
                            className={inputClass}
                          />
                        </label>
                        <div>
                          <button
                            type="button"
                            disabled={busy}
                            className={secondaryBtn}
                            onClick={() =>
                              void act(async () => {
                                const result = await api<{ join_code: string }>(
                                  `/api/v1/events/${selected.id}/teams`,
                                  session.csrf_token,
                                  { name: teamName.trim() || "My team" },
                                );
                                setNewJoinCode(result.join_code);
                              }, "Team created.")
                            }
                          >
                            Create team
                          </button>
                        </div>
                      </div>

                      <div className="grid gap-2.5">
                        <label className={fieldLabel}>
                          Team join code
                          <input
                            value={joinCode}
                            onChange={(e) => setJoinCode(e.target.value)}
                            placeholder="Paste code from teammate"
                            className={inputClass}
                          />
                        </label>
                        <div>
                          <button
                            type="button"
                            disabled={busy || !joinCode.trim()}
                            className={secondaryBtn}
                            onClick={() =>
                              void act(
                                () =>
                                  api(
                                    `/api/v1/events/${selected.id}/teams/join`,
                                    session.csrf_token,
                                    { join_code: joinCode.trim() },
                                  ),
                                "Joined team.",
                              )
                            }
                          >
                            Join team
                          </button>
                        </div>
                      </div>
                    </div>
                  )}

                  {newJoinCode && (
                    <p
                      role="status"
                      className="m-0 rounded-xl border border-link/35 bg-raised p-3.5 text-sm"
                    >
                      Share this one-time team code with registered teammates:{" "}
                      <code className="select-all font-mono font-semibold">{newJoinCode}</code>
                    </p>
                  )}
                </div>
              )}

              {selected.team_id && (
                <div className="grid gap-3 rounded-xl border border-hairline bg-canvas p-4">
                  <h3 className="m-0 text-base font-semibold">Project submission</h3>
                  <label className={fieldLabel} htmlFor="event-summary">
                    Summary of what your team built
                    <textarea
                      id="event-summary"
                      value={summary}
                      onChange={(e) => setSummary(e.target.value)}
                      maxLength={4000}
                      className="min-h-24 w-full resize-y rounded-lg border border-control bg-surface p-3 text-sm text-on-surface"
                      placeholder="Describe the project outcome, architecture, and what judges should review."
                    />
                  </label>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <label className={fieldLabel}>
                      Project link (optional)
                      <input
                        type="url"
                        value={projectURL}
                        onChange={(e) => setProjectURL(e.target.value)}
                        placeholder="https://peergit.example/projects/..."
                        className={inputClass}
                      />
                    </label>
                    <label className={fieldLabel}>
                      Demo URL (optional)
                      <input
                        type="url"
                        value={demoURL}
                        onChange={(e) => setDemoURL(e.target.value)}
                        placeholder="https://demo.example"
                        className={inputClass}
                      />
                    </label>
                  </div>
                  <div>
                    <button
                      type="button"
                      disabled={busy || !summary.trim()}
                      className={primaryBtn}
                      onClick={() => void act(submitReceipt, "Event submission receipt recorded.")}
                    >
                      Submit event receipt
                    </button>
                  </div>
                </div>
              )}

              {submissions.length > 0 && (
                <div className="grid gap-2.5">
                  <h3 className="m-0 text-base font-semibold">Your submission receipts</h3>
                  {submissions.map((row) => (
                    <article
                      key={row.id}
                      className="grid gap-1.5 rounded-xl border border-hairline bg-raised p-4 text-sm"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <code className="font-mono text-xs">
                          Receipt {row.receipt_sha256.slice(0, 16)}…
                        </code>
                        <div className="flex flex-wrap gap-1.5">
                          <Pill label={row.on_time ? "On time" : "Late"} />
                          <Pill label={row.verification_state} />
                        </div>
                      </div>
                      <span className="text-xs text-muted">
                        Received {formatDateTime(row.received_at)}
                      </span>
                      {row.result_label && selected.results_published_at && (
                        <p className="m-0 font-semibold text-success">
                          Result: {row.result_label}
                          {row.result_feedback ? ` — ${row.result_feedback}` : ""}
                        </p>
                      )}
                    </article>
                  ))}
                </div>
              )}
            </div>
          )}
        </section>
      ) : (
        <>
          {managed.length > 0 && (
            <section className="grid gap-3" aria-labelledby="managed-events-title">
              <div className="flex items-center justify-between gap-2">
                <h2 id="managed-events-title" className="m-0 text-lg font-semibold">
                  Events you organize
                </h2>
                <span className="text-xs font-medium text-muted tabular-nums">
                  {managed.length} {managed.length === 1 ? "event" : "events"}
                </span>
              </div>
              <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
                {managed.map((event) => (
                  <article
                    key={event.id}
                    className="flex flex-col justify-between gap-3 rounded-2xl border border-hairline bg-surface p-5"
                  >
                    <div className="grid gap-1.5">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <Pill label={event.state} />
                        <span className="text-xs text-muted">{event.organization}</span>
                      </div>
                      <h3 className="m-0 text-base font-semibold">{event.title}</h3>
                      <span className="text-xs text-muted">
                        Starts {formatDateTime(event.starts_at)}
                      </span>
                    </div>
                    <div>
                      <button
                        type="button"
                        className={secondaryBtn}
                        onClick={() => void open(event.id)}
                      >
                        Manage event →
                      </button>
                    </div>
                  </article>
                ))}
              </div>
            </section>
          )}

          {loading ? (
            <p className="m-0 text-sm text-muted" role="status">
              Loading events…
            </p>
          ) : (
            <section className="grid gap-3" aria-label="Published campus events">
              <h2 className="m-0 text-lg font-semibold">Published events</h2>
              {items.length === 0 ? (
                <div className="grid min-h-48 content-center justify-items-center gap-2 rounded-2xl border border-dashed border-control bg-surface p-8 text-center">
                  <p className="m-0 text-base font-semibold">No upcoming events are published.</p>
                  <p className="m-0 max-w-[50ch] text-sm text-muted">
                    Published campus hackathons, showcases, and club events will appear here when
                    opened.
                  </p>
                </div>
              ) : (
                <div className="grid gap-4 md:grid-cols-2">
                  {items.map((item) => (
                    <article
                      key={item.id}
                      className="flex flex-col justify-between gap-4 rounded-2xl border border-hairline bg-surface p-5 sm:p-6"
                    >
                      <div className="grid gap-2">
                        <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted">
                          <span>Starts {formatDateTime(item.starts_at)}</span>
                          <span className="tabular-nums">
                            {item.capacity} seats · teams {item.team_min}–{item.team_max}
                          </span>
                        </div>
                        <h3 className="m-0 text-xl font-semibold leading-6">{item.title}</h3>
                        <p className="m-0 text-sm leading-6 text-muted">{item.summary}</p>
                      </div>
                      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-hairline pt-3">
                        <span className="text-xs text-muted">
                          Registration closes {formatDateTime(item.registration_closes_at)}
                        </span>
                        <button
                          type="button"
                          className={secondaryBtn}
                          onClick={() => void open(item.id)}
                        >
                          View event →
                        </button>
                      </div>
                    </article>
                  ))}
                </div>
              )}
            </section>
          )}
        </>
      )}
    </div>
  );
}
