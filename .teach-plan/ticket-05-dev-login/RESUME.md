# RESUME: ticket-05-dev-login (teaching session notes)

Last updated: 2026-11-26 (session 6). Supersedes the earlier notes.

## Plan
`docs/plans/ticket-05-dev-login.md`. Points 1, 2, 3, and the Point 4 end-to-end PostgreSQL integration test are complete and verified.
Map rules: the user writes all Go code and >90% of tests; agent explains, reviews, verifies, proposes tests. Agent replies in the map are meant to be short (the teach-plan skill allows longer teaching text).

## Current position
Points 1–3 and the Point 4 end-to-end integration test (`TestDevLoginEndToEndIntegration` in `api/cmd/api/devroutes_dev_test.go`) are complete and verified (2026-11-26).
Next up when resuming:
1. Optional live browser verification of `POST /api/auth/dev-login` at `localhost:8080` (checking that the target browser accepts the `Secure` `__Host-session` cookie on localhost and sends it on subsequent requests).
2. Remaining Ticket 05 work: session authentication middleware (`__Host-session` cookie -> SHA-256 hash -> `AuthenticateSession` -> 401 on missing/unknown/expired/idle-expired), D31 exact `Origin` check on mutating authenticated routes, logout handler (`DeleteSession` + clear cookie), and focused unit/integration tests.

## Done (verified 2026-11-26)
- Point 1 complete: `DevLogin` + `DevUserConfig` in `api/internal/auth/service.go`; fake-repo unit tests in `service_test.go`; Postgres integration tests in `repository_test.go` (migrations embedded via `api/db/migrations/embed.go`, `testdb.StartMigrated`). Commits 8efd33e..edd8c79.
- Point 2 complete (commit 89479ae):
  - `api/internal/httpapi/origin.go` (untagged, `package httpapi`): `requireOrigin(allowed string) func(http.Handler) http.Handler`.
  - `api/internal/httpapi/origin_test.go` (untagged, `package httpapi`): 12-case table-driven `TestRequireOrigin`.
  - `api/internal/httpapi/devlogin.go` (`//go:build dev`, `package httpapi`): `hasPayload` and `DevLoginHandler`.
  - `api/internal/httpapi/devlogin_test.go` (`//go:build dev`, `package httpapi_test`): 6 black-box handler unit tests.
- Point 3 & Point 4 integration test complete:
  - `api/cmd/api/main.go`: constructs `db.New(pool)`, `auth.NewSessionRepository(queries)`, `auth.NewService(authRepo)`, and calls `registerDevRoutes(mux, authService)`.
  - `api/cmd/api/devroutes_nodev.go` (`//go:build !dev`) & `api/cmd/api/devroutes_nodev_test.go` (`//go:build !dev`): no-op `registerDevRoutes`; `TestRegisterDevRoutesNoDev` verifies `POST /api/auth/dev-login` returns 404.
  - `api/cmd/api/devroutes_dev.go` (`//go:build dev`) & `api/cmd/api/devroutes_dev_test.go` (`//go:build dev`): validates `APP_ENV == "development"`, non-empty `DEV_USER_EMAIL`, `DEV_USER_NAME`, `DEV_USER_TIME_ZONE`, and `time.LoadLocation(devUserTimeZone)`, then registers `POST /api/auth/dev-login`. Tested by `TestRegisterDevRoutesSuccess`, `TestRegisterDevRoutesValidationErrors` (6 cases), and `TestDevLoginEndToEndIntegration` (migrated PostgreSQL 17 testcontainer, repeat login user ID reuse + 2 session rows + SHA-256 hash verification).
  - `.env.example`: documents `APP_ENV`, `DEV_USER_EMAIL`, `DEV_USER_NAME`, `DEV_USER_TIME_ZONE`.
- Evidence: `gofmt -l api` clean; `go build ./...`, `go build -tags dev ./...`, `go vet ./...`, `go vet -tags dev ./...`, `go test -short ./...`, `go test -short -tags dev ./...`, `go test ./...`, and `go test -tags dev ./...` all pass.

