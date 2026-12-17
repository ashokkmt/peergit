# Database migrations

Run `go run ./cmd/migrate` after PostgreSQL is ready and before starting the API or worker. Each migration and its history row commit in one transaction under a PostgreSQL advisory lock. Running the command a second time verifies the recorded checksums and applies any pending migrations.

Phase 1A consolidates the disposable, pre-release baseline into 15 ordered SQL files. Run it against an empty database. An existing database with the old history requires the [disposable local reset](../plans/mvp-implementation.md#disposable-local-reset) or a separately planned forward migration for data-bearing environments. Treat applied SQL as immutable after the first supported release.

| Migration | Scope |
| --- | --- |
| `0001_platform.sql` | Request idempotency, durable jobs, outbox, and append-only audit. Jobs can have a deadline and an optional unique request link. |
| `0002_identity_campus_media.sql` | Campus identity, sessions, consent, organizations, rate limiting, and media records. |
| `0003_projects_recruitment.sql` | Projects, roles, applications, memberships, and team invitations. |
| `0004_github_evidence.sql` | GitHub installations, bindings, webhooks, sync cursors, contributions, and observations. |
| `0005_github_project_imports.sql` | GitHub installation grants, repository authorization states, and import candidates. |
| `0006_github_connection_retention.sql` | Per-installation candidate scope, refreshed authorization, and GitHub disconnect recovery. |
| `0007_resend_campus_email.sql` | Provider delivery metadata, signed receipt tracking, and recipient suppression. |
| `0008_daily_collaboration.sql` | Updates, discussions, tasks, milestones, follows, bookmarks, and reports. |
| `0009_durable_notifications.sql` | Inbox, email preferences and attempts, and replay cursors. |
| `0010_scoped_messaging_discovery.sql` | Project and application conversations, messages and blocks, search, and the activity ledger. |
| `0011_portfolios_succession.sql` | Portfolio shares and project or organization handovers. |
| `0012_academic_mentorship_programs.sql` | Faculty and mentor scope, courses, terms, cohorts, assignments, endorsements, programs, and exports. |
| `0013_basic_events.sql` | Events, participant registrations, teams, submission receipts, results, and organizer exports. |
| `0014_governance.sql` | Moderation, incidents, privacy requests, and institutional export grants. |
| `0015_staff_identity.sql` | Staff credentials and setup, administrator login challenges, and portal-scoped sessions. |
