// Package xai is a minimal client of the xAI chat completions API (OpenAI-compatible), with streaming and function
// calling. The API key is held in memory only and never appears in errors or logs.
package xai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// DefaultBaseURL is the xAI API.
const DefaultBaseURL = "https://api.x.ai/v1"

// Message is one chat message.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall is a function call requested by the model.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Tool is a function the model may call.
type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// ToolFunction describes a function.
type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Request is a chat completion request.
type Request struct {
	Model     string    `json:"model"`
	Messages  []Message `json:"messages"`
	Tools     []Tool    `json:"tools,omitempty"`
	MaxTokens int       `json:"max_tokens,omitempty"`
	Stream    bool      `json:"stream,omitempty"`
}

// Client calls the API.
type Client struct {
	BaseURL string
	Key     string
	HTTP    *http.Client
}

// ErrNoKey means the secret reference resolved to nothing.
var ErrNoKey = errors.New("xai: API key is not configured")

// ResolveSecret reads a secret reference: env:NAME. vault:NAME is reserved for the smartycab vault (not readable over
// its API by design, so not supported yet).
func ResolveSecret(ref string) (string, error) {
	kind, name, ok := strings.Cut(ref, ":")
	if !ok || name == "" {
		return "", fmt.Errorf("secret ref must be env:NAME")
	}
	switch kind {
	case "env":
		if v := os.Getenv(name); v != "" {
			return v, nil
		}
		return "", ErrNoKey
	case "vault":
		return "", fmt.Errorf("vault:%s: smartycab vault refs are not supported by the bot yet; use env:%s", name, name)
	}
	return "", fmt.Errorf("unknown secret ref kind %q", kind)
}

// APIError is a non-2xx answer (the body is trimmed and never contains the key).
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("xai: HTTP %d: %s", e.Status, e.Body) }

func (c *Client) do(ctx context.Context, req Request) (*http.Response, error) {
	if c.Key == "" {
		return nil, ErrNoKey
	}
	body, _ := json.Marshal(req)
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Authorization", "Bearer "+c.Key)
	hr.Header.Set("Content-Type", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 3 * time.Minute}
	}
	res, err := hc.Do(hr)
	if err != nil {
		return nil, fmt.Errorf("xai: request failed: %w", errors.Unwrap(err))
	}
	if res.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		_ = res.Body.Close()
		return nil, &APIError{Status: res.StatusCode, Body: strings.ReplaceAll(string(b), c.Key, "***")}
	}
	return res, nil
}

// Result is the assistant's answer.
type Result struct {
	Content   string
	ToolCalls []ToolCall
}

// Complete runs a non-streaming completion.
func (c *Client) Complete(ctx context.Context, req Request) (Result, error) {
	req.Stream = false
	res, err := c.do(ctx, req)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || len(out.Choices) == 0 {
		return Result{}, fmt.Errorf("xai: bad answer")
	}
	m := out.Choices[0].Message
	return Result{Content: m.Content, ToolCalls: m.ToolCalls}, nil
}

// Stream runs a streaming completion, calling onDelta with the text so far. Tool calls are accumulated.
func (c *Client) Stream(ctx context.Context, req Request, onDelta func(text string)) (Result, error) {
	req.Stream = true
	res, err := c.do(ctx, req)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var sb strings.Builder
	calls := map[int]*ToolCall{}
	var order []int
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil || len(chunk.Choices) == 0 {
			continue
		}
		d := chunk.Choices[0].Delta
		if d.Content != "" {
			sb.WriteString(d.Content)
			if onDelta != nil {
				onDelta(sb.String())
			}
		}
		for _, tc := range d.ToolCalls {
			call, ok := calls[tc.Index]
			if !ok {
				call = &ToolCall{Type: "function"}
				calls[tc.Index] = call
				order = append(order, tc.Index)
			}
			if tc.ID != "" {
				call.ID = tc.ID
			}
			call.Function.Name += tc.Function.Name
			call.Function.Arguments += tc.Function.Arguments
		}
	}
	if err := sc.Err(); err != nil {
		return Result{}, fmt.Errorf("xai: stream interrupted")
	}
	out := Result{Content: sb.String()}
	for _, i := range order {
		out.ToolCalls = append(out.ToolCalls, *calls[i])
	}
	return out, nil
}
