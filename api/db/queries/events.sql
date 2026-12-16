-- name: CreateLifeEvent :one
-- Ticket 07; D10 (dates in user time_zone), D12 (kind is set once on insert).
-- Creates a life_events row scoped to @user_id. Optional @occurred_at requires
-- @time_zone to be non-null (enforced by ck_event_exact_time).
INSERT INTO life_events (
    user_id,
    kind,
    status,
    title,
    description,
    starts_on,
    ends_on,
    occurred_at,
    time_zone
)
VALUES (
    @user_id,
    @kind,
    @status,
    @title,
    @description,
    @starts_on,
    @ends_on,
    @occurred_at,
    @time_zone
)
RETURNING id, user_id, kind, status, title, description, starts_on, ends_on,
          occurred_at, time_zone, created_at, updated_at;

-- name: GetLifeEventByID :one
-- Ticket 07: single-event lookup scoped by @user_id.
-- No row (pgx.ErrNoRows) means missing or owned by another user (API answers 404).
SELECT id, user_id, kind, status, title, description, starts_on, ends_on,
       occurred_at, time_zone, created_at, updated_at
FROM life_events
WHERE id = @id
  AND user_id = @user_id;
