# Life Events · One-time Telegram reminders

The first milestone is **create an event, schedule a one-time reminder, and receive it in your Telegram chat**. The first run uses the local app, its existing dev login, and a real Telegram bot. An always-on release follows with Google login and VPS deployment so reminders can run while your laptop is off. [Project scope](../../project.md)

## 1. Ticket order

| Ticket | Deliverable | Prerequisites |
|---|---|---|
| **07 · Event foundation** | Add `life_events` and authenticated create and get endpoints for `GENERAL` and `MILESTONE`. | 05 and 06, resolved |
| **08 · Reminder API design** | Settle the one-time reminder create, read, and stop contract. | 06, resolved |
| **09 · One-time reminders** | Add reminder rules, notification endpoints, and targets. Ship create, read, and stop. | 07 and 08 |
| **10 · Scheduler design** | Settle claiming, duplicate prevention, and failure handling. | Available now |
| **11 · Scheduler** | Add delivery history and a worker. Verify scheduling with a fake sender. | 09 and 10 |
| **12 · Telegram linking design** | Settle private chat linking, verification, and disabling. | Available now |
| **13 · Telegram delivery** | Build linking and sending. Close the milestone with a real Telegram message. | 11 and 12 |
| **20 · Event management** | Finish list, filters, pagination, edit, complete, cancel, and delete. | 07 and 13 |
| **21 · Recurring reminders** | Add recurrence, pause, and editing, with local calendar and daylight-saving tests. | 09 and 13 |

Use **07 → 08 → 09 → 10 → 11 → 12 → 13** as the default order. The design sessions for 08, 10, and 12 can start independently. Take up 20 and 21 after the Telegram milestone. Add 20 as a prerequisite for ticket 17 so vacations and purchases can build on the completed event lifecycle. Keep one ticket per implementation session. [Execution map](../../.scratch/api-db-layer/map.md) · [Approved API conventions](../../.scratch/api-db-layer/issues/06-api-conventions.md)

## 2. PostgreSQL schema

Migration `01` exists. Migrations `02–05` are proposed. **PK** marks a primary key and **FK** marks a foreign key. The two marked keys on `reminder_targets` form one composite primary key. [Existing auth migration](../../api/db/migrations/00001_users_sessions.sql) · [Database model](../../Complete%20PostgreSQL%20Database%20Model%20for%20the%20Life%20Events%20App.md)

```mermaid
erDiagram
    direction TB

    users["users · 01 existing"] {
        uuid id PK
        text oidc_issuer "Unique with oidc_subject"
        text oidc_subject
        text email UK "Case insensitive"
        text display_name "Nullable"
        text time_zone "Default Europe/Berlin"
        char(3) preferred_currency "Default EUR"
        timestamptz created_at
        timestamptz updated_at
    }

    sessions["sessions · 01 existing"] {
        bytea token_hash PK
        uuid user_id FK
        timestamptz created_at
        timestamptz last_seen_at
        timestamptz expires_at
    }

    life_events["life_events · 02"] {
        uuid id PK
        uuid user_id FK
        event_kind kind
        event_status status "Default COMPLETED"
        text title "Nonblank"
        text description "Nullable"
        date starts_on "Local calendar date"
        date ends_on "Nullable, on or after start"
        timestamptz occurred_at "Nullable, API starts_at"
        text time_zone "Nullable, required with occurred_at"
        timestamptz created_at
        timestamptz updated_at
    }

    reminder_rules["reminder_rules · 03"] {
        uuid id PK
        uuid event_id FK
        text name
        text message "Nullable"
        timestamptz first_fire_at "Separate from event time"
        timestamptz next_fire_at "Nullable, required while active"
        text time_zone
        recurrence_frequency frequency "Default ONCE"
        integer interval_value "Default 1"
        timestamptz ends_at "Nullable"
        integer max_occurrences "Nullable"
        integer occurrences_created "Default 0"
        reminder_status status "Default ACTIVE"
        timestamptz stopped_at "Nullable"
        timestamptz created_at
        timestamptz updated_at
    }

    notification_endpoints["notification_endpoints · 03"] {
        uuid id PK
        uuid user_id FK
        notification_channel channel "Telegram in v1"
        text endpoint "Telegram chat ID"
        timestamptz verified_at "Nullable"
        boolean enabled "Default true"
        timestamptz created_at
    }

    reminder_targets["reminder_targets · 03"] {
        uuid reminder_id PK, FK
        uuid endpoint_id PK, FK
    }

    reminder_deliveries["reminder_deliveries · 04"] {
        uuid id PK
        uuid reminder_id FK
        uuid endpoint_id FK
        timestamptz scheduled_for
        smallint attempt_number "Default 1"
        delivery_status status "Default PENDING"
        timestamptz attempted_at "Nullable"
        timestamptz delivered_at "Nullable"
        text provider_message_id "Nullable"
        text error_code "Nullable"
        text error_message "Nullable"
        timestamptz created_at
    }

    telegram_link_tokens["telegram_link_tokens · 05"] {
        bytea token_hash PK
        uuid user_id FK
        timestamptz expires_at
        timestamptz consumed_at "Nullable"
    }

    users ||..o{ sessions : authenticates
    users ||..o{ life_events : owns
    users ||..o{ notification_endpoints : links
    users ||..o{ telegram_link_tokens : requests
    life_events ||..o{ reminder_rules : schedules
    reminder_rules ||--o{ reminder_targets : targets
    notification_endpoints ||--o{ reminder_targets : receives
    reminder_rules ||..o{ reminder_deliveries : records
    notification_endpoints ||..o{ reminder_deliveries : receives
```

