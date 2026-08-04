# FastyGo Bot

`github.com/fastygo/bot` — universal Telegram-shaped bot core for FastyGo.

One bot logic, three adapters (stabilize first, split later):

| Adapter | Role |
| --- | --- |
| `pwa` | Telegram-like chat UX in the browser |
| `telegram` | Optional real Telegram Bot API transport |
| `buildy` | BuildY / agent session as the same bot instance |

Shared medium (near-term): **`RecordStore`** for industry app data
(`sqlite` default durable path — [ADR 002](.project/adr/002-data-ports-recordstore-first.md)).  
Optional experiment: **private Git** as an untrusted encrypted object store
(`envelope` + blind Runner).  
Admin works in Cursor on decrypted **logic** (prompts, skills, tools).  
User data privacy modes (`admin_open` | `admin_blind` | `admin_grant`) apply to
the experimental sync track, not as the only way to store CRM rows.

## Packages

| Path | Role |
| --- | --- |
| [`pkg/botapi`](pkg/botapi) | Telegram-like Update / Message / CallbackQuery contracts |
| [`pkg/engine`](pkg/engine) | Handlers, middleware, bot runtime |
| [`pkg/syncgate`](pkg/syncgate) | **No session start until remote tip is synced** |
| [`pkg/privacy`](pkg/privacy) | Admin visibility modes |
| [`pkg/envelope`](pkg/envelope) | Opaque signed ciphertext envelopes |
| [`pkg/adapter`](pkg/adapter) | Shared sync-gated adapter boundary |
| [`pkg/telegram`](pkg/telegram) | go-telegram/bot polling and webhook transport |
| [`pkg/runner`](pkg/runner) | Blind HTTPS tool API (BotFather-shaped token per tenant) |
| [`pkg/templatepack`](pkg/templatepack) | Niche template packs |
| [`panel`](panel) | Admin control-plane descriptors via `github.com/fastygo/panel` |

Product UI lives in [`github.com/fastygo/botapp`](../@BotApp).

## Project documentation

The implementation roadmap, near-term plan, and LLM-friendly progress tracker
are in [`.project/README.md`](.project/README.md).

## Invariants

1. Session must not start until `syncgate` reports tip synced **when blind sync is enabled**.
2. Runner never decrypts or logs plaintext bodies (experimental blind path).
3. Markdown / CRM plaintext is never a git-tracked **ciphertext** remote artifact.
4. Industry CRUD uses `RecordStore` (ADR 002); Git envelopes are opt-in.
5. Per-agent keys for data when `admin_blind`; logic keys separate (experiment).
6. One Cursor SDK key per tenant during stabilization; Git remote only if sync experiment is on.

## Quick test

```bash
go test ./...
```

## License

MIT.
