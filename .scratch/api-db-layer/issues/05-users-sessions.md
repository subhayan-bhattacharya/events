# Chunk 1: Users and sessions

Type: task
Status: resolved
Blocked by: 02, 03, 04

## Question

Build the users and sessions layer.

## Done when

- Migration creates `users` and `sessions` per the plan, applies and rolls back cleanly
- Dev login (per "Dev-only login") creates a user and a session and sets the `__Host-session` cookie
- Session middleware authenticates requests via the hashed token; expired or unknown token gives 401
- Logout deletes the session row

## Plan decisions to check

D4, D23, D28, D30

## Progress

- User writes Go code and tests; agent writes SQL and other non-Go files for review.
- `pgcrypto` omitted: PostgreSQL 17 has built-in `gen_random_uuid()`.
- Migration `api/db/migrations/00001_users_sessions.sql` written and verified locally:
  up → down (tables and function removed) → up; probes confirmed defaults, named
  uniqueness/PK/FK errors (`uq_users_oidc_identity`, `uq_users_email`, `pk_sessions`,
  `fk_sessions_user`), session cascade on user delete, and the `updated_at` trigger.
  `go build`, `go vet`, `go test -short` pass. Go tests for it not yet written.
- Queries `api/db/queries/auth.sql` written (agent), generated into `api/internal/db`:
  `UpsertUserByIdentity`, `CreateSession`, `AuthenticateSession`, `DeleteSession`.
  The user reports reviewing the code so far. The new `AuthenticateSession` query
  refreshes `last_seen_at` only when the session is within both limits; no row means
  unknown, absolutely expired, or idle-expired. sqlc generation, build, vet and
  short tests pass. With Docker available on 2026-11-02, the local database was
  confirmed at migration version 1. A rolled-back SQL probe confirmed successful
  `last_seen_at` refresh without changing `expires_at`, rejection at the exact
  24-hour idle boundary, and rejection at the absolute expiry boundary.
  `go test ./...` passed; no Go auth tests exist yet.
- Session policy agreed in the 2026-11-02 conversation: seven days absolute from
  login (`expires_at` set by Go), plus 24 hours of inactivity. Successful
  authentication refreshes `last_seen_at` without extending `expires_at`.
- On 2026-11-03, `api/internal/auth/service.go` and `repository.go` were added:
  session creation generates a random token, stores only its SHA-256 hash through
  sqlc, and returns the raw token and seven-day expiry for the future cookie
  handler. Build, vet and the existing full Go tests pass, but no auth tests or
  HTTP wiring exist yet. The user paused ticket work after requesting a commit
  and push; resume this claimed ticket with dev login, middleware, logout and tests.
- On 2026-11-14, point-1 service orchestration and its first unit-test slice are
  committed and pushed in `8efd33e`. `DevLogin` upserts the fixed `dev`/`local`
  identity with the configured profile before creating a session. Black-box tests
  verify that call order and UUID propagation, plus `CreateSession` forwarding the
  caller context and UUID, returning a 32-byte URL-base64 token, storing only its
  SHA-256 hash, and using the same approximately seven-day expiry in the return and
  repository input. `go build ./...`, `go vet ./...`, and `go test -short ./...`
  pass. Point 1 is still incomplete: distinct-token and upsert/session-insert
  failure tests remain, as do PostgreSQL repository integration tests. No dev-login
  HTTP handler, runtime wiring, authentication middleware, or logout exists yet.
- On 2026-11-15, `TestCreateSessionCreatesDistinctTokens` was added. It calls
  `CreateSession` twice for the same user and verifies two session inserts, different
  raw tokens, and different stored token hashes. The focused test, full short suite,
  build, and vet pass. The remaining point-1 unit cases are upsert failure (no session
  insert and zero token data) and session-insert failure (propagated error and zero
  token data).
