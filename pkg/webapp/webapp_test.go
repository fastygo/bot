package webapp

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

const testToken = "123456:TEST-TOKEN-VALUE-XXXX"

func TestValidateInitDataComputedVector(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	user, _ := json.Marshal(User{ID: 42, FirstName: "Ada", Username: "ada"})
	raw := SignInitData(testToken, map[string]string{
		"auth_date": strconv.FormatInt(now.Unix(), 10),
		"query_id":  "AAE",
		"user":      string(user),
	})
	got, err := ValidateInitData(raw, testToken, now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got.User == nil || got.User.ID != 42 || got.User.Username != "ada" || got.QueryID != "AAE" {
		t.Fatalf("%+v", got)
	}
	if _, err := ValidateInitData(raw, "654321:other-token-value-yyyy", now, time.Hour); err == nil {
		t.Fatal("expected invalid mac")
	}
	if _, err := ValidateInitData(raw, testToken, now.Add(48*time.Hour), time.Hour); err == nil {
		t.Fatal("expected expired")
	}
}

func TestValidateInitDataTamper(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	raw := SignInitData(testToken, map[string]string{
		"auth_date": strconv.FormatInt(now.Unix(), 10),
		"query_id":  "q",
	})
	tampered := raw + "x"
	if _, err := ValidateInitData(tampered, testToken, now, time.Hour); err == nil {
		t.Fatal("expected invalid")
	}
	if _, err := ValidateInitData("", testToken, now, time.Hour); err == nil {
		t.Fatal("expected unsigned or malformed")
	}
	if _, err := ValidateInitData("auth_date=1", "", now, time.Hour); err == nil {
		t.Fatal("empty token")
	}
}

func TestValidateInitDataSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	pairs := map[string]string{
		"auth_date": strconv.FormatInt(now.Unix(), 10),
		"query_id":  "ed",
	}
	msg := "99:WebAppData\n" + checkString(pairs)
	sig := ed25519.Sign(priv, []byte(msg))
	pairs["signature"] = base64.RawURLEncoding.EncodeToString(sig)
	vals := SignInitData("unused", pairs) // adds hash; signature already set
	// Rebuild query with signature from pairs (SignInitData copied hash only).
	_ = vals
	raw := ""
	{
		from := map[string]string{}
		for k, v := range pairs {
			from[k] = v
		}
		raw = SignInitData("unused", from)
	}
	got, err := ValidateInitDataSignature(raw, 99, pub, now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got.QueryID != "ed" {
		t.Fatalf("%+v", got)
	}
	if _, err := ValidateInitDataSignature(raw, 100, pub, now, time.Hour); err == nil {
		t.Fatal("wrong bot id")
	}
}

func TestLoginWidgetComputedVector(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	vals := SignLoginWidget(testToken, map[string]string{
		"id":         "7",
		"first_name": "Ada",
		"username":   "ada",
		"auth_date":  strconv.FormatInt(now.Unix(), 10),
	})
	got, err := ValidateLoginWidget(vals, testToken, now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 7 || got.Username != "ada" {
		t.Fatalf("%+v", got)
	}
	vals.Set("username", "eve")
	if _, err := ValidateLoginWidget(vals, testToken, now, time.Hour); err == nil {
		t.Fatal("tamper")
	}
}

func TestMiddlewarePutsUser(t *testing.T) {
	now := time.Unix(time.Now().Unix(), 0)
	user, _ := json.Marshal(User{ID: 9, FirstName: "G"})
	raw := SignInitData(testToken, map[string]string{
		"auth_date": strconv.FormatInt(now.Unix(), 10),
		"user":      string(user),
	})
	var saw int64
	h := Middleware(MiddlewareConfig{Token: testToken, MaxAge: time.Hour}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFromContext(r.Context())
		if !ok || u.ID != 9 {
			t.Errorf("user %+v ok=%v", u, ok)
		}
		saw = u.ID
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Telegram-Init-Data", raw)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || saw != 9 {
		t.Fatalf("status %d saw %d", rec.Code, saw)
	}
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing initData: %d", rec.Code)
	}
}
