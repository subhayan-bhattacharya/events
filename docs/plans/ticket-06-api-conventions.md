# Plan: Ticket 06 — API Conventions

**Ticket:** [`.scratch/api-db-layer/issues/06-api-conventions.md`](../../.scratch/api-db-layer/issues/06-api-conventions.md)  
**Type:** `grilling` (decision ticket)  
**Status at time of writing:** `open` (unblocked)  
**Unblocks:**
- [07-basic-events.md](../../.scratch/api-db-layer/issues/07-basic-events.md) (`Chunk 2: Basic events`)
- [08-reminders-api-shape.md](../../.scratch/api-db-layer/issues/08-reminders-api-shape.md) (`Reminders API shape`)
- [16-tracker-http-api.md](../../.scratch/api-db-layer/issues/16-tracker-http-api.md) (`Chunk 8: Tracker HTTP API`)

---

## 1. Starting Point

Ticket `05` ([`05-users-sessions.md`](../../.scratch/api-db-layer/issues/05-users-sessions.md)) is `resolved`. Currently implemented and verified:

- **Database & Auth (`api/db/`, `api/internal/auth/`):** `00001_users_sessions.sql`, `sqlc` auth queries, `SessionRepository`, and `auth.Service` (SHA-256 session token hashes, 7-day absolute / 24-hour idle policy).
- **HTTP & Wiring (`api/internal/httpapi/`, `api/cmd/api/`):** `GET /api/healthz`, dev-tagged `POST /api/auth/dev-login`, `POST /api/auth/logout`, `requireOrigin` (D31), and `RequireSession` / `SessionFromContext` middleware ready to wrap protected routes. See [`docs/architecture.md`](../architecture.md).

---

## 2. Goal and Scope

### In scope
Settle the shared HTTP, JSON, validation, pagination, and middleware conventions for `/api` (D30) before implementing feature endpoints in Chunk 2 (`07-basic-events.md`) and beyond.

### Out of scope
- Writing Go or SQL implementation code.
- Changing Ticket `05` auth behaviour (unless an explicit consistency adjustment is agreed).
- Designing reminder-specific or tracker-specific endpoint payloads (covered in `08-reminders-api-shape.md` and `16-tracker-http-api.md`).

---

## 3. Topics to Decide (One Question at a Time)

1. **Router:** Keep Go standard library `http.ServeMux` (already used in `api/cmd/api/main.go`) vs adopting a third-party router.
2. **URL & resource shapes under `/api` (D30):** Naming, nesting, and action endpoints (e.g., `POST .../cancel` vs `PATCH`), plus **list pagination and filtering** (listed under *Not yet specified* in [`map.md`](../../.scratch/api-db-layer/map.md)).
3. **JSON & date/time formats:** Field casing (`snake_case` vs `camelCase`), local dates (`YYYY-MM-DD` per D10) vs UTC timestamps (RFC 3339), and standard error response envelope.
4. **Status codes & request validation:** Status codes for create/read/update/delete/idempotent actions (e.g., duplicate log returning `200` vs `201`), unknown JSON fields (`DisallowUnknownFields`), `Content-Type` checks, and max request body size.
5. **Middleware composition:** How `RequireSession` and D31 `requireOrigin` are wired across upcoming routes (per-handler wrapping vs method-based middleware on mutating requests).

---

## 4. Skills and Workflow

Run in order when taking up this ticket:

1. **Start the ticket session:** Say `work the map .scratch/api-db-layer/map.md` (which claims `06-api-conventions.md`) or run `/grill-me`.
2. **`grilling` / `/grill-me`:** Work through the topics in Section 3 one question at a time until every convention is settled.
3. **`go-development` (agent):** Verify that chosen conventions align with Go 1.27 stdlib `net/http` patterns and `api/internal/httpapi` seams.
4. **`project-journal` (agent):** Update [`docs/project-journal.html`](../project-journal.html) once `06` is resolved.

- **Subagents:** None needed.
- **Who writes what:** The agent records the agreed decisions in `06-api-conventions.md`, updates `.scratch/api-db-layer/map.md`, and updates `docs/project-journal.html`. No Go or SQL code is written in this ticket.

---

## 5. Done When

- Every question in `06-api-conventions.md` (plus pagination/filtering in `map.md`) has an explicit recorded decision.
- `06-api-conventions.md` has an `## Answer` section and `Status: resolved`.
- `map.md` *Decisions so far* includes the resolved summary for `06`, unblocking `07-basic-events.md`.
