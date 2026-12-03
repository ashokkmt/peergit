"use client";

import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { StackedBrandLogo } from "@/components/layout/brand-logo";
import { MFAEnrollment } from "@/components/account/mfa-enrollment";
import { fetchSession, readApiEnvelope } from "@/lib/http";

type StaffKind = "admin" | "faculty";
type StaffSession = {
  csrf_token?: string;
  origins?: { student?: string; faculty?: string; admin?: string };
  user?: {
    email?: string;
    display_name?: string;
    college_name?: string;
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
  const [challenge, setChallenge] = useState<{ id: string; email: string }>();
  const admin = kind === "admin";
  async function signIn(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setError("");
    setBusy(true);
    try {
      const result = await staffRequest<{ challenge_id?: string; email?: string }>("/auth/" + kind + "/login", "POST", Object.fromEntries(form));
      if (admin && result?.challenge_id) {
        setChallenge({ id: result.challenge_id, email: result.email ?? String(form.get("email")) });
        setBusy(false);
        return;
      }
      window.location.assign(admin ? "/admin" : "/faculty");
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : "Sign-in failed.");
      setBusy(false);
    }
  }
  async function verifyEmailCode(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const code = new FormData(event.currentTarget).get("code");
    setError("");
    setBusy(true);
    try {
      await staffRequest("/auth/admin/login/verify", "POST", { challenge_id: challenge?.id, code });
      window.location.assign("/admin");
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : "The sign-in code could not be verified.");
      setBusy(false);
    }
  }
  return <Entry title={admin ? "College administrator sign-in" : "Faculty sign-in"}
    description={admin ? "Use the email address where you received your administrator setup link." : "Use the email address where you received your faculty setup link."}>
    {challenge ? <form className="grid gap-4" onSubmit={(event) => void verifyEmailCode(event)}>
      <p className="m-0 text-sm text-muted">Enter the 6-digit sign-in code sent to <strong>{challenge.email}</strong>. It expires in 10 minutes.</p>
      <label className="grid gap-1 text-sm font-medium">Email code<input className={staffField} name="code" inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} required /></label>
      {error && <StaffNotice>{error}</StaffNotice>}
      <button className={staffButton} disabled={busy}>Verify and continue</button>
      <button className={staffSecondary} type="button" disabled={busy} onClick={() => setChallenge(undefined)}>Back to sign in</button>
    </form> : <form className="grid gap-4" onSubmit={(event) => void signIn(event)}>
      <label className="grid gap-1 text-sm font-medium">Email address<input className={staffField} name="email" type="email" autoComplete="username" required /></label>
      <label className="grid gap-1 text-sm font-medium">Password<input className={staffField} name="password" type="password" autoComplete="current-password" maxLength={1024} required /></label>
      {error && <StaffNotice>{error}</StaffNotice>}
      <button className={staffButton} disabled={busy}>Sign in</button>
    </form>}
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

export function StaffGate({ kind, coordinate = false, showMfaPrompt = true, children }: {
  kind: StaffKind;
  coordinate?: boolean;
  showMfaPrompt?: boolean;
  children: (csrf: string, user: NonNullable<StaffSession["user"]>) => ReactNode;
}) {
  const [session, setSession] = useState<StaffSession>();
  const [error, setError] = useState("");
  const [secret, setSecret] = useState("");
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [skipMfaPrompt, setSkipMfaPrompt] = useState(false);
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
  if ((admin && user.mfa_enabled && !user.mfa_verified) || (coordinate && (!user.mfa_enabled || !user.mfa_verified))) {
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
        {secret && !user.mfa_enabled && <MFAEnrollment secret={secret} email={user.email ?? ""} />}
        <label className="grid gap-1 text-sm font-medium">{user.mfa_enabled ? "Authenticator or recovery code" : "Authenticator code"}
          <input className={staffField} name="code" inputMode={user.mfa_enabled ? "text" : "numeric"} autoComplete="one-time-code" pattern={user.mfa_enabled ? undefined : "[0-9]{6}"} maxLength={12} required />
        </label>
        <button className={staffButton} disabled={busy}>Verify and continue</button>
      </form>}
      {error && <StaffNotice>{error}</StaffNotice>}
    </Entry>;
  }
  const studentOrigin = session.origins?.student ?? "https://localhost";
  const facultyOrigin = session.origins?.faculty ?? "https://faculty.localhost";
  const adminOrigin = session.origins?.admin ?? "https://admin.localhost";
  const dashboard = admin ? "/admin" : "/faculty";
  const role = user.faculty ? "Faculty" : user.platform_admin ? "PeerGit administrator" : "College administrator";
  return <div className="mx-auto grid w-full max-w-6xl gap-5 px-4 pt-5 sm:px-8">
    <section className="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-hairline bg-surface px-4 py-3" aria-label="Account access">
      <div className="min-w-0"><strong className="block truncate text-sm">{user.display_name}</strong><span className="text-sm text-muted">{role}{user.college_name ? ` · ${user.college_name}` : ""}</span></div>
      <nav className="flex flex-wrap gap-3 text-sm" aria-label="Switch account">
        <a className="text-link hover:underline" href={dashboard}>Continue to dashboard</a>
        <a className="text-link hover:underline" href={dashboard + "/settings"}>Security settings</a>
        <a className="text-link hover:underline" href={`${studentOrigin}/login`}>Switch to student</a>
        <a className="text-link hover:underline" href={`${facultyOrigin}/faculty/login`}>Switch to faculty</a>
        <a className="text-link hover:underline" href={`${adminOrigin}/admin/login`}>Switch to administrator</a>
      </nav>
    </section>
    {admin && !user.mfa_enabled && showMfaPrompt && !skipMfaPrompt && <section className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-hairline bg-surface px-4 py-3" aria-label="Authenticator setup">
      <p className="m-0 text-sm">Add an authenticator for stronger account protection. Email codes will be used at sign-in until then.</p>
      <div className="flex flex-wrap gap-2"><a className={staffButton} href="/admin/settings">Set up authenticator</a><button type="button" className={staffSecondary} onClick={() => setSkipMfaPrompt(true)}>Skip for now</button></div>
    </section>}
    {children(csrf, user)}
  </div>;
}

