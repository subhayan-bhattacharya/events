# Chunk 3: Reminder rules

Type: task
Status: claimed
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
