-- Life events base table and enums (ticket 07).
-- Decisions: D10 (dates in user time_zone), D12 (kind never updated in place),
-- D22 (hard delete with cascade; planned events cancelled).
-- Reuses set_updated_at() created in 00001_users_sessions.sql.

-- +goose Up

CREATE TYPE event_kind AS ENUM (
    'VACATION',
    'PURCHASE',
    'MILESTONE',
    'TRACKER_ENTRY',
    'GENERAL'
);

CREATE TYPE event_status AS ENUM (
    'PLANNED',
    'COMPLETED',
    'CANCELLED'
);

CREATE TABLE life_events (
    id              UUID NOT NULL DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL,
    kind            event_kind NOT NULL,
    status          event_status NOT NULL DEFAULT 'COMPLETED',
    title           TEXT NOT NULL,
    description     TEXT,
    starts_on       DATE NOT NULL,
    ends_on         DATE,
    occurred_at     TIMESTAMPTZ,
    time_zone       TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT pk_life_events PRIMARY KEY (id),
    CONSTRAINT fk_life_events_user FOREIGN KEY (user_id)
        REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT ck_life_events_title_nonblank
        CHECK (length(btrim(title)) > 0),
    CONSTRAINT ck_event_date_order
        CHECK (ends_on IS NULL OR ends_on >= starts_on),
    CONSTRAINT ck_event_exact_time
        CHECK (occurred_at IS NULL OR time_zone IS NOT NULL)
);

CREATE INDEX idx_events_user_start
    ON life_events (user_id, starts_on DESC);

CREATE INDEX idx_events_user_kind_start
    ON life_events (user_id, kind, starts_on DESC);

CREATE INDEX idx_events_user_status_start
    ON life_events (user_id, status, starts_on);

CREATE TRIGGER trg_life_events_updated_at
BEFORE UPDATE ON life_events
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- +goose Down
DROP TABLE life_events;
DROP TYPE event_status;
DROP TYPE event_kind;
