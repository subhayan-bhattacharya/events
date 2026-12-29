# Chunk 13: Recurring reminders

Type: task
Status: open
Blocked by: 09, 13, 22

## Question

Add recurring reminder schedules, pause/resume, and editing, with local-calendar and daylight-saving tests.

## Done when

- A pure Go next-fire function passes table-driven tests: daily 09:00 across the March and October DST changes, monthly on the 31st, yearly on 29 February, computed from `first_fire_at` plus N periods
- Recurring schedules (`DAILY`, `WEEKLY`, `MONTHLY`, `YEARLY`), pause, and rule editing work end to end per `reminder_rules` constraints
- Scheduler advances `next_fire_at` for recurring rules after delivery

## Plan decisions to check

D20, D21, D25
