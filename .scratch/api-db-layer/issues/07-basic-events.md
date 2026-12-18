# Chunk 2: Basic events

Type: task
Status: resolved
Blocked by: 05, 06

## Question

The `life_events` table and minimal create/get endpoints, enough for one-time reminders to attach to.
Only kinds without a detail table (`GENERAL`, `MILESTONE`) get endpoints here;
list, filters, pagination, edit, complete, cancel and delete move to ticket 20, and
vacations, purchases and tracker entries come later.

## Done when

- Migration creates `event_kind`, `event_status` and `life_events` per the plan; applies and rolls back cleanly
- `event.Service` + `event.Repository` (per "Go project layout") can create and get an event
- `POST /api/events` and `GET /api/events/{id}` follow "API conventions"; every query is scoped by `user_id`; another user's or unsupported-kind event gives 404
- Optional API `starts_at` maps to the database model's `occurred_at`, with local-date validation in the user's account time zone.
- Dates come from Go in `users.time_zone`, never `CURRENT_DATE` (D10)

## Plan decisions to check

D10, D12, D22, D30, D31

## Answer

- **Migration & SQL**: `api/db/migrations/00002_life_events.sql` creates `event_kind`, `event_status`, `life_events` (with `ck_life_events_title_nonblank`, `ck_event_date_order`, `ck_event_exact_time`, `fk_life_events_user`), indexes, and `trg_life_events_updated_at`, plus `-- +goose Down` rollback. `api/db/queries/events.sql` + `api/internal/db/events.sql.go` provide `CreateLifeEvent` and `GetLifeEventByID` (`WHERE id = $1 AND user_id = $2`). No `CURRENT_DATE` is used.
- **Domain & repository**: `api/internal/event/repository.go` (`LifeEventRepository`, `Kind`, `Status`, `Event`, `CreateEventParams`, `ErrNotFound`) and `api/internal/event/service.go` (`Service.Create`, `Service.Get`, `*ValidationError`) scope operations to `GENERAL` and `MILESTONE` (returning `ErrNotFound` on `Get` for unsupported kinds) and validate `starts_at` against `starts_on` in `users.time_zone`.
- **HTTP & routing**: `api/internal/httpapi/json.go` provides shared JSON/error helpers (`writeJSON`, `writeError`, `writeValidationError`, `decodeJSON`), `api/internal/httpapi/events.go` provides `CreateEventHandler` (`POST /api/events` -> `201 Created`) and `GetEventHandler` (`GET /api/events/{id}` -> `200 OK`), and `api/cmd/api/main.go` (`registerEventRoutes`) wires both with `RequireJSONSession` (and `RequireJSONOrigin(allowedOrigin)` on `POST /api/events`).
- **Verification**: `go test -count=1 ./...` and `go test -tags=dev -count=1 ./...` pass against Docker/PostgreSQL 17, including `TestLifeEventRepositoryPostgres` (`api/internal/event/repository_test.go`) and `TestEventsEndToEndFlow` (`api/internal/httpapi/events_test.go`).
