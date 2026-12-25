package main

import (
	"path/filepath"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/tui"
	"github.com/amasok/yugao/internal/usercmd"
)

// openCommand is the TUI's one runner of the user's command (#395,
// openspec/changes/archive/2026-12-25-open-command design.md 7 章): of [open] command as wire.OpenCommand gave
// it (argv, or why it is not used: refused), nil when it is not set. Every screen of the
// process is given the same one (screenOptions.open), those made again after tui.ErrMove
// too.
func openCommand(e env.Env, argv []string, refused string) *tui.OpenCommand {
	switch {
	case refused != "":
		return tui.RefusedOpenCommand(refused)
	case len(argv) == 0:
		return nil
	}
	// The command runs in the user's home folder (design.md 4 章): not where yugao was
	// opened, a repository an agent may write to.
	home, err := env.Home(e)
	known := err == nil && filepath.IsAbs(home)
	return tui.NewOpenCommand(argv[0], known, func(scope string, number int) tui.OpenResult {
		return runOpenCommand(e, argv, home, scope, number, usercmd.Wait)
	})
}

// runOpenCommand hands the pull request number of the repository scope to the command
// argv, and waits for it at most wait. Nothing but that name goes to the command: its
// environment is e's, with PWD made home.
func runOpenCommand(e env.Env, argv []string, home, scope string, number int, wait time.Duration) tui.OpenResult {
	args, err := usercmd.Expand(argv, usercmd.TargetOf(scope, number))
	if err != nil {
		// (the form is checked before: the settings', and the screen's)
		return tui.OpenResult{Kind: tui.OpenBadTarget}
	}
	r := usercmd.Run(e, args, home, wait)
	out := tui.OpenResult{Code: r.Code, Stderr: r.Stderr, Err: r.Err}
	switch r.Kind {
	case usercmd.Done:
		out.Kind = tui.OpenDone
	case usercmd.Failed:
		out.Kind = tui.OpenFailed
	case usercmd.Signaled:
		out.Kind = tui.OpenSignaled
	case usercmd.NotFound:
		out.Kind = tui.OpenNotFound
	case usercmd.Waiting:
		out.Kind = tui.OpenWaiting
	case usercmd.NoHome:
		out.Kind = tui.OpenNoHome
	default:
		out.Kind = tui.OpenNotStarted
	}
	return out
}
