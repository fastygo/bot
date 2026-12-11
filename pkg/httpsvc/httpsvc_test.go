package httpsvc

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fastygo/bot/pkg/delivery"
	"github.com/fastygo/bot/pkg/metrics"
	"github.com/fastygo/bot/pkg/sendapi"
)

type stubSender struct{ n int }

func (s *stubSender) Deliver(_ *http.Request, _ string, _ delivery.Message) error {
	s.n++
	return nil
}

func TestHealthAndMetrics(t *testing.T) {
	var reg metrics.Registry
	reg.Inc("bot_sends_total", "channel", "telegram", "result", "ok")
	h := New(Options{Metrics: &reg, Expvar: true})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != 200 {
		t.Fatalf("healthz %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != 200 || rec.Body.Len() == 0 {
		t.Fatalf("metrics %d %s", rec.Code, rec.Body.String())
	}
}

func TestInboundSend(t *testing.T) {
	snd := &stubSender{}
	h := New(Options{Send: sendapi.Config{BearerToken: "tok", Sender: snd}})
	req := httptest.NewRequest(http.MethodPost, "/v1/send", bytes.NewReader([]byte(`{"user_id":"u","text":"hi"}`)))
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || snd.n != 1 {
		t.Fatalf("status %d n=%d body=%s", rec.Code, snd.n, rec.Body.String())
	}
}
