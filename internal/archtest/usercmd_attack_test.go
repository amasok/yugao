package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The user's command of [open] command is the TUI's alone (#395, spec agent-interface):
// only cmd/yugao imports internal/usercmd, and only the places below name the setting. The
// MCP server, the CLI, the web and Chrome have no way to it.
func TestAttackOpenCommandIsTheTUIsAlone(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	// The files (or folders, ending in /) that may name the setting.
	allowed := []string{
		"cmd/yugao/tui.go", "cmd/yugao/tui_usercmd.go",
		"internal/settings/", "internal/config/", "internal/usercmd/", "internal/tui/", "internal/wire/open_command.go",
	}
	fset := token.NewFileSet()
	found := 0
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				if strings.HasSuffix(p, "/internal/usercmd") && !strings.HasPrefix(rel, "cmd/yugao/") {
					t.Errorf("%s imports internal/usercmd", rel)
				}
			}
			if slices.ContainsFunc(allowed, func(a string) bool { return rel == a || strings.HasSuffix(a, "/") && strings.HasPrefix(rel, a) }) {
				found++
				return nil
			}
			ast.Inspect(f, func(n ast.Node) bool {
				s, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				x, _ := s.X.(*ast.SelectorExpr)
				pkg, _ := s.X.(*ast.Ident)
				switch {
				case s.Sel.Name == "OpenCommandRefused",
					s.Sel.Name == "Command" && x != nil && x.Sel.Name == "Open",
					pkg != nil && pkg.Name == "wire" && s.Sel.Name == "OpenCommand":
					t.Errorf("%s:%d names [open] command", rel, fset.Position(n.Pos()).Line)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if found == 0 {
		t.Error("none of the allowed places was found")
	}
}
