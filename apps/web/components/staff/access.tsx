"use client";

import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { MFAEnrollment } from "@/components/account/mfa-enrollment";
import { AppearanceControl } from "@/components/layout/appearance-control";
import { BrandLogo, StackedBrandLogo } from "@/components/layout/brand-logo";
import { fetchSession, readApiEnvelope } from "@/lib/http";

export type StaffKind = "admin" | "faculty";

export type StaffSession = {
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

export type StaffNavItem = {
  id: string;
  label: string;
  href?: string;
  badge?: string;
  active?: boolean;
  onClick?: () => void;
};

export const staffField =
  "min-h-11 w-full min-w-0 rounded-lg border border-control bg-canvas px-3 py-2 text-sm text-on-surface placeholder:text-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link";
export const staffButton =
  "inline-flex min-h-11 w-fit cursor-pointer items-center justify-center rounded-lg border border-primary bg-primary px-4 py-2 text-sm font-semibold text-on-primary transition-opacity hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link disabled:cursor-not-allowed disabled:opacity-55";
export const staffSecondary =
  "inline-flex min-h-10 w-fit cursor-pointer items-center justify-center rounded-lg border border-control bg-surface px-3.5 py-2 text-[13px] font-medium text-on-surface transition-colors hover:bg-raised focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link disabled:cursor-not-allowed disabled:opacity-55";
export const staffDanger =
  "inline-flex min-h-10 w-fit cursor-pointer items-center justify-center rounded-lg border border-danger/45 bg-surface px-3.5 py-2 text-[13px] font-medium text-danger transition-colors hover:bg-danger/10 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link disabled:cursor-not-allowed disabled:opacity-55";

export async function staffRequest<T>(
  path: string,
  method = "GET",
  data?: unknown,
  csrf?: string,
) {
  const res = await fetch("/api/v1" + path, {
    method,
    cache: "no-store",
    headers: {
      ...(data !== undefined ? { "Content-Type": "application/json" } : {}),
      ...(csrf ? { "X-CSRF-Token": csrf } : {}),
    },
    body: data === undefined ? undefined : JSON.stringify(data),
  });
  const result = await readApiEnvelope<T>(res, "PeerGit could not complete this request.");
  if (!res.ok) {
    throw new Error(result.error?.message ?? "PeerGit could not complete this request.");
  }
  return result.data;
}

async function readStaffSession() {
  const res = await fetchSession();
  const result = await readApiEnvelope<StaffSession>(res, "Staff access could not load.");
  if (!res.ok) throw new Error(result.error?.message ?? "Staff access could not load.");
  return result.data ?? {};
}

export function StaffNotice({ children }: { children: ReactNode }) {
  return (
    <p
      role="alert"
      className="m-0 rounded-xl border border-danger/40 bg-danger/10 px-4 py-3 text-sm font-medium text-danger"
    >
      {children}
    </p>
  );
}

export function StaffStatusBanner({ children }: { children: ReactNode }) {
  return (
    <p
      role="status"
      aria-live="polite"
      className="m-0 rounded-xl border border-success/40 bg-success/10 px-4 py-3 text-sm font-medium text-success"
    >
      {children}
    </p>
  );
}

function Entry({
  title,
  description,
  badge,
  children,
}: {
  title: string;
  description?: string;
  badge?: string;
  children: ReactNode;
}) {
  return (
    <div className="min-h-screen flex flex-col bg-canvas text-on-surface">
      <header className="border-b border-hairline bg-surface">
        <div className="mx-auto flex h-16 max-w-5xl items-center justify-between gap-3 px-4 sm:px-6">
          <BrandLogo />
          <AppearanceControl variant="toggle" />
        </div>
      </header>
      <main className="mx-auto grid w-full max-w-lg flex-1 content-center gap-5 px-4 py-10 sm:px-6">
        <div className="mx-auto flex flex-col items-center gap-2">
          <StackedBrandLogo />
          {badge && (
            <span className="inline-flex items-center rounded-full border border-hairline bg-surface px-3 py-1 text-xs font-medium text-muted">
              {badge}
            </span>
          )}
        </div>
        <section
          className="grid gap-4 rounded-2xl border border-hairline bg-surface p-6 shadow-[var(--shadow)] sm:p-7"
          aria-labelledby="staff-entry-title"
        >
          <div className="grid gap-1.5">
            <h1
              id="staff-entry-title"
              className="m-0 font-display text-2xl font-semibold tracking-[-0.015em] sm:text-[28px]"
            >
              {title}
            </h1>
            {description && <p className="m-0 text-sm leading-5 text-muted">{description}</p>}
          </div>
          {children}
        </section>
      </main>
    </div>
  );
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
      const result = await staffRequest<{ challenge_id?: string; email?: string }>(
        "/auth/" + kind + "/login",
        "POST",
        Object.fromEntries(form),
      );
      if (admin && result?.challenge_id) {
        setChallenge({
          id: result.challenge_id,
          email: result.email ?? String(form.get("email")),
        });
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
      await staffRequest("/auth/admin/login/verify", "POST", {
        challenge_id: challenge?.id,
        code,
      });
      window.location.assign("/admin");
    } catch (problem) {
      setError(
        problem instanceof Error ? problem.message : "The sign-in code could not be verified.",
      );
      setBusy(false);
    }
  }

  return (
    <Entry
      badge={admin ? "College administration portal" : "Faculty workspace portal"}
      title={admin ? "College administrator sign-in" : "Faculty sign-in"}
      description={
        admin
          ? "Use the email address where you received your administrator setup link."
          : "Use the email address where you received your faculty setup link."
      }
    >
      {challenge ? (
        <form className="grid gap-4" onSubmit={(event) => void verifyEmailCode(event)}>
          <p className="m-0 rounded-xl border border-hairline bg-raised px-3.5 py-2.5 text-sm text-on-surface">
            Enter the 6-digit sign-in code sent to{" "}
            <strong className="font-mono">{challenge.email}</strong>. It expires in 10 minutes.
          </p>
          <label className="grid gap-1.5 text-sm font-medium">
            Email code
            <input
              className={`${staffField} font-mono tracking-widest`}
              name="code"
              inputMode="numeric"
              autoComplete="one-time-code"
              pattern="[0-9]{6}"
              maxLength={6}
              placeholder="123456"
              required
            />
          </label>
          {error && <StaffNotice>{error}</StaffNotice>}
          <div className="flex flex-wrap items-center gap-2.5">
            <button type="submit" className={staffButton} disabled={busy}>
              {busy ? "Verifying…" : "Verify and continue"}
            </button>
            <button
              className={staffSecondary}
              type="button"
              disabled={busy}
              onClick={() => setChallenge(undefined)}
            >
              Back to sign in
            </button>
          </div>
        </form>
      ) : (
        <form className="grid gap-4" onSubmit={(event) => void signIn(event)}>
          <label className="grid gap-1.5 text-sm font-medium">
            Email address
            <input
              className={staffField}
              name="email"
              type="email"
              autoComplete="username"
              placeholder={admin ? "registrar@college.edu" : "faculty@college.edu"}
              required
            />
          </label>
          <label className="grid gap-1.5 text-sm font-medium">
            Password
            <input
              className={staffField}
              name="password"
              type="password"
              autoComplete="current-password"
              maxLength={1024}
              required
            />
          </label>
          {error && <StaffNotice>{error}</StaffNotice>}
          <button type="submit" className={`${staffButton} w-full`} disabled={busy}>
            {busy ? "Signing in…" : "Sign in"}
          </button>
        </form>
      )}

      <div className="rounded-xl border border-hairline bg-raised p-3.5 text-xs leading-5 text-muted">
        <strong className="block font-medium text-on-surface">
          Separate staff and student access
        </strong>
        Staff accounts stay isolated from student GitHub sessions so campus credentials and
        student repositories never mix.
      </div>

      {!admin && (
        <p className="m-0 text-xs text-muted">
          Contact your college or platform administrator for a new setup link or password reset.
        </p>
      )}
      <a href="/login" className="w-fit text-sm font-medium text-link hover:underline">
        Back to student sign-in
      </a>
    </Entry>
  );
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
      await staffRequest("/auth/faculty/password", "POST", {
        token,
        password: values.get("password"),
      });
      setSaved(true);
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : "The password could not be saved.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Entry
      badge={admin ? "College administration setup" : "Faculty account setup"}
      title={`Choose your ${admin ? "administrator" : "faculty"} password`}
      description="Use at least 15 characters. A memorable passphrase works well."
    >
      {saved ? (
        <StaffStatusBanner>Password saved. You can sign in now.</StaffStatusBanner>
      ) : (
        ready &&
        (token ? (
          <form className="grid gap-4" onSubmit={(event) => void save(event)}>
            <label className="grid gap-1.5 text-sm font-medium">
              New password
              <input
                className={staffField}
                name="password"
                type="password"
                autoComplete="new-password"
                minLength={15}
                maxLength={1024}
                required
              />
            </label>
            <label className="grid gap-1.5 text-sm font-medium">
              Confirm password
              <input
                className={staffField}
                name="confirmation"
                type="password"
                autoComplete="new-password"
                minLength={15}
                maxLength={1024}
                required
              />
            </label>
            {error && <StaffNotice>{error}</StaffNotice>}
            <button type="submit" className={`${staffButton} w-full`} disabled={busy}>
              {busy ? "Saving…" : "Save password"}
            </button>
          </form>
        ) : (
          <StaffNotice>
            {admin
              ? "This administrator setup link has expired or was replaced. Contact PeerGit to issue another."
              : "Open the setup or reset link from your email. Ask your administrator for another link if it has expired."}
          </StaffNotice>
        ))
      )}
      <a
        href={admin ? "/admin/login" : "/faculty/login"}
        className="w-fit text-sm font-medium text-link hover:underline"
      >
        {admin ? "Administrator sign-in" : "Faculty sign-in"}
      </a>
    </Entry>
  );
}