## Approved outline for point 2 (all steps not started unless noted)
1. Package and seam: `api/internal/httpapi/`, dev-tagged file (`//go:build dev`), small consumer-side interface with one method `DevLogin(ctx, auth.DevUserConfig) (auth.TokenData, error)`, constructor taking service + `auth.DevUserConfig` + allowed origin, returning `http.Handler`.
2. Origin check (403): untagged helper/middleware taking the allowed origin; the `http://localhost:8080` constant stays in the dev-tagged file. Table-driven tests (missing, wrong port/scheme/host, trailing slash, `null`, exact match).
3. Body check (400): reject any body incl. chunked (ContentLength -1) via `http.MaxBytesReader`; Origin checked before body.
4. Success/failure: call service; set `__Host-session` (Secure, HttpOnly, SameSite=Lax, Path=/, no Domain, Expires = service expiry); 204 empty body. Service error: log server-side (never the token), 500, no cookie.
5. Handler tests through a `ServeMux` with pattern `POST /api/auth/dev-login` and a spy fake service: valid (cookie+204), wrong method 405, 403 with service not called, 400, 500 with no cookie. Verify build/vet/test with and without `-tags dev`.

## Decisions and answers
- User approved the outline and its defaults: handler tests use `httptest.NewRecorder` (matches existing tests; open question 6 on `httptest.NewTestServer` not adopted for now); route registration and the `APP_ENV` gate stay in point 3; plain status codes, no JSON error body (ticket 06 owns error format and D31 wiring).
- User decided (2026-11-17) to keep `DevLoginService` in package `auth` (with a `var _ DevLoginService = (*Service)(nil)` assertion in service.go), not in `httpapi`: `auth` cannot import `httpapi` (cycle), so the assertion could not sit beside `Service` otherwise. Agent accepted. Step 1 constructor is `httpapi.DevLoginHandler(service auth.DevLoginService, devUserDetails auth.DevUserConfig) http.HandlerFunc` (placeholder 501). Step 2 will change the return type to `http.Handler` because it wraps the inner handler with `requireOrigin`.
- Step 2 design given to user: untagged `origin.go` with unexported `requireOrigin(allowed string) func(http.Handler) http.Handler`; package doc comment moves there; 403 via `http.Error`; exact `==` compare; guard the empty-allowed/empty-header case; constant `http://localhost:8080` and the wrapping live in the dev-tagged file's constructor; table-driven tests in untagged `origin_test.go` (match, missing, host/port/scheme differ, trailing slash, path, `null`, prefix trick, both empty; rejections assert 403 and `next` not called).
- Plan file was NOT edited; its status snapshot and resume checklist are stale (say point 1 unfinished). Offer to refresh it later; user has not answered.
- Earlier undecided nits from point 1 (clock injection, etc.) are not blocking point 2.

## Remaining after point 2
Point 3 config/construction/route gates (`dev` and `!dev` registration files in `api/cmd/api/`, startup validation, `.env.example` placeholders: it currently has only POSTGRES_PASSWORD and DB_URL). Point 4 end-to-end and browser check of the Secure cookie on localhost. Then remaining ticket 05: session middleware (401), D31 Origin on authenticated mutations, logout, expiry/idle tests.

## Learning state
User wrote the auth service, repository and tests independently; comfortable with interfaces, fakes and table tests. First time in `net/http` handler details (cookies, request bodies, build tags): explain carefully.

## Commands (from `api/`)
`gofmt -l .`, `go build ./...`, `go build -tags dev ./...`, `go vet ./...`, `go vet -tags dev ./...`, `go test -short ./...`, `go test ./...` (Docker). Last run 2026-11-17: all pass.

## Gotchas
- `go vet ./...` and `go test ./...` without `-tags dev` do not compile dev-tagged files or their tests: always run both variants.
- `docs/project-journal.html` has an uncommitted edit in the working tree (user's point-1 checkpoint entry).
- Stored session hash is SHA-256 of the base64 cookie string; the future middleware must hash the same way.
- Go's `http.SetCookie` may silently drop invalid cookies; verify the header in tests.
