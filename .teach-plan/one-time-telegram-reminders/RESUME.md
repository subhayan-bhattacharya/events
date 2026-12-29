# Ticket 09 · One-time reminders

Plan — `docs/plans/one-time-telegram-reminders.md`. Focus on the reminder HTTP layer. The user writes Go and tests. Teach one step at a time, review the actual changes and run checks. Ticket 09 remains claimed.

## Verified

- At `5ff21bf` the reminder repository and its PostgreSQL tests were in place. Eight cases passed across all six methods, including ownership and rollback. The default and dev-tagged suites passed.
- Steps 1 and 2 — Service constructors, injected clock, typed UUIDs, CreateInput and ValidationError reviewed in `api/internal/reminder/service.go`. Exported Go comments added.
- Step 3A — The user fixed the account time zone fallback. At their request the agent corrected the JSON field keys, validation messages and dependent end-time check. Temporary checks through Service.Create reproduced the previous issues and passed after the fixes, including time boundaries, bad account defaults and explicit zone overrides.
- Steps 3B and 3C — Both lookups use the authenticated user ID and propagate errors. Cancelled events return ErrConflict. Disabled, non-Telegram and unverified endpoints return endpoint_id validation errors.
- Step 3D — Reviewed the user's persistence code and made the requested small edits to UTC conversion, interval handling, endpoint messages, documentation and returning the saved rule. All 22 cases in `api/internal/reminder/service_test.go` passed, with 100% statement coverage for Service.Create. The explicit offset case exposed the original service's non-UTC arguments to the repository. The PostgreSQL repository already converted those arguments before storing them.
- Step 4 and the read portion of Step 6 — The user implemented Get and List in `api/internal/reminder/service.go` and corrected the List error for zero IDs. At their request the agent simplified both return paths, documented the methods and extended the existing fake (now fakeRepository) in `api/internal/reminder/service_test.go`. All 8 Get and 10 List cases passed, covering ownership, zero IDs, error propagation, readable history, schedules, empty lists, targets, ordering and clock independence. All 40 service cases passed. Create, Get and List each reached 100% statement coverage.
- From `api/`, formatting, build, vet, uncached short tests and the full default and dev-tagged PostgreSQL suites passed after Step 4.

- Steps 5 and 6 — At the user's request the agent added Service.Cancel and ten direct service cases in `api/internal/reminder/service.go` and `api/internal/reminder/service_test.go`. Cancellation and retry, original stop time, planned end, ownership, zero IDs, completed rules and repository errors are covered. The fake implements all six repository methods. All 50 service cases passed. Create, Get, List and Cancel each reached 100% statement coverage. The full reminder package reached 93.3%. Formatting, build, vet, uncached short tests and both default and dev-tagged PostgreSQL suites passed. Updated the journal for the service milestone.

## Current position

Steps 5 and 6 verified and pushed to origin/main as `b86a9de` after `500f3fd` (Step 4) and `5bb6f1c` (Steps 1–3). Ticket 09 remains claimed. Ticket 08 and ticket 09 agree on PATCH with `{"status":"CANCELLED"}` for cancellation.

Steps 7A and 7B are implemented in `api/internal/httpapi/reminders.go`. The request types, `ReminderResponse` and `newReminderResponse` are in place. The converter returns an error unless the rule has exactly one endpoint. It formats timestamps in UTC and preserves absent optional timestamps. Build, vet and existing uncached short and full suites passed. Dedicated converter tests are pending.

Resume at **Step 7C** in `api/internal/httpapi/reminders.go`. Use `parseCreateEventInput` in `events.go` as a reference. Parse the endpoint UUID, required first fire time and optional end time. Use the event ID from the route and account details from the session. Return `(reminder.CreateInput, map[string]string)` with field errors keyed by JSON name. Leave business validation to the service.

 Eligibility checks precede the write transaction, so revisit concurrent event cancellation and endpoint disabling when implementing those features.

The user has explored why there are two constructors and when to aggregate field errors versus returning immediately. Return to teaching mode for the remaining steps.

## Remaining

7. Implement `parseCreateReminderInput`, then the HTTP handlers, error handling and route registration.
8. HTTP unit and PostgreSQL integration tests.
9. Verify all Ticket 09 criteria and follow the map's resolve protocol once both agree.

Recurrence belongs to ticket 21.
