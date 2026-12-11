package local

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/core"
)

// Source is a core.UpdateSource that long-polls the hub (getUpdates).
type Source struct {
	Hub     *Hub
	Token   string
	Timeout int // seconds, default 25
	Limit   int
	offset  int64
}

// Updates long-polls the hub with getUpdates and advances the offset.
func (s *Source) Updates(ctx context.Context) ([]botapi.Update, error) {
	if s.Hub == nil {
		return nil, core.Permanent(fmt.Errorf("local: nil hub"))
	}
	timeout := s.Timeout
	if timeout == 0 {
		timeout = 25
	}
	limit := s.Limit
	if limit == 0 {
		limit = 100
	}
	resp := s.Hub.dispatch(ctx, s.Token, &botapi.GetUpdates{
		Offset:  s.offset,
		Limit:   limit,
		Timeout: timeout,
	})
	if !resp.OK {
		return nil, botapi.ErrFromResponse("getUpdates", resp)
	}
	var updates []botapi.Update
	if err := resp.Decode(&updates); err != nil {
		return nil, err
	}
	for _, u := range updates {
		if u.UpdateID >= s.offset {
			s.offset = u.UpdateID + 1
		}
	}
	return updates, nil
}

// Sender is a core.Sender that executes methods on the hub in-process.
type Sender struct {
	Hub   *Hub
	Token string
}

// Do calls method m on the hub.
func (s *Sender) Do(ctx context.Context, m botapi.Method) (json.RawMessage, error) {
	if s.Hub == nil {
		return nil, core.Permanent(fmt.Errorf("local: nil hub"))
	}
	if m == nil {
		return nil, fmt.Errorf("local: nil method")
	}
	resp := s.Hub.dispatch(ctx, s.Token, m)
	if !resp.OK {
		return nil, botapi.ErrFromResponse(m.MethodName(), resp)
	}
	return resp.Result, nil
}

var (
	_ core.UpdateSource = (*Source)(nil)
	_ core.Sender       = (*Sender)(nil)
)

// Transport returns the in-process UpdateSource and Sender for token.
func (h *Hub) Transport(token string) (*Source, *Sender) {
	return &Source{Hub: h, Token: token}, &Sender{Hub: h, Token: token}
}
