# Chunk 2: Basic events

Type: task
Status: claimed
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
