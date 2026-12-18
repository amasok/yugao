package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The cross-repo `yugao web` (openspec/changes/archive/2026-12-15-web-anywhere design.md 8 章): the registration,
// the locks and how a store is opened stay in the wiring (wire/web_cross.go); the browser's
// server reaches the repositories through its port (webui.RepoSource) only, and imports
// neither internal/workspace nor internal/store.
func TestWebUIImportsNeitherWorkspaceNorStore(t *testing.T) {
	dir := filepath.Join("..", "webui")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var bad []string
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if strings.HasSuffix(p, "/internal/workspace") || strings.HasSuffix(p, "/internal/store") {
				bad = append(bad, "internal/webui/"+e.Name()+": "+p)
			}
		}
	}
	report(t, bad, "internal/webui imports what only the wiring may")
}

// The TUI's socket (openspec/changes/archive/2026-12-18-tui-open design-tui.md 2 章): internal/tui is the
// Desk of internal/tuiopen's server through tui.Remote, joined by cmd/yugao; it imports
// neither internal/tuiopen nor internal/localsock, and tuiopen does not import tui.
func TestTUIImportsNoSocket(t *testing.T) {
	var bad []string
	for pkg, banned := range map[string][]string{
		"tui":     {"/internal/tuiopen", "/internal/localsock"},
		"tuiopen": {"/internal/tui"},
	} {
		dir := filepath.Join("..", pkg)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		fset := token.NewFileSet()
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".go") {
				continue
			}
			f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				for _, b := range banned {
					if strings.HasSuffix(p, b) {
						bad = append(bad, "internal/"+pkg+"/"+e.Name()+": "+p)
					}
				}
			}
		}
	}
	report(t, bad, "internal/tui and internal/tuiopen import each other or the socket")
}
