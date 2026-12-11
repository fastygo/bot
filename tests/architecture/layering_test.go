// Package architecture enforces AGENTS.md layering: the messenger core, BotFather, the Grok bot, xAI and cabinet
// clients, and the identity core are plain Go; only adapters, store packages, bootstrap and cmd use the framework.
package architecture

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var pure = []string{"internal/core", "internal/messenger", "internal/botfather", "internal/grokbot", "internal/xai",
	"internal/cabinet", "internal/botclient", "internal/supervisor", "pkg"}

var forbidden = []string{"go.laravel.com", "github.com/fastygo/bot/internal/adapters", "github.com/fastygo/bot/bootstrap"}

// storeDirs may use the framework's db package.
var storeDirs = []string{"/store/"}

func TestPurePackagesDoNotImportTheFramework(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, dir := range pure {
		base := filepath.Join(root, dir)
		if _, err := os.Stat(base); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
			for _, s := range storeDirs {
				if strings.Contains(rel, s) {
					return nil
				}
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				for _, bad := range forbidden {
					if strings.HasPrefix(p, bad) {
						t.Errorf("%s imports %s: pure layers must not import the framework or adapters", rel, p)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
