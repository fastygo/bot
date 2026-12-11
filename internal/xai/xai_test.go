package xai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamAccumulatesTextAndToolCalls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k-secret" {
			t.Errorf("missing auth")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range []string{
			`{"choices":[{"delta":{"content":"При"}}]}`,
			`{"choices":[{"delta":{"content":"вет"}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"list_","arguments":"{\"op"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"cards","arguments":"en\":true}"}}]}}]}`,
		} {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", c)
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Key: "k-secret"}
	var last string
	res, err := c.Stream(context.Background(), Request{Model: "grok-4.7"}, func(s string) { last = s })
	if err != nil {
		t.Fatal(err)
	}
	if res.Content != "Привет" || last != "Привет" {
		t.Fatalf("content %q last %q", res.Content, last)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Function.Name != "list_cards" || res.ToolCalls[0].Function.Arguments != `{"open":true}` {
		t.Fatalf("tool calls %+v", res.ToolCalls)
	}
}

func TestErrorsNeverContainTheKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad key k-secret", http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, err := (&Client{BaseURL: srv.URL, Key: "k-secret"}).Complete(context.Background(), Request{})
	if err == nil || strings.Contains(err.Error(), "k-secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveSecret(t *testing.T) {
	t.Setenv("X_TEST_KEY", "v")
	if v, err := ResolveSecret("env:X_TEST_KEY"); err != nil || v != "v" {
		t.Fatal(v, err)
	}
	if _, err := ResolveSecret("env:X_TEST_MISSING"); err != ErrNoKey {
		t.Fatal(err)
	}
	if _, err := ResolveSecret("vault:XAI_API_KEY"); err == nil {
		t.Fatal("vault refs are not supported yet")
	}
}
