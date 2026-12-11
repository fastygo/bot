// Package mcp is `bot mcp`: a Model Context Protocol server on stdio (JSON-RPC 2.0, newline-delimited) with the
// BotFather and messenger use cases as tools, acting as the owner. Tokens appear only in the answer of the tools that
// create them (newbot, token), exactly as in the chat BotFather.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"go.laravel.com/console"

	"github.com/fastygo/bot/internal/messenger"
	"github.com/fastygo/bot/internal/version"
	"github.com/fastygo/bot/pkg/botapi"
)

// Command is the MCP server command.
type Command struct {
	Messenger *messenger.Service
	In        io.Reader
	Out       io.Writer
}

func (*Command) Name() string { return "mcp" }
func (*Command) Description() string {
	return "MCP server on stdio: BotFather and messenger tools for agents (acts as the owner)"
}

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func schema(required []string, props map[string]any) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var str = map[string]any{"type": "string"}
var integer = map[string]any{"type": "integer"}

// Tools is the tool list (contracts/mcp/tools.json mirrors it).
var Tools = []tool{
	{"botfather_newbot", "Create a bot (name, username ending in 'bot'). Returns the token once.", schema([]string{"name", "username"}, map[string]any{"name": str, "username": str})},
	{"botfather_list", "List the owner's bots (never tokens).", schema(nil, map[string]any{})},
	{"botfather_token", "Revoke a bot's token and issue a new one (returned once).", schema([]string{"username"}, map[string]any{"username": str})},
	{"botfather_edit", "Change a bot's name, description, about text or commands.", schema([]string{"username"}, map[string]any{
		"username": str, "name": str, "description": str, "about": str,
		"commands": map[string]any{"type": "array", "items": schema([]string{"command", "description"}, map[string]any{"command": str, "description": str})},
	})},
	{"botfather_delete", "Delete a bot.", schema([]string{"username"}, map[string]any{"username": str})},
	{"messenger_chats", "List the owner's chats with their last messages.", schema(nil, map[string]any{})},
	{"messenger_history", "Messages of a chat (oldest first).", schema([]string{"chat_id"}, map[string]any{"chat_id": integer, "limit": integer})},
	{"messenger_send", "Send a message as the owner.", schema([]string{"chat_id", "text"}, map[string]any{"chat_id": integer, "text": str})},
	{"messenger_open_private", "Open the private chat with a person or bot by username.", schema([]string{"username"}, map[string]any{"username": str})},
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (m *Command) Run(ctx context.Context, c *console.Console) error {
	in, out := m.In, m.Out
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = c.Stdout()
	}
	return Serve(ctx, m.Messenger, in, out)
}

// Serve answers JSON-RPC requests from in until EOF.
func Serve(ctx context.Context, svc *messenger.Service, in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		var req request
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error"}})
			continue
		}
		if len(req.ID) == 0 {
			continue // notification
		}
		res, rpcErr := handle(ctx, svc, req)
		msg := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		if rpcErr != nil {
			msg["error"] = rpcErr
		} else {
			msg["result"] = res
		}
		_ = enc.Encode(msg)
	}
	return sc.Err()
}

func handle(ctx context.Context, svc *messenger.Service, req request) (any, map[string]any) {
	switch req.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": "2025-06-18",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "fastygo-bot", "version": version.Version},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": Tools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid params"}
		}
		v, err := call(ctx, svc, p.Name, p.Arguments)
		if err != nil {
			return map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": err.Error()}}}, nil
		}
		raw, _ := json.MarshalIndent(v, "", "  ")
		return map[string]any{"content": []map[string]any{{"type": "text", "text": string(raw)}}, "structuredContent": v}, nil
	}
	return nil, map[string]any{"code": -32601, "message": "method not found"}
}

func call(ctx context.Context, svc *messenger.Service, name string, raw json.RawMessage) (any, error) {
	var a struct {
		Name        *string              `json:"name"`
		Username    string               `json:"username"`
		Description *string              `json:"description"`
		About       *string              `json:"about"`
		Commands    *[]botapi.BotCommand `json:"commands"`
		ChatID      int64                `json:"chat_id"`
		Text        string               `json:"text"`
		Limit       int                  `json:"limit"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, fmt.Errorf("invalid arguments: %v", err)
		}
	}
	owner := messenger.OwnerID
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	switch name {
	case "botfather_newbot":
		return svc.CreateBot(ctx, owner, str(a.Name), a.Username)
	case "botfather_list":
		bots, err := svc.MyBots(ctx, owner)
		return map[string]any{"bots": bots}, err
	case "botfather_token":
		return svc.RegenerateToken(ctx, owner, a.Username)
	case "botfather_edit":
		return svc.EditBot(ctx, owner, a.Username, messenger.BotEdit{Name: a.Name, Description: a.Description, About: a.About, Commands: a.Commands})
	case "botfather_delete":
		return map[string]bool{"deleted": true}, svc.DeleteBot(ctx, owner, a.Username)
	case "messenger_chats":
		chats, err := svc.Chats(ctx, owner)
		return map[string]any{"chats": chats}, err
	case "messenger_history":
		ms, err := svc.History(ctx, owner, a.ChatID, 0, a.Limit)
		return map[string]any{"messages": ms}, err
	case "messenger_send":
		return svc.Send(ctx, owner, a.ChatID, a.Text, 0)
	case "messenger_open_private":
		return svc.OpenPrivate(ctx, owner, a.Username)
	}
	return nil, fmt.Errorf("unknown tool %s", name)
}
