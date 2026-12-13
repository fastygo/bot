# Developer tasks. Run `make help` for the list.

GO          ?= go
PKGS        ?= ./...
STATICCHECK ?= $(GO) run honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOIMPORTS   ?= $(GO) run golang.org/x/tools/cmd/goimports@v0.54.0
COVERFILE   ?= coverage.out

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show targets
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "  %-10s %s\n", $$1, $$2}'

.PHONY: build
build: ## Build all packages
	$(GO) build $(PKGS)

.PHONY: fmt
fmt: ## Format code (gofmt -s + goimports)
	gofmt -s -w $$(git ls-files '*.go')
	$(GOIMPORTS) -w $$(git ls-files '*.go')

.PHONY: lint
lint: ## go vet + staticcheck + gofmt check
	@test -z "$$(gofmt -l $$(git ls-files '*.go'))" || (echo "gofmt needed:"; gofmt -l $$(git ls-files '*.go'); exit 1)
	$(GO) vet $(PKGS)
	$(STATICCHECK) $(PKGS)
	$(STATICCHECK) -tags webpush ./pkg/delivery

.PHONY: test
test: ## Run tests
	$(GO) test $(PKGS)

.PHONY: test-webpush
test-webpush: ## Vet and test the frozen Web Push code (-tags webpush)
	$(GO) vet -tags webpush ./pkg/delivery
	$(GO) test -tags webpush ./pkg/delivery

.PHONY: parity
parity: ## Bot API parity: go-telegram/bot vs pkg/local, the messenger and pkg/telegram
	$(GO) test -count=1 ./tests/parity/ ./pkg/local/ ./pkg/telegram/

.PHONY: race
race: ## Run tests with the race detector
	$(GO) test -race $(PKGS)

.PHONY: cover
cover: ## Run tests with coverage and print a summary
	$(GO) test -covermode=atomic -coverprofile=$(COVERFILE) $(PKGS)
	$(GO) tool cover -func=$(COVERFILE) | tail -n 1

.PHONY: tidy
tidy: ## go mod tidy
	$(GO) mod tidy

.PHONY: run-pwa
run-pwa: ## Run the PWA example on the local hub (BOT_TRANSPORT=telegram for Telegram)
	$(GO) run ./examples/pwa

.PHONY: run-minimal
run-minimal: ## Run the minimal in-process example
	$(GO) run ./examples/minimal

.PHONY: web
web: ## Build the Svelte messenger client into internal/webui/app
	cd web && npm ci && npm run build

.PHONY: web-dev
web-dev: ## Vite on :5174, proxies to BOT_URL (default http://127.0.0.1:18140)
	cd web && npm run dev

.PHONY: check
check: lint test race test-webpush ## Everything CI runs
