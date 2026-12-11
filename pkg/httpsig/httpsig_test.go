package httpsig

import (
	"net/http"
	"testing"
	"time"
)

func TestSignVerify(t *testing.T) {
	secret := []byte("s3cret")
	now := time.Unix(1_700_000_000, 0)
	body := []byte(`{"ok":true}`)
	sig, err := Sign(secret, now, body)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(secret, "1700000000", sig, body, now, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := Verify(secret, "1700000000", sig, []byte("tamper"), now, time.Minute); err == nil {
		t.Fatal("expected bad signature")
	}
	if err := Verify(secret, "100", sig, body, now, time.Minute); err == nil {
		t.Fatal("expected replay")
	}
	if err := Verify(nil, "1", "ab", body, now, time.Minute); err == nil {
		t.Fatal("expected no secret")
	}
}

func TestSetAndVerifyRequest(t *testing.T) {
	secret := []byte("k")
	now := time.Unix(50, 0)
	body := []byte("abc")
	req, _ := http.NewRequest(http.MethodPost, "http://x/", nil)
	if err := SetHeaders(req.Header, secret, now, body); err != nil {
		t.Fatal(err)
	}
	if err := VerifyRequest(req, secret, body, now, time.Minute); err != nil {
		t.Fatal(err)
	}
}
