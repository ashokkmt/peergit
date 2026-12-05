"use client";

import { useEffect, useId, useState, type FormEvent, type ReactNode } from "react";
import { fetchSession, readApiEnvelope } from "@/lib/http";

const root = "/api/v1/academic/pbl";
const buttonPrimary =
  "inline-flex min-h-10 cursor-pointer items-center justify-center rounded-lg border border-primary bg-primary px-3.5 py-2 text-[13px] font-semibold text-on-primary hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link disabled:cursor-not-allowed disabled:opacity-55";
const button =
  "inline-flex min-h-10 cursor-pointer items-center justify-center rounded-lg border border-control bg-surface px-3.5 py-2 text-[13px] font-medium text-on-surface hover:bg-raised focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link disabled:cursor-not-allowed disabled:opacity-55";
const field =
  "min-h-10 min-w-0 w-full rounded-lg border border-control bg-canvas px-3 py-2 text-sm text-on-surface placeholder:text-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link";
const stageNames = ["Idea presentation", "Phase 1", "Phase 2", "Phase 3"];

type Member = { id: string; name: string; section: string; user_id?: string; roll_number?: string };
type Checkpoint = {
  stage: number;
  sha: string;
  deadline: string;
  receipt_at: string;
  capture_state: string;
  archive_sha256?: string;
  feedback: string;
};
type Team = {
  id: string;
  offering_id: string;
  title: string;
  confirmed: boolean;
  is_leader: boolean;
  can_review: boolean;
  is_member: boolean;
  faculty_name: string;
  project_id?: string;
  idea: string;
  idea_state: string;
  idea_feedback: string;
  members: Member[];
  attendance: { student_id: string; stage: number; present: boolean }[];
  checkpoints: Checkpoint[];
};
type Offering = {
  id: string;
  course: string;
  course_code: string;
  term: string;
  closes_at: string;
  eligible: boolean;
  eligible_course_of_study: string;
  eligible_academic_year: number | null;
  eligible_semester: number | null;
  can_change_audience: boolean;
};
type Workspace = {
  coordinator: boolean;
  audit_access: boolean;
  offerings: Offering[];
  teams: Team[];
};
type Choice = { id: string; label: string };
type Catalog = { courses: Choice[]; terms: Choice[]; faculty: Choice[]; cohorts: Choice[] };
type Repository = {
  state: string;
  mode: string;
  can_provision: boolean;
  can_git: boolean;
  clone_url?: string;
  storage_limit_kib: number;
  project_id?: string;
  campus_visible?: boolean;
};
type Source = { id: number; installation_id: string; full_name: string };
type Credential = { username: string; password: string; expires_at: string };
type Branch = { name: string; commit: { id: string } };
type FileEntry = { path: string; name: string; type: string; content?: string; encoding?: string };

async function read<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, { ...init, cache: "no-store" });
  if (res.status === 204) return undefined as T;
  const result = await readApiEnvelope<T>(res, "This PBL request could not be completed.");
  if (!res.ok || !result.data || result.error) {
    throw new Error(result.error?.message ?? "This PBL request could not be completed.");
  }
  return result.data;
}

function stateBadgeClass(value: string): string {
  const normalized = value.toLowerCase();
  if (["ready", "verified", "approved", "confirmed", "active", "merged"].includes(normalized)) {
    return "border-success/35 bg-success/10 text-success";
  }
  if (
    ["queued", "awaiting_authorization", "submitted", "revise", "pending", "provisioning"].includes(
      normalized,
    )
  ) {
    return "border-warning/35 bg-warning/10 text-warning";
  }
  if (["failed", "closed", "rejected"].includes(normalized)) {
    return "border-danger/35 bg-danger/10 text-danger";
  }
  return "border-hairline bg-raised text-muted";
}

function Badge({ value }: { value: string }) {
  return (
    <span
      className={`inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-semibold capitalize ${stateBadgeClass(
        value,
      )}`}
    >
      {value.replaceAll("_", " ")}
    </span>
  );
}

function CopyButton({ value, label }: { value: string; label: string }) {
  const [copied, setCopied] = useState(false);

  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  }

  return (
    <button
      type="button"
      onClick={() => void copy()}
      aria-label={copied ? `Copied ${label}` : `Copy ${label}`}
      className="inline-flex min-h-7 shrink-0 cursor-pointer items-center rounded border border-hairline bg-surface px-2 py-0.5 text-xs font-medium text-on-surface hover:bg-raised focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link"
    >
      {copied ? "Copied" : "Copy"}
    </button>
  );
}

function Panel({
  title,
  description,
  step,
  children,
}: {
  title: string;
  description?: string;
  step?: string;
  children: ReactNode;
}) {
  return (
    <section className="grid min-w-0 gap-3.5 rounded-2xl border border-hairline bg-surface p-5 sm:p-6">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h2 className="m-0 font-display text-lg font-semibold leading-6">{title}</h2>
          {description && <p className="mb-0 mt-1 text-xs leading-5 text-muted">{description}</p>}
        </div>
        {step && (
          <span className="shrink-0 rounded-full border border-hairline bg-raised px-2.5 py-0.5 text-[11px] font-semibold text-link">
            {step}
          </span>
        )}
      </div>
      {children}
    </section>
  );
}

function Field({
  label,
  name,
  type = "text",
  maxLength,
  required = true,
  defaultValue,
}: {
  label: string;
  name: string;
  type?: string;
  maxLength?: number;
  required?: boolean;
  defaultValue?: string;
}) {
  return (
    <label className="grid min-w-0 gap-1.5 text-[13px] font-medium text-on-surface">
      {label}
      <input
        className={field}
        name={name}
        type={type}
        maxLength={maxLength}
        required={required}
        defaultValue={defaultValue}
      />
    </label>
  );
}

function Select({
  label,
  name,
  items,
}: {
  label: string;
  name: string;
  items: { id: string; label: string }[];
}) {
  const id = useId();
  return (
    <div className="grid min-w-0 gap-1.5 text-[13px] font-medium text-on-surface">
      <label htmlFor={id}>{label}</label>
      <select id={id} name={name} className={field} required defaultValue="">
        <option value="">Choose {label.toLowerCase()}</option>
        {items.map((item) => (
          <option key={item.id} value={item.id}>
            {item.label}
          </option>
        ))}
      </select>
    </div>
  );
}

type Action = <T>(path: string, method: string, data?: unknown) => Promise<T>;
type FormAction = (
  event: FormEvent<HTMLFormElement>,
  action: (data: FormData) => Promise<unknown>,
  message: string,
) => void;

