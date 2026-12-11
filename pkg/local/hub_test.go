package local

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/identity"
)

const testToken = "100000:local-test-secret"

func newTestHub(t *testing.T) *Hub {
	t.Helper()
	auth, err := identity.NewAuthenticator([]byte("test-hmac-secret-key-32b!!!!"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHub(WithAuthenticator(auth), WithBot(BotInfo{
		Token:     testToken,
		Username:  "testbot",
		FirstName: "TestBot",
	}))
	return h
}

func TestGetMeAndSendMessage(t *testing.T) {
	h := newTestHub(t)
	resp := h.Call(context.Background(), testToken, "getMe", nil)
	if !resp.OK {
		t.Fatalf("%+v", resp)
	}
	var me botapi.User
	if err := resp.Decode(&me); err != nil || !me.IsBot || me.Username != "testbot" {
		t.Fatalf("%v %+v", err, me)
	}

	ident, err := h.RegisterUser("Ada", "", "ada")
	if err != nil {
		t.Fatal(err)
	}
	if !identity.IsLocalID(ident.ChatID) {
		t.Fatalf("chat id %d not in local range", ident.ChatID)
	}

	raw, _ := json.Marshal(&botapi.SendMessage{ChatID: botapi.NewChatID(ident.ChatID), Text: "hello"})
	resp = h.Call(context.Background(), testToken, "sendMessage", raw)
	if !resp.OK {
		t.Fatalf("%+v", resp)
	}
	var msg botapi.Message
	if err := resp.Decode(&msg); err != nil || msg.Text != "hello" || msg.Date == 0 {
		t.Fatalf("%v %+v", err, msg)
	}
}

func TestGetUpdatesOffsetAndLongPoll(t *testing.T) {
	h := newTestHub(t)
	ident, _ := h.RegisterUser("Ada", "", "")
	src := &Source{Hub: h, Token: testToken, Timeout: 1, Limit: 10}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() {
		time.Sleep(50 * time.Millisecond)
		_, _ = h.UserMessage(testToken, ident, "hi")
	}()
	updates, err := src.Updates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 || updates[0].Message == nil || updates[0].Message.Text != "hi" {
		t.Fatalf("%+v", updates)
	}
	// confirmed by offset; next poll should be empty (timeout)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel2()
	updates, err = src.Updates(ctx2)
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 0 {
		t.Fatalf("expected empty after offset, got %+v", updates)
	}
}

func TestWebhookDeliversSecret(t *testing.T) {
	h := newTestHub(t)
	var gotReq *http.Request
	var gotBody []byte
	h.webhookDo = func(req *http.Request) (*http.Response, error) {
		gotReq = req
		gotBody, _ = io.ReadAll(req.Body)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Header: make(http.Header)}, nil
	}
	raw, _ := json.Marshal(&botapi.SetWebhook{URL: "https://example.test/hook", SecretToken: "tok-secret"})
	resp := h.Call(context.Background(), testToken, "setWebhook", raw)
	if !resp.OK {
		t.Fatalf("%+v", resp)
	}
	ident, _ := h.RegisterUser("Ada", "", "")
	_, err := h.UserMessage(testToken, ident, "via webhook")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for gotReq == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if gotReq == nil {
		t.Fatal("webhook not called")
	}
	if gotReq.Header.Get("X-Telegram-Bot-Api-Secret-Token") != "tok-secret" {
		t.Fatalf("secret header %q", gotReq.Header.Get("X-Telegram-Bot-Api-Secret-Token"))
	}
	var u botapi.Update
	if err := json.Unmarshal(gotBody, &u); err != nil || u.Message == nil || u.Message.Text != "via webhook" {
		t.Fatalf("%v %s", err, gotBody)
	}

	conflict := h.Call(context.Background(), testToken, "getUpdates", []byte(`{"timeout":0}`))
	if conflict.OK || conflict.ErrorCode != 409 {
		t.Fatalf("expected 409, got %+v", conflict)
	}
}

func TestUnauthorizedToken(t *testing.T) {
	h := newTestHub(t)
	resp := h.Call(context.Background(), "1:nope", "getMe", nil)
	if resp.OK || resp.ErrorCode != 401 {
		t.Fatalf("%+v", resp)
	}
}

func TestBotAPIHTTP(t *testing.T) {
	h := newTestHub(t)
	srv := httptest.NewServer(h.BotAPI())
	defer srv.Close()
	res, err := http.Post(srv.URL+"/bot"+testToken+"/getMe", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var env botapi.Response
	if err := json.NewDecoder(res.Body).Decode(&env); err != nil || !env.OK {
		t.Fatalf("%v %+v", err, env)
	}
}

func TestChatSSERequiresAuth(t *testing.T) {
	h := newTestHub(t)
	api := &ChatAPI{Hub: h, Token: testToken, AllowSignUp: true}
	mux := http.NewServeMux()
	mux.Handle("/chat/", api)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/chat/stream?user=attacker")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d, must not trust ?user=", res.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/chat/session", strings.NewReader(`{"first_name":"Ada"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	res.Body.Close()
	tok, _ := body["token"].(string)
	if tok == "" {
		t.Fatalf("session %v", body)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	sreq, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/chat/stream", nil)
	sreq.Header.Set("Authorization", "Bearer "+tok)
	sres, err := http.DefaultClient.Do(sreq)
	if err != nil {
		t.Fatal(err)
	}
	defer sres.Body.Close()
	if sres.StatusCode != 200 {
		t.Fatalf("stream %d", sres.StatusCode)
	}
	if ct := sres.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("content-type %s", ct)
	}

	chatID := int64(body["user"].(map[string]any)["id"].(float64))
	raw, _ := json.Marshal(&botapi.SendMessage{ChatID: botapi.NewChatID(chatID), Text: "from bot"})
	sent := h.Call(context.Background(), testToken, "sendMessage", raw)
	if !sent.OK {
		t.Fatalf("send %+v", sent)
	}

	buf := make([]byte, 4096)
	n, _ := sres.Body.Read(buf)
	chunk := string(buf[:n])
	if !strings.Contains(chunk, "event: message") || !strings.Contains(chunk, "from bot") {
		t.Fatalf("sse %q", chunk)
	}
}

func TestUnknownMethod404(t *testing.T) {
	h := newTestHub(t)
	resp := h.Call(context.Background(), testToken, "sendInvoice", []byte(`{}`))
	if resp.OK || resp.ErrorCode != 404 {
		t.Fatalf("%+v", resp)
	}
}

func TestMultipartUploadGetFileDownload(t *testing.T) {
	h := newTestHub(t)
	ident, err := h.RegisterUser("Ada", "", "ada")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h.BotAPI())
	t.Cleanup(srv.Close)

	payload := []byte("hello-upload")
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("chat_id", strconv.FormatInt(ident.ChatID, 10))
	_ = w.WriteField("caption", "cap")
	part, err := w.CreateFormFile("photo", "hello.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/bot"+testToken+"/sendPhoto", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var env botapi.Response
	if err := json.Unmarshal(raw, &env); err != nil || !env.OK {
		t.Fatalf("sendPhoto %s %v", raw, err)
	}
	var msg botapi.Message
	if err := env.Decode(&msg); err != nil || len(msg.Photo) == 0 {
		t.Fatalf("decode %v %+v", err, msg)
	}
	fileID := msg.Photo[0].FileID
	if fileID == "" {
		t.Fatal("empty file_id")
	}

	gf := h.Call(context.Background(), testToken, "getFile", mustJSON(botapi.GetFile{FileID: fileID}))
	if !gf.OK {
		t.Fatalf("getFile %+v", gf)
	}
	var file botapi.File
	if err := gf.Decode(&file); err != nil || file.FilePath == "" {
		t.Fatalf("file %+v %v", file, err)
	}

	dres, err := http.Get(srv.URL + "/file/bot" + testToken + "/" + file.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	defer dres.Body.Close()
	got, _ := io.ReadAll(dres.Body)
	if dres.StatusCode != 200 || string(got) != "hello-upload" {
		t.Fatalf("download %d %q", dres.StatusCode, got)
	}

	jsonPhoto := h.Call(context.Background(), testToken, "sendPhoto", mustJSON(botapi.SendPhoto{
		ChatID: botapi.NewChatID(ident.ChatID),
		Photo:  botapi.FileID(fileID),
	}))
	if !jsonPhoto.OK {
		t.Fatalf("file_id send %+v", jsonPhoto)
	}
}

func TestAttachUploadAndAudioVoiceAnimation(t *testing.T) {
	h := newTestHub(t)
	ident, _ := h.RegisterUser("Ada", "", "")
	files := map[string]botapi.InputFile{
		"clip": botapi.FileBytes("clip.mp3", []byte("AUDIO")),
	}
	params, _ := json.Marshal(map[string]any{
		"chat_id": ident.ChatID,
		"audio":   "attach://clip",
	})
	resp := h.CallWithFiles(context.Background(), testToken, "sendAudio", params, files)
	if !resp.OK {
		t.Fatalf("sendAudio %+v", resp)
	}
	var msg botapi.Message
	if err := resp.Decode(&msg); err != nil || msg.Audio == nil || msg.Audio.FileID == "" {
		t.Fatalf("%v %+v", err, msg)
	}

	voice := h.CallWithFiles(context.Background(), testToken, "sendVoice", mustJSON(map[string]any{"chat_id": ident.ChatID}), map[string]botapi.InputFile{
		"voice": botapi.FileBytes("v.ogg", []byte("VOX")),
	})
	if !voice.OK {
		t.Fatalf("sendVoice %+v", voice)
	}
	anim := h.CallWithFiles(context.Background(), testToken, "sendAnimation", mustJSON(map[string]any{"chat_id": ident.ChatID}), map[string]botapi.InputFile{
		"animation": botapi.FileBytes("a.gif", []byte("GIF")),
	})
	if !anim.OK {
		t.Fatalf("sendAnimation %+v", anim)
	}

	_, sender := h.Transport(testToken)
	raw, err := sender.Do(context.Background(), &botapi.SendDocument{
		ChatID:   botapi.NewChatID(ident.ChatID),
		Document: botapi.FileBytes("n.txt", []byte("DOC")),
	})
	if err != nil {
		t.Fatal(err)
	}
	var doc botapi.Message
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Document == nil || doc.Document.FileID == "" {
		t.Fatalf("in-process upload %v %+v", err, doc)
	}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
