# Environment boundaries

**Change note — 2026-12-03:** Added distinct student, faculty and administrator origins and matching web build values. The API must be reachable only through a trusted proxy that overwrites the portal-host header.

| Environment | Runtime and data |
|---|---|
| Local | Go API/worker and Next.js on the host; Compose PostgreSQL, SeaweedFS, Mailpit, and Caddy. Synthetic data only. |
| Staging | Production-shaped immutable images with separate database, object storage, secrets, and test provider accounts. |
| Production | Qualified host and approved providers, encrypted storage, independent backups, external monitoring, and a named operator. |

Keep separate environment files and secret stores. Never copy production data to local or staging. Production must not use local credentials, debug logging, development bind mounts, or captured email. Deploy the same built artifacts from staging to production without rebuilding.


For production Caddy routing, start from [`Caddyfile.production.example`](../deploy/caddy/Caddyfile.production.example) and set `PEERGIT_STUDENT_HOST`, `PEERGIT_FACULTY_HOST`, and `PEERGIT_ADMIN_HOST` to the configured DNS names. Provision DNS and certificates for all three hosts before deployment.

Set distinct `APP_ORIGIN`, `FACULTY_ORIGIN`, and `ADMIN_ORIGIN` values to HTTPS origins. Set `NEXT_PUBLIC_STUDENT_ORIGIN`, `NEXT_PUBLIC_FACULTY_ORIGIN`, and `NEXT_PUBLIC_ADMIN_ORIGIN` to the same values when building the web application. Route each host through the same API/web deployment and overwrite `X-PeerGit-Portal` at the proxy. Do not expose the API directly to public traffic. Keep the GitHub OAuth callback on the student origin and ensure staff password mail uses the faculty/admin origins.
