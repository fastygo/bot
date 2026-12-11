# Identity and account linking

## Model

- **Internal user** — `identity.UserID`, an opaque string owned by your app.
- **Provider binding** — `(provider, externalID) → internal id` in a
  `link.Store`. Providers: `local`, `telegram`; `webapp` (Telegram Mini App)
  is canonicalised to `telegram` because it shares the Telegram id space.
- **Local chat ids** — the local hub allocates numeric `User.ID` / private
  `Chat.ID` values from `[2^52, 2^53)` (`identity.MinLocalID`,
  `identity.MaxLocalID`). They are JavaScript-safe and do not overlap
  Telegram user ids; group ids are negative. `identity.IsLocalID` tells them
  apart. Never store a local id as a Telegram id.

```go
store := link.NewMemoryStore()
_ = store.Link(internalID, identity.ProviderLocal, "4503599627370496")
_ = store.Link(internalID, identity.ProviderTelegram, "123456789")
id, ok, _ := store.Resolve(identity.ProviderTelegram, "123456789")
```

`link.MemoryStore` is for development and tests; implement `link.Store` on
your database for production.

## Sessions (web chat / PWA)

`identity.Authenticator` issues HMAC-signed session tokens (default TTL 30
days). The token is accepted from the `fastygo_bot_session` cookie or
`Authorization: Bearer`. Query parameters and `X-User-ID` are never trusted.

```go
auth, err := identity.NewAuthenticator([]byte(os.Getenv("SESSION_SECRET")), 30*24*time.Hour)
```

Use a long random secret (32+ bytes) and keep it stable across restarts.

## Linking a Telegram account

Signed tokens fit the 64-character `/start` payload limit
(`link.StartParamMax`):

```go
tokens := link.NewTokens([]byte(os.Getenv("LINK_HMAC_SECRET")), store, 15*time.Minute)
token, err := tokens.Issue(internalID, time.Now())
url := telegram.DeepLink("my_bot", token) // https://t.me/my_bot?start=<token>

bot := engine.New(handler, telegram.OnStartLink(tokens, store, emitter))
```

When the user opens the link, Telegram sends `/start <token>`;
`OnStartLink` verifies it, consumes it once, and binds the Telegram user id to
the same internal user, replies "Account linked." and emits `account.linked`
if an emitter is set. Invalid or expired tokens fall through to your `/start`
handler.

`link.MemoryStore.IssueStartToken` / `MigrateTelegram` provide the same flow
for the in-memory store used by the local hub.

## Telegram Mini Apps and Login Widget

`pkg/webapp` validates data server-side:

- `webapp.ValidateInitData(initData, botToken, now, maxAge)` — HMAC with the
  `WebAppData` key, `auth_date` TTL.
- `webapp.ValidateInitDataSignature(...)` — Ed25519 signature for third-party
  validation (`webapp.PublicKeyHex`).
- `webapp.ValidateLoginWidget(values, botToken, now, maxAge)` — Login Widget
  hash.
- `webapp.Middleware(webapp.MiddlewareConfig{Token: botToken}, next)` — reads
  `X-Telegram-Init-Data`, validates it and puts the user in the request
  context (`webapp.UserFromContext`).

Buttons: `botapi.WebAppInlineButton(text, url)` and
`client.SetChatMenuButton(ctx, chatID, botapi.MenuButtonWebAppValue(text, url))`.
