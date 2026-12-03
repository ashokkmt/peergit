"use client";

import { useState } from "react";
import { QRCodeSVG } from "qrcode.react";

export function MFAEnrollment({ secret, email }: { secret: string; email: string }) {
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState("");
  const value = `otpauth://totp/${encodeURIComponent(`PeerGit:${email}`)}?secret=${secret}&issuer=PeerGit`;
  return <div className="grid gap-3 rounded-xl border border-hairline bg-surface p-4">
    <p className="m-0 text-sm">Scan this QR code or enter the setup key in your authenticator app.</p>
    <div className="w-fit rounded-lg bg-white p-3"><QRCodeSVG value={value} size={192} level="M" marginSize={4} /></div>
    <div className="grid gap-2 sm:grid-cols-[1fr_auto] sm:items-center">
      <code className="break-all rounded-lg bg-raised p-3 text-sm">{secret}</code>
      <button type="button" className="w-fit rounded-lg border border-control bg-surface px-3 py-2 text-sm font-medium hover:bg-raised focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link" onClick={async () => {
        setError("");
        try { await navigator.clipboard.writeText(secret); setCopied(true); }
        catch { setError("Copy failed. Select and copy the setup key."); }
      }}>{copied ? "Copied" : "Copy key"}</button>
    </div>
    {error && <p role="alert" className="m-0 text-sm text-danger">{error}</p>}
  </div>;
}
