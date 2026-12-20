# Reminders API shape

Type: grilling
Status: resolved
Blocked by: 06

## Question

How are reminder rules exposed in the API? Nested under events or top-level; how
recurrence is expressed in JSON; what "stop reminding me", pause and edit look like;
whether editing a rule recomputes `next_fire_at`.

## Answer

1. **Nested routes under events.** Expose all reminder-rule endpoints under their owning event:
   - `POST /api/events/{event_id}/reminders` — create a reminder rule (`201`)
   - `GET /api/events/{event_id}/reminders` — list reminder rules for an event (`200`)
   - `GET /api/events/{event_id}/reminders/{id}` — get a reminder rule (`200`)
   - `PATCH /api/events/{event_id}/reminders/{id}` — edit fields or change `status` (`200`)
   - `DELETE /api/events/{event_id}/reminders/{id}` — permanently delete a reminder rule (`204` or `200`, `404` once gone)
2. **Flat `snake_case` JSON shape.**
   - Writable fields: `name` (required on create), `message` (optional/nullable), `first_fire_at` (RFC 3339, required on create), `time_zone` (IANA zone, optional—defaults to the user's account `time_zone` on create), `frequency` (`ONCE` default, `DAILY`, `WEEKLY`, `MONTHLY`, `YEARLY`), `interval` (integer >= 1, default `1`, mapped to `reminder_rules.interval_value`), `ends_at` (RFC 3339, nullable), `max_occurrences` (integer >= 1, nullable; mutually exclusive with `ends_at`).
   - Read-only fields in responses: `id`, `event_id`, `status`, `next_fire_at`, `occurrences_created`, `stopped_at`, `created_at`, `updated_at`.
3. **Lifecycle via `PATCH` `status` + `DELETE`.**
   - Status transitions go through `PATCH` `status` (`ACTIVE`, `PAUSED`, `CANCELLED`).
   - **"Stop reminding me"** (`status: "CANCELLED"`) sets `status = 'CANCELLED'`, `stopped_at = now()`, and `next_fire_at = NULL`, leaving `ends_at` untouched (D21). Repeating `"CANCELLED"` is idempotent (`200`).
   - **Pause / resume** transitions `ACTIVE <-> PAUSED` via `PATCH` `status` (`409` on invalid transitions, e.g., editing or resuming `CANCELLED` or `COMPLETED` rules, or setting `COMPLETED` directly).
   - **Delete** uses `DELETE /api/events/{event_id}/reminders/{id}` for permanent removal.
4. **Editing and `next_fire_at` recomputation.**
   - `PATCH` uses Ticket 06 semantics: explicit `null` clears nullable fields (`message`, `ends_at`, `max_occurrences`); omitted fields keep their existing values.
   - Changing any schedule field (`first_fire_at`, `time_zone`, `frequency`, `interval`, `ends_at`, `max_occurrences`)—or resuming from `PAUSED` when `next_fire_at` is in the past—recomputes `next_fire_at` immediately (in `time_zone` for recurring rules, or transitioning to `COMPLETED` with `next_fire_at = NULL` if no future occurrence remains).
   - Editing only `name` or `message` leaves `next_fire_at` unchanged.

### Implementation handoff

- Ticket 09 implements one-time reminders (`frequency: ONCE`, `interval: 1`, no `max_occurrences`) using these routes and fields.
- Ticket 21 implements recurring schedules, `PAUSED`/`ACTIVE` transitions, schedule editing with `next_fire_at` recomputation, and DST tests.
