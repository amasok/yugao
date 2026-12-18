package main

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/tui"
	"github.com/amasok/yugao/internal/wire"
)

// `yugao tui <where>`: readmodel.ParseTUITarget's forms (its tests), put as tui.StartAt.
func TestParseTUITarget(t *testing.T) {
	t.Parallel()
	got, err := parseTUITarget("acme/api#42", false)
	if want := (tui.StartAt{Scope: "acme/api", Number: 42, Typed: "acme/api#42"}); err != nil || got != want {
		t.Errorf("= %+v, %v; want %+v", got, err, want)
	}
	if _, err := parseTUITarget("a\tb", false); err == nil {
		t.Error("a bad form accepted")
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
