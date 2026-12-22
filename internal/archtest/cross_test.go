package archtest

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

// The cross-repo view (openspec/changes/archive/2026-12-05-cross-repo-view design.md 10 章): who may read the
// registration, open the stores without migrating them, migrate the one the user said yes
// to, and write from the view; and what the view's building (wire.OpenCross) may not use.

var crossRules = []selectorRule{
	{pkg: "", names: []string{"Register", "Unregister", "SyncOwn"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI (the user) registers and syncs from the cross-repo view"},
	{pkg: "internal/store", names: []string{"OpenReadOnly", "OpenExisting", "OpenMigrateFrom"}, allowed: []string{"internal/wire", "internal/store"},
		why: "only wire opens the stores of the cross-repo view"},
	{pkg: "", names: []string{"WithMigrateFrom"}, allowed: []string{"cmd/yugao", "internal/wire"},
		why: "only the way in cmd/yugao gives the TUI migrates, after the user's yes (design.md 8.5)"},
}

func TestCrossRules(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	bad, err := selectorViolations(root, crossRules)
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "calls of the cross-repo view's writers")
}

// Only internal/wire imports internal/workspace (the registration and the scan).
func TestOnlyWireImportsWorkspace(t *testing.T) {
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
		dir := filepath.ToSlash(filepath.Dir(rel))
		if dir == "internal/wire" || dir == "internal/workspace" {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); strings.HasSuffix(p, "/internal/workspace") {
				bad = append(bad, rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "files importing internal/workspace outside internal/wire")
}

// The view's building (internal/wire/cross.go) neither writes to GitHub, nor holds the
// key that signs, nor runs git: only the link key checks links.
func TestOpenCrossNeitherWritesNorSigns(t *testing.T) {
	path := filepath.Join("..", "wire", "cross.go")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if strings.HasSuffix(p, "/internal/gitrepo") || strings.HasSuffix(p, "/internal/github") {
			t.Errorf("internal/wire/cross.go imports %s", p)
		}
	}
	rules := []selectorRule{
		{pkg: "", names: []string{"Sign", "SignLink", "WithSigner", "WithLinkSigner", "WithResponding", "NewPublish", "NewFastForward",
			"CreatePullRequest", "AddThreadReply", "AddPRComment", "ResolveThread", "RequestReviews", "MergePullRequest",
			"DeleteBranch", "SubmitReview", "AddReviewThread", "AddPendingReview", "UpdatePullRequest"},
			why: "the cross-repo view's building holds no signing key and no writer to GitHub"},
		{pkg: "internal/ghsync", names: []string{"New"}, why: "the cross-repo view's building makes no sender"},
	}
	report(t, fileViolations(fset, f, "internal/wire/cross", "internal/wire/cross.go", rules), "the cross-repo view's building")
}

// The rules find what they should, on made-up files.
func TestCrossRulesCatchViolations(t *testing.T) {
	for _, tc := range []struct {
		name, dir, src string
		want           int
	}{
		{"cli registers", "internal/cli", `package cli
func f(c interface{ Register(); SyncOwn() }) { c.Register(); c.SyncOwn() }`, 2},
		{"tui registers", "internal/tui", `package tui
func f(c interface{ Register(); Unregister(); SyncOwn() }) { c.Register(); c.Unregister(); c.SyncOwn() }`, 0},
		{"mcp opens existing", "internal/mcpserver", `package mcpserver
import "github.com/amasok/yugao/internal/store"
func f() { store.OpenExisting(nil, ""); store.OpenReadOnly(nil, "") }`, 2},
		{"tui migrates", "internal/tui", `package tui
func f(w interface{ WithMigrateFrom(int) }) { w.WithMigrateFrom(1) }`, 1},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", tc.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(fileViolations(fset, f, tc.dir, tc.dir+"/x.go", crossRules)); got != tc.want {
			t.Errorf("%s: %d violations, want %d", tc.name, got, tc.want)
		}
	}
}
