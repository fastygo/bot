# Data: records, templates, privacy

## RecordStore (`pkg/records`)

Application data (notes, leads, orders, settings) goes through one small port,
so drivers can change without touching the bot
([ADR 002](adr/002-data-ports-recordstore-first.md)).

```go
store, err := records.Open("sqlite", "data/bot.db") // memory | sqlite | postgres
rec, err := store.Upsert(ctx, tenant, "notes", records.Record{Payload: payload})
page, err := store.List(ctx, tenant, "notes", records.Query{Eq: map[string]string{"status": "open"}, Limit: 20})
```

| Driver | Use |
| --- | --- |
| `memory` | tests and demos |
| `sqlite` | default durable single-node store (`modernc.org/sqlite`, no cgo) |
| `postgres` | shared database (`bot_records` table, `pgx`) |

`records.HasCapability(store, records.CapQuery)` reports driver features.
The Postgres contract test runs when `BOT_RECORDS_TEST_DSN` (or
`DATABASE_URL`) is set.

## Template packs (`pkg/templatepack`)

A pack is a directory with `bot.json` plus prompt and skill files:

```json
{
  "id": "support",
  "title": "Support bot",
  "privacy": "admin_blind",
  "adapters": ["pwa", "telegram"],
  "prompts_dir": "prompts",
  "skills_dir": "skills"
}
```

`templatepack.LoadDir(dir)` validates the id and applies defaults (privacy
`admin_blind`, all adapters).

## Privacy modes (`pkg/privacy`)

| Mode | Admin sees logic | Admin sees user data |
| --- | --- | --- |
| `admin_open` | yes | yes |
| `admin_blind` | yes | no |
| `admin_grant` | yes | only with a per-session grant |

## Experimental: blind sync

`pkg/envelope`, `pkg/runner` and `pkg/syncgate` implement an opt-in path where
data travels as opaque ciphertext envelopes through a runner that never
decrypts, and a bot session does not start until the local state matches the
verified remote tip ([ADR 001](adr/001-sync-before-session.md)). The envelope
signature is a v0 HMAC placeholder; do not treat it as production
cryptography. Pass a `nil` gate everywhere to stay off this path.
