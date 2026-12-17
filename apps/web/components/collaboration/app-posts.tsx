"use client";

import { FormEvent, useEffect, useRef, useState } from "react";
import { fetchSession, readApiEnvelope } from "@/lib/http";

const api = "/api/v1/app-posts";
const panel = "grid min-w-0 gap-4 rounded-xl border border-hairline bg-surface p-4 sm:p-6";
const field = "grid min-w-0 gap-1.5 text-sm font-medium text-on-surface";
const input = "min-h-11 w-full rounded-lg border border-control bg-canvas px-3 py-2 text-on-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link";
const primary = "inline-flex min-h-11 w-fit items-center justify-center rounded-lg border border-primary bg-primary px-4 py-2 text-sm font-semibold text-on-primary no-underline hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link disabled:opacity-60";
const secondary = "inline-flex min-h-11 w-fit cursor-pointer items-center rounded-lg border border-control bg-surface px-3 py-2 text-sm font-medium text-on-surface no-underline hover:bg-raised focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link disabled:opacity-60";
const link = "font-medium text-link hover:underline focus-visible:outline-2 focus-visible:outline-offset-2";
const labels: Record<string, string> = {
  worked: "Worked", got_stuck: "Got stuck", suggestion: "Suggestion", open: "Open",
  awaiting_retest: "Awaiting retest", request_retest: "Retest requested", fixed: "Fixed for me",
  still_stuck: "Still stuck", close: "Thread closed", closed: "Closed", reply: "Reply",
};

type Project = { id: string; title: string };
type Post = {
  id: string; title: string; task: string; demo_url: string; author: string; is_author: boolean; has_feedback: boolean;
  closed: boolean; version: number; created_at: string; project_id?: string | null;
  project_title?: string | null; has_attachment?: boolean;
};
type Feedback = {
  id: string; tester: string; is_tester: boolean; outcome: string; note: string;
  status: string; round: number; version: number; provider_url?: string | null;
};
type Reply = {
  id: string; author: string; is_author: boolean; kind: string; body: string; round: number;
  created_at: string; provider_url?: string | null;
};
type Page<T> = { items: T[]; next_cursor?: string };
type Send = (path: string, body: Record<string, string | number>, method?: string) => Promise<string | undefined>;

async function read<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(path, { cache: "no-store", signal });
  const message = "Campus testing is unavailable. Check your campus access and try again.";
  const { data, error } = await readApiEnvelope<T>(response, message);
  if (!response.ok || !data) throw new Error(error?.message ?? message);
  return data;
}

function usePage<T>(path: string, revision = 0, enabled = true) {
  const [items, setItems] = useState<T[]>([]);
  const [next, setNext] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(enabled);
  const [refresh, setRefresh] = useState(0);
  const [position, setPosition] = useState<{ path: string; revision: number; cursor: string } | null>(null);
  const cursor = position?.path === path && position.revision === revision ? position.cursor : "";
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    void (async () => {
      setBusy(true);
      setError("");
      try {
        const url = new URL(path, window.location.origin);
        if (cursor) url.searchParams.set("cursor", cursor);
        const data = await read<Page<T>>(url.toString(), controller.signal);
        if (controller.signal.aborted) return;
        setItems((old) => cursor ? [...old, ...data.items] : data.items);
        setNext(data.next_cursor ?? "");
      } catch (problem) {
        if (controller.signal.aborted) return;
        setError(problem instanceof Error ? problem.message : "Campus testing is unavailable.");
        setItems([]);
        setNext("");
      } finally {
        if (!controller.signal.aborted) setBusy(false);
      }
    })();
    return () => controller.abort();
  }, [path, revision, enabled, cursor, refresh]);
  return { items, next, busy, error, more: () => setPosition({ path, revision, cursor: next }), retry: () => {
    setPosition(null);
    setRefresh((v) => v + 1);
  } };
}

function PageControls({ busy, error, next, more, retry }: {
  busy: boolean; error: string; next: string; more: () => void; retry: () => void;
}) {
  return <>
    {error && <p role="alert" className="m-0 text-sm text-danger">{error} <button className={secondary} onClick={retry}>Retry</button></p>}
    {busy && <p role="status" className="m-0 text-sm text-muted">Loading…</p>}
    {next && <button className={secondary} disabled={busy} onClick={more}>Load more</button>}
  </>;
}

function useSend(onSaved?: () => void) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const inFlight = useRef(false);
  const send: Send = async (path, body, method = "POST") => {
    if (inFlight.current) return;
    inFlight.current = true;
    setBusy(true);
    setError("");
    setSaved(false);
    try {
      const { data: session } = await readApiEnvelope<{ csrf_token?: string }>(await fetchSession(), "Sign in to continue.");
      const response = await fetch(api + path, { method, headers: {
        "Content-Type": "application/json", "X-CSRF-Token": session?.csrf_token ?? "",
      }, body: JSON.stringify(body) });
      const { data, error } = await readApiEnvelope<{ id: string }>(response, "The change could not be saved.");
      if (!response.ok || !data) throw new Error(error?.message ?? "The change could not be saved.");
      setSaved(true);
      onSaved?.();
      return data.id;
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : "The change could not be saved.");
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  };
  return { send, error, busy, saved };
}

