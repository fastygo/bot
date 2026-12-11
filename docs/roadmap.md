# Roadmap

Done items are in [CHANGELOG.md](../CHANGELOG.md). Open directions, carried
over from the earlier planning notes:

- **Commerce and advanced Bot API** — payments (Telegram Stars: `sendInvoice`,
  `pre_checkout_query`, `successful_payment`, refunds), polls, business
  connections, moderation, and the remaining Bot API methods as explicit
  `botapi.Method` types with local-hub support.
- **Durable stores** — database-backed `link.Store`, inactive recipients,
  dedup, push subscriptions and idempotency for multi-replica deployments.
- **BuildY embed surface** — the embedder owns the shell; the core keeps the
  `adapter.BuildY` name and the same engine.
- **Data ports** — SaaS adapters (Airtable, Sheets, ...) only after the
  `RecordStore` base is stable ([ADR 002](adr/002-data-ports-recordstore-first.md)).
- **Blind sync** — production envelope cryptography before the experiment
  leaves opt-in status ([ADR 001](adr/001-sync-before-session.md)).
