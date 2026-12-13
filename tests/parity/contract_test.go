package parity

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/fastygo/bot/contracts"
	"github.com/fastygo/bot/internal/messenger"
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/local"
	tgbot "github.com/go-telegram/bot"
)

// contract is contracts/botapi.yaml.
type contract struct {
	BotAPI string `yaml:"bot_api"`
	// Upstream is the go-telegram/bot module and version the contract was last reviewed against.
	Upstream string                    `yaml:"upstream"`
	Methods  map[string]contractMethod `yaml:"methods"`
	// LocalExtensions are served by pkg/local only.
	LocalExtensions    []string                `yaml:"local_extensions"`
	UnsupportedMethods []string                `yaml:"unsupported_methods"`
	UpdateTypes        []string                `yaml:"update_types"`
	Errors             map[int]string          `yaml:"errors"`
	OmissionReasons    map[string]string       `yaml:"omission_reasons"`
	Types              map[string]contractType `yaml:"types"`
}

type contractMethod struct {
	On     []string               `yaml:"on"`
	Params map[string]paramStatus `yaml:"params"`
}

// contractType lists the deliberate differences between a pkg/botapi type and its go-telegram/bot model.
type contractType struct {
	// Omitted are upstream fields pkg/botapi does not model: field -> omission_reasons key.
	Omitted map[string]string `yaml:"omitted"`
	// Extensions are pkg/botapi fields the upstream model does not have: field -> reason.
	Extensions map[string]string `yaml:"extensions"`
}

// paramStatus is "honoured" | "ignored" | "rejected", or one per server.
type paramStatus struct{ ByServer map[string]string }

func (p *paramStatus) UnmarshalYAML(n *yaml.Node) error {
	p.ByServer = map[string]string{}
	if n.Kind == yaml.ScalarNode {
		p.ByServer["messenger"], p.ByServer["local"] = n.Value, n.Value
		return nil
	}
	return n.Decode(&p.ByServer)
}

func (p paramStatus) on(server string) string { return p.ByServer[server] }

func loadContract(t *testing.T) contract {
	t.Helper()
	raw, err := contracts.Files.ReadFile("botapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var c contract
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		t.Fatalf("contracts/botapi.yaml: %v", err)
	}
	return c
}

func (c contract) methodsOn(server string) []string {
	var out []string
	for name, m := range c.Methods {
		if slices.Contains(m.On, server) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// portable are the methods both servers serve: what a bot may use and still switch servers.
func (c contract) portable() []string {
	var out []string
	for _, name := range c.methodsOn("messenger") {
		if slices.Contains(c.Methods[name].On, "local") {
			out = append(out, name)
		}
	}
	return out
}

func sorted(xs []string) []string {
	out := slices.Clone(xs)
	sort.Strings(out)
	return slices.Compact(out)
}

func TestContractIsWellFormed(t *testing.T) {
	c := loadContract(t)
	if c.BotAPI == "" || len(c.Methods) == 0 || len(c.UpdateTypes) == 0 {
		t.Fatal("contracts/botapi.yaml: bot_api, methods and update_types are required")
	}
	for name, m := range c.Methods {
		if len(m.On) == 0 {
			t.Errorf("%s: on is empty", name)
		}
		for _, s := range m.On {
			if s != "messenger" && s != "local" {
				t.Errorf("%s: unknown server %q", name, s)
			}
		}
		for p, st := range m.Params {
			for server, v := range st.ByServer {
				if v != "honoured" && v != "ignored" && v != "rejected" {
					t.Errorf("%s.%s on %s: status %q (want honoured, ignored or rejected)", name, p, server, v)
				}
			}
		}
	}
	if want := "github.com/go-telegram/bot " + upstreamVersion(t); c.Upstream != want {
		t.Errorf("contracts/botapi.yaml upstream = %q, go.mod has %q: review the contract against the new version and update it", c.Upstream, want)
	}
	for _, u := range c.UpdateTypes {
		if _, ok := reflect.TypeFor[botapi.Update]().FieldByNameFunc(func(f string) bool { return jsonName(reflect.TypeFor[botapi.Update](), f) == u }); !ok {
			t.Errorf("update type %q is not a field of botapi.Update", u)
		}
	}
}

func upstreamVersion(t *testing.T) string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		t.Fatal("no build info")
	}
	for _, d := range bi.Deps {
		if d.Path == "github.com/go-telegram/bot" {
			return d.Version
		}
	}
	t.Fatal("github.com/go-telegram/bot is not a dependency")
	return ""
}

