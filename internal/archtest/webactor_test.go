package archtest

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// Who may name the user (openspec/changes/web-approval design.md 2 章, ADR 0112): user:web
// only the browser's entry point (internal/webui), user:tui only the TUI, besides the use
// cases that check the writer (internal/app) and the table itself (internal/domain/actor).
// scripts/demodata (the documentation's made-up reviews, never built into yugao) writes as
// the TUI's user too.
var userActorRules = []selectorRule{
	{pkg: "internal/domain/actor", names: []string{"UserWeb"}, allowed: []string{"internal/webui", "internal/app", "internal/domain/actor"},
		why: "only the browser's entry point writes as user:web"},
	{pkg: "internal/domain/actor", names: []string{"UserTUI"}, allowed: []string{"internal/tui", "internal/app", "internal/domain/actor", "scripts/demodata"},
		why: "only the TUI writes as user:tui"},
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
