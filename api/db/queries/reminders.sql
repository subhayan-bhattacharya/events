-- name: GetNotificationEndpointByID :one
-- Ticket 09: fetches an endpoint scoped to @user_id so the service can return
-- 404 when missing/unowned and reject unverified, disabled, or non-Telegram targets.
SELECT id, user_id, channel, endpoint, verified_at, enabled, created_at
FROM notification_endpoints
WHERE id = @id
  AND user_id = @user_id;

-- name: CreateReminderRule :one
-- Ticket 09; D20 (event_id NOT NULL), D25 (time_zone stored for schedule).
-- Creates a reminder_rules row; the service pairs this with CreateReminderTarget
-- inside a transaction.
INSERT INTO reminder_rules (
    event_id,
    name,
    first_fire_at,
    time_zone,
    frequency,
    interval_value,
    ends_at,
    max_occurrences,
    next_fire_at,
    status,
    message
)
VALUES (
    @event_id,
    @name,
    @first_fire_at,
    @time_zone,
    @frequency,
    @interval_value,
    @ends_at,
    @max_occurrences,
    @next_fire_at,
    @status,
    @message
)
RETURNING id, event_id, name, first_fire_at, time_zone, frequency,
          interval_value, ends_at, max_occurrences, next_fire_at,
          occurrences_created, status, stopped_at, message,
          created_at, updated_at;

-- name: CreateReminderTarget :exec
-- Ticket 09: links a reminder rule to a notification endpoint.
INSERT INTO reminder_targets (reminder_id, endpoint_id)
VALUES (@reminder_id, @endpoint_id);

-- name: GetReminderRuleByID :one
-- Ticket 09: single-rule lookup scoped to @user_id via the owning life_event.
-- No row (pgx.ErrNoRows) means missing or owned by another user (API answers 404).
SELECT rr.id, rr.event_id, rr.name, rr.first_fire_at, rr.time_zone, rr.frequency,
       rr.interval_value, rr.ends_at, rr.max_occurrences, rr.next_fire_at,
       rr.occurrences_created, rr.status, rr.stopped_at, rr.message,
       rr.created_at, rr.updated_at
FROM reminder_rules AS rr
JOIN life_events AS le ON le.id = rr.event_id
WHERE rr.id = @id
  AND rr.event_id = @event_id
  AND le.user_id = @user_id;

-- name: ListReminderRulesByEvent :many
-- Ticket 08 / 09: lists reminder rules for an owned event.
SELECT rr.id, rr.event_id, rr.name, rr.first_fire_at, rr.time_zone, rr.frequency,
       rr.interval_value, rr.ends_at, rr.max_occurrences, rr.next_fire_at,
       rr.occurrences_created, rr.status, rr.stopped_at, rr.message,
       rr.created_at, rr.updated_at
FROM reminder_rules AS rr
JOIN life_events AS le ON le.id = rr.event_id
WHERE rr.event_id = @event_id
  AND le.user_id = @user_id
ORDER BY rr.created_at ASC, rr.id ASC;

-- name: ListReminderTargetEndpointIDs :many
-- Ticket 09: returns target endpoint IDs for a reminder rule.
SELECT endpoint_id
FROM reminder_targets
WHERE reminder_id = @reminder_id
ORDER BY endpoint_id ASC;

-- name: UpdateReminderRuleText :one
-- Ticket 08: updates name and message on an ACTIVE or PAUSED rule without
-- touching next_fire_at.
UPDATE reminder_rules AS rr
SET name = @name,
    message = @message
FROM life_events AS le
WHERE rr.id = @id
  AND rr.event_id = @event_id
  AND le.id = rr.event_id
  AND le.user_id = @user_id
  AND rr.status IN ('ACTIVE', 'PAUSED')
RETURNING rr.id, rr.event_id, rr.name, rr.first_fire_at, rr.time_zone,
          rr.frequency, rr.interval_value, rr.ends_at, rr.max_occurrences,
          rr.next_fire_at, rr.occurrences_created, rr.status, rr.stopped_at,
          rr.message, rr.created_at, rr.updated_at;

-- name: CancelReminderRule :one
-- Ticket 08 / 09; D21: sets status = 'CANCELLED', clears next_fire_at, and
-- records stopped_at without modifying ends_at. Idempotent if already CANCELLED;
-- returns no row if missing, unowned, or COMPLETED.
UPDATE reminder_rules AS rr
SET status = 'CANCELLED',
    next_fire_at = NULL,
    stopped_at = COALESCE(rr.stopped_at, now())
FROM life_events AS le
WHERE rr.id = @id
  AND rr.event_id = @event_id
  AND le.id = rr.event_id
  AND le.user_id = @user_id
  AND rr.status IN ('ACTIVE', 'PAUSED', 'CANCELLED')
RETURNING rr.id, rr.event_id, rr.name, rr.first_fire_at, rr.time_zone,
          rr.frequency, rr.interval_value, rr.ends_at, rr.max_occurrences,
          rr.next_fire_at, rr.occurrences_created, rr.status, rr.stopped_at,
          rr.message, rr.created_at, rr.updated_at;

-- name: DeleteReminderRule :execrows
-- Ticket 08: permanently deletes a reminder rule scoped to @user_id.
DELETE FROM reminder_rules AS rr
USING life_events AS le
WHERE rr.id = @id
  AND rr.event_id = @event_id
  AND le.id = rr.event_id
  AND le.user_id = @user_id;