export function PBLWorkspace({
  mode = "student",
}: {
  mode?: "student" | "coordinator" | "mentor" | "audit";
}) {
  const [data, setData] = useState<Workspace>();
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [csrf, setCSRF] = useState("");
  const [selected, setSelected] = useState("");
  const [catalog, setCatalog] = useState<Catalog>();
  const [registrationSize, setRegistrationSize] = useState(1);

  async function load() {
    setError("");
    setLoading(true);
    try {
      const [session, workspace] = await Promise.all([
        fetchSession().then((res) =>
          readApiEnvelope<{ csrf_token?: string }>(res, "Sign in to continue."),
        ),
        read<Workspace>(root),
      ]);
      setCSRF(session.data?.csrf_token ?? "");
      setData(workspace);
      if (mode === "coordinator" && !workspace.coordinator) {
        throw new Error(
          "Verify your authenticator or check your coordinator access, then reload this page.",
        );
      }
      if (mode === "coordinator") {
        setCatalog(await read<Catalog>(root + "/setup"));
      }
    } catch (reason) {
      setData(undefined);
      setError(reason instanceof Error ? reason.message : "Could not load PBL.");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load();
  }, []);

  const action: Action = (path, method, payload) =>
    read(path, {
      method,
      headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
      body: payload === undefined ? undefined : JSON.stringify(payload),
    });

  const submit: FormAction = (e, operation, message) => {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    setError("");
    setStatus("");
    void operation(form)
      .then(async () => {
        setStatus(message);
        await load();
      })
      .catch((reason: unknown) =>
        setError(reason instanceof Error ? reason.message : "The action failed."),
      );
  };

  const audit = mode === "audit" && data?.audit_access === true;
  const teams =
    data?.teams.filter((item) =>
      mode === "audit"
        ? audit
        : mode === "coordinator" ||
          (mode === "mentor" ? item.can_review : item.is_member || item.is_leader),
    ) ?? [];
  const team = teams.find((item) => item.id === selected) ?? teams[0];
  const offering = data?.offerings.find((item) => item.id === team?.offering_id);
  const coordinator = mode === "coordinator" && data?.coordinator === true;

  const headingTitle =
    mode === "audit"
      ? "PBL audit"
      : mode === "coordinator"
        ? "PBL coordination"
        : mode === "mentor"
          ? "Assigned PBL teams"
          : "Project-based learning";

  const headingSubtitle =
    mode === "audit"
      ? "Authorized campus-wide view of PBL rosters, checkpoint archives, and audit CSVs."
      : mode === "coordinator"
        ? "Prepare course-matched registrations, assign mentors, and monitor repository provisioning."
        : mode === "mentor"
          ? "Commit SHAs and capture states are tracked separately from attendance or mentor reviews."
          : "Register a verified team for matching open offerings, push coursework to Forgejo, and capture verified checkpoints.";

  const content = (
    <div className="grid min-w-0 gap-6">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          {mode === "student" && (
            <a href="/academics" className="text-sm font-medium text-link hover:underline">
              Courses and academics
            </a>
          )}
          <h1 className="m-0 font-display text-[clamp(1.5rem,2.5vw,2rem)] font-semibold leading-[1.19] tracking-[-0.015em]">
            {headingTitle}
          </h1>
          <p className="mb-0 mt-1 max-w-3xl text-sm leading-[21px] text-muted">{headingSubtitle}</p>
        </div>
        <button type="button" className={button} onClick={() => void load()} disabled={loading}>
          Refresh
        </button>
      </header>

      {error && (
        <p
          role="alert"
          className="m-0 rounded-xl border border-danger/40 bg-danger/10 px-4 py-3 text-sm font-medium text-danger"
        >
          {error}
        </p>
      )}
      {status && (
        <p
          role="status"
          aria-live="polite"
          className="m-0 rounded-xl border border-success/40 bg-success/10 px-4 py-3 text-sm font-medium text-success"
        >
          {status}
        </p>
      )}
      {loading && !data && (
        <p role="status" className="m-0 text-sm text-muted">
          Loading PBL workspace…
        </p>
      )}

      {data && (
        <>
          {coordinator && (
            <section
              aria-label="Course-matched eligibility contract"
              className="rounded-2xl border border-hairline bg-surface p-4 text-xs leading-5 text-muted sm:px-5"
            >
              <strong className="mr-1.5 text-on-surface">Eligibility rule:</strong>
              A verified student&apos;s saved <code className="font-mono">Course of study</code> and{" "}
              <code className="font-mono">Academic year</code> (plus optional semester) are matched
              case-insensitively on publish. Academic cohort enrollment is kept separate and is not
              required for PBL registration.
            </section>
          )}

          <div className="grid min-w-0 gap-5 lg:grid-cols-2">
            {coordinator && catalog && (
              <CoordinatorSetup catalog={catalog} csrf={csrf} action={action} submit={submit} />
            )}

            {coordinator && catalog && (
              <Panel
                title="Publish registration"
                step="Step 3"
                description="Match students by Course of study, academic year, and optional semester."
              >
                <form
                  className="grid gap-3 sm:grid-cols-2"
                  onSubmit={(e) =>
                    submit(
                      e,
                      (form) =>
                        action(root + "/offerings", "POST", {
                          course_id: form.get("course_id"),
                          term_id: form.get("term_id"),
                          eligible_course_of_study: form.get("eligible_course_of_study"),
                          eligible_academic_year: Number(form.get("eligible_academic_year")),
                          eligible_semester: form.get("eligible_semester")
                            ? Number(form.get("eligible_semester"))
                            : null,
                          ...Object.fromEntries(
                            ["closes_at", "phase_one_due", "phase_two_due", "phase_three_due"].map(
                              (key) => [key, new Date(String(form.get(key))).toISOString()],
                            ),
                          ),
                        }),
                      "Registrations opened.",
                    )
                  }
                >
                  <Select label="Subject" name="course_id" items={catalog.courses} />
                  <Select label="Term" name="term_id" items={catalog.terms} />
                  <Field
                    label="Eligible course of study"
                    name="eligible_course_of_study"
                    maxLength={120}
                  />
                  <Field
                    label="Eligible year"
                    name="eligible_academic_year"
                    type="number"
                  />
                  <Field
                    label="Eligible semester (optional)"
                    name="eligible_semester"
                    type="number"
                    required={false}
                  />
                  {["closes_at", "phase_one_due", "phase_two_due", "phase_three_due"].map(
                    (key, index) => (
                      <Field
                        key={key}
                        label={
                          [
                            "Registration closes",
                            "Phase 1 deadline",
                            "Phase 2 deadline",
                            "Phase 3 deadline",
                          ][index]
                        }
                        name={key}
                        type="datetime-local"
                      />
                    ),
                  )}
                  <div className="sm:col-span-2">
                    <button type="submit" className={buttonPrimary} disabled={!csrf}>
                      Publish form
                    </button>
                  </div>
                </form>
              </Panel>
            )}

            {coordinator && data.offerings.some((o) => o.can_change_audience) && (
              <Panel
                title="Set audience for published forms"
                step="Editable until registration"
                description="Set the program and year whose students can register. Audience locks once a team registers."
              >
                <div className="grid gap-3">
                  {data.offerings
                    .filter((o) => o.can_change_audience)
                    .map((o) => (
                      <form
                        key={o.id}
                        className="grid gap-3 rounded-xl border border-hairline bg-canvas p-4 sm:grid-cols-2"
                        onSubmit={(e) =>
                          submit(
                            e,
                            (form) =>
                              action(root + "/offerings/" + o.id + "/audience", "PUT", {
                                eligible_course_of_study: form.get("eligible_course_of_study"),
                                eligible_academic_year: Number(form.get("eligible_academic_year")),
                                eligible_semester: form.get("eligible_semester")
                                  ? Number(form.get("eligible_semester"))
                                  : null,
                              }),
                            "Form audience saved.",
                          )
                        }
                      >
                        <p className="m-0 text-sm font-semibold sm:col-span-2">
                          {o.course_code} · {o.course} · {o.term}
                        </p>
                        <Field
                          label="Eligible course of study"
                          name="eligible_course_of_study"
                          maxLength={120}
                          defaultValue={o.eligible_course_of_study}
                        />
                        <Field
                          label="Eligible year"
                          name="eligible_academic_year"
                          type="number"
                          defaultValue={
                            o.eligible_academic_year ? String(o.eligible_academic_year) : ""
                          }
                        />
                        <Field
                          label="Eligible semester (optional)"
                          name="eligible_semester"
                          type="number"
                          required={false}
                          defaultValue={
                            o.eligible_semester ? String(o.eligible_semester) : ""
                          }
                        />
                        <div className="self-end">
                          <button type="submit" className={button} disabled={!csrf}>
                            Save audience
                          </button>
                        </div>
                      </form>
                    ))}
                </div>
              </Panel>
            )}

            {mode === "student" && (
              <Panel
                title="Register a team"
                description="Only open forms matching your course of study and academic year are available. Some forms also require a specific semester."
              >
                <form
                  className="grid gap-3"
                  onSubmit={(e) =>
                    submit(
                      e,
                      (form) =>
                        action(root + "/offerings/" + form.get("offering") + "/teams", "POST", {
                          title: form.get("title"),
                          members: Array.from({ length: registrationSize }, (_, index) => ({
                            name: form.get(`name_${index}`),
                            roll_number: form.get(`roll_${index}`),
                            section: form.get(`section_${index}`),
                          })),
                        }),
                      "Registration submitted.",
                    )
                  }
                >
                  <Select
                    label="Offering"
                    name="offering"
                    items={data.offerings
                      .filter((o) => o.eligible && new Date(o.closes_at) > new Date())
                      .map((o) => ({
                        id: o.id,
                        label: `${o.course_code} · ${o.eligible_course_of_study} year ${
                          o.eligible_academic_year ?? "any"
                        }${o.eligible_semester ? ` semester ${o.eligible_semester}` : ""} · ${
                          o.term
                        }`,
                      }))}
                  />
                  <Field label="Team project name" name="title" maxLength={120} />
                  {Array.from({ length: registrationSize }, (_, index) => (
                    <fieldset
                      key={index}
                      className="grid gap-2.5 rounded-xl border border-hairline bg-canvas p-3.5 sm:grid-cols-3"
                    >
                      <legend className="px-1.5 text-xs font-semibold text-on-surface">
                        {index === 0 ? "Team leader" : `Member ${index + 1}`}
                      </legend>
                      <Field label="Student name" name={`name_${index}`} maxLength={120} />
                      <Field label="Roll number" name={`roll_${index}`} maxLength={40} />
                      <Field label="Section" name={`section_${index}`} maxLength={40} />
                    </fieldset>
                  ))}
                  <div className="flex flex-wrap gap-2">
                    <button
                      type="button"
                      className={button}
                      disabled={registrationSize >= 12}
                      onClick={() => setRegistrationSize((size) => size + 1)}
                    >
                      Add member
                    </button>
                    {registrationSize > 1 && (
                      <button
                        type="button"
                        className={button}
                        onClick={() => setRegistrationSize((size) => size - 1)}
                      >
                        Remove last member
                      </button>
                    )}
                    <button type="submit" className={buttonPrimary} disabled={!csrf}>
                      Submit roster
                    </button>
                  </div>
                </form>
              </Panel>
            )}
          </div>

          {team ? (
            <div className="grid min-w-0 gap-5">
              <div className="rounded-2xl border border-hairline bg-surface p-4 sm:p-5">
                <label className="grid gap-1.5 text-[13px] font-semibold text-on-surface">
                  Team
                  <select
                    className={field}
                    value={team.id}
                    onChange={(e) => setSelected(e.target.value)}
                  >
                    {teams.map((item) => (
                      <option key={item.id} value={item.id}>
                        {item.title} ·{" "}
                        {data.offerings.find((o) => o.id === item.offering_id)?.course_code}
                      </option>
                    ))}
                  </select>
                </label>
              </div>
              <TeamPanel
                key={team.id}
                team={team}
                offering={offering}
                action={action}
                submit={submit}
                coordinator={coordinator}
                audit={audit}
                faculty={catalog?.faculty ?? []}
              />
            </div>
          ) : (
            <p className="m-0 rounded-2xl border border-hairline bg-surface p-5 text-sm text-muted">
              {mode === "audit" && !audit ? (
                <>
                  Verify as a campus administrator in{" "}
                  <a href="/account/settings" className="text-link underline">
                    Account settings
                  </a>
                  , then refresh this page.
                </>
              ) : (
                "No teams are assigned or available to this account yet."
              )}
            </p>
          )}
        </>
      )}
    </div>
  );

  if (mode === "student") {
    return (
      <main id="main-content" className="mx-auto grid w-full max-w-6xl gap-5 px-4 py-6 sm:px-6">
        {content}
      </main>
    );
  }

  return content;
}