func jsonName(t reflect.Type, field string) string {
	f, _ := t.FieldByName(field)
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	return name
}

// The messenger's router (messenger.Methods, what /bot{token}/{method} dispatches) is exactly the contract.
func TestContractMatchesMessengerRouter(t *testing.T) {
	c := loadContract(t)
	if got, want := sorted(messenger.Methods), c.methodsOn("messenger"); !slices.Equal(got, want) {
		t.Fatalf("messenger.Methods = %v\ncontracts/botapi.yaml (on: messenger) = %v", got, want)
	}
}

// Each server answers every contract method it serves (anything but 404) and 404 for everything else.
func TestContractMatchesServers(t *testing.T) {
	c := loadContract(t)
	ctx := context.Background()
	const tok = "77:AA-contract-router"
	hub := local.NewHub(local.WithBot(local.BotInfo{Token: tok, Username: "contract_bot"}))
	m := newMessengerPeer(t).(*messengerPeer)
	status := func(server, method string) int {
		if server == "local" {
			return hub.Call(ctx, tok, method, json.RawMessage("{}")).ErrorCode
		}
		code, r := m.a.Bot(t, m.tok, method, map[string]any{})
		if r.OK {
			return 0
		}
		return code
	}
	for _, server := range []string{"messenger", "local"} {
		served := c.methodsOn(server)
		if server == "local" {
			served = append(served, c.LocalExtensions...)
		}
		for _, method := range served {
			if code := status(server, method); code == 404 {
				t.Errorf("%s: %s is in the contract but answers 404", server, method)
			}
		}
		var absent []string
		absent = append(absent, c.UnsupportedMethods...)
		if server == "messenger" {
			absent = append(absent, c.LocalExtensions...)
		}
		for name, cm := range c.Methods {
			if !slices.Contains(cm.On, server) {
				absent = append(absent, name)
			}
		}
		for _, method := range absent {
			if code := status(server, method); code != 404 {
				t.Errorf("%s: %s is not served by the contract but answers %d", server, method, code)
			}
		}
	}
}

// upstreamParams maps each contract method to the go-telegram/bot parameters struct.
var upstreamParams = map[string]any{
	"getMe": nil, "getWebhookInfo": nil, "close": nil, "logOut": nil,
	"getUpdates":             upstreamGetUpdates{},
	"setWebhook":             tgbot.SetWebhookParams{},
	"deleteWebhook":          tgbot.DeleteWebhookParams{},
	"sendMessage":            tgbot.SendMessageParams{},
	"editMessageText":        tgbot.EditMessageTextParams{},
	"editMessageReplyMarkup": tgbot.EditMessageReplyMarkupParams{},
	"deleteMessage":          tgbot.DeleteMessageParams{},
	"answerCallbackQuery":    tgbot.AnswerCallbackQueryParams{},
	"answerInlineQuery":      tgbot.AnswerInlineQueryParams{},
	"sendChatAction":         tgbot.SendChatActionParams{},
	"setMyCommands":          tgbot.SetMyCommandsParams{},
	"getMyCommands":          tgbot.GetMyCommandsParams{},
	"deleteMyCommands":       tgbot.DeleteMyCommandsParams{},
	"getChat":                tgbot.GetChatParams{},
	"getChatMember":          tgbot.GetChatMemberParams{},
	"getChatMemberCount":     tgbot.GetChatMemberCountParams{},
	"leaveChat":              tgbot.LeaveChatParams{},
}

// upstreamGetUpdates mirrors go-telegram/bot's unexported getUpdatesParams (get_updates.go), which its poller sends.
type upstreamGetUpdates struct {
	Offset         int64    `json:"offset,omitempty"`
	Limit          int      `json:"limit,omitempty"`
	Timeout        int      `json:"timeout,omitempty"`
	AllowedUpdates []string `json:"allowed_updates,omitempty"`
}

