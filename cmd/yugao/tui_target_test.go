package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/tui"
	"github.com/amasok/yugao/internal/wire"
)

// `yugao tui <where>` (external-tools design-tui.md 1.1): the forms read, and the wrong
// ones refused before the TUI opens.
func TestParseTUITarget(t *testing.T) {
	t.Parallel()
	ok := map[string]tui.StartAt{
		"":                        {},
		"add-limiter":             {Change: "add-limiter", Typed: "add-limiter"},
		"feat/x.y_z":              {Change: "feat/x.y_z", Typed: "feat/x.y_z"},
		"acme/api:add-limiter":    {Scope: "acme/api", Change: "add-limiter", Typed: "acme/api:add-limiter"},
		"acme/api#42":             {Scope: "acme/api", Number: 42, Typed: "acme/api#42"},
		"acme/api#2147483647":     {Scope: "acme/api", Number: 2147483647, Typed: "acme/api#2147483647"},
		"acme/a.b-c_d:chg_abc123": {Scope: "acme/a.b-c_d", Change: "chg_abc123", Typed: "acme/a.b-c_d:chg_abc123"},
	}
	for arg, want := range ok {
		got, err := parseTUITarget(arg, false)
		if err != nil || got != want {
			t.Errorf("%q = %+v, %v; want %+v", arg, got, err, want)
		}
	}
	bad := []string{"acme/api#4x", "acme/api#0", "acme/api#042", "acme/api#2147483648", "acme/api#-1", "acme/api#",
		"#42", "acme#42", "acme/api.git#1", "acme/..#1", "-acme/api#1", "acme/api:", ":x", "acme/api:a b",
		"acme/api:a:b", "a\x1b[31m", "-rf", "a\tb", "acme/api:" + strings.Repeat("x", 256), "a#b:c"}
	for _, arg := range bad {
		if got, err := parseTUITarget(arg, false); err == nil {
			t.Errorf("%q accepted: %+v", arg, got)
		} else if strings.Contains(err.Error(), "\x1b") {
			t.Errorf("%q: the refusal shows an escape: %q", arg, err)
		}
	}
	if got, err := parseTUITarget("", true); err != nil || !got.Approvals {
		t.Errorf("--approvals = %+v, %v", got, err)
	}
	if _, err := parseTUITarget("add-limiter", true); err == nil {
		t.Error("--approvals with a place accepted")
	}
}

// Refused with exit code 2, before the terminal is asked for (the tests have none).
func TestTUICommandRefusesBadForms(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"acme/api#4x"}, {"--approvals", "add-limiter"}, {"a", "b"}} {
		cmd := tuiCommand(nil)
		cmd.SetArgs(args)
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		err := cmd.Execute()
		var ex *cli.ExitError
		if len(args) == 2 && args[0] == "a" {
			if err == nil {
				t.Errorf("%v accepted", args)
			}
			continue
		}
		if !errors.As(err, &ex) || ex.Code != 2 {
			t.Errorf("%v: %v, want exit code 2", args, err)
		}
	}
}

// A <change> with no scope is refused outside a repository (code 2), not inside one nor in
// a bare repository started in.
func TestTUIInside(t *testing.T) {
	t.Parallel()
	ch := tui.StartAt{Change: "add-limiter", Typed: "add-limiter"}
	var ex *cli.ExitError
	if err := tuiInside(ch, wire.Place{Cross: true}); !errors.As(err, &ex) || ex.Code != 2 {
		t.Errorf("outside: %v", err)
	}
	for _, p := range []wire.Place{{}, {Cross: true, Bare: "/x"}} {
		if err := tuiInside(ch, p); err != nil {
			t.Errorf("%+v: %v", p, err)
		}
	}
	if err := tuiInside(tui.StartAt{Scope: "acme/api", Change: "x"}, wire.Place{Cross: true}); err != nil {
		t.Errorf("with a scope: %v", err)
	}
}
