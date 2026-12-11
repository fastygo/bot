package core

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/fastygo/bot/pkg/botapi"
)

type stub struct {
	n int
}

func (s *stub) Updates(ctx context.Context) ([]botapi.Update, error) {
	if s.n > 0 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	s.n++
	return []botapi.Update{{UpdateID: 1}}, nil
}

func (s *stub) Do(context.Context, botapi.Method) (json.RawMessage, error) {
	return []byte("true"), nil
}

func TestPumpAndDoDecode(t *testing.T) {
	s := &stub{}
	ctx, cancel := context.WithCancel(context.Background())
	var seen int
	err := Pump(ctx, s, func(_ context.Context, u botapi.Update) error {
		seen++
		cancel()
		return nil
	})
	if seen != 1 {
		t.Fatalf("seen %d", seen)
	}
	if err != context.Canceled {
		t.Fatalf("err %v", err)
	}
	got, err := DoDecode[bool](context.Background(), s, &botapi.GetMe{})
	if err != nil || !got {
		t.Fatalf("%v %v", err, got)
	}
}