function CoordinatorSetup({
  catalog,
  csrf,
  action,
  submit,
}: {
  catalog: Catalog;
  csrf: string;
  action: Action;
  submit: FormAction;
}) {
  return (
    <>
      <Panel title="Create a PBL course" step="Step 1">
        <form
          className="grid gap-3"
          onSubmit={(e) =>
            submit(
              e,
              (form) => action(root + "/courses", "POST", Object.fromEntries(form)),
              "PBL course created.",
            )
          }
        >
          <div className="grid gap-3 sm:grid-cols-[140px_minmax(0,1fr)]">
            <Field label="Course code" name="code" maxLength={40} />
            <Field label="Course title" name="title" maxLength={160} />
          </div>
          <Field label="Description" name="description" required={false} maxLength={1000} />
          <div>
            <button type="submit" className={buttonPrimary} disabled={!csrf}>
              Create course
            </button>
          </div>
        </form>
      </Panel>

      <Panel title="Set up a term" step="Step 2">
        <form
          className="grid gap-3 sm:grid-cols-2"
          onSubmit={(e) =>
            submit(
              e,
              (form) => action(root + "/terms", "POST", Object.fromEntries(form)),
              "Term created.",
            )
          }
        >
          <div className="sm:col-span-2">
            <Field label="Term name" name="label" maxLength={120} />
          </div>
          <Field label="Starts on" name="starts_at" type="date" />
          <Field label="Ends on" name="ends_at" type="date" />
          <div className="sm:col-span-2">
            <button type="submit" className={buttonPrimary} disabled={!csrf}>
              Create term
            </button>
          </div>
        </form>
      </Panel>

      <Panel
        title="Create a PBL cohort"
        description="Optional cohort container for other academic tracking; separate from course-matched PBL registration."
      >
        <form
          className="grid gap-3"
          onSubmit={(e) =>
            submit(
              e,
              (form) =>
                action(root + "/courses/" + form.get("course_id") + "/cohorts", "POST", {
                  term_id: form.get("term_id"),
                  label: form.get("label"),
                }),
              "Cohort created.",
            )
          }
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <Select label="Course" name="course_id" items={catalog.courses} />
            <Select label="Term" name="term_id" items={catalog.terms} />
          </div>
          <Field label="Cohort name" name="label" maxLength={120} />
          <div>
            <button type="submit" className={button} disabled={!csrf}>
              Create cohort
            </button>
          </div>
        </form>
      </Panel>

      <Panel
        title="Enroll a verified student"
        description="Adds a verified student handle into an academic cohort."
      >
        <form
          className="grid gap-3"
          onSubmit={(e) =>
            submit(
              e,
              (form) =>
                action(root + "/cohorts/" + form.get("cohort_id") + "/enrollments", "POST", {
                  handle: form.get("handle"),
                }),
              "Student enrolled.",
            )
          }
        >
          <Select label="Cohort" name="cohort_id" items={catalog.cohorts} />
          <Field label="Student handle" name="handle" maxLength={30} />
          <div>
            <button type="submit" className={button} disabled={!csrf}>
              Enroll student
            </button>
          </div>
        </form>
      </Panel>
    </>
  );
}

