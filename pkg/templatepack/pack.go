// Package templatepack loads niche bot templates (prompts, skills, privacy).
package templatepack

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/fastygo/bot/pkg/privacy"
)

// Pack describes a bot template: prompts, skills, privacy and target adapters.
type Pack struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Privacy     privacy.Mode   `json:"privacy"`
	Adapters    []string       `json:"adapters"` // pwa, telegram, buildy
	PromptsDir  string         `json:"prompts_dir"`
	SkillsDir   string         `json:"skills_dir"`
	Meta        map[string]any `json:"meta,omitempty"`
}

// Load reads a pack manifest (bot.json) and applies defaults.
func Load(path string) (Pack, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Pack{}, err
	}
	var p Pack
	if err := json.Unmarshal(raw, &p); err != nil {
		return Pack{}, err
	}
	if p.ID == "" {
		return Pack{}, fmt.Errorf("templatepack: id required")
	}
	if !p.Privacy.Valid() {
		p.Privacy = privacy.AdminBlind
	}
	if len(p.Adapters) == 0 {
		p.Adapters = []string{"pwa", "telegram", "buildy"}
	}
	return p, nil
}

// LoadDir loads dir/bot.json.
func LoadDir(dir string) (Pack, error) {
	return Load(filepath.Join(dir, "bot.json"))
}