// Every parameter go-telegram/bot sends is classified in the contract, and nothing else is; pkg/botapi's method
// structs (what pkg/telegram sends) use only upstream parameter names with the upstream JSON shape.
func TestContractParamsMatchGoTelegramBot(t *testing.T) {
	c := loadContract(t)
	for name, cm := range c.Methods {
		up, known := upstreamParams[name]
		if !known {
			t.Errorf("%s: add its go-telegram/bot params struct to upstreamParams", name)
			continue
		}
		var upFields map[string]reflect.StructField
		if up != nil {
			upFields = jsonFields(reflect.TypeOf(up))
		}
		for p := range upFields {
			if _, ok := cm.Params[p]; !ok {
				t.Errorf("%s: go-telegram/bot sends %q (%s): classify it in contracts/botapi.yaml (honoured, ignored or rejected)", name, p, jsonKind(upFields[p].Type))
			}
		}
		for p := range cm.Params {
			if _, ok := upFields[p]; !ok {
				t.Errorf("%s: contracts/botapi.yaml lists %q, which go-telegram/bot does not send", name, p)
			}
		}
		ours, err := botapi.DecodeMethod(name, nil)
		if err != nil {
			continue // a messenger-only method without a pkg/botapi struct
		}
		for p, f := range jsonFields(reflect.TypeOf(ours)) {
			g, ok := upFields[p]
			switch {
			case !ok:
				t.Errorf("botapi.%T sends %q, which go-telegram/bot does not have for %s", ours, p, name)
			case !kindsCompatible(jsonKind(f.Type), jsonKind(g.Type)):
				t.Errorf("botapi.%T.%s is %s, go-telegram/bot sends %s", ours, p, jsonKind(f.Type), jsonKind(g.Type))
			}
		}
	}
}

// botapi.StringParams covers every String parameter go-telegram/bot sends for the contract methods, so form values
// for them are never decoded as numbers or booleans.
func TestStringParamsCoverUpstream(t *testing.T) {
	c := loadContract(t)
	for name := range c.Methods {
		up := upstreamParams[name]
		if up == nil {
			continue
		}
		for p, f := range jsonFields(reflect.TypeOf(up)) {
			if jsonKind(f.Type) == "string" && !botapi.StringParams[p] {
				t.Errorf("%s.%s is a String parameter: add it to botapi.StringParams", name, p)
			}
		}
	}
}

var (
	docsMethodRow = regexp.MustCompile("(?m)^\\| ((?:\x60[A-Za-z]+\x60(?: / )?)+) \\|")
	docsName      = regexp.MustCompile("\x60([A-Za-z_]+)\x60")
)

// docs/bot-api.md lists the same methods and update types as the contract.
func TestContractMatchesDocs(t *testing.T) {
	c := loadContract(t)
	raw, err := os.ReadFile("../../docs/bot-api.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	methods, rest, ok := strings.Cut(doc, "## Methods")
	_ = methods
	if !ok {
		t.Fatal("docs/bot-api.md: no '## Methods' section")
	}
	table, _, _ := strings.Cut(rest, "\n## ")
	var documented []string
	for _, row := range docsMethodRow.FindAllStringSubmatch(table, -1) {
		for _, n := range docsName.FindAllStringSubmatch(row[1], -1) {
			documented = append(documented, n[1])
		}
	}
	if got, want := sorted(documented), c.methodsOn("messenger"); !slices.Equal(got, want) {
		t.Errorf("docs/bot-api.md methods table = %v\ncontracts/botapi.yaml (on: messenger) = %v", got, want)
	}
	_, ups, ok := strings.Cut(doc, "## Update types delivered")
	if !ok {
		t.Fatal("docs/bot-api.md: no '## Update types delivered' section")
	}
	ups, _, _ = strings.Cut(ups, "\n## ")
	var types []string
	for _, n := range docsName.FindAllStringSubmatch(ups, -1) {
		types = append(types, n[1])
	}
	if got, want := sorted(types), sorted(c.UpdateTypes); !slices.Equal(got, want) {
		t.Errorf("docs/bot-api.md update types = %v, contracts/botapi.yaml = %v", got, want)
	}
}

// Every portable method, update type, error code and rejected parameter is exercised by the interop suite against
// both servers.
func TestContractCoverage(t *testing.T) {
	c := loadContract(t)
	covered := map[string]bool{}
	for _, ic := range slices.Concat(interopCases, messengerCases) {
		for _, s := range ic.covers {
			covered[s] = true
		}
	}
	var want []string
	for _, m := range c.portable() {
		want = append(want, m)
		for p, st := range c.Methods[m].Params {
			if st.on("messenger") == "rejected" || st.on("local") == "rejected" {
				want = append(want, m+"."+p)
			}
		}
	}
	for _, m := range c.methodsOn("messenger") {
		if !slices.Contains(c.Methods[m].On, "local") {
			want = append(want, m)
		}
	}
	for _, u := range c.UpdateTypes {
		want = append(want, "update."+u)
	}
	for code := range c.Errors {
		want = append(want, "error."+itoa(int64(code)))
	}
	for _, w := range want {
		if !covered[w] {
			t.Errorf("%s is in contracts/botapi.yaml but no interop case covers it", w)
		}
	}
}
