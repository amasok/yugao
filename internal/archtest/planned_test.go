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

// The planned branches (openspec/changes/cross-planned design.md 7 章): workspace finds
// worktrees without running git (no os/exec, no gitrepo) and opens no store; the status's
// reader of them (internal/wire/status_planned.go) makes no GitHub client and loads no
// key.
func TestPlannedRunsNoGit(t *testing.T) {
	check := func(path string, bad []string) {
		t.Helper()
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			for _, b := range bad {
				if p == b || strings.HasSuffix(p, b) {
					t.Errorf("%s imports %s", path, p)
				}
			}
		}
	}
	dir := filepath.Join("..", "workspace")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			check(filepath.Join(dir, n), []string{"os/exec", "/internal/gitrepo", "/internal/store"})
		}
	}
	check(filepath.Join("..", "wire", "status_planned.go"),
		[]string{"os/exec", "/internal/gitrepo", "/internal/store", "/internal/github", "/internal/ghsync", "/internal/approvalkey"})
}
