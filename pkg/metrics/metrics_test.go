package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRegistryPrometheus(t *testing.T) {
	var r Registry
	r.Inc("bot_sends_total", "channel", "telegram", "result", "ok")
	r.Inc("bot_sends_total", "channel", "telegram", "result", "ok")
	r.Inc("bot_sends_total", "channel", "sse", "result", "failed")
	r.Set("bot_queue_depth", 3)
	r.Observe("bot_send_latency_seconds", 250*time.Millisecond, "channel", "telegram")
	if r.Get("bot_sends_total", "channel", "telegram", "result", "ok") != 2 {
		t.Fatalf("counter = %d", r.Get("bot_sends_total", "channel", "telegram", "result", "ok"))
	}
	var b strings.Builder
	r.WritePrometheus(&b)
	got := b.String()
	for _, want := range []string{
		`bot_sends_total{channel="telegram",result="ok"} 2`,
		`bot_sends_total{channel="sse",result="failed"} 1`,
		`bot_queue_depth 3`,
		`bot_send_latency_seconds_count{channel="telegram"} 1`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in\n%s", want, got)
		}
	}
}

func TestHealthzReadyz(t *testing.T) {
	h := NewHealth()
	mux := http.NewServeMux()
	mux.Handle("GET /healthz", http.HandlerFunc(h.Healthz))
	mux.Handle("GET /readyz", http.HandlerFunc(h.Readyz))
	mux.Handle("GET /metrics", &Registry{})

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != 200 {
		t.Fatalf("healthz %d", rec.Code)
	}
	h.SetReady(false)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz %d", rec.Code)
	}
}
