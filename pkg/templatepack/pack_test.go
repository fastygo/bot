package templatepack

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fastygo/bot/pkg/privacy"
)

func TestLoadDir(t *testing.T) {
	p, err := LoadDir(filepath.Join("testdata", "demo-assistant"))
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "demo-assistant" || p.Privacy != privacy.AdminBlind {
		t.Fatalf("pack = %+v", p)
	}
	if len(p.Adapters) != 3 || p.PromptsDir != "prompts" || p.SkillsDir != "skills" {
		t.Fatalf("pack = %+v", p)
	}
}

func TestLoadDefaultsAndValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bot.json")
	if err := os.WriteFile(path, []byte(`{"id":"x","privacy":"bogus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if p.Privacy != privacy.AdminBlind || len(p.Adapters) != 3 {
		t.Fatalf("defaults not applied: %+v", p)
	}
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("want error for missing id")
	}
}
