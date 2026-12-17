# Local development

The API, worker and Next.js app run on the host. Compose provides PostgreSQL, SeaweedFS, Mailpit and Caddy. The [MVP runbook](../plans/mvp-implementation.md#current-checkout-runbook) covers local setup and GitHub App authorization.

## Start

In PowerShell at the repository root:

```powershell
if (-not (Test-Path .env)) { Copy-Item .env.example .env }
docker compose -f deploy/compose/local.yml up -d --wait
go run ./cmd/migrate
```

The Go commands load `.env` from the repository root. Apply the consolidated baseline to an empty database. Existing local databases with older checksums need the [disposable database reset](../plans/mvp-implementation.md#disposable-local-reset). In separate host terminals:

```powershell
go run ./cmd/api
```

```powershell
go run ./cmd/worker
```

The worker processes verification and staff email, GitHub synchronization, notifications, and event submission verification. Inspect dead jobs with `go run ./cmd/jobctl`.

```powershell
npm --prefix apps/web ci
npm --prefix apps/web run dev
```

Use `https://localhost` through Caddy for browser sign-in. Follow the run guide for local CA trust. The API exposes `/healthz`, `/readyz` and `/metrics` through the same origin.

Run `node scripts/test.mjs` for the same checks as CI. It creates a disposable Compose project with PostgreSQL, SeaweedFS, Mailpit, and a test proxy. It applies migrations twice and runs Go tests and static analysis, the web type check and build, and Playwright with a fake GitHub provider. Stop the interactive stack first so its ports are available.

For a focused baseline check, set `TEST_DATABASE_URL` to a disposable PostgreSQL database and run `go test ./tests/integration -run '^TestPlatformMigrationsAndDurableWork$' -count=1 -v`. The [verification guide](../plans/mvp-implementation.md#verification-and-test-commands) lists the other checks and the conditions for live provider testing.

## Stop and reset

Stop containers without deleting local database, object, or Caddy data:

```powershell
docker compose -f deploy/compose/local.yml --profile tools down
```

Confirm the local Compose project and its PostgreSQL volume before resetting. Reapply the baseline with `go run ./cmd/migrate` and repeat the command to verify there are no pending migrations.

## Services

| Service | Local address | Purpose |
|---|---|---|
| PostgreSQL | `127.0.0.1:5432` | Application state and durable jobs/outbox |
| SeaweedFS S3 API | `127.0.0.1:8333` | Local object storage |
| Mailpit SMTP/UI | `127.0.0.1:1025` / `127.0.0.1:8025` | Local sink for campus verification email |
| Caddy | `https://localhost` | Same-origin local HTTPS proxy |

Compose files bind host ports to loopback. The PostgreSQL Compose credentials are development-only.
