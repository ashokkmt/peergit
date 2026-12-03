# Worklog

## Entries

### 2026-12-03T14:17:06Z — Fix CI test proxy connectivity
- Updated the shared test runner to bind the web server and API to interfaces reachable from the Caddy test container.
- Validation: `node scripts/test.mjs` passed, including Go tests, vet, staticcheck, web typecheck/build, browser walkthroughs, and compose validation.
- Follow-up: none.
