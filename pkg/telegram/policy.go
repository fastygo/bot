package telegram

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/core"
	"github.com/fastygo/bot/pkg/reliability"
)

// NewPolicy returns Telegram Bot API rate limits:
// approximately 30 messages/second globally and 1 message/second per chat.
// Group 20/minute is not applied unless the caller uses a chat-type-aware
// wrapper; 1/s per chat is the conservative portable default.
func NewPolicy() reliability.Policy {
	return reliability.GlobalThenKey{
		Global: reliability.NewTokenBucket(30, 30),
		PerKey: reliability.NewTokenBucket(1, 1),
	}
}

// MapAPIError marks a chat inactive on Telegram 403 Forbidden.
func MapAPIError(store *reliability.InactiveStore, err error, chatID int64) {
	if store == nil || err == nil || chatID == 0 {
		return
	}
	var api *botapi.APIError
	if errors.As(err, &api) && api.Code == 403 {
		store.Mark(chatID)
	}
}

// MapMyChatMember updates the inactive store from a my_chat_member update.
func MapMyChatMember(store *reliability.InactiveStore, u botapi.Update) {
	if store == nil || u.MyChatMember == nil {
		return
	}
	id := u.MyChatMember.Chat.ID
	switch u.MyChatMember.NewChatMember.Status {
	case botapi.ChatMemberStatusKicked, botapi.ChatMemberStatusLeft:
		store.Mark(id)
	case botapi.ChatMemberStatusMember, botapi.ChatMemberStatusAdministrator, botapi.ChatMemberStatusCreator, botapi.ChatMemberStatusRestricted:
		store.Clear(id)
	}
}

type guardedSender struct {
	inner core.Sender
	store *reliability.InactiveStore
}

// GuardSender wraps a Sender so Telegram 403 responses mark the chat inactive.
func GuardSender(inner core.Sender, store *reliability.InactiveStore) core.Sender {
	return guardedSender{inner: inner, store: store}
}

func (g guardedSender) Do(ctx context.Context, m botapi.Method) (json.RawMessage, error) {
	raw, err := g.inner.Do(ctx, m)
	MapAPIError(g.store, err, botapi.MethodChatID(m))
	return raw, err
}