export function ProjectAppPosts({ projectID, manager, canAttach }: { projectID: string; manager: boolean; canAttach: boolean }) {
  const page = usePage<Post>(`${api}?project_id=${encodeURIComponent(projectID)}`);
  return <section className={panel} aria-label="Project testing">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <h2 className="m-0 text-xl font-semibold">Testing</h2>
      {manager && <a className={primary} href={canAttach ? `/app-posts/new?project=${encodeURIComponent(projectID)}` : "/app-posts/new"}>Ask classmates to test</a>}
    </div>
    {page.items.map((post) => <article key={post.id} className="grid gap-1 border-t border-hairline pt-3">
      <a className={link} href={`/app-posts/${post.id}`}>{post.title}</a>
      <p className="m-0 break-words text-sm text-muted">{post.closed ? "Closed" : "Needs testers"} · {post.task}</p>
    </article>)}
    {!page.busy && !page.error && page.items.length === 0 && <p className="m-0 text-sm text-muted">There are no app posts for this project.</p>}
    <PageControls {...page} />
  </section>;
}

export function NewAppPost({ project }: { project?: string }) {
  const choices = usePage<Project>(api + "/projects");
  const [selected, setSelected] = useState(project ?? "");
  const { send, busy, error } = useSend();
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const values = new FormData(event.currentTarget);
    const id = await send("", {
      title: String(values.get("title")), demo_url: String(values.get("demo_url")), task: String(values.get("task")), project_id: selected,
    });
    if (id) window.location.assign(`/app-posts/${id}`);
  }
  return <>
    <a className={link} href="/feed">← Campus feed</a>
    <h1 className="m-0 font-display text-3xl font-semibold">Ask classmates to test</h1>
    <form className={panel} onSubmit={(event) => void submit(event)}>
      <label className={field}>Title<input className={input} name="title" required minLength={3} maxLength={120} /></label>
      <label className={field}>Live demo URL
        <input className={input} name="demo_url" type="url" placeholder="https://your-app.example" required maxLength={2048} />
      </label>
      <label className={field}>What should classmates try?
        <textarea className={input} name="task" required rows={4} minLength={3} maxLength={2000} />
      </label>
      <label className={field}>Attach a campus project (optional)
        <select className={input} value={selected} onChange={(event) => setSelected(event.target.value)}>
          <option value="">No project</option>
          {selected && !choices.items.some((item) => item.id === selected) && <option value={selected}>{choices.busy ? "Loading selected project…" : "Selected project"}</option>}
          {choices.items.map((item) => <option key={item.id} value={item.id}>{item.title}</option>)}
        </select>
      </label>
      <PageControls {...choices} />
      <p className="m-0 text-sm text-muted">Verified classmates can open the demo directly on its host.</p>
      {error && <p role="alert" className="m-0 text-sm text-danger">{error}</p>}
      <button type="submit" className={primary} disabled={busy}>Publish app post</button>
    </form>
  </>;
}

