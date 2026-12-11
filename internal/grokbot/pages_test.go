package grokbot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/fastygo/bot/internal/cabinet"
	"github.com/fastygo/bot/internal/xai"
)

const goodDoc = `{"version":2,"title":"Гриль на Новый год","slug":"grill","locale":"ru","seo":{},"blocks":[` +
	`{"id":"header","item":"header-simple","props":{"brand":"Мангал"}},` +
	`{"id":"hero","item":"hero-simple","variant":"mediaEnd","props":{"title":"Шашлык с доставкой","actionLabel":"Заказать","actionHref":"#order"}}]}`

// pagesCabinet fakes /api/v1/pages: 3 existing pages in creation order; createStatus overrides the POST answer.
func pagesCabinet(t *testing.T, createStatus int) (*cabinet.Client, *[]string) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sca_test" {
			w.WriteHeader(401)
			return
		}
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/pages":
			if createStatus != 0 {
				w.WriteHeader(createStatus)
				_, _ = w.Write([]byte(`{"error":"insufficient_scope","message":"token lacks pages:write"}`))
				return
			}
			var in struct {
				Name     string          `json:"name"`
				Document json.RawMessage `json:"document"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if cabinet.ValidatePageDocument(in.Document) != nil || in.Name == "" {
				t.Errorf("saved an invalid page: %s %s", in.Name, in.Document)
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":"pag_42","name":` + mustJSON(in.Name) + `,"document":` + string(in.Document) + `,"version":1}`))
		case "GET /api/v1/pages":
			all := []string{`{"id":"pag_1","name":"Первая","title":"A","blocks":2,"version":1}`,
				`{"id":"pag_2","name":"Вторая","title":"B","blocks":3,"version":2}`,
				`{"id":"pag_3","name":"Третья","title":"C","blocks":4,"version":1}`}
			off := 0
			if r.URL.Query().Get("offset") != "" {
				off = 1
			}
			_, _ = w.Write([]byte(`{"items":[` + strings.Join(all[off:], ",") + `],"total":3}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return &cabinet.Client{BaseURL: srv.URL, Token: "sca_test", HTTP: srv.Client()}, &seen
}

func lastEdit(api *fakeAPI) string {
	e := api.only("editMessageText")
	if len(e) == 0 {
		return ""
	}
	return e[len(e)-1].Params["text"].(string)
}

func TestPageDraftsValidatesAndSaves(t *testing.T) {
	cab, seen := pagesCabinet(t, 0)
	llm := echo("```json\n{\"name\":\"Новогодний гриль\",\"document\":" + goodDoc + "}\n```")
	b, api := newBot(llm)
	b.Cabinet = cab
	b.Handle(context.Background(), msg("private", 100, "/page лендинг доставки шашлыка на Новый год"))
	got := lastEdit(api)
	for _, want := range []string{"«Новогодний гриль»", "id: pag_42", "slug: grill", "блоков: 2", cab.BaseURL + "/constructor"} {
		if !strings.Contains(got, want) {
			t.Errorf("answer misses %q: %s", want, got)
		}
	}
	if !strings.Contains(strings.Join(*seen, "\n"), "POST /api/v1/pages") {
		t.Fatalf("page not saved: %v", *seen)
	}
	if len(llm.requests) != 1 || !strings.Contains(llm.requests[0].Messages[0].Content, "page-contract v2") {
		t.Fatal("the model was not asked for a v2 draft")
	}
}

func TestPageRejectsInvalidDraftWithoutSaving(t *testing.T) {
	cab, seen := pagesCabinet(t, 0)
	bad := strings.Replace(goodDoc, `"id":"hero"`, `"id":"header"`, 1)
	b, api := newBot(echo(`{"name":"x","document":` + bad + `}`))
	b.Cabinet = cab
	b.Handle(context.Background(), msg("private", 100, "/page что-нибудь"))
	if got := lastEdit(api); !strings.Contains(got, "не проходит проверку") || !strings.Contains(got, "повторяется") {
		t.Fatalf("answer = %q", got)
	}
	for _, s := range *seen {
		if strings.HasPrefix(s, "POST") {
			t.Fatal("an invalid document was saved")
		}
	}
	b, api = newBot(echo("не json"))
	b.Cabinet = cab
	b.Handle(context.Background(), msg("private", 100, "/page что-нибудь"))
	if got := lastEdit(api); !strings.Contains(got, "не проходит проверку") {
		t.Fatalf("non-JSON answer = %q", got)
	}
}

func TestPageShowsShortErrorOn4xx(t *testing.T) {
	cab, _ := pagesCabinet(t, 403)
	b, api := newBot(echo(`{"name":"x","document":` + goodDoc + `}`))
	b.Cabinet = cab
	b.Handle(context.Background(), msg("private", 100, "/page гриль"))
	if got := lastEdit(api); !strings.Contains(got, "pages:write") || strings.Contains(got, "sca_test") {
		t.Fatalf("403 answer = %q", got)
	}
}

func TestPageUsageAndNotConnected(t *testing.T) {
	b, api := newBot(echo(""))
	b.Handle(context.Background(), msg("private", 100, "/page гриль"))
	b.Handle(context.Background(), msg("private", 100, "/pages"))
	for _, s := range api.only("sendMessage") {
		if s.Params["text"] != NotConnected {
			t.Fatalf("answer = %q", s.Params["text"])
		}
	}
	cab, _ := pagesCabinet(t, 0)
	llm := echo("")
	b, api = newBot(llm)
	b.Cabinet = cab
	b.Handle(context.Background(), msg("private", 100, "/page"))
	if s := api.only("sendMessage"); !strings.Contains(s[len(s)-1].Params["text"].(string), "Опишите страницу") || len(llm.requests) != 0 {
		t.Fatal("/page without a description should explain usage and not call the model")
	}
}

func TestPagesListsNewestFirst(t *testing.T) {
	cab, seen := pagesCabinet(t, 0)
	b, api := newBot(echo(""))
	b.Cabinet = cab
	b.Handle(context.Background(), msg("private", 100, "/pages"))
	s := api.only("sendMessage")
	got := s[len(s)-1].Params["text"].(string)
	i3, i1 := strings.Index(got, "Третья"), strings.Index(got, "Первая")
	if i3 < 0 || i1 < 0 || i3 > i1 || !strings.Contains(got, "/constructor") {
		t.Fatalf("pages list = %q", got)
	}
	if !strings.Contains(strings.Join(*seen, "\n"), "limit=10") {
		t.Fatalf("calls = %v", *seen)
	}
}

func TestValidatePageDocument(t *testing.T) {
	if err := cabinet.ValidatePageDocument(json.RawMessage(goodDoc)); err != nil {
		t.Fatalf("good doc rejected: %v", err)
	}
	for name, doc := range map[string]string{
		"version 1":     strings.Replace(goodDoc, `"version":2`, `"version":1`, 1),
		"no slug":       strings.Replace(goodDoc, `"slug":"grill"`, `"slug":""`, 1),
		"cyrillic slug": strings.Replace(goodDoc, `"slug":"grill"`, `"slug":"гриль"`, 1),
		"no blocks":     `{"version":2,"title":"t","slug":"s","locale":"ru","blocks":[]}`,
		"bad id":        strings.Replace(goodDoc, `"id":"hero"`, `"id":"Hero 1"`, 1),
		"html":          strings.Replace(goodDoc, `Шашлык с доставкой`, `<b>Шашлык</b>`, 1),
		"script link":   strings.Replace(goodDoc, `"#order"`, `"javascript:alert(1)"`, 1),
		"extra key":     strings.Replace(goodDoc, `"seo":{}`, `"seo":{},"children":[]`, 1),
		"not json":      `{`,
	} {
		if err := cabinet.ValidatePageDocument(json.RawMessage(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	d, err := parseDraft("Вот: {\"document\":" + goodDoc + "} готово")
	if err != nil || len(d.Document) == 0 {
		t.Fatalf("parseDraft: %v", err)
	}
	_ = xai.Result{}
}

func TestParseDraftRepairsModelOutput(t *testing.T) {
	// grok-4.7 dropped the final brace and wrote "variant": null.
	answer := "```json\n{\"name\":\"n\",\"document\":" + strings.Replace(goodDoc, `"item":"header-simple",`, `"item":"header-simple","variant":null,`, 1) + "}\n```"
	answer = strings.TrimSuffix(strings.TrimSpace(answer), "```")
	answer = strings.TrimSpace(answer)
	answer = answer[:len(answer)-1] // drop the root's closing brace
	d, err := parseDraft(answer)
	if err != nil {
		t.Fatalf("parseDraft: %v", err)
	}
	if err := cabinet.ValidatePageDocument(d.Document); err != nil {
		t.Fatalf("validate: %v (%s)", err, d.Document)
	}
	if strings.Contains(string(d.Document), "null") {
		t.Fatalf("null variant kept: %s", d.Document)
	}
	if _, err := parseDraft(`{"name": "x", "docum`); err == nil {
		t.Fatal("a draft cut inside a string must not be repaired")
	}
	bare, err := parseDraft(goodDoc)
	if err != nil || cabinet.ValidatePageDocument(bare.Document) != nil {
		t.Fatalf("bare document: %v", err)
	}
}
