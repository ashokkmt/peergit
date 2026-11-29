"use client";

import { useCallback, useEffect, useState } from "react";
import { readApiEnvelope } from "@/lib/http";

type RequestItem = {
  id: string;
  type: string;
  state: string;
  created_at: string;
  download_expires_at: string;
};

const STATE_STYLES: Record<string, string> = {
  completed: "border-success/35 bg-success/10 text-success",
  approved: "border-success/35 bg-success/10 text-success",
  pending: "border-warning/35 bg-warning/10 text-warning",
  processing: "border-warning/35 bg-warning/10 text-warning",
  rejected: "border-danger/35 bg-danger/10 text-danger",
};

function formatTimestamp(raw: string): string {
  if (!raw) return "";
  const parsed = new Date(raw);
  return Number.isNaN(parsed.getTime()) ? raw : parsed.toLocaleString();
}

export function PrivacyRequests() {
  const [csrf, setCsrf] = useState("");
  const [items, setItems] = useState<RequestItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyType, setBusyType] = useState<"export" | "deletion" | null>(null);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [sessionResponse, requestsResponse] = await Promise.all([
        fetch("/api/v1/session", { cache: "no-store" }),
        fetch("/api/v1/me/privacy-requests", { cache: "no-store" }),
      ]);
      const session = await readApiEnvelope<{ csrf_token?: string }>(
        sessionResponse,
        "Could not read session",
      );
      const requests = await readApiEnvelope<{ items?: RequestItem[] }>(
        requestsResponse,
        "Could not read privacy requests",
      );
      if (!sessionResponse.ok || !requestsResponse.ok) {
        throw new Error(
          requests.error?.message ?? session.error?.message ?? "Sign in to use privacy tools.",
        );
      }
      setCsrf(session.data?.csrf_token ?? "");
      setItems(requests.data?.items ?? []);
      setError("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Privacy requests are unavailable.");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function create(type: "export" | "deletion") {
    if (busyType) return;
    setBusyType(type);
    setMessage("");
    setError("");
    try {
      const response = await fetch("/api/v1/me/privacy-requests", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
        body: JSON.stringify({ type }),
      });
      const result = await readApiEnvelope<{ id?: string }>(
        response,
        "Could not create privacy request",
      );
      if (!response.ok) {
        throw new Error(result.error?.message ?? "Could not create privacy request");
      }
      setConfirmDelete(false);
      setMessage(
        type === "export"
          ? "Your account export is ready for seven days."
          : "Your deletion request is waiting for a campus privacy review.",
      );
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Privacy request failed.");
    } finally {
      setBusyType(null);
    }
  }

  return (
    <section
      aria-labelledby="privacy-requests-heading"
      className="grid gap-4 rounded-2xl border border-hairline bg-surface p-6"
    >
      <div>
        <h2 id="privacy-requests-heading" className="m-0 text-[22px] font-semibold">
          Data export and deletion
        </h2>
        <p className="mb-0 mt-1.5 max-w-3xl text-sm leading-5 text-muted">
          Exports contain your account, consent, and project membership metadata; they never include
          another student’s private data or repository contents. Exports expire after seven days.
          Deletion requests are reviewed against shared academic and legal retention duties.
        </p>
      </div>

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

      {message && (
        <p
          role="status"
          className="m-0 rounded-xl border border-success/35 bg-success/10 p-3 text-sm text-success"
        >
          {message}
        </p>
      )}

      <div className="flex flex-wrap items-center gap-2.5">
        <button
          type="button"
          disabled={loading || busyType !== null}
          onClick={() => void create("export")}
          className="inline-flex min-h-10 cursor-pointer items-center rounded-lg border border-control bg-surface px-3.5 py-2 text-[13px] font-medium text-on-surface hover:bg-raised disabled:cursor-not-allowed disabled:opacity-60"
        >
          {busyType === "export" ? "Creating export…" : "Create data export"}
        </button>

        {!confirmDelete && (
          <button
            type="button"
            disabled={loading || busyType !== null}
            onClick={() => setConfirmDelete(true)}
            className="inline-flex min-h-10 cursor-pointer items-center rounded-lg border border-danger/40 bg-surface px-3.5 py-2 text-[13px] font-medium text-danger hover:bg-raised disabled:cursor-not-allowed disabled:opacity-60"
          >
            Request account deletion
          </button>
        )}
      </div>

      {confirmDelete && (
        <div className="grid gap-3 rounded-xl border border-danger/35 bg-canvas p-4">
          <p className="m-0 text-sm text-on-surface">
            Account deletion removes your personal profile and private credentials after campus
            retention checks complete. Shared course submissions and transferred project records may
            remain under institutional rules.
          </p>
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              disabled={busyType !== null}
              onClick={() => void create("deletion")}
              className="inline-flex min-h-9 cursor-pointer items-center rounded-lg bg-danger px-3.5 py-1.5 text-[13px] font-semibold text-white hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-60"
            >
              {busyType === "deletion" ? "Submitting…" : "Confirm deletion request"}
            </button>
            <button
              type="button"
              disabled={busyType !== null}
              onClick={() => setConfirmDelete(false)}
              className="inline-flex min-h-9 cursor-pointer items-center rounded-lg border border-control bg-surface px-3.5 py-1.5 text-[13px] font-medium text-on-surface hover:bg-raised disabled:cursor-not-allowed disabled:opacity-60"
            >
              Cancel
            </button>
          </div>
        </div>
      )}

      {loading ? (
        <p className="m-0 text-sm text-muted">Loading privacy requests…</p>
      ) : items.length === 0 ? (
        <p className="m-0 text-sm text-muted">No export or deletion requests submitted yet.</p>
      ) : (
        <ul className="m-0 grid list-none gap-2.5 p-0">
          {items.map((item) => {
            const badgeTone =
              STATE_STYLES[item.state] ?? "border-hairline bg-raised text-muted";
            const canDownload =
              item.type === "export" &&
              item.state === "completed" &&
              Boolean(item.download_expires_at);

            return (
              <li
                key={item.id}
                className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-hairline bg-canvas p-3.5"
              >
                <div className="min-w-0 grid gap-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-medium text-on-surface">
                      {item.type === "export" ? "Data export" : "Deletion request"}
                    </span>
                    <span
                      className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-semibold capitalize ${badgeTone}`}
                    >
                      {item.state}
                    </span>
                  </div>
                  <span className="text-xs text-muted">
                    Requested {formatTimestamp(item.created_at)}
                    {canDownload
                      ? ` · Expires ${formatTimestamp(item.download_expires_at)}`
                      : ""}
                  </span>
                </div>

                {canDownload && (
                  <a
                    className="inline-flex min-h-9 items-center rounded-lg border border-control bg-surface px-3 py-1.5 text-xs font-medium text-link no-underline hover:bg-raised"
                    href={`/api/v1/me/privacy-requests/${encodeURIComponent(item.id)}/download`}
                  >
                    Download JSON
                  </a>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
