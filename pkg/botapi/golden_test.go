package botapi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDateIsUnixInt64(t *testing.T) {
	raw := []byte(`{"message_id":1,"date":1700000000,"chat":{"id":1,"type":"private"}}`)
	var msg Message
	if err := json.Unmarshal(raw, &msg); err != nil {
		t.Fatalf("unmarshal telegram date: %v", err)
	}
	if msg.Date != 1700000000 {
		t.Fatalf("Date = %d, want 1700000000 (unix)", msg.Date)
	}
	out, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte(`"date":"`)) {
		t.Fatalf("date marshaled as string: %s", out)
	}
	if !bytes.Contains(out, []byte(`"date":1700000000`)) {
		t.Fatalf("date missing as unix number: %s", out)
	}
}

func TestGoldenUpdatesRoundTrip(t *testing.T) {
	files, err := filepath.Glob("testdata/update_*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no testdata/update_*.json samples")
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			original, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var u Update
			if err := json.Unmarshal(original, &u); err != nil {
				t.Fatalf("unmarshal sample: %v", err)
			}
			if u.UpdateID == 0 {
				t.Fatal("update_id missing")
			}
			assertUnixDates(t, u)

			encoded, err := json.Marshal(u)
			if err != nil {
				t.Fatal(err)
			}
			var again Update
			if err := json.Unmarshal(encoded, &again); err != nil {
				t.Fatalf("re-unmarshal: %v\njson=%s", err, encoded)
			}
			if !reflect.DeepEqual(u, again) {
				t.Fatalf("meaning changed after round-trip\n first=%#v\n second=%#v\n json=%s", u, again, encoded)
			}

			var origMap, encMap any
			if err := json.Unmarshal(original, &origMap); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(encoded, &encMap); err != nil {
				t.Fatal(err)
			}
			if err := jsonMeaningSubset(encMap, origMap); err != nil {
				t.Fatalf("encoded JSON is not a meaning-preserving subset of the sample: %v\nencoded=%s", err, encoded)
			}
		})
	}
}

func assertUnixDates(t *testing.T, u Update) {
	t.Helper()
	assertUnixMessage(t, "message", u.Message)
	assertUnixMessage(t, "edited_message", u.EditedMessage)
	assertUnixMessage(t, "channel_post", u.ChannelPost)
	if u.CallbackQuery != nil {
		assertUnixMessage(t, "callback_query.message", u.CallbackQuery.Message)
	}
	if u.MyChatMember != nil && u.MyChatMember.Date < 1_000_000_000 {
		t.Fatalf("my_chat_member.date %d is not Unix seconds", u.MyChatMember.Date)
	}
}

func assertUnixMessage(t *testing.T, name string, msg *Message) {
	t.Helper()
	if msg == nil {
		return
	}
	if msg.Date != 0 && msg.Date < 1_000_000_000 {
		t.Fatalf("%s.date %d looks like it is not Unix seconds", name, msg.Date)
	}
	if msg.Date > 10_000_000_000 {
		t.Fatalf("%s.date %d looks like milliseconds", name, msg.Date)
	}
	if msg.ReplyToMessage != nil {
		assertUnixMessage(t, name+".reply_to_message", msg.ReplyToMessage)
	}
}

// jsonMeaningSubset reports whether got is a subset of want: every value in
// got exists in want with equal meaning (object keys, array items, numbers).
func jsonMeaningSubset(got, want any) error {
	switch g := got.(type) {
	case map[string]any:
		w, ok := want.(map[string]any)
		if !ok {
			return fmtError("type", got, want)
		}
		for k, gv := range g {
			wv, ok := w[k]
			if !ok {
				return fmtError("missing key "+k, got, want)
			}
			if err := jsonMeaningSubset(gv, wv); err != nil {
				return err
			}
		}
		return nil
	case []any:
		w, ok := want.([]any)
		if !ok {
			return fmtError("array type", got, want)
		}
		if len(g) != len(w) {
			return fmtError("array length", got, want)
		}
		for i := range g {
			if err := jsonMeaningSubset(g[i], w[i]); err != nil {
				return err
			}
		}
		return nil
	default:
		if !jsonScalarEqual(got, want) {
			return fmtError("scalar", got, want)
		}
		return nil
	}
}

func jsonScalarEqual(a, b any) bool {
	// encoding/json uses float64 for all numbers.
	af, aOK := a.(float64)
	bf, bOK := b.(float64)
	if aOK && bOK {
		return af == bf
	}
	return reflect.DeepEqual(a, b)
}

func fmtError(kind string, got, want any) error {
	gb, _ := json.Marshal(got)
	wb, _ := json.Marshal(want)
	return &subsetError{kind: kind, got: string(gb), want: string(wb)}
}

type subsetError struct{ kind, got, want string }

func (e *subsetError) Error() string {
	return e.kind + ": got " + e.got + " want " + e.want
}

func TestTelegramDateDoesNotUseTimeTime(t *testing.T) {
	// Regression: time.Time unmarshals RFC3339, not Bot API unix numbers.
	var msg Message
	if err := json.Unmarshal([]byte(`{"message_id":1,"date":1700000000,"chat":{"id":1,"type":"private"},"text":"hi"}`), &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Text != "hi" || msg.Date != 1_700_000_000 {
		t.Fatalf("got %+v", msg)
	}
	out, _ := json.Marshal(msg)
	if strings.Contains(string(out), "T") && strings.Contains(string(out), "date") {
		// RFC3339 would include T; unix number must not.
		if bytes.Contains(out, []byte(`"date":"`)) {
			t.Fatalf("date encoded as time string: %s", out)
		}
	}
}
