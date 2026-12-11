package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/clock"
	"github.com/fastygo/bot/pkg/core"
	"github.com/fastygo/bot/pkg/reliability"
)

// Policy is Telegram Bot FAQ send limits: ~30/s globally, 1/s per chat,
// and 20/minute per group/supergroup (negative chat ids).
type Policy struct {
	global *reliability.TokenBucket
	chat   *reliability.TokenBucket
	group  *reliability.SlidingWindow
}

// NewPolicy returns Telegram Bot API rate limits:
// approximately 30 messages/second globally, 1 message/second per chat,
// and 20 messages/minute per group or supergroup (negative chat ids).
func NewPolicy() reliability.Policy {
	return NewPolicyWithClock(nil)
}

// NewPolicyWithClock is NewPolicy using clk (nil = wall clock). Tests pass
// clock.Fake so waits can be Advanced instead of sleeping.
func NewPolicyWithClock(clk clock.Clock) reliability.Policy {
	return &Policy{
		global: reliability.NewTokenBucket(30, 30).WithClock(clk),
		chat:   reliability.NewTokenBucket(1, 1).WithClock(clk),
		group:  reliability.NewSlidingWindow(20, time.Minute).WithClock(clk),
	}
}

// Wait implements reliability.Policy.
func (p *Policy) Wait(ctx context.Context, key string) error {
	if p == nil {
		return nil
	}
	if err := p.global.Wait(ctx, "_"); err != nil {
		return err
	}
	if err := p.chat.Wait(ctx, key); err != nil {
		return err
	}
	if isGroupKey(key) {
		return p.group.Wait(ctx, key)
	}
	return nil
}

func isGroupKey(key string) bool {
	s := strings.TrimPrefix(key, "chat:")
	id, err := strconv.ParseInt(s, 10, 64)
	return err == nil && id < 0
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
