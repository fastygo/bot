package telegram

import (
	"context"
	"testing"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/delivery"
	"github.com/fastygo/bot/pkg/link"
)

type recSender struct {
	last []botapi.Method
}

func (r *recSender) send(_ context.Context, methods []botapi.Method) error {
	r.last = methods
	return nil
}

func TestDeliveryChannelUsesIdentity(t *testing.T) {
	ident := link.NewMemoryStore()
	if err := ident.LinkTelegram("alice", 77); err != nil {
		t.Fatal(err)
	}
	s := &recSender{}
	ch := &DeliveryChannel{SendTo: s.send, Identity: ident, Active: func(id int64) bool { return id == 77 }}
	if !ch.Available(context.Background(), "alice") {
		t.Fatal("available")
	}
	if err := ch.Send(context.Background(), "alice", delivery.Message{Text: "yo"}); err != nil {
		t.Fatal(err)
	}
	if len(s.last) != 1 {
		t.Fatalf("%+v", s.last)
	}
	sm, ok := s.last[0].(*botapi.SendMessage)
	if !ok || sm.ChatID.Int64() != 77 || sm.Text != "yo" {
		t.Fatalf("%+v", s.last[0])
	}
}
