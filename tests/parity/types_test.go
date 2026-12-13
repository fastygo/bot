package parity

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/go-telegram/bot/models"
)

// Field-level parity of pkg/botapi (what pkg/telegram, pkg/local and the messenger encode and decode) against
// github.com/go-telegram/bot/models. Starting from the root pairs below, every field reachable through plain structs
// is compared by JSON name and JSON kind; nested struct pairs are compared the same way. Differences are allowed only
// when contracts/botapi.yaml lists them under types (omitted upstream fields with a reason key, or pkg/botapi
// extensions with a reason), so a new upstream field shows up as a failing test and a reviewed diff.

type typePair struct{ ours, theirs reflect.Type }

func pairOf[O, T any]() typePair { return typePair{reflect.TypeFor[O](), reflect.TypeFor[T]()} }

// upstreamAPIResponse mirrors go-telegram/bot's unexported apiResponse (raw_request.go), what it reads from every
// answer.
type upstreamAPIResponse struct {
	OK          bool                       `json:"ok"`
	Result      any                        `json:"result,omitempty"`
	Description string                     `json:"description,omitempty"`
	ErrorCode   int                        `json:"error_code,omitempty"`
	Parameters  upstreamResponseParameters `json:"parameters,omitempty"`
}

type upstreamResponseParameters struct {
	RetryAfter      int `json:"retry_after,omitempty"`
	MigrateToChatID int `json:"migrate_to_chat_id,omitempty"`
}

var rootPairs = []typePair{
	pairOf[botapi.Update, models.Update](),
	pairOf[botapi.User, models.BotFullInfo](), // getMe
	pairOf[botapi.WebhookInfo, models.WebhookInfo](),
	pairOf[botapi.BotCommand, models.BotCommand](),
	pairOf[botapi.ReplyParameters, models.ReplyParameters](),
	pairOf[botapi.InlineKeyboardMarkup, models.InlineKeyboardMarkup](),
	pairOf[botapi.ReplyKeyboardMarkup, models.ReplyKeyboardMarkup](),
	pairOf[botapi.ReplyKeyboardRemove, models.ReplyKeyboardRemove](),
	pairOf[botapi.ForceReply, models.ForceReply](),
	pairOf[botapi.LinkPreviewOptions, models.LinkPreviewOptions](),
	pairOf[botapi.InlineQueryResultArticle, models.InlineQueryResultArticle](),
	pairOf[botapi.InputTextMessageContent, models.InputTextMessageContent](),
	pairOf[botapi.InlineQueryResultsButton, models.InlineQueryResultsButton](),
	pairOf[botapi.File, models.File](),
	pairOf[botapi.Response, upstreamAPIResponse](),
	pairOf[botapi.ResponseParameters, upstreamResponseParameters](),
}

func pairKey(p typePair) string {
	if p.ours.Name() == p.theirs.Name() {
		return p.ours.Name()
	}
	return p.ours.Name() + "/" + p.theirs.Name()
}

type fieldDiff struct {
	key, field, kind string // kind: missing | extra | mismatch
	detail           string
}

func compareStructs(p typePair, seen map[string]bool, diffs *[]fieldDiff) {
	key := pairKey(p)
	if seen[key] {
		return
	}
	seen[key] = true
	ours, theirs := jsonFields(p.ours), jsonFields(p.theirs)
	for name, g := range theirs {
		f, ok := ours[name]
		if !ok {
			*diffs = append(*diffs, fieldDiff{key, name, "missing", jsonKind(g.Type)})
			continue
		}
		ko, kt := jsonKind(f.Type), jsonKind(g.Type)
		if !kindsCompatible(ko, kt) {
			*diffs = append(*diffs, fieldDiff{key, name, "mismatch", ko + " vs upstream " + kt})
		}
		if eo, et := structElem(f.Type), structElem(g.Type); eo != nil && et != nil {
			compareStructs(typePair{eo, et}, seen, diffs)
		}
	}
	for name := range ours {
		if _, ok := theirs[name]; !ok {
			*diffs = append(*diffs, fieldDiff{key, name, "extra", ""})
		}
	}
}

func TestTypesMatchGoTelegramModels(t *testing.T) {
	c := loadContract(t)
	seen := map[string]bool{}
	var diffs []fieldDiff
	for _, p := range rootPairs {
		compareStructs(p, seen, &diffs)
	}
	sort.Slice(diffs, func(i, j int) bool {
		if diffs[i].key != diffs[j].key {
			return diffs[i].key < diffs[j].key
		}
		return diffs[i].field < diffs[j].field
	})
	used := map[string]map[string]bool{}
	mark := func(key, field string) {
		if used[key] == nil {
			used[key] = map[string]bool{}
		}
		used[key][field] = true
	}
	var todo []string
	for _, d := range diffs {
		ct := c.Types[d.key]
		switch d.kind {
		case "mismatch":
			t.Errorf("%s.%s: JSON kind %s", d.key, d.field, d.detail)
		case "missing":
			reason, ok := ct.Omitted[d.field]
			if !ok {
				todo = append(todo, fmt.Sprintf("types.%s.omitted.%s (%s)", d.key, d.field, d.detail))
				continue
			}
			if _, ok := c.OmissionReasons[reason]; !ok {
				t.Errorf("types.%s.omitted.%s: unknown omission reason %q", d.key, d.field, reason)
			}
			mark(d.key, d.field)
		case "extra":
			if _, ok := ct.Extensions[d.field]; !ok {
				t.Errorf("botapi.%s has %q, which go-telegram/bot does not: rename it to the upstream name, or list it under types.%s.extensions with a reason", d.key, d.field, d.key)
				continue
			}
			mark(d.key, d.field)
		}
	}
	if len(todo) > 0 {
		t.Errorf("go-telegram/bot has fields pkg/botapi does not model. Add them to pkg/botapi, or list each under contracts/botapi.yaml types with an omission reason:\n  %s", strings.Join(todo, "\n  "))
	}
	// Stale entries: the allowlist names only real, current differences.
	for key, ct := range c.Types {
		if !seen[key] {
			t.Errorf("contracts/botapi.yaml types.%s: no such type pair is compared", key)
			continue
		}
		for f := range ct.Omitted {
			if !used[key][f] {
				t.Errorf("contracts/botapi.yaml types.%s.omitted.%s is stale (pkg/botapi has it now, or upstream dropped it)", key, f)
			}
		}
		for f := range ct.Extensions {
			if !used[key][f] {
				t.Errorf("contracts/botapi.yaml types.%s.extensions.%s is stale", key, f)
			}
		}
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	t.Logf("compared %d type pairs: %s", len(keys), strings.Join(keys, ", "))
}
