# Chunk 3: Reminder rules

Type: task
Status: resolved
Blocked by: 07, 08

## Question

One-time reminder rules, notification endpoints, reminder targets, and create/read/stop endpoints.
Recurrence, pause, editing, and local-calendar/DST next-fire tests move to ticket 21.

## Done when

- Migration creates `reminder_rules`, `notification_endpoints`, `reminder_targets`, and full reminder enums; applies and rolls back cleanly
- `POST /api/events/{event_id}/reminders`, `GET /api/events/{event_id}/reminders/{id}`, and `PATCH /api/events/{event_id}/reminders/{id}` follow "API conventions" and ticket 08
- For this ticket, PATCH accepts only `{"status":"CANCELLED"}`. It clears `next_fire_at`, sets `stopped_at` and preserves `ends_at`. Retrying returns the saved rule with the original stop time.
- Reminders exist only on events

## Plan decisions to check

D20, D21, D25

## Answer

Verified and resolved on 2026-12-30 (all unit, route, and Docker/PostgreSQL 17 integration suites passed in both default and `-tags dev` builds).

- **Schema & sqlc:** `api/db/migrations/00003_reminders.sql` creates `recurrence_frequency`, `reminder_status`, `notification_channel`, `reminder_rules` (D20 `event_id NOT NULL` FK with `ON DELETE CASCADE`, D21 `stopped_at` + `ck_reminder_stopped`, D25 `time_zone`, `ck_reminder_once`, `ck_reminder_end`, `ck_reminder_one_limit`, `ck_active_reminder_next_fire`, partial due index, `set_updated_at()` trigger), `notification_endpoints`, and `reminder_targets`, with reverse-order `+goose Down`. Queries live in `api/db/queries/reminders.sql` (generated code under `api/internal/db/`).
- **Domain, repository & service:** `api/internal/reminder/repository.go` implements `PostgresRepository` accepting `DB` (pool or `pgx.Tx` for savepoint-isolated transactional tests) with all six methods (`GetEventStatus`, `GetEndPointByID`, transactional `CreateRule`, `GetRuleByID`, `ListRulesByEvent`, `CancelRule`). `api/internal/reminder/service.go` implements `Create`, `Get`, `List`, and `Cancel` (one-time `ONCE` only, future `first_fire_at`, valid IANA zone defaulting to user zone, enabled/verified Telegram endpoint check, cancelled-event `ErrConflict`, completed-rule `ErrConflict`).
- **HTTP handlers & server wiring:** `api/internal/httpapi/reminders.go` implements `POST /api/events/{event_id}/reminders`, `GET /api/events/{event_id}/reminders`, `GET /api/events/{event_id}/reminders/{id}`, and `PATCH /api/events/{event_id}/reminders/{id}` (accepting only `{"status":"CANCELLED"}`, preserving `ends_at` and original `stopped_at` on retry per D21). `api/cmd/api/main.go` wires `reminder.NewPostgresRepository(pool)` → `reminder.NewService` → `registerReminderRoutes`, with `RequireJSONOrigin(allowedOrigin)` outside `RequireJSONSession` on `POST` and `PATCH` and `RequireJSONSession` on both `GET`s.
- **Tests verified:** `api/internal/reminder/repository_test.go`, `api/internal/reminder/service_test.go`, `api/internal/httpapi/reminders_test.go`, `api/internal/httpapi/reminders_integration_test.go`, and `api/cmd/api/reminders_routes_test.go`. Full checks passed from `api/`: `go build ./...`, `go vet ./...`, `go test -count=1 -short ./...`, `go test -count=1 -tags dev -short ./cmd/api`, `go test -count=1 ./...`, and `go test -count=1 -tags dev ./cmd/api`.
- **Facts for later tickets:** Recurrence, pause/resume, editing, and DST next-fire tests belong to ticket 21. Scheduler claiming/delivery (`reminder_deliveries`) and Telegram linking belong to tickets 10–13. Revisit concurrent event cancellation and endpoint disabling when implementing those features (eligibility checks currently precede the `CreateRule` transaction).
