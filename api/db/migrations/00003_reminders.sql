-- Reminder rules, notification endpoints, and targets (ticket 09).
-- Decisions: D7/D8/D9 (Telegram in v1, future channels in enum),
-- D20 (reminders belong to events only), D21 (stopped_at separate from ends_at),
-- D25 (reminder_rules.time_zone for local wall-clock recurrence).
-- Reuses set_updated_at() created in 00001_users_sessions.sql.

-- +goose Up

CREATE TYPE recurrence_frequency AS ENUM (
    'ONCE',
    'DAILY',
    'WEEKLY',
    'MONTHLY',
    'YEARLY'
);

CREATE TYPE reminder_status AS ENUM (
    'ACTIVE',
    'PAUSED',
    'COMPLETED',
    'CANCELLED'
);

-- D7/D8/D9: TELEGRAM is the only channel implemented in v1.
CREATE TYPE notification_channel AS ENUM (
    'TELEGRAM',
    'EMAIL',
    'WEB_PUSH'
);

CREATE TABLE reminder_rules (
    id                  UUID NOT NULL DEFAULT gen_random_uuid(),
    -- D20: reminders belong to events only.
    event_id            UUID NOT NULL,
    name                TEXT NOT NULL,
    first_fire_at       TIMESTAMPTZ NOT NULL,
    time_zone           TEXT NOT NULL,
    frequency           recurrence_frequency NOT NULL DEFAULT 'ONCE',
    interval_value      INTEGER NOT NULL DEFAULT 1,
    ends_at             TIMESTAMPTZ,
    max_occurrences     INTEGER,
    next_fire_at        TIMESTAMPTZ,
    occurrences_created INTEGER NOT NULL DEFAULT 0,
    status              reminder_status NOT NULL DEFAULT 'ACTIVE',
    stopped_at          TIMESTAMPTZ,
    message             TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT pk_reminder_rules PRIMARY KEY (id),
    CONSTRAINT fk_reminder_rules_event FOREIGN KEY (event_id)
        REFERENCES life_events (id) ON DELETE CASCADE,
    CONSTRAINT ck_reminder_rules_name_nonblank
        CHECK (length(btrim(name)) > 0),
    CONSTRAINT ck_reminder_interval_positive
        CHECK (interval_value > 0),
    CONSTRAINT ck_reminder_max_occurrences_positive
        CHECK (max_occurrences IS NULL OR max_occurrences > 0),
    CONSTRAINT ck_reminder_occurrences_nonnegative
        CHECK (occurrences_created >= 0),
    CONSTRAINT ck_reminder_once
        CHECK (
            frequency <> 'ONCE'
            OR (
                interval_value = 1
                AND max_occurrences IS NULL
            )
        ),
    CONSTRAINT ck_reminder_end
        CHECK (ends_at IS NULL OR ends_at >= first_fire_at),
    CONSTRAINT ck_reminder_one_limit
        CHECK (NOT (ends_at IS NOT NULL AND max_occurrences IS NOT NULL)),
    CONSTRAINT ck_active_reminder_next_fire
        CHECK (
            status <> 'ACTIVE'
            OR next_fire_at IS NOT NULL
        ),
    -- D21: stopped_at records manual stop separately from planned ends_at.
    CONSTRAINT ck_reminder_stopped
        CHECK (stopped_at IS NULL OR status = 'CANCELLED')
);

CREATE INDEX idx_reminders_due
    ON reminder_rules (next_fire_at)
    WHERE status = 'ACTIVE';

CREATE INDEX idx_reminders_event
    ON reminder_rules (event_id);

CREATE TRIGGER trg_reminder_rules_updated_at
BEFORE UPDATE ON reminder_rules
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE notification_endpoints (
    id          UUID NOT NULL DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL,
    channel     notification_channel NOT NULL,
    endpoint    TEXT NOT NULL,
    verified_at TIMESTAMPTZ,
    enabled     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT pk_notification_endpoints PRIMARY KEY (id),
    CONSTRAINT fk_notification_endpoints_user FOREIGN KEY (user_id)
        REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT ck_notification_endpoints_endpoint_nonblank
        CHECK (length(btrim(endpoint)) > 0),
    CONSTRAINT uq_notification_endpoints_user_channel_endpoint
        UNIQUE (user_id, channel, endpoint)
);

CREATE TABLE reminder_targets (
    reminder_id UUID NOT NULL,
    endpoint_id UUID NOT NULL,

    CONSTRAINT pk_reminder_targets PRIMARY KEY (reminder_id, endpoint_id),
    CONSTRAINT fk_reminder_targets_reminder FOREIGN KEY (reminder_id)
        REFERENCES reminder_rules (id) ON DELETE CASCADE,
    CONSTRAINT fk_reminder_targets_endpoint FOREIGN KEY (endpoint_id)
        REFERENCES notification_endpoints (id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE reminder_targets;
DROP TABLE notification_endpoints;
DROP TABLE reminder_rules;
DROP TYPE notification_channel;
DROP TYPE reminder_status;
DROP TYPE recurrence_frequency;
