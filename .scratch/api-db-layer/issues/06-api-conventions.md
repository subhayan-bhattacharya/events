# API conventions

Type: grilling
Status: resolved
Blocked by:

## Question

Router library, URL and resource shapes, JSON field naming, date/time formats in JSON,
error response format, status codes (e.g. duplicate log returns 200 with the existing
entry?), request validation, and how the D31 origin check is wired.

## Answer

The user accepted the final eight recommendations on 2026-12-12, completing the
decisions below. These conventions guide the implementation in ticket 07 and
subsequent feature tickets.

- **Router:** Keep Go's standard-library `http.ServeMux` for `/api` with
  method-specific patterns and named path parameters. The existing router covers
  the planned event routes without an additional dependency.
- **Event cancellation:** Use `POST /api/events/{id}/cancel` to mark a planned
  event `CANCELLED` and retain it in history (D22).
- **List pagination:** `GET /api/events` uses cursor pagination, with latest event
  dates first and 50 results per page by default. When more results exist, the
  response includes a `next_cursor` the client can send as `cursor` to continue.
- **Event filters:** `GET /api/events` supports optional `kind`, `status`, and
  date-range filters (`from` and `to`). Date bounds are inclusive and match any
  event that overlaps the requested range. With no `status` filter, the list
  includes `PLANNED`, `COMPLETED`, and `CANCELLED` events.
- **JSON field names:** Use `snake_case` for API request and response keys, such
  as `starts_on` and `next_cursor`. Set the key explicitly with a `json` tag on
  the exported Go field.
- **Event time:** An event has one optional time selected by the user. The user
  can update it if the actual time differs from the planned time. Date-only
  events are supported.
- **Date and time formats:** Use `YYYY-MM-DD` for local calendar dates, including
  event date filters. Use RFC 3339 for timestamps. Accept an explicit offset
  (including `Z`) on input and return timestamps in UTC with `Z`. Preserve the
  local event date independently of the UTC timestamp (D10).
- **Event editing:** `PATCH /api/events/{id}` updates the supplied title,
  description, dates, and optional time. Omitted fields keep their values. Event
  kind is fixed (D12), and cancellation uses its dedicated route (D22).
- **JSON errors:** Use an `error` object containing a stable `code`, a readable
  `message`, and optional `fields` mapping JSON field names to validation
  messages. For example, `error.code` can be `validation_failed` with
  `error.fields.title` set to `Enter a title.` Omit `fields` when the error has no
  field-specific feedback.
- **Successful event writes:** Create returns `201 Created` with the saved
  event. Edit and cancel return `200 OK` with the saved event. Delete returns
  `204 No Content` with an empty body.

### Additional accepted conventions

The following defaults were accepted together in the final review.

1. **Routes and reads.** Use `GET` and `POST` on `/api/events` and `GET` on
   `/api/events/{id}`. Successful reads return `200 OK`. A single-event response
   is the event object, and create sets `Location` to its item URL.
2. **List response and cursor.** Return an `items` array and include
   `next_cursor` only when there are more results. Order by `starts_on DESC, id
   DESC`. Accept `limit` from 1 to 100 with the agreed default of 50. Treat
   cursors as opaque and reject malformed cursors or cursors reused with changed
   filters with `400`.
3. **Request validation.** Require `application/json` for routes that accept a
   JSON body and cap it at 64 KiB. Return `415` for an unsupported media type,
   `413` for an oversized body, and `400` for malformed JSON, unknown JSON
   fields, trailing JSON values, or invalid request fields and filters. Include
   field messages where applicable.
4. **Date and time editing.** Name the optional exact time `starts_at` in
   the basic event API, mapped to `life_events.occurred_at` in the existing
   database model. Use the user's account time zone to interpret the
   event's local date (D10). Reject a timestamp that disagrees with that date
   in the account zone. With `PATCH`, explicit `null` clears nullable details,
   including the optional time. Omitted values keep their prior meaning.
5. **Event lifecycle.** Let create accept `PLANNED` or `COMPLETED` and default
   to `COMPLETED`. Add `POST /api/events/{id}/complete` in ticket 07 to let the
   user mark a plan as completed and return `200` with the saved event. Use
   `409` to reject cancelling a completed event or completing a cancelled one.
   Use cancel when a plan falls through. Allow an explicit permanent delete
   when the user wants to remove a mistaken record in any status.
6. **Retries and duplicate logs.** Repeating cancel or complete returns `200`
   with the existing event. Repeating delete returns `404` once the event is
   gone. A duplicate tracker log under D18 returns `200` with the existing
   entry, and the initial creation returns `201`.
7. **Error coverage.** Use the JSON error format on new feature handlers, their
   session and Origin rejections, and API route misses and method mismatches.
   Use `401` for missing or invalid sessions, `403` for missing or wrong
   Origin, `404` for missing or unowned resources, `405` with `Allow` for a
   method mismatch, and a generic `500` for unexpected failures. Preserve the
   existing health, login and logout response formats.
8. **Middleware wiring.** Run the D31 Origin check centrally on mutations
   before session authentication. Require sessions on protected feature routes.
   Keep the existing dev Origin exception and the logout flow that works with
   a missing or expired session.

### Implementation handoff

- Ticket 07 implements the event schema and routes, including edit and complete,
  and the shared HTTP conventions needed by those routes.
- Ticket 08 defines reminder-specific routes and payloads. Ticket 16 defines
  tracker routes using these conventions and the accepted duplicate-log response.
- Observability and deployment remain on the map for later work.