- **Keys and deletion.** Use `gen_random_uuid()` for generated UUIDs. The depicted foreign keys cascade on deletion. Enforce uniqueness on `(user_id, channel, endpoint)` for endpoints and `(reminder_id, endpoint_id, scheduled_for, attempt_number)` for deliveries. Scheduled reminders use exactly one verified endpoint in the first release.
- **Checks and indexes.** Reuse `set_updated_at()` for events and reminder rules. Keep the three event timeline indexes by user, user/kind, and user/status. Index rules by `event_id` and active rules by `next_fire_at`. Keep the model’s delivery work and history indexes. Retain the rule checks for positive intervals and limits, nonnegative occurrence counts, end-time ordering, mutually exclusive recurrence limits, active schedules requiring a next fire time, and stop times belonging to cancelled rules.
- **Compatibility.** Create the model’s full enums in the initial migrations. The API initially accepts only the two basic event kinds, one-time reminder frequency, and Telegram targets. Each goose Down migration removes only its own objects in reverse dependency order.

## 3. API and delivery behavior

| Operation | Contract |
|---|---|
| `POST /api/events` | Require `kind`, `title`, and `starts_on`. Accept optional `description`, `ends_on`, `starts_at`, and `status`. Create as `PLANNED` or `COMPLETED`, defaulting to `COMPLETED`. Return `201`, the saved event, and its item URL in `Location`. |
| `GET /api/events/{id}` | Return the owned event with `200`. Missing, unowned, or unsupported-kind events return `404`. |
| `POST /api/events/{event_id}/reminders` | Require `name`, future `first_fire_at`, and `endpoint_id`. Accept optional `message`. Create the rule and target together and return `201`. Require an owned event and an owned, verified, enabled Telegram endpoint. Reject scheduling on a cancelled event. |
| `GET /api/events/{event_id}/reminders/{id}` | Return the owned rule with `200`, including its schedule, status, and target ID. |
| `PATCH /api/events/{event_id}/reminders/{id}` | Accept only `{"status":"CANCELLED"}` in ticket 09. Return `200` and the saved rule after clearing `next_fire_at` and recording `stopped_at`. Preserve `ends_at`. A repeated stop returns the existing cancelled rule. A rule already claimed for delivery returns `409`. |
| `POST /api/telegram/link` | Return `201` with a bot deep link and expiry. Generate a random token, store its hash, and expire it after 10 minutes. |
| `GET /api/telegram/endpoints` | Return `200` with the signed-in user’s endpoint IDs, verification times, and enabled states. |
| `POST /api/telegram/endpoints/{id}/disable` | Return `200` with the disabled endpoint. Preserve delivery history and skip queued work for that endpoint. |

