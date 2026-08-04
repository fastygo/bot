# ADR 002 — Data ports: industry RecordStore first, blind Git experimental

## Status

Accepted · **Date:** 2026-08-04

## Context

The bot must stay **one template** across surfaces (`pwa` | `telegram` |
`buildy_embed`) while supporting durable, flexible application data
(notes, leads, orders, tenant settings — industry CRUD).

Earlier goal text treated private Git ciphertext as the sole shared medium.
That privacy path (`pkg/envelope`, blind Runner `Store`, syncgate tip) remains
valuable, but it is **experimental** and not the near-term product priority.

Near-term priority is **stability and flexibility**:

- reliable persistence for normal bot/product data;
- swap storage drivers without rewriting chat surfaces;
- keep encrypted Git as an optional track, not the default for all rows.

Trying to force Airtable, Sheets, SQL, and E2E-encrypted Git through one
`Put(blob)` interface would either break queryability or pretend privacy
where the vendor indexes plaintext.

## Decision

### 1. Split data kinds (not vendors)

| Kind | Role | Near-term home |
|------|------|----------------|
| **Records** | Industry app data (CRUD, filters, tenant scope) | `RecordStore` port |
| **Blind sync** | Opaque envelopes, tip, grants (privacy experiment) | existing `runner.Store` + `envelope` |
| **Logic / pack** | Prompts, skills, support markdown | pack dir / git logic repo (readable to admin) |
| **Ephemeral UI** | In-process PWA transcript buffers | memory OK until Records cover transcripts |

Surfaces never import SQL/SDK clients. They only speak `botapi`. The template
talks to ports.

### 2. Primary port: `RecordStore` (stable base)

Minimal interface (names illustrative):

```text
Get(ctx, tenant, collection, id) (Record, error)
Upsert(ctx, tenant, collection, Record) error
Delete(ctx, tenant, collection, id) error
List(ctx, tenant, collection, Query) (Page, error)
```

- `collection` is a stable string id (`notes`, `leads`, …), not a SQL table name
  leaked to the bot layer.
- `Record` is JSON-shaped domain payload + metadata (`id`, `updated_at`, …).
- `Query` is a **small** filter subset (eq / in / limit / cursor), not arbitrary SQL.

**Near-term drivers (only these until proven):**

| Driver | Use |
|--------|-----|
| `memory` | tests + demos |
| `sqlite` | default durable local / single-node BotApp |
| `postgres` | optional when the deploy already has Postgres (e.g. BuildY control plane) |

**Explicitly deferred:** Airtable, Google Sheets, MariaDB-as-first-class,
Supabase-specific APIs, Mongo, etc. They may appear later as adapters that
implement the same `RecordStore` + declare a capability matrix — not in the
first durable slice.

### 3. Experimental port: keep blind Git as-is

- Do **not** block RecordStore work on encrypt-then-MAC production keys.
- `envelope` / Runner `Put|Get|Head` stay for the privacy experiment and
  syncgate tip sync where that path is enabled.
- Invariant preserved when the experiment is on: Runner does not decrypt;
  plaintext CRM rows do **not** go into the ciphertext Git remote.
- Default BotApp/support demos may run **without** blind Git (Records + memory
  hub) until the experiment is opted in per tenant.

### 4. Capability honesty

Each `RecordStore` driver advertises capabilities (`query`, `transactions`,
`blind_ciphertext`, …). Skills/tools that need filters require `query`.
Blind Git does not pretend to be a CRM query engine.

### 5. Config is the switch, not forks of the chatbot

Tenant/profile config selects drivers, e.g.:

```text
records.driver = sqlite | postgres | memory
sync.driver    = none | memory | git   # git = experimental
```

Same PWA / Telegram / widget binary; different profile.

## Non-goals (this ADR)

- Shipping every SaaS spreadsheet/CRM adapter.
- Making E2E privacy the default for all collections.
- Unifying knowledge retrieve (Context / vectors) into `RecordStore`
  (separate later port if needed).
- Admin cabinet / visual schema builder.

## Consequences

### Positive

- Clear base for durable bot data without waiting on crypto/Git maturity.
- Surfaces stay thin; storage swaps stay behind one port.
- Privacy experiment can proceed on Git without contaminating industry CRUD.

### Trade-offs

- Goal docs that said “only private Git” need soft-update: Git ciphertext is
  an **optional sync/privacy track**, not the only store.
- Two ports to maintain (`RecordStore` + blind `Store`) instead of one mega-API.
- Early `Query` must stay intentionally small or adapters diverge.

### Near-term implementation order

1. [x] Define `Record` / `Query` / `RecordStore` in `fastygo/bot` + `memory` driver + tests.
2. [x] Add `sqlite` driver as default durable path for BotApp.
3. [ ] Optional `postgres` when sharing BuildY’s DB is measured and wanted.
4. [x] Wire one collection end-to-end (`notes` via `/note` `/notes`) through
   support + botruntime — all surfaces.
5. Leave Airtable/Sheets and production envelope crypto for a later ADR after
   the Record base is boring and reliable.

## Related

- ADR 001 — Sync before session (still required when blind sync is enabled)
- `pkg/envelope`, `pkg/runner.Store` — experimental blind path
- BotApp support bot S1–S4 — surface parity; storage was out of that slice
- Context Runtime — knowledge retrieve, not industry CRUD
