"use client";

import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { StackedBrandLogo } from "@/components/layout/brand-logo";
import { fetchSession, readApiEnvelope } from "@/lib/http";

type StaffKind = "admin" | "faculty";
type StaffSession = {
  csrf_token?: string;
  user?: {
    platform_admin?: boolean;
    campus_admin?: boolean;
    college_admin?: boolean;
    faculty?: boolean;
    pbl_coordinator?: boolean;
    terms_accepted?: boolean;
    privacy_accepted?: boolean;
    mfa_enabled?: boolean;
    mfa_verified?: boolean;
  };
};

export const staffField = "min-h-11 w-full min-w-0 rounded-lg border border-control bg-canvas px-3 py-2 text-sm text-on-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link";
export const staffButton = "w-fit rounded-lg border border-primary bg-primary px-4 py-2.5 text-sm font-semibold text-on-primary hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link disabled:opacity-50";
export const staffSecondary = "w-fit rounded-lg border border-control bg-surface px-3 py-2 text-sm font-medium hover:bg-raised focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link disabled:opacity-50";

export async function staffRequest<T>(path: string, method = "GET", data?: unknown, csrf?: string) {
  const res = await fetch("/api/v1" + path, {
    method,
    cache: "no-store",
    headers: { ...(data !== undefined ? { "Content-Type": "application/json" } : {}), ...(csrf ? { "X-CSRF-Token": csrf } : {}) },
    body: data === undefined ? undefined : JSON.stringify(data),
  });
  const result = await readApiEnvelope<T>(res, "PeerGit could not complete this request.");
  if (!res.ok) throw new Error(result.error?.message ?? "PeerGit could not complete this request.");
  return result.data;
}

async function readStaffSession() {
  const res = await fetchSession();
  const result = await readApiEnvelope<StaffSession>(res, "Staff access could not load.");
  if (!res.ok) throw new Error(result.error?.message ?? "Staff access could not load.");
  return result.data ?? {};
}

export function StaffNotice({ children }: { children: ReactNode }) {
  return <p role="alert" className="m-0 rounded-lg border border-danger/40 bg-danger/10 p-3 text-sm text-danger">{children}</p>;
}

function Entry({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
  return <main className="mx-auto grid min-h-screen w-full max-w-lg content-center gap-5 px-4 py-10 sm:px-8">
    <div className="mx-auto w-fit"><StackedBrandLogo /></div>
    <section className="grid gap-4 rounded-xl border border-hairline bg-surface p-5 sm:p-7" aria-labelledby="staff-entry-title">
      <h1 id="staff-entry-title" className="m-0 font-display text-3xl font-semibold">{title}</h1>
      {description && <p className="m-0 text-sm text-muted">{description}</p>}
      {children}
    </section>
  </main>;
}

export function StaffLogin({ kind }: { kind: StaffKind }) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const admin = kind === "admin";
  async function signIn(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setError("");
    setBusy(true);
    try {
      await staffRequest("/auth/" + kind + "/login", "POST", Object.fromEntries(form));
      window.location.assign(admin ? "/admin" : "/faculty");
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : "Sign-in failed.");
      setBusy(false);
    }
  }
  return <Entry title={admin ? "College administrator sign-in" : "Faculty sign-in"}
    description={admin ? "Use the email address where you received your administrator setup link." : "Use the email address where you received your faculty setup link."}>
    <form className="grid gap-4" onSubmit={(event) => void signIn(event)}>
      <label className="grid gap-1 text-sm font-medium">Email address<input className={staffField} name="email" type="email" autoComplete="username" required /></label>
      <label className="grid gap-1 text-sm font-medium">Password<input className={staffField} name="password" type="password" autoComplete="current-password" maxLength={1024} required /></label>
      {error && <StaffNotice>{error}</StaffNotice>}
      <button className={staffButton} disabled={busy}>Sign in</button>
    </form>
    {!admin && <p className="m-0 text-sm text-muted">Contact your platform administrator for a new setup link or password reset.</p>}
    <a href="/login" className="w-fit text-sm text-link hover:underline">Back to student sign-in</a>
  </Entry>;
}

export function FacultyPassword({ admin = false }: { admin?: boolean }) {
  const [token, setToken] = useState("");
  const [ready, setReady] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  useEffect(() => {
    const fragment = window.location.hash.slice(1);
    if (fragment) {
      setToken(fragment);
      window.history.replaceState(null, "", window.location.pathname);
    }
    setReady(true);
  }, []);
  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const values = new FormData(event.currentTarget);
    setError("");
    if (values.get("password") !== values.get("confirmation")) {
      setError("The passwords did not match.");
      return;
    }
    setBusy(true);
    try {
      await staffRequest("/auth/faculty/password", "POST", { token, password: values.get("password") });
      setSaved(true);
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : "The password could not be saved.");
    } finally {
      setBusy(false);
    }
  }
  return <Entry title={`Choose your ${admin ? "administrator" : "faculty"} password`} description="Use at least 15 characters. A passphrase works well.">
    {saved ? <p role="status" className="m-0 text-sm text-success">Password saved. You can sign in now.</p> : ready && (token ?
      <form className="grid gap-4" onSubmit={(event) => void save(event)}>
        <label className="grid gap-1 text-sm font-medium">New password<input className={staffField} name="password" type="password" autoComplete="new-password" minLength={15} maxLength={1024} required /></label>
        <label className="grid gap-1 text-sm font-medium">Confirm password<input className={staffField} name="confirmation" type="password" autoComplete="new-password" minLength={15} maxLength={1024} required /></label>
        {error && <StaffNotice>{error}</StaffNotice>}
        <button className={staffButton} disabled={busy}>Save password</button>
      </form> : <StaffNotice>{admin ? "This administrator setup link has expired or was replaced. Contact PeerGit to issue another." : "Open the setup or reset link from your email. Ask your administrator for another link if it has expired."}</StaffNotice>)}
    <a href={admin ? "/admin/login" : "/faculty/login"} className="w-fit text-sm text-link hover:underline">{admin ? "Administrator sign-in" : "Faculty sign-in"}</a>
  </Entry>;
}

