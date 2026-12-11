package telegram

import "github.com/go-telegram/bot/models"

type options struct {
	allowedUpdates []string
	secretToken    string
	workers        int
	skipGetMe      bool
}

func defaultOptions() options {
	return options{
		allowedUpdates: []string{
			models.AllowedUpdateMessage,
			models.AllowedUpdateCallbackQuery,
			models.AllowedUpdateInlineQuery,
		},
		workers: 1,
	}
}

// Option configures polling and webhook construction.
type Option func(*options)

// WithAllowedUpdates restricts getUpdates to the given update types.
// An empty list requests Telegram's default (all types except chat_member,
// message_reaction, and message_reaction_count). The package default is
// message, callback_query, and inline_query — the types MapUpdate handles.
func WithAllowedUpdates(updates ...string) Option {
	return func(o *options) {
		o.allowedUpdates = append([]string(nil), updates...)
	}
}

// WithWebhookSecretToken sets the expected X-Telegram-Bot-Api-Secret-Token
// header for webhook requests. An empty token disables the check.
func WithWebhookSecretToken(token string) Option {
	return func(o *options) {
		o.secretToken = token
	}
}

// WithWorkers sets how many updates are handled at once.
// For polling it is passed to go-telegram/bot (default 1).
// For webhooks it sizes the in-process semaphore; a full queue waits until
// a slot frees or the request is canceled (HTTP 503). Values < 1 use 1.
func WithWorkers(n int) Option {
	return func(o *options) {
		o.workers = n
	}
}

// WithSkipGetMe skips the GetMe call that bot.New makes. Production code
// should leave GetMe enabled so a bad token fails at startup.
func WithSkipGetMe() Option {
	return func(o *options) {
		o.skipGetMe = true
	}
}

func applyOptions(opts []Option) options {
	cfg := defaultOptions()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.workers < 1 {
		cfg.workers = 1
	}
	return cfg
}
