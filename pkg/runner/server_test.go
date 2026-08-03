package runner

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fastygo/bot/pkg/envelope"
)

func TestServer_PushHead(t *testing.T) {
	store := NewMemoryStore()
	srv := NewServer("bot-token", store)
	env := envelope.Envelope{
		ID:         "e1",
		Kind:       envelope.KindLogic,
		Seq:        1,
		Ciphertext: envelope.EncodePlainForTest([]byte("{}")),
	}
	body, _ := json.Marshal(env)
	req := httptest.NewRequest(http.MethodPost, "/v1/push", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer bot-token")
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("push status %d", rr.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/head", nil)
	req.Header.Set("Authorization", "Bearer bot-token")
	rr = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("head status %d", rr.Code)
	}
}