export function AppPost({ id, feedbackID }: { id: string; feedbackID?: string }) {
  const [post, setPost] = useState<Post | null>(null);
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  const [fullThreadList, setFullThreadList] = useState(!feedbackID);
  const refresh = () => setRevision((n) => n + 1);
  const { send, error: writeError, busy, saved } = useSend(refresh);
  const feedbackPath = `${api}/${id}/feedback${fullThreadList ? "" : `?thread=${encodeURIComponent(feedbackID ?? "")}`}`;
  const feedback = usePage<Feedback>(feedbackPath, revision, Boolean(post));
  const choices = usePage<Project>(api + "/projects", revision, Boolean(post?.is_author));
  useEffect(() => {
    const controller = new AbortController();
    void read<Post>(`${api}/${id}`, controller.signal).then((value) => {
      if (controller.signal.aborted) return;
      setPost(value);
      setError("");
    }).catch((problem: Error) => {
      if (controller.signal.aborted) return;
      setPost(null);
      setError(problem.message);
    });
    return () => controller.abort();
  }, [id, revision]);
  useEffect(() => {
    const onFocus = () => setRevision((n) => n + 1);
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, []);

  return <>
    <a className={link} href="/feed">← Campus feed</a>
    {error && <p role="alert" className="m-0 text-sm text-danger">{error} <button className={secondary} onClick={refresh}>Retry</button></p>}
    {!post && !error && <p role="status" className="m-0 text-sm text-muted">Loading app post…</p>}
    {post && <>
      <article className={panel}>
        <div className="flex flex-wrap items-center gap-2 text-sm text-muted">
          <span className="rounded-full border border-hairline bg-raised px-2 py-1 font-medium text-on-surface">{post.closed ? "Closed" : "Needs testers"}</span>
          <span>Campus · {post.author}</span>
        </div>
        <h1 className="m-0 break-words font-display text-3xl font-semibold">{post.title}</h1>
        <h2 className="m-0 text-lg font-semibold">What to try</h2>
        <p className="m-0 whitespace-pre-wrap break-words">{post.task}</p>
        <div className="flex flex-wrap items-center gap-3">
          <a className={primary} href={post.demo_url} rel="noreferrer noopener" target="_blank">Try the app</a>
          <span className="min-w-0 break-all text-sm text-muted">{new URL(post.demo_url).host} · opens in a new tab</span>
        </div>
        {post.project_id && <a className={link} href={`/projects/${post.project_id}?tab=testing`}>{post.project_title}</a>}
        {!post.is_author && <Report name="Report app post" busy={busy} send={(reason) => send(`/${id}/reports`, { reason })} />}
      </article>
      {post.is_author && <section className={panel} aria-label="Manage app post">
        <form className="grid gap-3" key={post.version} onSubmit={(event) => {
          event.preventDefault();
          const values = new FormData(event.currentTarget);
          void send(`/${id}/project`, { version: post.version, project_id: String(values.get("project_id")) }, "PATCH");
        }}>
          <label className={field}>Attached project
            <select className={input} name="project_id" defaultValue={post.project_id ?? ""}>
              <option value="">No project</option>
              {post.project_id && !choices.items.some((item) => item.id === post.project_id) &&
                <option value={post.project_id}>{post.project_title}</option>}
              {choices.items.map((item) => <option key={item.id} value={item.id}>{item.title}</option>)}
            </select>
          </label>
          {post.has_attachment && !post.project_id && <p className="m-0 text-sm text-muted">The attached project is unavailable. You can detach it or choose another.</p>}
          <PageControls {...choices} />
          <button className={secondary} disabled={busy}>Save attachment</button>
        </form>
        {!post.closed && <button className={secondary} disabled={busy} onClick={() => void send(`/${id}/close`, { version: post.version })}>Close app post</button>}
      </section>}
      {(writeError || saved) && <p role={writeError ? "alert" : "status"} className={`m-0 text-sm ${writeError ? "text-danger" : "text-success"}`}>{writeError || "Saved."}</p>}
      {!post.is_author && !post.closed && !post.has_feedback &&
        <FeedbackForm post={post} send={send} busy={busy} />}
      {post.closed && <p className="m-0 text-sm text-muted">New feedback is closed. Existing discussions and retests are available.</p>}
      <section className="grid gap-3" aria-label="Testing feedback">
        <h2 className="m-0 text-xl font-semibold">Feedback and retests</h2>
        {!fullThreadList && <button className={secondary} onClick={() => { feedback.retry(); setFullThreadList(true); }}>Show all feedback</button>}
        {!feedback.busy && !feedback.error && feedback.items.length === 0 && <p className="m-0 text-sm text-muted">No feedback yet.</p>}
        {feedback.items.map((item) => <Thread key={item.id} post={post} feedback={item} send={send} busy={busy} defaultOpen={item.id === feedbackID} revision={revision} />)}
        <PageControls {...feedback} />
      </section>
    </>}
  </>;
}

function FeedbackForm({ post, send, busy }: { post: Post; send: Send; busy: boolean }) {
  const [outcome, setOutcome] = useState("worked");
  return <form className={panel} onSubmit={async (event) => {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    if (await send(`/${post.id}/feedback`, { outcome, note: String(data.get("note")), provider_url: String(data.get("provider_url") ?? "") })) form.reset();
  }}>
    <h2 className="m-0 text-xl font-semibold">Share your result</h2>
    <label className={field}>Result<select className={input} aria-label="Result" value={outcome} onChange={(event) => setOutcome(event.target.value)}>
      <option value="worked">Worked</option><option value="got_stuck">Got stuck</option><option value="suggestion">Suggestion</option>
    </select></label>
    <label className={field}>What happened?
      <textarea className={input} name="note" rows={3} maxLength={2000} required={outcome !== "worked"}
        placeholder={outcome === "got_stuck" ? "For example, couldn’t open the app." : undefined} />
    </label>
    {post.project_id && <ProviderField />}
    <button className={primary} disabled={busy}>Submit feedback</button>
  </form>;
}

function ProviderField() {
  return <label className={field}>GitHub issue or pull request (optional)
    <input className={input} type="url" name="provider_url" maxLength={2048} placeholder="https://github.com/owner/repo/pull/1" />
  </label>;
}

function Report({ name, busy, send }: { name: string; busy: boolean; send: (reason: string) => Promise<string | undefined> }) {
  const [reported, setReported] = useState(false);
  return <details className="text-sm">
    <summary className={`w-fit cursor-pointer ${link}`}>{name}</summary>
    {reported ? <p role="status">Report sent.</p> : <form className="mt-2 grid gap-2" onSubmit={async (event) => {
      event.preventDefault();
      const values = new FormData(event.currentTarget);
      if (await send(String(values.get("reason")))) setReported(true);
    }}>
      <label className={field}>Reason<textarea className={input} required name="reason" minLength={5} maxLength={1000} /></label>
      <button className={secondary} disabled={busy}>Send report</button>
    </form>}
  </details>;
}

function Thread({ post, feedback, send, busy, defaultOpen, revision }: {
  post: Post; feedback: Feedback; send: Send; busy: boolean; defaultOpen: boolean; revision: number;
}) {
  const [open, setOpen] = useState(defaultOpen);
  const path = `/${post.id}/feedback/${feedback.id}`;
  const replies = usePage<Reply>(api + path + "/replies", revision, open);
  const retry = useRef<{ key: string; id: string } | null>(null);
  const postAuthor = post.is_author;
  const canReply = feedback.status !== "closed";
  async function reply(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    const submitter = (event.nativeEvent as SubmitEvent).submitter as HTMLButtonElement | null;
    const action = submitter?.value || "replies";
    const verdict = action === "fixed" || action === "still_stuck" ? action : "";
    const payload = { version: feedback.version, body: String(data.get("body") ?? ""),
      provider_url: String(data.get("provider_url") ?? ""), verdict };
    const key = JSON.stringify([action, payload.body, payload.provider_url]);
    if (retry.current?.key !== key) retry.current = { key, id: crypto.randomUUID() };
    if (await send(`${path}/${verdict ? "verdict" : action}`, { ...payload, client_reply_id: retry.current.id })) {
      retry.current = null;
      form.reset();
    }
  }
  return <details className={panel} open={open} onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary className="cursor-pointer font-semibold focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link">
      {feedback.tester} · {labels[feedback.outcome]} · {labels[feedback.status]}
    </summary>
    {open && <div className="grid gap-4">
      {feedback.note && <p className="m-0 whitespace-pre-wrap break-words">{feedback.note}</p>}
      {feedback.provider_url && <a className={link} href={feedback.provider_url} rel="noreferrer noopener" target="_blank">Related GitHub record</a>}
      {!feedback.is_tester && <Report name="Report feedback" busy={busy} send={(reason) => send(`/${post.id}/reports`, { feedback_id: feedback.id, reason })} />}
      {replies.items.map((item) => <article key={item.id} className="grid gap-2 border-t border-hairline pt-3">
        <p className="m-0 text-sm font-semibold">{item.author} · {labels[item.kind]}{item.kind !== "reply" && item.round > 0 ? ` · Round ${item.round}` : ""}</p>
        {item.body && <p className="m-0 whitespace-pre-wrap break-words text-sm">{item.body}</p>}
        {item.provider_url && <a className={link} href={item.provider_url} rel="noreferrer noopener" target="_blank">Related GitHub record</a>}
        {!item.is_author && <Report name="Report reply" busy={busy} send={(reason) => send(`/${post.id}/reports`, { feedback_id: feedback.id, reply_id: item.id, reason })} />}
      </article>)}
      <PageControls {...replies} />
      {canReply && <>
        <form className="grid gap-2" onSubmit={(event) => void reply(event)}>
          <label className={field}>Reply<textarea className={input} name="body" rows={2} required maxLength={2000} /></label>
          {post.project_id && <ProviderField />}
          <button className={secondary} disabled={busy} value="replies">Send reply</button>
        </form>
        {postAuthor && feedback.status === "open" && <form className="grid gap-2" onSubmit={(event) => void reply(event)}>
          <label className={field}>What changed? (optional)<textarea className={input} name="body" rows={2} maxLength={2000} /></label>
          {post.project_id && <ProviderField />}
          <button className={primary} disabled={busy} value="retest">Request retest</button>
        </form>}
        {feedback.is_tester && feedback.status === "awaiting_retest" && <form className="flex flex-wrap gap-2" onSubmit={(event) => void reply(event)}>
          <button className={primary} disabled={busy} value="fixed">Fixed for me</button>
          <button className={secondary} disabled={busy} value="still_stuck">Still stuck</button>
        </form>}
        {(postAuthor || feedback.is_tester) && <form onSubmit={(event) => void reply(event)}>
          <button className={secondary} disabled={busy} value="close">Close thread</button>
        </form>}
      </>}
    </div>}
  </details>;
}
