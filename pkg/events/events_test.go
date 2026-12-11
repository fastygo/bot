package events

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/clock"
	"github.com/fastygo/bot/pkg/httpsig"
)

func TestDispatcherSignsAndRetries(t *testing.T) {
	var hits atomic.Int32
	secret := []byte("hook-secret")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		n := hits.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if err := httpsig.VerifyRequest(r, secret, body, time.Now(), time.Minute); err != nil {
			t.Errorf("signature: %v", err)
			http.Error(w, "sig", 400)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	d := NewDispatcher(WebhookConfig{URL: srv.URL, Secret: secret, Retries: 3}, clock.Real(), nil)
	d.Emit(context.Background(), Event{Type: TypeMessageReceived, ChatID: 1})
	if hits.Load() != 2 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

func TestDispatcherNoURL(t *testing.T) {
	d := NewDispatcher(WebhookConfig{}, clock.Real(), nil)
	d.Emit(context.Background(), Event{Type: "x"})
}
