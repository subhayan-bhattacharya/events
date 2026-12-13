# Chunk 12: Event management

Type: task
Status: open
Blocked by: 07, 13

## Question

Finish the remaining event lifecycle and listing endpoints for `GENERAL` and `MILESTONE`: list, filters, cursor pagination, partial edit, complete, cancel, and hard delete.

## Done when

- `GET /api/events` supports `kind`, `status`, and inclusive overlapping `from`/`to` date filters, with opaque cursor pagination ordered by `starts_on DESC, id DESC`
- `PATCH /api/events/{id}` updates supplied title, description, dates, and optional `starts_at`; omitted fields keep their values, explicit `null` clears nullable fields, and `kind` is fixed (D12)
- `POST /api/events/{id}/complete` and `POST /api/events/{id}/cancel` follow ticket 06 lifecycle rules and repeat/conflict responses (`409`)
- `DELETE /api/events/{id}` hard-deletes and cascades (D22), returning `204` then `404` on repeat
- Every query is scoped by `user_id`; another user's event gives `404`

## Plan decisions to check

D10, D12, D22, D30, D31
