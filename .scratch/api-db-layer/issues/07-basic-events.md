# Chunk 2: Basic events

Type: task
Status: open
Blocked by: 05, 06

## Question

The `life_events` table and a minimal event API, enough for reminders to attach to.
Only kinds without a detail table (`GENERAL`, `MILESTONE`) get endpoints here;
vacations, purchases and tracker entries come later.

## Done when

- Migration creates `event_kind`, `event_status` and `life_events` per the plan; applies and rolls back cleanly
- `event.Service` + `event.Repository` (per "Go project layout") can create, get, list, edit, complete, cancel and delete an event
- Endpoints follow "API conventions"; every query is scoped by `user_id`; another user's event gives 404
- `PATCH /api/events/{id}` updates the supplied title, description, dates and optional time. Omitted fields keep their values, and event kind is fixed (D12).
- `POST /api/events/{id}/complete` marks a planned event completed. Lifecycle checks, repeat actions, success responses, validation and JSON errors follow resolved ticket 06.
- Optional API `starts_at` maps to the database model's `occurred_at`, with local-date validation in the user's account time zone.
- Cancel sets `status = 'CANCELLED'`; delete is a hard delete (D22)
- Dates come from Go in `users.time_zone`, never `CURRENT_DATE` (D10)

## Plan decisions to check

D10, D12, D22, D30, D31
