package archtest

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// agentaskImporters are the packages that may import internal/agentask: of the entry
// points only the TUI holds an Asker (openspec/changes/archive/2026-12-06-ask-agent design-entry.md 7 章: the
// CLI and MCP do not run the agent), with the wiring that makes it and cmd/yugao that hands
// it to the TUI.
var agentaskImporters = map[string]bool{
	"internal/agentask": true,
	"internal/tui":      true,
	"internal/wire":     true,
	"cmd/yugao":         true,
}

// Only the TUI (and the wiring) imports internal/agentask.
func TestOnlyTUIImportsAgentask(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if agentaskImporters[filepath.ToSlash(filepath.Dir(rel))] {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); strings.HasSuffix(p, "/internal/agentask") {
				bad = append(bad, rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "files importing internal/agentask outside the TUI and its wiring")
}
