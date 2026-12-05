"use client";

import { useState } from "react";
import { QRCodeSVG } from "qrcode.react";

export function MFAEnrollment({ secret, email }: { secret: string; email: string }) {
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState("");
  const value = `otpauth://totp/${encodeURIComponent(`PeerGit:${email}`)}?secret=${secret}&issuer=PeerGit`;

  async function copyKey() {
    setError("");
    try {
      await navigator.clipboard.writeText(secret);
      setCopied(true);
    } catch {
      setError("Copy failed. Select and copy the setup key manually.");
    }
  }

  return (
    <div className="grid gap-4 rounded-xl border border-hairline bg-raised p-4 sm:p-5">
      <p className="m-0 text-sm text-on-surface">
        Scan this QR code or enter the manual setup key in your authenticator app.
      </p>
      <div className="w-fit rounded-xl border border-hairline bg-white p-3">
        <QRCodeSVG value={value} size={176} level="M" marginSize={3} />
      </div>
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <div className="min-w-0">
          <span className="block text-xs font-medium text-muted">Manual setup key</span>
          <code className="mt-0.5 block break-all font-mono text-sm font-medium text-on-surface">
            {secret}
          </code>
        </div>
        <button
          type="button"
          className="inline-flex min-h-10 shrink-0 cursor-pointer items-center justify-center rounded-lg border border-control bg-surface px-3.5 py-2 text-[13px] font-medium text-on-surface hover:bg-canvas focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link"
          onClick={() => void copyKey()}
        >
          {copied ? "Copied" : "Copy key"}
        </button>
      </div>
      {copied && (
        <p role="status" className="m-0 text-xs text-success">
          Manual setup key copied to clipboard.
        </p>
      )}
      {error && (
        <p role="alert" className="m-0 text-xs text-danger">
          {error}
        </p>
      )}
    </div>
  );
}
