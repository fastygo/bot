# FastyGo Bot project documentation

This directory records the implementation direction for the portable bot core.

- [roadmap.md](roadmap.md) describes the staged path to broad Telegram Bot API and Mini Apps support.
- [plan.md](plan.md) lists the next implementation work.
- [progress.md](progress.md) is the checkbox-oriented delivery record for people and LLMs.

The core keeps one bot template portable across Telegram, PWA, and BuildY.

ADRs:

- [001 — Sync before session](adr/001-sync-before-session.md)
- [002 — Data ports: RecordStore first](adr/002-data-ports-recordstore-first.md)