function TeamPanel({
  team,
  offering,
  action,
  submit,
  coordinator,
  audit,
  faculty,
}: {
  team: Team;
  offering?: Offering;
  action: Action;
  submit: FormAction;
  coordinator: boolean;
  audit: boolean;
  faculty: { id: string; label: string }[];
}) {
  const banner = root + "/teams/" + team.id;
  const [roomError, setRoomError] = useState("");

  const openRoom = async (scope: string) => {
    setRoomError("");
    try {
      const room = await action<{ id: string }>(banner + "/rooms/" + scope, "POST", {});
      window.location.assign("/messages/" + room.id);
    } catch (reason) {
      setRoomError(reason instanceof Error ? reason.message : "This room is unavailable.");
    }
  };

  return (
    <div className="grid min-w-0 gap-5">
      <Panel
        title={team.title}
        description={[
          offering?.course,
          offering?.term,
          team.faculty_name || "Mentor unassigned",
        ]
          .filter(Boolean)
          .join(" · ")}
      >
        <div className="flex flex-wrap items-center gap-2">
          <Badge value={team.confirmed ? "confirmed" : "pending"} />
          {team.idea_state && <Badge value={team.idea_state} />}
        </div>

        <ul className="m-0 grid list-none divide-y divide-hairline rounded-xl border border-hairline bg-canvas p-0 text-sm">
          {team.members.map((m) => (
            <li key={m.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5">
              <span className="font-medium text-on-surface">{m.name}</span>
              <span className="font-mono text-xs text-muted">
                {m.section}
                {m.roll_number ? ` · ${m.roll_number}` : ""}
              </span>
            </li>
          ))}
        </ul>

        {coordinator && !team.confirmed && (
          <p className="m-0 border-t border-hairline pt-4 text-sm text-muted">
            Confirm this registration from the PBL registrations tab after reviewing the submitted roster.
          </p>
        )}

        {coordinator && team.confirmed && (
          <form
            className="grid gap-3 border-t border-hairline pt-4 sm:grid-cols-[1fr_auto] sm:items-end"
            onSubmit={(e) =>
              submit(
                e,
                (form) =>
                  action(banner + "/faculty", "PUT", { faculty_id: form.get("faculty") }),
                "Faculty assignment saved.",
              )
            }
          >
            <Select label="Faculty" name="faculty" items={faculty} />
            <button type="submit" className={buttonPrimary}>
              {team.faculty_name ? "Replace mentor" : "Assign faculty"}
            </button>
          </form>
        )}

        {team.confirmed && (team.can_review || team.is_member) && (
          <div className="flex flex-wrap gap-2 border-t border-hairline pt-4">
            <button type="button" className={button} onClick={() => void openRoom("team")}>
              Open team room
            </button>
            {team.faculty_name && (
              <button type="button" className={button} onClick={() => void openRoom("faculty")}>
                Open faculty group
              </button>
            )}
          </div>
        )}
        {roomError && (
          <p role="alert" className="m-0 text-sm text-danger">
            {roomError}
          </p>
        )}
      </Panel>

      {team.is_leader && !team.confirmed && (
        <GitPanel banner={banner} action={action} leader confirmed={false} />
      )}

      {team.confirmed && (audit || team.can_review || team.is_member) && (
        <>
          <GitPanel banner={banner} action={action} leader={team.is_leader} confirmed />

          <Panel title="Project idea">
            <div className="flex items-center gap-2">
              <Badge value={team.idea_state === "revise" ? "Revision requested" : team.idea_state} />
            </div>
            {team.idea && <p className="m-0 whitespace-pre-wrap break-words text-sm">{team.idea}</p>}
            {team.idea_feedback && (
              <p className="m-0 whitespace-pre-wrap break-words rounded-xl border border-hairline bg-canvas p-3 text-sm text-muted">
                {team.idea_feedback}
              </p>
            )}
            {team.is_leader && ["draft", "revise"].includes(team.idea_state) && (
              <form
                className="grid gap-3"
                onSubmit={(e) =>
                  submit(
                    e,
                    (form) => action(banner + "/idea", "POST", { idea: form.get("idea") }),
                    "Idea submitted.",
                  )
                }
              >
                <label className="grid gap-1.5 text-[13px] font-medium">
                  Idea description
                  <textarea
                    name="idea"
                    className={field}
                    required
                    maxLength={4000}
                    rows={4}
                    defaultValue={team.idea}
                  />
                </label>
                <div>
                  <button type="submit" className={buttonPrimary}>
                    Submit idea
                  </button>
                </div>
              </form>
            )}
            {team.can_review && team.idea_state === "submitted" && (
              <form
                className="grid gap-3 border-t border-hairline pt-4"
                onSubmit={(e) =>
                  submit(
                    e,
                    (form) =>
                      action(banner + "/idea", "PUT", {
                        decision: form.get("decision"),
                        feedback: form.get("feedback"),
                      }),
                    "Idea review saved.",
                  )
                }
              >
                <div className="grid gap-3 sm:grid-cols-2">
                  <Select
                    name="decision"
                    label="Decision"
                    items={[
                      { id: "approved", label: "Approve" },
                      { id: "revise", label: "Request revision" },
                    ]}
                  />
                  <Field label="Feedback" name="feedback" maxLength={2000} required={false} />
                </div>
                <div>
                  <button type="submit" className={buttonPrimary}>
                    Save idea review
                  </button>
                </div>
              </form>
            )}
          </Panel>

          <Panel
            title="Attendance and checkpoints"
            description="Commit SHAs and capture/archive states are reported separately from attendance records."
          >
            {(audit || team.can_review) && (
              <div>
                <a className="text-sm font-medium text-link hover:underline" href={banner + "/audit.csv"}>
                  Download team audit CSV
                </a>
              </div>
            )}

            {team.attendance.length > 0 && (
              <ul className="m-0 grid list-none divide-y divide-hairline rounded-xl border border-hairline bg-canvas p-0 text-sm">
                {team.attendance.map((a) => (
                  <li
                    key={`${a.student_id}-${a.stage}`}
                    className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5"
                  >
                    <span>
                      {team.members.find((m) => m.user_id === a.student_id)?.name} ·{" "}
                      {stageNames[a.stage]}
                    </span>
                    <Badge value={a.present ? "Present" : "Absent"} />
                  </li>
                ))}
              </ul>
            )}

            {team.can_review && (
              <form
                className="grid gap-3 sm:grid-cols-3"
                onSubmit={(e) =>
                  submit(
                    e,
                    (form) =>
                      action(banner + "/attendance", "PUT", {
                        student_id: form.get("student"),
                        stage: Number(form.get("stage")),
                        present: form.get("attendance") === "present",
                      }),
                    "Attendance saved.",
                  )
                }
              >
                <Select
                  label="Student"
                  name="student"
                  items={team.members.flatMap((m) =>
                    m.user_id ? [{ id: m.user_id, label: m.name }] : [],
                  )}
                />
                <Select
                  label="Stage"
                  name="stage"
                  items={stageNames.map((label, index) => ({ id: String(index), label }))}
                />
                <Select
                  label="Attendance"
                  name="attendance"
                  items={[
                    { id: "present", label: "Present" },
                    { id: "absent", label: "Absent" },
                  ]}
                />
                <div className="sm:col-span-3">
                  <button type="submit" className={button}>
                    Save attendance
                  </button>
                </div>
              </form>
            )}

            {team.is_leader && team.idea_state === "approved" && team.project_id && (
              <form
                className="grid gap-3 border-t border-hairline pt-4 sm:grid-cols-2"
                onSubmit={(e) =>
                  submit(
                    e,
                    (form) =>
                      action(`${banner}/checkpoints/${form.get("stage")}`, "POST", {
                        sha: form.get("sha"),
                      }),
                    "Checkpoint receipt recorded.",
                  )
                }
              >
                <Select
                  label="Checkpoint"
                  name="stage"
                  items={stageNames.slice(1).map((label, index) => ({
                    id: String(index + 1),
                    label,
                  }))}
                />
                <Field label="Pushed commit SHA" name="sha" maxLength={40} />
                <div className="sm:col-span-2">
                  <button type="submit" className={buttonPrimary}>
                    Submit checkpoint
                  </button>
                </div>
              </form>
            )}

            {team.checkpoints.map((item) => (
              <div
                key={item.stage}
                className="grid min-w-0 gap-2 rounded-xl border border-hairline bg-canvas p-4 text-sm"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <strong className="font-display text-base">{stageNames[item.stage]}</strong>
                  <Badge value={item.capture_state} />
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <code className="break-all font-mono text-xs text-on-surface">{item.sha}</code>
                  <CopyButton value={item.sha} label="commit SHA" />
                </div>

                <p className="m-0 text-xs text-muted">
                  {new Date(item.receipt_at) <= new Date(item.deadline)
                    ? "Received on time"
                    : "Received after deadline"}{" "}
                  · {new Date(item.receipt_at).toLocaleString()}
                </p>

                {item.archive_sha256 && (
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-xs font-medium text-muted">Archive SHA-256:</span>
                    <code className="break-all font-mono text-xs text-on-surface">
                      {item.archive_sha256}
                    </code>
                    <CopyButton value={item.archive_sha256} label="archive checksum" />
                  </div>
                )}

                {item.capture_state === "verified" && (
                  <div>
                    <a
                      className="text-sm font-medium text-link hover:underline"
                      href={`${banner}/checkpoints/${item.stage}/download`}
                    >
                      Download verified archive
                    </a>
                  </div>
                )}

                {team.is_leader && item.capture_state === "failed" && (
                  <form
                    onSubmit={(e) =>
                      submit(
                        e,
                        () => action(`${banner}/checkpoints/${item.stage}/retry`, "POST", {}),
                        "Capture retried for the same commit.",
                      )
                    }
                  >
                    <button type="submit" className={button}>
                      Retry capture
                    </button>
                  </form>
                )}

                {item.feedback && (
                  <p className="m-0 whitespace-pre-wrap break-words rounded-lg border border-hairline bg-surface p-3 text-xs text-muted">
                    {item.feedback}
                  </p>
                )}

                {team.can_review && (
                  <form
                    className="grid gap-2 border-t border-hairline pt-3 sm:grid-cols-[1fr_auto] sm:items-end"
                    onSubmit={(e) =>
                      submit(
                        e,
                        (form) =>
                          action(`${banner}/checkpoints/${item.stage}`, "PUT", {
                            feedback: form.get("feedback"),
                          }),
                        "Checkpoint feedback saved.",
                      )
                    }
                  >
                    <Field
                      label="Checkpoint feedback"
                      name="feedback"
                      maxLength={2000}
                      defaultValue={item.feedback}
                      required={false}
                    />
                    <button type="submit" className={button}>
                      Save feedback
                    </button>
                  </form>
                )}
              </div>
            ))}
          </Panel>
        </>
      )}
    </div>
  );
}

function GitPanel({
  banner,
  action,
  leader,
  confirmed,
}: {
  banner: string;
  action: Action;
  leader: boolean;
  confirmed: boolean;
}) {
  const [repo, setRepo] = useState<Repository>();
  const [candidates, setCandidates] = useState<Source[]>([]);
  const [credential, setCredential] = useState<Credential>();
  const [message, setMessage] = useState("");
  const [problem, setProblem] = useState("");
  const [pending, setPending] = useState(false);
  const [showSources, setShowSources] = useState(false);

  const refresh = async () => {
    try {
      setRepo(await read<Repository>(banner + "/repository"));
    } catch (reason) {
      setRepo(undefined);
      setCredential(undefined);
      setProblem(reason instanceof Error ? reason.message : "Repository unavailable.");
    }
  };

  useEffect(() => {
    void refresh();
  }, [banner]);

  async function perform(run: () => Promise<unknown>) {
    setPending(true);
    setProblem("");
    try {
      await run();
    } catch (reason) {
      setProblem(reason instanceof Error ? reason.message : "Repository action failed.");
    } finally {
      setPending(false);
    }
  }

  async function provision(source?: Source) {
    const result = await action<{ authorization_url?: string }>(
      banner + "/repository",
      "POST",
      source ? { repository_id: source.id, installation_id: source.installation_id } : {},
    );
    if (result.authorization_url) window.location.assign(result.authorization_url);
    else {
      setMessage("Repository request recorded.");
      await refresh();
    }
  }

  const readinessSteps = [
    { key: "pending", label: confirmed ? "Registration confirmed" : "Coordinator review pending", done: confirmed },
    { key: "confirmed", label: "Repository created", done: Boolean(repo?.state && repo.state !== "unconfigured") },
    {
      key: "queued",
      label: repo?.state === "failed" ? "Failed · Retry available" : "Repository queued",
      failed: repo?.state === "failed",
      done: repo?.state === "ready",
    },
    { key: "ready", label: "Ready", done: repo?.state === "ready" },
  ];

  return (
    <Panel
      title="Private PeerGit repository"
      description={confirmed ? "Forgejo repositories are provisioned for this PBL team. Only the submitting leader's PeerGit account is linked by registration." : "Create the team's PeerGit repository now while the coordinator reviews it. Only the submitting leader's PeerGit account is linked by registration."}
    >
      <div
        aria-label="Repository readiness sequence"
        className="flex flex-wrap items-center gap-2 rounded-xl border border-hairline bg-canvas p-3 text-xs"
      >
        {readinessSteps.map((step, index) => (
          <span key={step.key} className="inline-flex items-center gap-2">
            {index > 0 && (
              <span aria-hidden="true" className="text-muted">
                →
              </span>
            )}
            <span
              className={`rounded-full border px-2.5 py-0.5 font-medium ${
                step.failed
                  ? "border-danger/35 bg-danger/10 text-danger"
                  : step.done
                    ? "border-success/35 bg-success/10 text-success"
                    : "border-hairline bg-surface text-muted"
              }`}
            >
              {step.label}
            </span>
          </span>
        ))}
      </div>

      {problem && (
        <p role="alert" className="m-0 text-sm text-danger">
          {problem}
        </p>
      )}
      {message && (
        <p role="status" className="m-0 text-sm text-success">
          {message}
        </p>
      )}

      {repo ? (
        <div className="flex flex-wrap items-center gap-2 text-sm text-muted">
          <Badge value={repo.state} />
          <span>Storage limit {repo.storage_limit_kib / 1024} MiB</span>
        </div>
      ) : (
        <p className="m-0 text-sm text-muted">No repository details available.</p>
      )}

      <div className="flex flex-wrap gap-2">
        {repo?.can_provision && ["unconfigured", "awaiting_authorization", "failed"].includes(repo.state) && (
          <>
            {(repo.state !== "failed" || repo.mode === "empty") && (
              <button
                className={buttonPrimary}
                disabled={pending}
                type="button"
                onClick={() => void perform(() => provision())}
              >
                {repo.state === "failed" ? "Retry creation" : "Create on PeerGit"}
              </button>
            )}
            {(repo.state !== "failed" || repo.mode === "github") && (
              <button
                className={button}
                disabled={pending}
                type="button"
                onClick={() =>
                  void perform(async () => {
                    setCandidates(
                      (await read<{ items: Source[] }>("/api/v1/me/github/repositories")).items,
                    );
                    setShowSources(true);
                  })
                }
              >
                Copy from GitHub
              </button>
            )}
          </>
        )}
        <button
          className={button}
          disabled={pending}
          type="button"
          onClick={() => void perform(refresh)}
        >
          Refresh repository
        </button>
      </div>

      {showSources && (
        <form
          className="grid gap-3 rounded-xl border border-hairline bg-canvas p-4"
          onSubmit={(e) => {
            e.preventDefault();
            const i = Number(new FormData(e.currentTarget).get("source"));
            if (candidates[i]) void perform(() => provision(candidates[i]));
          }}
        >
          <p className="m-0 text-sm text-muted">
            One-time copy of branches and tags. Issues, pull requests, settings, secrets, LFS
            objects, and submodules stay on GitHub.
          </p>
          {candidates.length ? (
            <>
              <Select
                name="source"
                label="GitHub repository"
                items={candidates.map((item, i) => ({ id: String(i), label: item.full_name }))}
              />
              <div>
                <button type="submit" className={buttonPrimary} disabled={pending}>
                  Authorize GitHub copy
                </button>
              </div>
            </>
          ) : (
            <a className="text-sm text-link hover:underline" href="/account/github">
              Refresh your GitHub connections
            </a>
          )}
        </form>
      )}

      {repo?.can_git && repo.clone_url && (
        <div className="grid gap-3 rounded-xl border border-hairline bg-canvas p-4">
          <div className="grid gap-1.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <label htmlFor="pbl-clone-url" className="text-[13px] font-medium text-on-surface">
                PeerGit clone URL
              </label>
              <CopyButton value={repo.clone_url} label="PeerGit clone URL" />
            </div>
            <input
              id="pbl-clone-url"
              className={`${field} font-mono`}
              readOnly
              value={repo.clone_url}
            />
          </div>
          <p className="m-0 text-xs text-muted">
            Use this remote for PBL pushes. For a new repository, push main first, then use pull
            requests to update it.
          </p>
          <div className="flex flex-wrap gap-2">
            <button
              className={buttonPrimary}
              disabled={pending}
              type="button"
              onClick={() =>
                void perform(async () => {
                  setCredential(await action<Credential>(banner + "/git-credential", "POST"));
                })
              }
            >
              Issue Git credential
            </button>
            <button
              className={button}
              disabled={pending}
              type="button"
              onClick={() =>
                void perform(async () => {
                  await action(banner + "/git-credential", "DELETE");
                  setCredential(undefined);
                  setMessage("Git credential revoked.");
                })
              }
            >
              Revoke credential
            </button>
          </div>
          {credential && (
            <div className="grid gap-2.5 rounded-xl border border-control bg-surface p-3.5">
              <p className="m-0 text-sm">
                Username <code className="font-mono">{credential.username}</code> · Expires{" "}
                {new Date(credential.expires_at).toLocaleString()}
              </p>
              <label className="grid gap-1.5 text-[13px] font-medium">
                One-time Git password
                <input className={`${field} font-mono`} value={credential.password} readOnly />
              </label>
              <button
                className={button}
                type="button"
                onClick={() => setCredential(undefined)}
              >
                Hide password
              </button>
            </div>
          )}
        </div>
      )}

      {repo?.state === "ready" && <SourceBrowser banner={banner} />}
      {repo?.state === "ready" && (
        <RepositoryWork banner={banner} action={action} canWrite={repo.can_git} leader={leader} />
      )}
      {repo?.state === "ready" && repo.can_provision && (
        <div className="flex flex-wrap items-center gap-3 border-t border-hairline pt-3">
          <button
            type="button"
            className={button}
            disabled={pending}
            onClick={() =>
              void perform(async () => {
                await action(banner + "/campus-card", "PUT", { visible: !repo.campus_visible });
                await refresh();
              })
            }
          >
            {repo.campus_visible ? "Hide campus card" : "Share campus card"}
          </button>
          <p className="m-0 text-xs text-muted">
            The card shows the project name and summary. Coursework and source stay private.
          </p>
        </div>
      )}
    </Panel>
  );
}

type WorkItem = {
  id: number;
  number: number;
  title: string;
  body?: string;
  state: string;
  merged?: boolean;
  user: { login: string };
  head?: { ref: string; sha: string };
  base?: { ref: string };
  assignees?: { login: string }[];
  labels?: { id: number; name: string }[];
};
type WorkList = {
  issues: WorkItem[] | null;
  pulls: WorkItem[] | null;
  labels: { id: number; name: string }[] | null;
  members: Record<string, string>;
};
type WorkDetail = { item: WorkItem; comments: WorkItem[] | null; reviews: WorkItem[] | null };

function RepositoryWork({
  banner,
  action,
  canWrite,
  leader,
}: {
  banner: string;
  action: Action;
  canWrite: boolean;
  leader: boolean;
}) {
  const [work, setWork] = useState<WorkList>();
  const [kind, setKind] = useState<"issues" | "pulls">("issues");
  const [detail, setDetail] = useState<WorkDetail>();
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const [branches, setBranches] = useState<{ branches: Branch[]; default_branch: string }>();
  const route = banner + "/work";

  async function perform(fn: () => Promise<void>) {
    setError("");
    setPending(true);
    try {
      await fn();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Repository work is unavailable.");
    } finally {
      setPending(false);
    }
  }

  const choose = async (number: number, selected = kind) => {
    setDetail(
      await read<WorkDetail>(
        route + "?" + new URLSearchParams({ kind: selected, number: String(number) }),
      ),
    );
  };

  async function transact(e: FormEvent<HTMLFormElement>, type: string, item?: WorkItem) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    await perform(async () => {
      const result = await action<{ number?: number }>(route, "POST", {
        action: type,
        number: item?.number,
        sha: item?.head?.sha,
        title: form.get("title"),
        body: form.get("body"),
        head: form.get("head"),
        member: form.get("member"),
        decision: form.get("decision"),
        labels: form.getAll("label").map(Number),
      });
      setWork(await read<WorkList>(route));
      if (item || result.number) await choose(item?.number ?? result.number!);
      setNotice("Repository work saved.");
    });
  }

  const item = detail?.item;
  const shown = (login: string) =>
    work?.members[login.replace(/^pbl-/, "")] ?? "Repository participant";

  return (
    <section
      className="grid min-w-0 gap-3 border-t border-hairline pt-4"
      aria-label="PBL repository work"
    >
      <h3 className="m-0 text-sm font-semibold">Issues and pull requests</h3>
      <div className="flex flex-wrap gap-2">
        {(["issues", "pulls"] as const).map((selected) => (
          <button
            key={selected}
            type="button"
            className={button}
            disabled={pending}
            aria-pressed={kind === selected && Boolean(work)}
            onClick={() => {
              setDetail(undefined);
              setKind(selected);
              setNotice("");
              void perform(async () => {
                setWork(await read<WorkList>(route));
                if (selected === "pulls" && canWrite) setBranches(await read(banner + "/source"));
              });
            }}
          >
            {selected === "issues" ? "Issues" : "Pull requests"}
          </button>
        ))}
      </div>
      {error && (
        <p role="alert" className="m-0 text-sm text-danger">
          {error}
        </p>
      )}
      {notice && (
        <p role="status" className="m-0 text-sm text-success">
          {notice}
        </p>
      )}
      {work && (
        <>
          {(work[kind] ?? []).length === 0 && (
            <p className="m-0 text-sm text-muted">
              There are no {kind === "issues" ? "issues" : "pull requests"} yet.
            </p>
          )}
          {(work[kind] ?? []).map((entry) => (
            <button
              key={entry.id}
              type="button"
              className={button + " justify-start whitespace-normal break-words"}
              disabled={pending}
              onClick={() => void perform(() => choose(entry.number))}
            >
              #{entry.number} {entry.title} · {entry.merged ? "merged" : entry.state}
            </button>
          ))}
          {item && (
            <div className="grid gap-2 rounded-xl border border-control bg-canvas p-4 text-sm">
              <strong className="break-words">
                #{item.number} {item.title}
              </strong>
              <p className="m-0 text-muted">
                {shown(item.user.login)} · {item.merged ? "Merged" : item.state}
              </p>
              {item.head && (
                <p className="m-0 break-all font-mono text-xs">
                  {item.head.ref} → {item.base?.ref} · {item.head.sha}
                </p>
              )}
              {item.assignees?.length ? (
                <p className="m-0">
                  Assigned to {item.assignees.map((assignee) => shown(assignee.login)).join(", ")}
                </p>
              ) : null}
              {item.labels?.length ? (
                <p className="m-0">{item.labels.map((label) => label.name).join(", ")}</p>
              ) : null}
              {item.body && <p className="m-0 whitespace-pre-wrap break-words">{item.body}</p>}
              {[...(detail?.comments ?? []), ...(detail?.reviews ?? [])].map((comment) => (
                <p
                  key={comment.id + ":" + comment.state}
                  className="m-0 whitespace-pre-wrap break-words text-muted"
                >
                  {shown(comment.user.login)}{" "}
                  {comment.state ? "· " + comment.state.toLowerCase().replaceAll("_", " ") : ""}
                  {comment.body ? " · " + comment.body : ""}
                </p>
              ))}
              {canWrite && (
                <form className="grid gap-2" onSubmit={(e) => void transact(e, "comment", item)}>
                  <Field label="Comment" name="body" maxLength={8000} />
                  <div>
                    <button type="submit" className={button} disabled={pending}>
                      Post comment
                    </button>
                  </div>
                </form>
              )}
              {canWrite && kind === "issues" && (
                <form onSubmit={(e) => void transact(e, "issue_state", item)}>
                  <input
                    type="hidden"
                    name="decision"
                    value={item.state === "open" ? "closed" : "open"}
                  />
                  <button type="submit" className={button} disabled={pending}>
                    {item.state === "open" ? "Close issue" : "Reopen issue"}
                  </button>
                </form>
              )}
              {canWrite && item.head && item.state === "open" && (
                <>
                  <form className="grid gap-2" onSubmit={(e) => void transact(e, "review", item)}>
                    <Select
                      name="decision"
                      label="Review decision"
                      items={[
                        { id: "COMMENT", label: "Comment" },
                        { id: "APPROVED", label: "Approve" },
                        { id: "REQUEST_CHANGES", label: "Request changes" },
                      ]}
                    />
                    <Field
                      label="Review comment"
                      name="body"
                      maxLength={8000}
                      required={false}
                    />
                    <div>
                      <button type="submit" className={button} disabled={pending}>
                        Submit review
                      </button>
                    </div>
                  </form>
                  {leader && (
                    <form onSubmit={(e) => void transact(e, "merge", item)}>
                      <button type="submit" className={buttonPrimary} disabled={pending}>
                        Merge approved pull request
                      </button>
                    </form>
                  )}
                </>
              )}
            </div>
          )}
          {canWrite && (
            <form
              className="grid gap-3 rounded-xl border border-control bg-canvas p-4"
              onSubmit={(e) => void transact(e, kind === "issues" ? "issue" : "pull")}
            >
              <Field
                label={kind === "issues" ? "Issue title" : "Pull request title"}
                name="title"
                maxLength={160}
              />
              <label className="grid gap-1.5 text-[13px] font-medium">
                Description
                <textarea name="body" maxLength={8000} rows={3} className={field} />
              </label>
              {kind === "pulls" && branches && (
                <Select
                  name="head"
                  label="Source branch"
                  items={branches.branches
                    .filter((branch) => branch.name !== branches.default_branch)
                    .map((branch) => ({ id: branch.name, label: branch.name }))}
                />
              )}
              {kind === "pulls" && branches && (
                <p className="m-0 text-xs text-muted">
                  Merges target {branches.default_branch}.
                </p>
              )}
              <label className="grid gap-1.5 text-[13px] font-medium">
                {kind === "issues" ? "Assignee" : "Reviewer"}
                <select
                  className={field}
                  name="member"
                  required={kind === "pulls"}
                  defaultValue=""
                >
                  <option value="">
                    {kind === "issues" ? "Unassigned" : "Choose a reviewer"}
                  </option>
                  {Object.entries(work.members).map(([id, name]) => (
                    <option key={id} value={id}>
                      {name}
                    </option>
                  ))}
                </select>
              </label>
              {kind === "issues" && work.labels?.length ? (
                <label className="grid gap-1.5 text-[13px] font-medium">
                  Labels
                  <select multiple className={field} name="label">
                    {work.labels.map((label) => (
                      <option key={label.id} value={label.id}>
                        {label.name}
                      </option>
                    ))}
                  </select>
                </label>
              ) : null}
              <div>
                <button type="submit" className={buttonPrimary} disabled={pending}>
                  {kind === "issues" ? "Create issue" : "Open pull request"}
                </button>
              </div>
            </form>
          )}
          {canWrite && kind === "issues" && (
            <form
              className="grid gap-2 sm:grid-cols-[1fr_auto] sm:items-end"
              onSubmit={(e) => void transact(e, "label")}
            >
              <Field label="New label" name="title" maxLength={40} />
              <button type="submit" className={button} disabled={pending}>
                Create label
              </button>
            </form>
          )}
        </>
      )}
    </section>
  );
}

