package contract

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"

	"github.com/fastygo/bot/contracts"
	"github.com/fastygo/bot/tests/testapp"
)

type spec struct {
	Paths map[string]map[string]json.RawMessage `json:"paths"`
	doc   any
}

func loadSpec(t *testing.T) spec {
	t.Helper()
	raw, err := contracts.Files.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var y any
	if err := yaml.Unmarshal(raw, &y); err != nil {
		t.Fatalf("openapi.yaml: %v", err)
	}
	j, err := json.Marshal(y)
	if err != nil {
		t.Fatalf("openapi.yaml is not JSON-compatible: %v", err)
	}
	var s spec
	if err := json.Unmarshal(j, &s); err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(j))
	if err != nil {
		t.Fatal(err)
	}
	s.doc = doc
	return s
}

var methods = map[string]bool{"get": true, "post": true, "put": true, "patch": true, "delete": true}

func operations(s spec) map[string][2]string {
	ops := map[string][2]string{}
	for path, item := range s.Paths {
		for m, raw := range item {
			if !methods[m] {
				continue
			}
			var op struct {
				OperationID string `json:"operationId"`
			}
			_ = json.Unmarshal(raw, &op)
			ops[op.OperationID] = [2]string{strings.ToUpper(m), path}
		}
	}
	return ops
}

func fill(path string) string {
	r := strings.NewReplacer("{chat}", "1", "{message}", "1", "{user}", "1", "{bot}", "nobody_bot", "{name}", "nobody",
		"{query}", "q", "{token}", "1:x", "{method}", "getMe")
	return r.Replace(path)
}

// TestEveryDocumentedOperationIsServed: no documented route falls through to "no such route".
func TestEveryDocumentedOperationIsServed(t *testing.T) {
	a := testapp.New(t)
	s := loadSpec(t)
	for id, op := range operations(s) {
		status, body := a.Do(t, op[0], fill(op[1]), "", nil)
		if status == http.StatusMethodNotAllowed || (status == 404 && strings.Contains(string(body), "no such route")) {
			t.Errorf("%s (%s %s) is not served: %d %s", id, op[0], op[1], status, body)
		}
	}
}

type fixture struct {
	Name        string `json:"name"`
	OperationID string `json:"operationId"`
	Request     struct {
		Method string          `json:"method"`
		Path   string          `json:"path"`
		Auth   string          `json:"auth"`
		Body   json.RawMessage `json:"body"`
	} `json:"request"`
	Expect struct {
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body"`
	} `json:"expect"`
}

// TestFixtures runs contracts/fixtures/*.json in order against one app: status, a body subset, and the documented
// response schema.
func TestFixtures(t *testing.T) {
	a := testapp.New(t)
	s := loadSpec(t)
	ops := operations(s)
	c := jsonschema.NewCompiler()
	if err := c.AddResource("openapi.json", s.doc); err != nil {
		t.Fatal(err)
	}
	names, _ := fs.Glob(contracts.Files, "fixtures/*.json")
	sort.Strings(names)
	if len(names) == 0 {
		t.Fatal("no fixtures")
	}
	for _, n := range names {
		raw, _ := contracts.Files.ReadFile(n)
		var f fixture
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		op, ok := ops[f.OperationID]
		if !ok {
			t.Errorf("%s: operationId %q is not in openapi.yaml", n, f.OperationID)
			continue
		}
		if op[0] != f.Request.Method {
			t.Errorf("%s: method %s, openapi says %s", n, f.Request.Method, op[0])
		}
		auth := ""
		if f.Request.Auth == "host" {
			auth = a.Host
		}
		var body any
		if len(f.Request.Body) > 0 {
			body = string(f.Request.Body)
		}
		status, got := a.Do(t, f.Request.Method, f.Request.Path, auth, body)
		if status != f.Expect.Status {
			t.Errorf("%s (%s): status %d, want %d: %s", n, f.Name, status, f.Expect.Status, got)
			continue
		}
		var gotJSON any
		if err := json.Unmarshal(got, &gotJSON); err != nil {
			t.Errorf("%s: not JSON: %s", n, got)
			continue
		}
		if len(f.Expect.Body) > 0 {
			var want any
			_ = json.Unmarshal(f.Expect.Body, &want)
			if !subset(want, gotJSON) {
				t.Errorf("%s (%s): body %s does not contain %s", n, f.Name, got, f.Expect.Body)
			}
		}
		loc := "openapi.json#/paths/" + strings.ReplaceAll(strings.ReplaceAll(op[1], "~", "~0"), "/", "~1") + "/" +
			strings.ToLower(op[0]) + "/responses/" + itoa(status) + "/content/application~1json/schema"
		sch, err := c.Compile(loc)
		if err != nil {
			// A $ref'd response: resolve components/responses by name.
			var item map[string]json.RawMessage
			_ = json.Unmarshal(s.Paths[op[1]][strings.ToLower(op[0])], &item)
			var resp map[string]struct {
				Ref string `json:"$ref"`
			}
			_ = json.Unmarshal(item["responses"], &resp)
			ref := resp[itoa(status)].Ref
			if ref == "" {
				t.Errorf("%s: status %d is not documented for %s", n, status, f.OperationID)
				continue
			}
			sch, err = c.Compile("openapi.json" + ref + "/content/application~1json/schema")
			if err != nil {
				t.Errorf("%s: %v", n, err)
				continue
			}
		}
		if err := sch.Validate(gotJSON); err != nil {
			t.Errorf("%s (%s): the answer does not match openapi.yaml: %v\n%s", n, f.Name, err, got)
		}
		if strings.Contains(n, "list-bots") && strings.Contains(string(got), `"token"`) {
			t.Errorf("%s: a token in the bot list", n)
		}
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// subset reports whether every field of want is in got (arrays: element-wise prefix).
func subset(want, got any) bool {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return false
		}
		for k, v := range w {
			if !subset(v, g[k]) {
				return false
			}
		}
		return true
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) < len(w) || (len(w) == 0 && len(g) != 0) {
			return false
		}
		for i := range w {
			if !subset(w[i], g[i]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(want, got)
}