export function StaffGate({ kind, coordinate = false, children }: {
  kind: StaffKind;
  coordinate?: boolean;
  children: (csrf: string, user: NonNullable<StaffSession["user"]>) => ReactNode;
}) {
  const [session, setSession] = useState<StaffSession>();
  const [error, setError] = useState("");
  const [secret, setSecret] = useState("");
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const admin = kind === "admin";
  const user = session?.user;
  const csrf = session?.csrf_token ?? "";

  useEffect(() => {
    let active = true;
    void readStaffSession().then((current) => { if (active) setSession(current); })
      .catch((problem: Error) => { if (active) setError(problem.message); });
    return () => { active = false; };
  }, []);

  async function run(operation: () => Promise<unknown>) {
    setError("");
    setBusy(true);
    try {
      await operation();
      setSession(await readStaffSession());
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : "PeerGit could not complete this request.");
    } finally {
      setBusy(false);
    }
  }

  if (!session) return <Entry title="Checking staff access">{error ? <StaffNotice>{error}</StaffNotice> : <p role="status" className="m-0 text-sm">Loading…</p>}</Entry>;
    if (!user || !csrf || (admin ? (!user.platform_admin && !user.college_admin) : !user.faculty)) {
    return <Entry title={admin ? "College administrator access" : "Faculty access"}><a className="w-fit text-link hover:underline" href={admin ? "/admin/login" : "/faculty/login"}>Sign in to continue</a></Entry>;
  }
  if (!admin && (!user.terms_accepted || !user.privacy_accepted)) {
    const accept = () => run(() => Promise.all([
      staffRequest("/me/consent", "PUT", { purpose: "terms", policy_version: "draft-1", granted: true }, csrf),
      staffRequest("/me/consent", "PUT", { purpose: "privacy", policy_version: "draft-1", granted: true }, csrf),
    ]));
    return <Entry title="Accept the current policies">
      <p className="m-0 text-sm">Review the <a className="text-link underline" href="/terms">Terms of Service</a> and the <a className="text-link underline" href="/privacy">Privacy Policy</a>.</p>
      {error && <StaffNotice>{error}</StaffNotice>}
      <button className={staffButton} disabled={busy} onClick={() => void accept()}>Accept and continue</button>
    </Entry>;
  }
  if (coordinate && !user.pbl_coordinator) return <Entry title="PBL coordinator access"><p className="m-0 text-sm">Ask your platform administrator for coordinator access.</p><a href="/faculty/reviews" className="text-link hover:underline">Review assigned PBL teams</a></Entry>;
  if (recoveryCodes.length > 0) return <Entry title="Save your recovery codes" description="Keep these single-use codes somewhere secure. Use one if you lose access to your authenticator.">
    <ul className="m-0 grid list-none grid-cols-2 gap-2 rounded-lg bg-raised p-3 font-mono text-sm">
      {recoveryCodes.map((code) => <li key={code}>{code}</li>)}
    </ul>
    <button className={staffButton} onClick={() => setRecoveryCodes([])}>Continue to workspace</button>
  </Entry>;
  if ((admin || coordinate) && (!user.mfa_enabled || !user.mfa_verified)) {
    return <Entry title={user.mfa_enabled ? "Verify your authenticator" : "Set up your authenticator"}
      description="Use an authenticator app to protect access to this workspace.">
      {!user.mfa_enabled && !secret ? <button className={staffButton} disabled={busy} onClick={() => void run(async () => {
        const result = await staffRequest<{ secret: string }>("/auth/mfa/enroll", "POST", {}, csrf);
        setSecret(result?.secret ?? "");
      })}>Get setup key</button> : <form className="grid gap-4" onSubmit={(event) => {
        event.preventDefault();
        const code = new FormData(event.currentTarget).get("code");
        void run(async () => {
          const result = await staffRequest<{ recovery_codes?: string[] }>("/auth/mfa/" + (user.mfa_enabled ? "verify" : "confirm"), "POST", { code }, csrf);
          setRecoveryCodes(result?.recovery_codes ?? []);
        });
      }}>
        {secret && !user.mfa_enabled && <p className="m-0 break-all rounded-lg bg-raised p-3 text-sm">Enter this key in your authenticator app <strong className="font-mono">{secret}</strong></p>}
        <label className="grid gap-1 text-sm font-medium">{user.mfa_enabled ? "Authenticator or recovery code" : "Authenticator code"}
          <input className={staffField} name="code" inputMode={user.mfa_enabled ? "text" : "numeric"} autoComplete="one-time-code" pattern={user.mfa_enabled ? undefined : "[0-9]{6}"} maxLength={12} required />
        </label>
        <button className={staffButton} disabled={busy}>Verify and continue</button>
      </form>}
      {error && <StaffNotice>{error}</StaffNotice>}
    </Entry>;
  }
  return children(csrf, user);
}

export function StaffSignOut({ csrf, kind }: { csrf: string; kind: StaffKind }) {
  const [error, setError] = useState("");
  return <div className="grid gap-2">
    <button className={staffSecondary} onClick={() => {
      setError("");
      void staffRequest("/auth/logout", "POST", {}, csrf)
        .then(() => window.location.assign(kind === "admin" ? "/admin/login" : "/faculty/login"))
        .catch((problem: Error) => setError(problem.message));
    }}>Sign out</button>
    {error && <StaffNotice>{error}</StaffNotice>}
  </div>;
}