export function StaffWorkspaceShell({
  kind,
  user,
  session,
  csrf,
  navItems,
  children,
}: {
  kind: StaffKind;
  user: NonNullable<StaffSession["user"]>;
  session: StaffSession;
  csrf: string;
  navItems: StaffNavItem[];
  children: ReactNode;
}) {
  const admin = kind === "admin";
  const campusLabel = user.college_name || "Institution workspace";
  const roleLabel = admin ? "College administration" : "Faculty workspace";
  const settingsHref = admin ? "/admin/settings" : "/faculty/settings";
  const homeHref = admin ? "/admin" : "/faculty";
  const studentOrigin = session.origins?.student ?? "https://localhost";
  const facultyOrigin = session.origins?.faculty ?? "https://faculty.localhost";
  const adminOrigin = session.origins?.admin ?? "https://admin.localhost";

  const roleSummary = user.faculty
    ? user.pbl_coordinator
      ? "Faculty · PBL Coordinator"
      : "Faculty"
    : user.platform_admin
      ? "PeerGit administrator"
      : "College administrator";

  const mfaSummary = user.mfa_verified
    ? "MFA verified"
    : user.mfa_enabled
      ? "MFA enabled"
      : admin
        ? "Email OTP active"
        : "MFA optional";

  return (
    <div className="min-h-screen flex flex-col bg-canvas text-on-surface">
      <a
        className="fixed left-4 -top-20 z-50 rounded-lg bg-primary px-4 py-2.5 text-sm font-semibold text-on-primary no-underline focus:top-3"
        href="#main-content"
      >
        Skip to content
      </a>

      <header className="sticky top-0 z-30 border-b border-hairline bg-surface">
        <div className="mx-auto flex h-16 max-w-[1440px] items-center justify-between gap-3 px-4 sm:px-6 lg:px-8">
          <div className="flex min-w-0 items-center gap-3">
            <BrandLogo
              href={homeHref}
              ariaLabel={admin ? "College administration home" : "Faculty workspace home"}
            />
            <span className="hidden h-5 w-px bg-hairline sm:inline-block" aria-hidden="true" />
            <p className="m-0 hidden truncate text-[13px] font-medium text-muted sm:block">
              {roleLabel} ·{" "}
              <span className="font-semibold text-on-surface">{campusLabel}</span>
            </p>
          </div>

          <div className="flex shrink-0 items-center gap-2">
            <a
              href={settingsHref}
              className="inline-flex min-h-10 items-center gap-2 rounded-lg border border-hairline bg-surface px-3 py-1.5 text-[13px] font-medium text-on-surface no-underline hover:bg-raised"
            >
              <span className="max-w-[140px] truncate">{user.display_name || "Account"}</span>
            </a>
            <AppearanceControl variant="toggle" />
          </div>
        </div>
      </header>

      <div className="flex flex-1 flex-col min-[900px]:flex-row">
        <aside
          aria-label={roleLabel}
          className="flex w-full shrink-0 flex-col justify-between gap-5 border-b border-hairline bg-surface p-3 sm:p-4 min-[900px]:w-[248px] min-[900px]:border-b-0 min-[900px]:border-r"
        >
          <div className="grid gap-3">
            <p className="m-0 truncate px-2 text-xs font-medium text-muted sm:hidden">
              {roleLabel} · {campusLabel}
            </p>

            <nav
              aria-label={roleLabel}
              className="flex gap-1 overflow-x-auto pb-1 min-[900px]:flex-col min-[900px]:overflow-visible min-[900px]:pb-0"
            >
              {navItems.map((item) => {
                const base =
                  "flex min-h-11 shrink-0 items-center justify-between gap-2 whitespace-nowrap rounded-lg border-l-2 px-3 py-2 text-left text-[13px] font-medium transition-colors";
                const state = item.active
                  ? "border-l-brand bg-raised font-semibold text-on-surface"
                  : "border-l-transparent text-muted hover:bg-raised hover:text-on-surface";

                if (item.onClick) {
                  return (
                    <button
                      key={item.id}
                      type="button"
                      onClick={item.onClick}
                      aria-current={item.active ? "page" : undefined}
                      className={`${base} ${state} cursor-pointer`}
                    >
                      <span>{item.label}</span>
                      {item.badge && (
                        <span className="shrink-0 rounded-full border border-hairline bg-surface px-2 py-0.5 text-[11px] font-medium text-link">
                          {item.badge}
                        </span>
                      )}
                    </button>
                  );
                }

                return (
                  <a
                    key={item.id}
                    href={item.href}
                    aria-current={item.active ? "page" : undefined}
                    className={`${base} ${state} no-underline`}
                  >
                    <span>{item.label}</span>
                    {item.badge && (
                      <span className="shrink-0 rounded-full border border-hairline bg-surface px-2 py-0.5 text-[11px] font-medium text-link">
                        {item.badge}
                      </span>
                    )}
                  </a>
                );
              })}
            </nav>
          </div>

          <div className="hidden flex-col gap-3 border-t border-hairline px-2 pt-4 min-[900px]:flex">
            <div className="grid gap-0.5">
              <p className="m-0 truncate text-[13px] font-semibold text-on-surface">
                {user.display_name}
              </p>
              <p className="m-0 text-xs text-muted">{roleSummary}</p>
              <p className="m-0 font-mono text-xs text-muted">{mfaSummary}</p>
            </div>

            <details className="group text-xs">
              <summary className="cursor-pointer list-none font-medium text-link hover:underline [&::-webkit-details-marker]:hidden">
                Switch portal
              </summary>
              <nav className="mt-2 grid gap-1.5 pl-1" aria-label="Switch account">
                <a className="text-link no-underline hover:underline" href={`${studentOrigin}/login`}>
                  Switch to student
                </a>
                <a
                  className="text-link no-underline hover:underline"
                  href={`${facultyOrigin}/faculty/login`}
                >
                  Switch to faculty
                </a>
                <a
                  className="text-link no-underline hover:underline"
                  href={`${adminOrigin}/admin/login`}
                >
                  Switch to administrator
                </a>
              </nav>
            </details>

            <StaffSignOut csrf={csrf} kind={kind} compact />
          </div>
        </aside>

        <main
          id="main-content"
          className="flex w-full max-w-[1200px] flex-1 min-w-0 flex-col gap-6 p-4 sm:p-6 lg:p-8"
        >
          {children}
        </main>
      </div>
    </div>
  );
}

