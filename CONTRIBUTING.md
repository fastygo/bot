# Contributing

## Workflow

- Work happens directly on `main`. No feature branches and no pull requests.
- Keep history linear: rebase (`git pull --rebase`), never merge commits,
  never force-push `main`.
- One logical change per commit, with a short imperative title
  ("Add X", "Fix Y") and a body explaining why when it is not obvious.
- Breaking API changes need an entry in [MIGRATION.md](MIGRATION.md) and
  [CHANGELOG.md](CHANGELOG.md).

## Setup

Go 1.25+ (see `go.mod`). The `panel` package needs `github.com/fastygo/panel`
next to this repository because of `replace => ../@Panel`:

```bash
git clone https://github.com/fastygo/bot
git clone https://github.com/fastygo/panel @Panel
cd bot
```

## Checks before pushing

```bash
make fmt     # gofmt + goimports
make lint    # go vet + staticcheck
make test    # go test ./...
make race    # go test -race ./...
```

Postgres `RecordStore` tests run when `BOT_RECORDS_TEST_DSN` (or
`DATABASE_URL`) points at a disposable database.

## Code guidelines

- Bot logic depends on `pkg/botapi`, `pkg/engine` and `pkg/core` only;
  transports stay in `pkg/local` and `pkg/telegram`.
- No package-level mutable state; inject dependencies.
- Every exported identifier has a doc comment.
- New stores are interfaces with an in-memory implementation.
- Never log tokens or secrets; add tests for security checks.
