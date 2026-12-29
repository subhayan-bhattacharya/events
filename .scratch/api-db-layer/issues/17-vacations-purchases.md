# Chunk 9: Purchases

Type: task
Status: open
Blocked by: 20

## Question

Schema, queries and endpoints for purchases (vacations moved to [ticket 22](22-vacations.md) when priorities were reordered).

## Done when

- Event and purchase detail are written in one transaction; no endpoint writes a detail row alone
- Type change is delete + re-create; `kind` is never updated
- Cancel sets `status = 'CANCELLED'`; delete hard-deletes and cascades
- Two purchases on the same day are allowed (no duplicate constraint)

## Plan decisions to check

D11, D12, D19, D22, D32
