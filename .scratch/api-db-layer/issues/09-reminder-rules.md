# Chunk 3: Reminder rules

Type: task
Status: claimed
Blocked by: 07, 08

## Question

One-time reminder rules, notification endpoints, reminder targets, and create/read/stop endpoints.
Recurrence, pause, editing, and local-calendar/DST next-fire tests move to ticket 21.

## Done when

- Migration creates `reminder_rules`, `notification_endpoints`, `reminder_targets`, and full reminder enums; applies and rolls back cleanly
- `POST /api/events/{event_id}/reminders`, `GET /api/events/{event_id}/reminders/{id}`, and `POST /api/events/{event_id}/reminders/{id}/stop` follow "API conventions" and ticket 08
- "Stop" sets `CANCELLED`, clears `next_fire_at`, sets `stopped_at`
- Reminders exist only on events

## Plan decisions to check

D20, D21, D25
