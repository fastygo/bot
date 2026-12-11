package telegram

import (
	"context"
	"log/slog"
	"time"

	"github.com/fastygo/bot/pkg/events"
)

// WatchWebhook periodically calls getWebhookInfo and emits events when
// last_error_message is set or pending_update_count grows.
func (c *Client) WatchWebhook(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = 30 * time.Second
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	var lastPending int
	var lastErr string
	first := true
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			info, err := c.GetWebhookInfo(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				slog.Error("telegram getWebhookInfo", "error", Redact(err.Error()))
				continue
			}
			if info.LastErrorMessage != "" && info.LastErrorMessage != lastErr {
				lastErr = info.LastErrorMessage
				slog.Error("telegram webhook last_error_message", "message", Redact(info.LastErrorMessage), "date", info.LastErrorDate)
				events.Emit(c.events, ctx, events.Event{
					Type:    events.TypeWebhookError,
					Error:   info.LastErrorMessage,
					Channel: "telegram",
					Payload: nil,
				})
			}
			if !first && info.PendingUpdateCount > lastPending {
				slog.Warn("telegram pending_update_count grew", "from", lastPending, "to", info.PendingUpdateCount)
				events.Emit(c.events, ctx, events.Event{
					Type:    events.TypePendingUpdates,
					Channel: "telegram",
					Error:   "pending_update_count grew",
				})
			}
			lastPending = info.PendingUpdateCount
			first = false
		}
	}
}
