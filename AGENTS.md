# Life Events agent instructions

## Project journal

Only when the project reaches a major milestone or the team makes an important decision, load `.agents/skills/project-journal/SKILL.md` and update `docs/project-journal.html`. Record the outcome and why it matters once, even if the discussion spans several messages.

- Record milestones such as completing and verifying a ticket.
- Record important design decisions such as choosing a repository interface that accepts both a connection pool and a transaction so tests can roll back all writes.
- Skip routine questions, explanations, follow-ups, progress reports, and intermediate edits or test runs. Explaining how pools and transactions differ does not warrant a separate entry.

Record only supported facts. Distinguish proposals, decisions, and completed work. Never include secrets or private `.env` values.

The map's one-ticket-per-session claim/resolve protocol still governs ticket work. Journal maintenance does not count as a ticket.