- **Dates and request handling.** Use `YYYY-MM-DD` for calendar dates and RFC 3339 with an explicit offset for timestamp inputs. Return timestamps in UTC. Validate `starts_at` against the event date in the account’s IANA zone. Accept one JSON object with `application/json` and a 64 KiB cap. Use the agreed JSON error envelope, including `401` for invalid sessions, `403` for invalid Origin, `404` for unowned resources, and `405` with `Allow` for method mismatches. [Ticket 06](../../.scratch/api-db-layer/issues/06-api-conventions.md)
- **Go wiring.** Keep HTTP DTOs in `internal/httpapi` and business rules in feature services. Use sqlc-backed repositories and keep generated types internal. Bind ownership checks to the authenticated user. Wire routes through `http.ServeMux` with the exact Origin check before session lookup on mutations. Preserve the existing health, login, and logout response formats.
- **Telegram linking.** Use long polling to redeem the token from `/start` in a private bot chat. Consume the token and verify the endpoint in one transaction. Run the bot and scheduler with runtime configuration for the bot credentials. [Telegram deep linking](https://core.telegram.org/bots/features#deep-linking) · [Telegram Bot API](https://core.telegram.org/bots/api#getupdates)
- **Scheduling and delivery.** Poll every 30 seconds. In a short transaction, lock due rules with `FOR UPDATE SKIP LOCKED`, create pending delivery records, and move each one-time rule to `COMPLETED` with `next_fire_at = NULL`. Claim pending deliveries atomically before making the Telegram call outside the transaction (for example, by setting `attempted_at` while `status = 'PENDING'`, so untouched `PENDING` rows with `attempted_at IS NULL` survive a restart while stale claimed rows become `FAILED` with an unknown-outcome reason). Recheck the event and endpoint, then record `SENT`, `FAILED`, or `SKIPPED` as appropriate. The first milestone uses one attempt per occurrence. Disabling an endpoint or stopping a rule can prevent queued delivery, while a request already sent to Telegram may still arrive. [PostgreSQL row locks](https://www.postgresql.org/docs/17/explicit-locking.html) · [Telegram `sendMessage`](https://core.telegram.org/bots/api#sendmessage)
- **Follow-ups.** Ticket 20 adds event list filters with inclusive date overlap and a cursor ordered by `starts_on DESC, id DESC`. It also adds partial patch, complete, cancel, and hard delete. Preserve omitted fields and let explicit `null` clear nullable ones. The proposed default is to use the event’s saved zone when validating a retained exact time and the current account zone for a newly supplied time. Complete and cancel are repeatable, opposing transitions return `409`, and repeated delete returns `404`. Ticket 21 adds recurring schedules, pause, and editing using the saved local wall-clock rules. [Database decisions](../../Complete%20PostgreSQL%20Database%20Model%20for%20the%20Life%20Events%20App.md)

## 4. Acceptance and handoff

| Check | Pass condition |
|---|---|
| **Database** | Apply, roll back, and reapply each migration on disposable PostgreSQL 17. Verify keys, checks, defaults, cascades, and delivery uniqueness. |
| **API and ownership** | Two users can manage their own event and reminder records. Cross-user access returns `404`. Bad Origin fails before authentication. Invalid dates, past fire times, and unverified or disabled targets are rejected. |
| **Worker** | Two workers processing the same due reminder produce one sender call. Pending work survives restart. Stopped rules and disabled targets produce no queued send. Provider failures and uncertain outcomes leave a readable delivery record. |
| **Real Telegram** | Sign in locally, create a date-only event, link a private Telegram chat, and schedule a reminder two minutes ahead. Receive one message and verify `SENT` in delivery history and `COMPLETED` on the rule. Repeat with a reminder stopped before it is due and confirm no message arrives. |

From `api/`, run `make sqlc`, `go build ./...`, `go vet ./...`, and `go test -short ./...`. With Docker running, also run `go test ./...` and `go test -tags dev ./...`.

The local-first milestone and the defaults for tickets 08, 10, and 12 are proposals for those ticket sessions. [Execution map](../../.scratch/api-db-layer/map.md) · [Project journal](../project-journal.html)