export function StaffGate({
  kind,
  coordinate = false,
  showMfaPrompt = true,
  navItems,
  children,
}: {
  kind: StaffKind;
  coordinate?: boolean;
  showMfaPrompt?: boolean;
  navItems?: (
    user: NonNullable<StaffSession["user"]>,
  ) => StaffNavItem[];
  children: (
    csrf: string,
    user: NonNullable<StaffSession["user"]>,
    session: StaffSession,
  ) => ReactNode;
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
    void readStaffSession()
      .then((current) => {
        if (active) setSession(current);
      })
      .catch((problem: Error) => {
        if (active) setError(problem.message);
      });
    return () => {
      active = false;
    };
  }, []);

  async function run(operation: () => Promise<unknown>) {
    setError("");
    setBusy(true);
    try {
      await operation();
      setSession(await readStaffSession());
    } catch (problem) {
      setError(
        problem instanceof Error ? problem.message : "PeerGit could not complete this request.",
      );
    } finally {
      setBusy(false);
    }
  }

  if (!session) {
    return (
      <Entry title="Checking staff access">
        {error ? (
          <StaffNotice>{error}</StaffNotice>
        ) : (
          <p role="status" className="m-0 text-sm text-muted">
            Loading…
          </p>
        )}
      </Entry>
    );
  }

  if (!user || !csrf || (admin ? !user.platform_admin && !user.college_admin : !user.faculty)) {
    return (
      <Entry
        badge={admin ? "College administration" : "Faculty workspace"}
        title={admin ? "College administrator access" : "Faculty access"}
        description={
          admin
            ? "Sign in with your verified college administrator account to open this desk."
            : "Sign in with your verified faculty account to open this workspace."
        }
      >
        <a className={staffButton + " no-underline"} href={admin ? "/admin/login" : "/faculty/login"}>
          Sign in to continue
        </a>
      </Entry>
    );
  }

  if (!admin && (!user.terms_accepted || !user.privacy_accepted)) {
    const accept = () =>
      run(() =>
        Promise.all([
          staffRequest(
            "/me/consent",
            "PUT",
            { purpose: "terms", policy_version: "draft-1", granted: true },
            csrf,
          ),
          staffRequest(
            "/me/consent",
            "PUT",
            { purpose: "privacy", policy_version: "draft-1", granted: true },
            csrf,
          ),
        ]),
      );

    return (
      <Entry badge="Policy agreement" title="Accept the current policies">
        <p className="m-0 text-sm leading-6 text-muted">
          Review the{" "}
          <a className="font-medium text-link underline" href="/terms">
            Terms of Service
          </a>{" "}
          and the{" "}
          <a className="font-medium text-link underline" href="/privacy">
            Privacy Policy
          </a>
          .
        </p>
        {error && <StaffNotice>{error}</StaffNotice>}
        <button type="button" className={staffButton} disabled={busy} onClick={() => void accept()}>
          {busy ? "Saving…" : "Accept and continue"}
        </button>
      </Entry>
    );
  }

  if (coordinate && !user.pbl_coordinator) {
    return (
      <Entry
        badge="Access restricted"
        title="PBL coordinator access"
        description="This area is unlocked only after your college administrator grants the PBL coordinator role."
      >
        <a className="w-fit text-sm font-medium text-link hover:underline" href="/faculty/reviews">
          Review assigned PBL teams
        </a>
      </Entry>
    );
  }

  if (recoveryCodes.length > 0) {
    return (
      <Entry
        badge="Authenticator backup"
        title="Save your recovery codes"
        description="Keep these single-use codes somewhere secure. Use one if you lose access to your authenticator."
      >
        <ul className="m-0 grid list-none grid-cols-2 gap-2 rounded-xl border border-hairline bg-raised p-4 font-mono text-sm">
          {recoveryCodes.map((code) => (
            <li key={code}>{code}</li>
          ))}
        </ul>
        <button type="button" className={staffButton} onClick={() => setRecoveryCodes([])}>
          Continue to workspace
        </button>
      </Entry>
    );
  }

  if (
    (admin && user.mfa_enabled && !user.mfa_verified) ||
    (coordinate && (!user.mfa_enabled || !user.mfa_verified))
  ) {
    return (
      <Entry
        badge="Security verification"
        title={user.mfa_enabled ? "Verify your authenticator" : "Set up your authenticator"}
        description="Use an authenticator app to protect privileged actions in this workspace."
      >
        {!user.mfa_enabled && !secret ? (
          <button
            type="button"
            className={staffButton}
            disabled={busy}
            onClick={() =>
              void run(async () => {
                const result = await staffRequest<{ secret: string }>(
                  "/auth/mfa/enroll",
                  "POST",
                  {},
                  csrf,
                );
                setSecret(result?.secret ?? "");
              })
            }
          >
            Get setup key
          </button>
        ) : (
          <form
            className="grid gap-4"
            onSubmit={(event) => {
              event.preventDefault();
              const code = new FormData(event.currentTarget).get("code");
              void run(async () => {
                const result = await staffRequest<{ recovery_codes?: string[] }>(
                  "/auth/mfa/" + (user.mfa_enabled ? "verify" : "confirm"),
                  "POST",
                  { code },
                  csrf,
                );
                setRecoveryCodes(result?.recovery_codes ?? []);
              });
            }}
          >
            {secret && !user.mfa_enabled && (
              <MFAEnrollment secret={secret} email={user.email ?? ""} />
            )}
            <label className="grid gap-1.5 text-sm font-medium">
              {user.mfa_enabled ? "Authenticator or recovery code" : "Authenticator code"}
              <input
                className={`${staffField} font-mono tracking-widest`}
                name="code"
                inputMode={user.mfa_enabled ? "text" : "numeric"}
                autoComplete="one-time-code"
                pattern={user.mfa_enabled ? undefined : "[0-9]{6}"}
                maxLength={12}
                placeholder="123456"
                required
              />
            </label>
            <button type="submit" className={staffButton} disabled={busy}>
              {busy ? "Verifying…" : "Verify and continue"}
            </button>
          </form>
        )}
        {error && <StaffNotice>{error}</StaffNotice>}
      </Entry>
    );
  }

  const defaultNav: StaffNavItem[] = admin
    ? [
        { id: "overview", label: "Overview", href: "/admin" },
        { id: "domains", label: "Domains", href: "/admin?section=domains" },
        { id: "departments", label: "Departments", href: "/admin?section=departments" },
        { id: "faculty", label: "Faculty", href: "/admin?section=faculty" },
        { id: "security", label: "Security", href: "/admin/settings", active: !showMfaPrompt },
      ]
    : [
        { id: "faculty", label: "My work", href: "/faculty" },
        { id: "programs", label: "Programs & reviews", href: "/faculty/programs" },
        { id: "mentor", label: "Assigned PBL teams", href: "/faculty/reviews" },
        ...(user.pbl_coordinator
          ? [{ id: "coordinator", label: "PBL coordination", href: "/faculty/pbl", badge: "Grant" }]
          : []),
        { id: "security", label: "Security", href: "/faculty/settings", active: !showMfaPrompt },
      ];

  const items = navItems ? navItems(user) : defaultNav;

  return (
    <StaffWorkspaceShell kind={kind} user={user} session={session} csrf={csrf} navItems={items}>
      {admin && !user.mfa_enabled && showMfaPrompt && !skipMfaPrompt && (
        <section
          className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-hairline bg-surface px-5 py-4"
          aria-label="Authenticator setup"
        >
          <div className="min-w-0 grid gap-0.5">
            <p className="m-0 text-sm font-medium text-on-surface">
              Add an authenticator for stronger account protection
            </p>
            <p className="m-0 text-xs text-muted">
              Email codes will be used at sign-in until an authenticator app is enabled.
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            <a className={`${staffButton} no-underline`} href="/admin/settings">
              Set up authenticator
            </a>
            <button
              type="button"
              className={staffSecondary}
              onClick={() => setSkipMfaPrompt(true)}
            >
              Skip for now
            </button>
          </div>
        </section>
      )}
      {children(csrf, user, session)}
    </StaffWorkspaceShell>
  );
}