- Later on 2026-11-15, `TestDevLoginStopsWhenUpsertFails` was added. A scripted
  upsert error must remain discoverable with `errors.Is`, `DevLogin` must return zero
  `TokenData`, and the repository must record only the upsert call with no inserted
  session. The focused test, full short suite, build, and vet pass. Session-insert
  failure is the only remaining point-1 unit case.
- `TestDevLoginReturnsNoTokenWhenSessionInsertFails` now covers that final unit case.
  After a successful upsert, a scripted insert error remains discoverable through the
  service's wrapping, the returned `TokenData` is zero, and the fake records exactly
  one insert attempt after the upsert. Build, vet, the full short suite, and an
  independent review pass with no actionable findings. The planned point-1 fake-
  repository unit scenarios are complete; PostgreSQL repository integration tests
  remain before the point-1 checkpoint is complete.
- On 2026-11-17, the point-1 PostgreSQL repository checkpoint was completed. Production
  goose migrations are embedded for tests, `testdb.StartMigrated` applies them once to
  an isolated PostgreSQL 17 container, and repository subtests bind sqlc to rollback
  transactions. The integration suite proves that user upsert inserts then refreshes
  one identity while preserving its UUID, a case-insensitive duplicate email under a
  different identity fails on `uq_users_email`, and session insertion persists the
  exact token hash, owner UUID and expiry. The focused Docker tests, complete uncached
  suite, build, vet, short suite, sqlc compile, formatting/diff checks and independent
  review pass. Point 1 is complete; next within this claimed ticket is the dev-only HTTP
  handler in point 2 of `docs/plans/ticket-05-dev-login.md`.
- On 2026-11-17, the point-2 dev-only HTTP handler checkpoint in `api/internal/httpapi`
  was completed and verified. Untagged `requireOrigin` in `origin.go` enforces exact
  `Origin` header comparison (D31) and rejects missing or empty origins with 403 before
  calling `next` (covered by 12 table-driven cases in `origin_test.go`). Dev-tagged
  `DevLoginHandler` in `devlogin.go` wraps `requireOrigin("http://localhost:8080")`,
  rejects non-empty request bodies (including chunked/unknown-length bodies via a 1-byte
  `io.ReadFull` probe) or body read errors with 400, calls `auth.DevLoginService.DevLogin`,
  returns 500 with no cookie on service failure, and sets the `__Host-session` cookie
  (`Secure`, `HttpOnly`, `SameSite=Lax`, `Path=/`, no `Domain`, `Expires` from token data)
  with an empty 204 response on success (covered by 6 black-box unit tests in
  `devlogin_test.go`). `gofmt`, `go build`, `go vet`, and `go test -short` pass both with
  and without `-tags dev`. Next is point 3: startup config validation and `dev` / `!dev`
  route registration in `api/cmd/api/` plus `.env.example` placeholders.
- On 2026-11-26, Point 3 (`api/cmd/api/main.go`, `devroutes_dev.go`, `devroutes_nodev.go`,
  `devroutes_dev_test.go`, `devroutes_nodev_test.go`, and `.env.example`) and the Point 4
  end-to-end PostgreSQL integration test (`TestDevLoginEndToEndIntegration`) were completed
  and verified. In non-`dev` builds, `registerDevRoutes` is a no-op and `POST /api/auth/dev-login`
  returns `404 Not Found`. In `-tags dev` builds, `registerDevRoutes` validates
  `APP_ENV=development`, non-empty `DEV_USER_EMAIL`, `DEV_USER_NAME`, and `DEV_USER_TIME_ZONE`,
  and IANA time zone resolution via `time.LoadLocation` before wiring `httpapi.DevLoginHandler`.
  The end-to-end integration test exercises `registerDevRoutes` → `DevLoginHandler` →
  `auth.Service` → `auth.SessionRepository` against a migrated PostgreSQL 17 testcontainer,
  verifying `204 No Content`, `__Host-session` cookie attributes, SHA-256 hash persistence
  (and absence of raw token bytes in `sessions`), and repeat login reusing the same user UUID
  while inserting a second session row. `gofmt`, `go build`, `go vet`, `go test -short`, and
  full `go test` (with Docker) pass both with and without `-tags dev`. Remaining for ticket 05:
  live browser check of the `Secure` `__Host-session` cookie on `localhost:8080`, session
  authentication middleware, D31 Origin enforcement on authenticated mutations, and logout.
