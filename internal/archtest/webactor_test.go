package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
)

// Who may name the user (openspec/changes/archive/2026-12-07-web-approval design.md 2 章, ADR 0112): user:web
// only the browser's entry point (internal/webui), user:tui only the TUI, besides the use
// cases that check the writer (internal/app) and the table itself (internal/domain/actor).
// scripts/demodata (the documentation's made-up reviews, never built into yugao) writes as
// the TUI's user too.
var userActorRules = []selectorRule{
	{pkg: "internal/domain/actor", names: []string{"UserWeb"}, allowed: []string{"internal/webui", "internal/app", "internal/domain/actor"},
		why: "only the browser's entry point writes as user:web"},
	{pkg: "internal/domain/actor", names: []string{"UserTUI"}, allowed: []string{"internal/tui", "internal/app", "internal/domain/actor", "scripts/demodata"},
		why: "only the TUI writes as user:tui"},
	// The Chrome extension's other end (openspec/changes/chrome-ask design.md 3.4).
	{pkg: "internal/domain/actor", names: []string{"UserChrome"}, allowed: []string{"internal/chromehost", "internal/app", "internal/domain/actor"},
		why: "only the Chrome extension's host writes as user:chrome"},
}

func TestOnlyTheirEntryPointsNameTheUser(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	bad, err := selectorViolations(root, userActorRules)
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "names of the user outside their entry points")
}

// Nor may a file name the user around the rules above: by the string itself
// (actor.Actor("user:web")) or through a dot import of the actor package (UserWeb alone).
// Only internal/domain/actor holds the strings.
func TestNoUserActorByStringOrDotImport(t *testing.T) {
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
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		bad = append(bad, userActorSpellings(fset, f, filepath.ToSlash(filepath.Dir(rel)), rel)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "the user named by its string or through a dot import of internal/domain/actor")
}

func userActorSpellings(fset *token.FileSet, f *ast.File, dir, rel string) []string {
	if dir == "internal/domain/actor" {
		return nil
	}
	var bad []string
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); strings.HasSuffix(p, "/internal/domain/actor") && imp.Name != nil && imp.Name.Name == "." {
			bad = append(bad, rel+":"+strconv.Itoa(fset.Position(imp.Pos()).Line)+": a dot import of internal/domain/actor")
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
			if s, err := strconv.Unquote(l.Value); err == nil && (s == string(actor.UserTUI) || s == string(actor.UserWeb) || s == string(actor.UserChrome)) {
				bad = append(bad, rel+":"+strconv.Itoa(fset.Position(l.Pos()).Line)+": "+s+" spelled out")
			}
		}
		return true
	})
	return bad
}

func TestUserActorSpellingsCatchViolations(t *testing.T) {
	for _, tc := range []struct {
		name, dir, src string
		want           int
	}{
		{"cli by string", "internal/cli", "package cli\nvar a = Actor(\"user:web\")", 1},
		{"tui as chrome by string", "internal/tui", "package tui\nvar a = Actor(\"user:chrome\")", 1},
		{"mcp raw string", "internal/mcpserver", "package mcpserver\nvar a = `user:tui`", 1},
		{"dot import", "internal/cli", "package cli\nimport . \"github.com/amasok/yugao/internal/domain/actor\"\nvar a = UserWeb", 1},
		{"actor itself", "internal/domain/actor", "package actor\nconst UserWeb = \"user:web\"", 0},
		{"sql around it", "internal/store", "package store\nconst q = \"CHECK (approved_by IN ('user:tui','user:web'))\"", 0},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", tc.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(userActorSpellings(fset, f, tc.dir, tc.dir+"/x.go")); got != tc.want {
			t.Errorf("%s: %d violations, want %d", tc.name, got, tc.want)
		}
	}
}

// The rules find what they should, on made-up files.
func TestUserActorRulesCatchViolations(t *testing.T) {
	const imp = `import "github.com/amasok/yugao/internal/domain/actor"
`
	for _, tc := range []struct {
		name, dir, src string
		want           int
	}{
		{"cli as web", "internal/cli", "package cli\n" + imp + "var a = actor.UserWeb", 1},
		{"mcp as tui", "internal/mcpserver", "package mcpserver\n" + imp + "var a, b = actor.UserTUI, actor.UserWeb", 2},
		{"renamed import", "internal/wire", "package wire\nimport ac \"github.com/amasok/yugao/internal/domain/actor\"\nvar a = ac.UserTUI", 1},
		{"tui as web", "internal/tui", "package tui\n" + imp + "var a, b = actor.UserTUI, actor.UserWeb", 1},
		{"webui as tui", "internal/webui", "package webui\n" + imp + "var a, b = actor.UserTUI, actor.UserWeb", 1},
		{"mcp as chrome", "internal/mcpserver", "package mcpserver\n" + imp + "var a = actor.UserChrome", 1},
		{"tui and webui as chrome", "internal/tui", "package tui\n" + imp + "var a = actor.UserChrome", 1},
		{"the host as chrome", "internal/chromehost", "package chromehost\n" + imp + "var a, b = actor.UserChrome, actor.UserTUI", 1},
		{"app", "internal/app", "package app\n" + imp + "var a, b = actor.UserTUI, actor.UserWeb", 0},
		{"review domain", "internal/domain/review", "package review\n" + imp + "var a = actor.UserTUI", 1},
		{"no import", "internal/cli", "package cli\nvar a = x.UserWeb", 0},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", tc.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(fileViolations(fset, f, tc.dir, tc.dir+"/x.go", userActorRules)); got != tc.want {
			t.Errorf("%s: %d violations, want %d", tc.name, got, tc.want)
		}
	}
}