export function StaffSecuritySettings({ kind }: { kind: StaffKind }) {
  return <StaffGate kind={kind} showMfaPrompt={false}>{(csrf, user) => <StaffSecurityPanel csrf={csrf} user={user} />}</StaffGate>;
}

function StaffSecurityPanel({ csrf, user }: { csrf: string; user: NonNullable<StaffSession["user"]> }) {
  const [secret, setSecret] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([]);
  const [enabled, setEnabled] = useState<boolean>();
  const mfaEnabled = enabled ?? user.mfa_enabled;
  return <main className="mx-auto grid w-full max-w-3xl gap-5 px-4 py-8 sm:px-8">
    <section className="grid gap-4 rounded-xl border border-hairline bg-surface p-5">
      <div><h1 className="m-0 font-display text-2xl font-semibold">Security settings</h1><p className="mb-0 mt-2 text-sm text-muted">Authenticator protection is optional. If enabled, you will verify it after signing in.</p></div>
      <p className="m-0 text-sm">Authenticator: <strong>{mfaEnabled ? "Enabled" : "Not set up"}</strong></p>
      {!mfaEnabled && !secret && <button type="button" className={staffButton} disabled={busy} onClick={() => {
        setBusy(true); setError("");
        void staffRequest<{ secret: string }>("/auth/mfa/enroll", "POST", {}, csrf).then((result) => setSecret(result?.secret ?? "")).catch((problem: Error) => setError(problem.message)).finally(() => setBusy(false));
      }}>Set up authenticator</button>}
      {secret && <>
        <MFAEnrollment secret={secret} email={user.email ?? ""} />
        <form className="grid gap-3" onSubmit={(event) => {
          event.preventDefault(); setBusy(true); setError(""); setNotice("");
          const code = new FormData(event.currentTarget).get("code");
          void staffRequest<{ recovery_codes?: string[] }>("/auth/mfa/confirm", "POST", { code }, csrf).then((result) => {
            setRecoveryCodes(result?.recovery_codes ?? []); setSecret(""); setEnabled(true); setNotice("Authenticator enabled.");
          }).catch((problem: Error) => setError(problem.message)).finally(() => setBusy(false));
        }}>
          <label className="grid gap-1 text-sm font-medium">6-digit authenticator code<input className={staffField} name="code" inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} required /></label>
          <button className={staffButton} disabled={busy}>Confirm authenticator</button>
        </form>
      </>}
      {mfaEnabled && <form className="grid gap-3" onSubmit={(event) => {
        event.preventDefault(); setBusy(true); setError(""); setNotice("");
        const code = new FormData(event.currentTarget).get("code");
        void staffRequest("/auth/mfa/verify", "POST", { code }, csrf).then(() => setNotice("Authenticator verified for 10 minutes.")).catch((problem: Error) => setError(problem.message)).finally(() => setBusy(false));
      }}>
        <label className="grid gap-1 text-sm font-medium">Authenticator or recovery code<input className={staffField} name="code" autoComplete="one-time-code" required /></label>
        <button className={staffSecondary} disabled={busy}>Verify authenticator</button>
      </form>}
      {notice && <p role="status" className="m-0 text-sm text-success">{notice}</p>}
      {error && <StaffNotice>{error}</StaffNotice>}
      {recoveryCodes.length > 0 && <div className="grid gap-2 rounded-lg bg-raised p-3"><p className="m-0 text-sm">Save these recovery codes now. They will not be shown again.</p><ul className="m-0 grid list-none grid-cols-2 gap-2 font-mono text-sm">{recoveryCodes.map((code) => <li key={code}>{code}</li>)}</ul></div>}
    </section>
  </main>;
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