function SourceBrowser({ banner }: { banner: string }) {
  const [branches, setBranches] = useState<Branch[]>([]);
  const [tags, setTags] = useState<{ name: string; commit: { sha: string } }[]>([]);
  const [history, setHistory] = useState<{ sha: string; commit: { message: string } }[]>([]);
  const [diff, setDiff] = useState("");
  const [revision, setRevision] = useState("");
  const [entries, setEntries] = useState<FileEntry[]>([]);
  const [file, setFile] = useState<FileEntry>();
  const [pushes, setPushes] = useState<
    { ref: string; oid: string; pusher: string; observed_at: string }[]
  >([]);
  const [commits, setCommits] = useState<
    { canonical_id: string; title: string; author_name: string; verified_author: string }[]
  >([]);
  const [problem, setProblem] = useState("");

  async function readPath(sha: string, path = "") {
    setEntries([]);
    setFile(undefined);
    setProblem("");
    setDiff("");
    try {
      const content = await read<{ entries?: FileEntry[]; file?: FileEntry }>(
        banner + "/source?" + new URLSearchParams({ ref: sha, path }),
      );
      setEntries(content.entries ?? []);
      setFile(content.file);
    } catch (reason) {
      setProblem(reason instanceof Error ? reason.message : "Source unavailable.");
    }
  }

  return (
    <section
      className="grid min-w-0 gap-3 border-t border-hairline pt-4"
      aria-label="PBL source and activity"
    >
      <div>
        <button
          type="button"
          className={button}
          onClick={() => {
            setProblem("");
            void Promise.all([
              read<{ branches: Branch[]; tags: typeof tags }>(banner + "/source"),
              read<{ commits: typeof commits; pushes: typeof pushes }>(banner + "/evidence"),
            ])
              .then(([source, evidence]) => {
                setBranches(source.branches ?? []);
                setTags(source.tags);
                setPushes(evidence.pushes);
                setCommits(evidence.commits);
              })
              .catch((reason: Error) => setProblem(reason.message));
          }}
        >
          Load branches and activity
        </button>
      </div>
      {problem && (
        <p role="alert" className="m-0 text-sm text-danger">
          {problem}
        </p>
      )}
      {(branches.length > 0 || tags.length > 0) && (
        <label className="grid gap-1.5 text-[13px] font-medium">
          Branch or tag at exact revision
          <select
            className={field}
            defaultValue=""
            onChange={(e) => {
              const [kind, name] = e.target.value.split(":", 2);
              const branch = branches.find((ref) => kind === "branch" && ref.name === name);
              const sha =
                branch?.commit.id ??
                tags.find((ref) => kind === "tag" && ref.name === name)?.commit.sha;
              setHistory([]);
              if (sha) {
                setRevision(sha);
                void readPath(sha);
              }
              if (branch) {
                void read<{ history: typeof history }>(
                  banner + "/source?" + new URLSearchParams({ branch_history: name }),
                )
                  .then((result) => setHistory(result.history ?? []))
                  .catch((reason: Error) => setProblem(reason.message));
              }
            }}
          >
            <option value="">Choose branch or tag</option>
            <optgroup label="Branches">
              {branches.map((branch) => (
                <option key={branch.name} value={"branch:" + branch.name}>
                  {branch.name}
                </option>
              ))}
            </optgroup>
            <optgroup label="Tags">
              {tags.map((tag) => (
                <option key={tag.name} value={"tag:" + tag.name}>
                  {tag.name}
                </option>
              ))}
            </optgroup>
          </select>
        </label>
      )}
      {revision && (
        <div className="flex flex-wrap gap-2">
          <button type="button" className={button} onClick={() => void readPath(revision)}>
            Repository root
          </button>
          <button
            type="button"
            className={button}
            onClick={() =>
              void read<{ diff: string }>(
                banner + "/source?" + new URLSearchParams({ view: "diff", ref: revision }),
              )
                .then((result) => setDiff(result.diff))
                .catch((reason: Error) => setProblem(reason.message))
            }
          >
            Show commit diff
          </button>
        </div>
      )}
      {history.length > 0 && (
        <details>
          <summary className="cursor-pointer text-sm font-medium">Recent branch commits</summary>
          <ul className="m-0 mt-2 grid gap-1 pl-5 text-sm">
            {history.map((commit) => (
              <li key={commit.sha} className="min-w-0">
                <button
                  type="button"
                  className="max-w-full cursor-pointer break-words text-left font-mono text-xs text-link hover:underline"
                  onClick={() => {
                    setRevision(commit.sha);
                    void readPath(commit.sha);
                  }}
                >
                  {commit.sha.slice(0, 8)} {commit.commit.message.split("\n")[0]}
                </button>
              </li>
            ))}
          </ul>
        </details>
      )}
      {diff && (
        <pre className="m-0 max-w-full overflow-auto rounded-xl border border-hairline bg-raised p-3 font-mono text-xs">
          {diff}
        </pre>
      )}
      {entries.map((entry) => (
        <button
          key={entry.path}
          type="button"
          className={button + " justify-start break-all font-mono text-xs"}
          onClick={() => void readPath(revision, entry.path)}
        >
          {entry.name} · {entry.type}
        </button>
      ))}
      {file && (
        <pre className="m-0 overflow-auto rounded-xl border border-hairline bg-raised p-3 font-mono text-xs">
          {file.content && file.encoding === "base64"
            ? new TextDecoder().decode(
                Uint8Array.from(atob(file.content.replace(/\s/g, "")), (char) =>
                  char.charCodeAt(0),
                ),
              )
            : "This file is unavailable for preview."}
        </pre>
      )}
      {pushes.length > 0 && (
        <div>
          <h3 className="text-sm font-semibold">Authenticated push activity</h3>
          <ul className="grid gap-1 pl-5 font-mono text-xs">
            {pushes.map((p) => (
              <li key={p.observed_at + p.ref} className="break-all">
                {p.pusher} pushed {p.ref} · {p.oid}
              </li>
            ))}
          </ul>
        </div>
      )}
      {commits.some((commit) => commit.verified_author) && (
        <div>
          <h3 className="text-sm font-semibold">Verified commit authors</h3>
          <ul className="grid gap-1 pl-5 text-sm">
            {commits
              .filter((commit) => commit.verified_author)
              .map((commit) => (
                <li key={commit.canonical_id} className="break-words">
                  <code className="font-mono text-xs">{commit.canonical_id.slice(0, 8)}</code>{" "}
                  {commit.title} · {commit.verified_author}
                </li>
              ))}
          </ul>
        </div>
      )}
    </section>
  );
}