export function StaffSecuritySettings({ kind }: { kind: StaffKind }) {
  return (
    <StaffGate kind={kind} showMfaPrompt={false}>
      {(csrf, user, session) => (
        <StaffSecurityPanel kind={kind} csrf={csrf} user={user} session={session} />
      )}
    </StaffGate>
  );
}

function StaffSecurityPanel({
  kind,
  csrf,
  user,
  session,
}: {
  kind: StaffKind;
  csrf: string;
  user: NonNullable<StaffSession["user"]>;
  session: StaffSession;
}) {
  const [secret, setSecret] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([]);
  const [enabled, setEnabled] = useState<boolean>();

  const mfaEnabled = enabled ?? user.mfa_enabled;
  const admin = kind === "admin";
  const dashboardHref = admin ? "/admin" : "/faculty";
  const studentOrigin = session.origins?.student ?? "https://localhost";
  const facultyOrigin = session.origins?.faculty ?? "https://faculty.localhost";
  const adminOrigin = session.origins?.admin ?? "https://admin.localhost";

  return (
    <div className="grid max-w-3xl gap-6">
      <div>
        <h1 className="m-0 font-display text-[clamp(1.5rem,2.5vw,2rem)] font-semibold leading-[1.19] tracking-[-0.015em]">
          Security settings
        </h1>
        <p className="mb-0 mt-1 text-sm leading-[21px] text-muted">
          {admin
            ? "Email OTP is used at every sign-in until an authenticator app is enabled. Skipping authenticator setup is allowed, though privileged changes require recent verification."
            : "Authenticator MFA is optional for regular faculty reviews, but required before performing PBL coordination actions."}
        </p>
      </div>

      <section
        aria-labelledby="security-account-heading"
        className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 sm:p-6"
      >
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 grid gap-0.5">
            <h2 id="security-account-heading" className="m-0 font-display text-lg font-semibold">
              Account &amp; portal isolation
            </h2>
            <p className="m-0 text-sm text-muted">
              Signed in as{" "}
              <strong className="font-mono text-on-surface">
                {user.email || user.display_name}
              </strong>
              {user.college_name ? ` · ${user.college_name}` : ""}
            </p>
          </div>
          <span
            className={`inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-semibold ${
              user.mfa_verified
                ? "border-success/35 bg-success/10 text-success"
                : mfaEnabled
                  ? "border-warning/35 bg-warning/10 text-warning"
                  : "border-hairline bg-raised text-muted"
            }`}
          >
            {user.mfa_verified
              ? "Verified recently"
              : mfaEnabled
                ? "Authenticator enabled"
                : admin
                  ? "Email OTP active"
                  : "MFA optional"}
          </span>
        </div>

        <nav className="flex flex-wrap items-center gap-3 text-sm" aria-label="Switch account">
          <a className="font-medium text-link hover:underline" href={dashboardHref}>
            Continue to dashboard
          </a>
          <a className="text-link hover:underline" href={`${studentOrigin}/login`}>
            Switch to student
          </a>
          <a className="text-link hover:underline" href={`${facultyOrigin}/faculty/login`}>
            Switch to faculty
          </a>
          <a className="text-link hover:underline" href={`${adminOrigin}/admin/login`}>
            Switch to administrator
          </a>
        </nav>

        <div className="border-t border-hairline pt-4">
          <StaffSignOut csrf={csrf} kind={kind} />
        </div>
      </section>

      <section
        aria-labelledby="security-appearance-heading"
        className="grid gap-3 rounded-2xl border border-hairline bg-surface p-5 sm:p-6"
      >
        <div>
          <h2 id="security-appearance-heading" className="m-0 font-display text-lg font-semibold">
            Workspace appearance
          </h2>
          <p className="mb-0 mt-1 text-sm text-muted">
            Choose System default, Light, or Dark across your browser.
          </p>
        </div>
        <AppearanceControl variant="select" />
      </section>

      <section
        aria-labelledby="security-mfa-heading"
        className="grid gap-4 rounded-2xl border border-hairline bg-surface p-5 sm:p-6"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 id="security-mfa-heading" className="m-0 font-display text-lg font-semibold">
              Authenticator app
            </h2>
            <p className="mb-0 mt-1 text-sm text-muted">
              Authenticator protection is optional. If enabled, you verify it after signing in.
            </p>
          </div>
          <span className="rounded-full border border-hairline bg-raised px-2.5 py-0.5 text-xs font-medium text-on-surface">
            Authenticator: <strong>{mfaEnabled ? "Enabled" : "Not set up"}</strong>
          </span>
        </div>

        {!mfaEnabled && !secret && (
          <div className="flex flex-wrap gap-2.5">
            <button
              type="button"
              className={staffButton}
              disabled={busy}
              onClick={() => {
                setBusy(true);
                setError("");
                void staffRequest<{ secret: string }>("/auth/mfa/enroll", "POST", {}, csrf)
                  .then((result) => setSecret(result?.secret ?? ""))
                  .catch((problem: Error) => setError(problem.message))
                  .finally(() => setBusy(false));
              }}
            >
              Set up authenticator
            </button>
            <a className={`${staffSecondary} no-underline`} href={dashboardHref}>
              Skip for now
            </a>
          </div>
        )}

        {secret && (
          <div className="grid gap-4">
            <MFAEnrollment secret={secret} email={user.email ?? ""} />
            <form
              className="flex flex-wrap items-end gap-3"
              onSubmit={(event) => {
                event.preventDefault();
                setBusy(true);
                setError("");
                setNotice("");
                const code = new FormData(event.currentTarget).get("code");
                void staffRequest<{ recovery_codes?: string[] }>(
                  "/auth/mfa/confirm",
                  "POST",
                  { code },
                  csrf,
                )
                  .then((result) => {
                    setRecoveryCodes(result?.recovery_codes ?? []);
                    setSecret("");
                    setEnabled(true);
                    setNotice("Authenticator enabled.");
                  })
                  .catch((problem: Error) => setError(problem.message))
                  .finally(() => setBusy(false));
              }}
            >
              <label className="grid min-w-[200px] flex-1 gap-1.5 text-sm font-medium">
                6-digit authenticator code
                <input
                  className={`${staffField} font-mono tracking-widest`}
                  name="code"
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  pattern="[0-9]{6}"
                  maxLength={6}
                  placeholder="123456"
                  required
                />
              </label>
              <button type="submit" className={staffButton} disabled={busy}>
                Confirm authenticator
              </button>
              <a className={`${staffSecondary} no-underline`} href={dashboardHref}>
                Skip for now
              </a>
            </form>
          </div>
        )}

        {mfaEnabled && (
          <form
            className="flex flex-wrap items-end gap-3"
            onSubmit={(event) => {
              event.preventDefault();
              setBusy(true);
              setError("");
              setNotice("");
              const code = new FormData(event.currentTarget).get("code");
              void staffRequest("/auth/mfa/verify", "POST", { code }, csrf)
                .then(() => setNotice("Authenticator verified for 10 minutes."))
                .catch((problem: Error) => setError(problem.message))
                .finally(() => setBusy(false));
            }}
          >
            <label className="grid min-w-[220px] flex-1 gap-1.5 text-sm font-medium">
              Authenticator or recovery code
              <input
                className={`${staffField} font-mono`}
                name="code"
                autoComplete="one-time-code"
                placeholder="123456"
                required
              />
            </label>
            <button type="submit" className={staffSecondary} disabled={busy}>
              Verify authenticator
            </button>
          </form>
        )}

        {notice && <StaffStatusBanner>{notice}</StaffStatusBanner>}
        {error && <StaffNotice>{error}</StaffNotice>}

        {recoveryCodes.length > 0 && (
          <div className="grid gap-2.5 rounded-xl border border-hairline bg-raised p-4">
            <p className="m-0 text-sm font-medium text-on-surface">
              Save these recovery codes now. They will not be shown again.
            </p>
            <ul className="m-0 grid list-none grid-cols-2 gap-2 p-0 font-mono text-sm">
              {recoveryCodes.map((code) => (
                <li key={code}>{code}</li>
              ))}
            </ul>
          </div>
        )}
      </section>
    </div>
  );
}

export function StaffSignOut({
  csrf,
  kind,
  compact = false,
}: {
  csrf: string;
  kind: StaffKind;
  compact?: boolean;
}) {
  const [error, setError] = useState("");
  return (
    <div className="grid gap-2">
      <button
        type="button"
        className={compact ? `${staffSecondary} w-full min-h-9 px-3 py-1.5 text-xs` : staffSecondary}
        onClick={() => {
          setError("");
          void staffRequest("/auth/logout", "POST", {}, csrf)
            .then(() =>
              window.location.assign(kind === "admin" ? "/admin/login" : "/faculty/login"),
            )
            .catch((problem: Error) => setError(problem.message));
        }}
      >
        Sign out
      </button>
      {error && <StaffNotice>{error}</StaffNotice>}
    </div>
  );
}