- On 2026-12-04 through 2026-12-10, `RequireSession` middleware (`api/internal/httpapi/session.go`,
  `session_test.go`), `Logout` persistence/service/HTTP handler (`api/internal/auth/repository.go`,
  `service.go`, `service_test.go`, `api/internal/httpapi/logout.go`, `logout_test.go`), and
  route wiring in `api/cmd/api/main.go` (`newMux`, build-tagged `allowedOrigin` in
  `devroutes_nodev.go` / `devroutes_dev.go`, plus route tests) were completed. Full uncached
  Docker PostgreSQL 17 tests (`go test -v -count=1 ./...` and `-tags dev`), `gofmt`, `go build`,
  and `go vet` passed with zero skips. Live Postman checks and a live browser DevTools test on
  `http://localhost:8080` confirmed `POST /api/auth/dev-login` returns `204`, `document.cookie`
  hides `__Host-session` (`HttpOnly`), the browser stores and sends the `Secure` `__Host-session`
  cookie on `POST /api/auth/logout`, and logout returns `204` with the matching clearing
  `Set-Cookie` header.

## Answer

Built and verified the users, sessions, dev login, session middleware, and logout layer:

- **Schema & SQL:** `api/db/migrations/00001_users_sessions.sql` (embedded via `api/db/migrations/embed.go` for `testdb.StartMigrated`), `api/db/queries/auth.sql` (`UpsertUserByIdentity`, `CreateSession`, `AuthenticateSession`, `DeleteSession`), and generated sqlc bindings in `api/internal/db/`.
- **Auth layer (`api/internal/auth/`):** `SessionRepository` and `Service` (`NewService` / `NewServiceWithClock`) handle fixed `dev`/`local` user upsert, 32-byte URL-base64 session token generation (SHA-256 hash only stored in PostgreSQL per D28), 7-day absolute + 24-hour idle session authentication (`AuthenticateSession` returning `AuthenticatedSession` or `ErrInvalidSession`), and idempotent token revocation (`Logout`).
- **HTTP layer (`api/internal/httpapi/`):** `requireOrigin` (D31 exact `Origin` matching), dev-tagged `DevLoginHandler`, untagged `RequireSession` + `SessionFromContext` (attaching `auth.AuthenticatedSession` to request context, `401` on invalid/missing/expired sessions), and untagged `LogoutHandler` (D31 Origin check, revokes session, clears `__Host-session` with matching D30 attributes, returns `204`).
- **Server wiring (`api/cmd/api/`):** `newMux` registers `registerDevRoutes` (`dev` build tag + `APP_ENV=development` + `DEV_USER_*` validation in `devroutes_dev.go`; no-op in `devroutes_nodev.go`), `POST /api/auth/logout` with build-tagged `allowedOrigin` (`https://events.poulomi-subhayan.click` in `!dev`, `http://localhost:8080` in `dev`), and `GET /api/healthz`.
- **Facts for later tickets:**
  - Protected routes wrap handlers with `httpapi.RequireSession(authService)` and read the authenticated user via `httpapi.SessionFromContext(r.Context())`.
  - Mutating routes in `cmd/api` reuse `allowedOrigin` (production HTTPS origin in `!dev`, `http://localhost:8080` in `dev`).
  - Future Google OIDC login (ticket 19) reuses `auth.Service.CreateSession` and `UpsertUser` with Google's issuer/subject.
  - Browser testing confirmed `Secure` `__Host-session` works over HTTP `http://localhost:8080` without weakening cookie flags.
