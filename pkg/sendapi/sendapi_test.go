package sendapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/delivery"
	"github.com/fastygo/bot/pkg/httpsig"
)

type recSender struct {
	user string
	msg  delivery.Message
	n    int
}

func (r *recSender) Deliver(_ *http.Request, userID string, msg delivery.Message) error {
	r.n++
	r.user = userID
	r.msg = msg
	return nil
}

func TestSendHMACAndIdempotency(t *testing.T) {
	secret := []byte("inbound-secret")
	snd := &recSender{}
	idem := NewMemoryIdempotency(time.Hour)
	h := Handler(Config{HMACSecret: secret, Sender: snd, Idem: idem})
	body := []byte(`{"user_id":"u1","text":"hello"}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/send", bytes.NewReader(body))
	if err := httpsig.SetHeaders(req.Header, secret, time.Now(), body); err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Idempotency-Key", "k1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || snd.n != 1 || snd.user != "u1" {
		t.Fatalf("status %d n=%d user=%s body=%s", rec.Code, snd.n, snd.user, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/v1/send", bytes.NewReader(body))
	_ = httpsig.SetHeaders(req.Header, secret, time.Now(), body)
	req.Header.Set("Idempotency-Key", "k1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || snd.n != 1 {
		t.Fatalf("idempotent replay n=%d status=%d", snd.n, rec.Code)
	}
}

func TestSendBearerAndUnauthorized(t *testing.T) {
	snd := &recSender{}
	h := Handler(Config{BearerToken: "tok", Sender: snd})
	req := httptest.NewRequest(http.MethodPost, "/v1/send", bytes.NewReader([]byte(`{"user_id":"u","text":"x"}`)))
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/v1/send", bytes.NewReader([]byte(`{"user_id":"u","text":"x"}`)))
	req.Header.Set("Authorization", "Bearer no")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", rec.Code)
	}
}
