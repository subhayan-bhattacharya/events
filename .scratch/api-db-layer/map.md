# Map: API and database layer

Label: wayfinder:map

## Destination

A working, tested Go API and PostgreSQL layer for the Life Events app (trackers,
vacations, purchases, tags, attachment links, reminders, Telegram, Google login),
built chunk by chunk by the user, each chunk verified by the agent against the plan,
and **deployed to Kubernetes on a VPS** at `events.poulomi-subhayan.click`.

## Notes

**This map carries execution** (overrides wayfinder's plan-only default): chunk
tickets (`Type: task`) are built here.

**Source of truth for the data model:** `../../Complete PostgreSQL Database Model for the Life Events App.md`
(decision log D1–D32). Tickets cite D-numbers; never restate them.

**Session protocol: one ticket per session, then the user clears the context.**

1. User says "work the map `.scratch/api-db-layer/map.md`" (optionally naming a ticket).
2. Agent reads this map, scans `issues/` for the frontier (open, unblocked, unclaimed;
   lowest number wins), sets `Status: claimed`, and saves before any work.
3. **Decision ticket** (`Type: grilling`): load the grilling and domain-modeling
   skills, grill the user, and record the answer.
4. **Chunk ticket** (`Type: task`):
   - **The user writes all implementation code. The agent never writes implementation code.**
   - **The user writes >90% of all code, tests included.** The agent's code is limited
     to small acceptance or break-it probes used during verification (load the `tdd`
     skill), and only when the user agrees. The agent proposes *what* to test; the user
     writes it.
   - When the user says "verify", the agent reads the code, runs migrations and tests,
     runs its own break-it probes, and reviews against the cited D-numbers and resolved
     decision tickets. It reports pass/fail with concrete fixes, and the user fixes them.
     Repeat until both agree.
5. Resolve: append `## Answer` (what was built, file paths, facts later tickets need),
   set `Status: resolved`, and add one line to "Decisions so far" below. User clears context.

Docker must be running for verification. Plain-language explanations preferred.

**Replies to the user: never more than 10 lines.** Ask one question at a time.

## Decisions so far

- [Database plan, D1–D32](../../Complete%20PostgreSQL%20Database%20Model%20for%20the%20Life%20Events%20App.md): full schema and behaviour settled in two grilling sessions before this map
- [Go project layout](issues/01-go-project-layout.md): module in `api/`, packages grouped by feature, repository pattern (Service → Repository → sqlc), separate API types, sqlc/goose as Go tools. Build order changed: reminders before trackers
- [Test setup](issues/02-test-setup.md): testcontainers-go with PostgreSQL 17; one migrated container per suite and rollback transactions per repository test; integration tests skip in short mode
- [Chunk 0: Skeleton](issues/04-skeleton.md): module builds; `GET /api/healthz` returns 200/503 from a real DB ping; config via root `.env`
- [Dev-only login](issues/03-dev-login.md): dev-tagged route and development env gate; fixed configured identity, shared session creation; exact `http://localhost:8080` Origin accepted only in development, missing/wrong Origin rejected; production keeps D31's exact HTTPS Origin. Implementation and localhost Secure-cookie verification belong to 05.
- [Chunk 1: Users and sessions](issues/05-users-sessions.md): `00001_users_sessions.sql` migration, sqlc auth queries, `internal/auth` service/repository (SHA-256 session hashes, 7d absolute + 24h idle policy), `internal/httpapi` `requireOrigin`, dev-tagged `DevLoginHandler`, `RequireSession`/`SessionFromContext`, and `LogoutHandler` wired in `cmd/api` (`newMux`, build-tagged `allowedOrigin`); full Docker suite and live browser `Secure` `__Host-session` cookie check on `http://localhost:8080` verified.

- [API conventions](issues/06-api-conventions.md): standard-library routing, event edit/cancel/complete routes, cursor pagination and filters, snake_case JSON, date/time formats, structured errors, status codes, validation and central Origin/session wiring accepted. Unblocks 07 and 08; 16 still waits for 15.
- [One-time Telegram reminders milestone](../../docs/plans/one-time-telegram-reminders.md): local-first build order **07 → 08 → 09 → 10 → 11 → 12 → 13**. Ticket 07 is scoped to create/get (`20` takes list/edit/complete/cancel/delete and blocks `17`); ticket 09 is scoped to one-time reminders (`21` takes recurrence/pause/edit and DST tests).
- [Chunk 2: Basic events](issues/07-basic-events.md): `00002_life_events.sql` migration (`event_kind`, `event_status`, `life_events`), `sqlc` queries, `internal/event` repository & service (`GENERAL`/`MILESTONE`, `starts_at` local-date check in `users.time_zone`, `user_id` scoping), `POST /api/events` (`RequireJSONOrigin` + `RequireJSONSession`) and `GET /api/events/{id}` (`RequireJSONSession`) in `internal/httpapi` & `cmd/api`; full unit and Docker/PostgreSQL 17 integration suite verified.
- [Reminders API shape](issues/08-reminders-api-shape.md): nested routes under `/api/events/{event_id}/reminders/{id}`, flat `snake_case` JSON (`first_fire_at`, optional `time_zone`, `frequency`, `interval`, `ends_at`/`max_occurrences`), lifecycle via `PATCH` `status` (`ACTIVE`/`PAUSED`/`CANCELLED` for stop) + `DELETE`, and immediate `next_fire_at` recomputation on schedule edits or past-due resume.
- Post-Telegram priority reorder (2026-12-29): after 12 and 13, build order is **19 (Google login) → 20 (Event management) → 17 (Purchases) → 14–16 (Trackers) → 22 (Vacations)**, then **18 (Tags & attachment links)** and **21 (Recurring reminders)**. Ticket 17 was narrowed to purchases and vacations split out to ticket 22.
- Frontend brought into scope (2026-12-29): React + Vite + TypeScript in `web/`, served behind the same origin as `/api` (D30/D31). Starts right after ticket 09 for creating events and scheduling reminders. **Agent writes all frontend code; user does manual testing only.** (Backend chunk tickets in this map remain user-written.)
- [Chunk 3: One-time reminder rules](issues/09-reminder-rules.md): `00003_reminders.sql` migration (full reminder enums, `reminder_rules`, `notification_endpoints`, `reminder_targets`; D20/D21/D25), `sqlc` queries, `internal/reminder` repository (`DB` pool-or-tx interface) & service (`Create`/`Get`/`List`/`Cancel`), `internal/httpapi/reminders.go` handlers, and `registerReminderRoutes` in `cmd/api/main.go` (`RequireJSONOrigin` outside `RequireJSONSession` on `POST`/`PATCH`). Unit, route, and Docker/PostgreSQL 17 integration suites passed in default and `dev` builds; resolved 2026-12-30.
- Structured logging added (2026-12-30, commit `0103a99`): stdlib `log/slog` via `internal/logging` and `httpapi.RequestLogger` (`X-Request-ID`, `request_id`, `user_id`, redacted secrets/query strings, `LOG_FORMAT`/`LOG_LEVEL` env overrides).
- Ticket 19 pulled forward (2026-12-31): [Google OIDC login](issues/19-google-login.md) unblocked and moved ahead of `10–13` so production builds can authenticate; approved plan in [docs/plans/google-oidc-login.md](../../docs/plans/google-oidc-login.md) (PostgreSQL `oidc_login_attempts` + `__Host-oidc-state` CSRF cookie, `email_verified` + `ALLOWED_LOGIN_EMAILS` allow-list, `time_zone`-preserving OIDC upsert, `golang.org/x/oauth2` v0.38.0 + `go-oidc/v3` v3.22.0).

## Not yet specified

- What carries over (attachments, tags, reminders) when an event's type is changed via
  delete + re-create (plan Hole 2 / Q6, deferred by user). Likely surfaces around
  "Purchases" ([ticket 17](issues/17-vacations-purchases.md)) and "Vacations" ([ticket 22](issues/22-vacations.md)).
- Configuration loading (logging format and request IDs landed in commit `0103a99`).
- **Deployment** (in scope; grill it when the chunks reach that stage): VPS provider and
  Kubernetes flavour, container image, manifests, ingress routing `/api` (D30), TLS for
  `events.poulomi-subhayan.click`, goose migration Job (D29), secrets, CI/CD, backups,
  HTTP server hardening (`ReadHeaderTimeout`, graceful shutdown on SIGTERM, `PORT`).
  Includes **separate database users**: `events_migrator` (owns schema, used only by the
  migration Job) and `events_app` (SELECT/INSERT/UPDATE/DELETE only, used by the API).
  The `postgres` superuser in the Makefile is for local development only.

## Out of scope

- None currently (the React + Vite + TypeScript frontend in `web/` was brought into scope on 2026-12-29, starting after ticket 09).
