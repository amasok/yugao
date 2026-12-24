package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tuiopen"
)

// `yugao tui quit` (Issue #308, openspec/changes/archive/2026-12-24-tui-quit design.md 1 章): a running TUI
// closed from outside, as its q does, only when nothing would be lost.

// quitTexts are the lines of a TUI that stayed, by why.
var quitTexts = map[string]i18n.Text{
	tuiopen.ActivityWriting:  tuiopen.TextQuitWriting,
	tuiopen.ActivityBusy:     tuiopen.TextQuitBusy,
	tuiopen.QuitRecentInput:  tuiopen.TextQuitRecentInput,
	tuiopen.QuitOff:          tuiopen.TextQuitOff,
	tuiopen.QuitNotAnswering: tuiopen.TextQuitNotAnswering,
	tuiopen.QuitOldTUI:       tuiopen.TextQuitOldTUI,
}

func tuiQuitCommand(e env.Env) *cobra.Command {
	var (
		to     int
		asJSON bool
	)
	cmd := &cobra.Command{
		Use: "quit [--lane <lane> | --to <pid>] [--json]",
		Example: `  yugao tui quit
  yugao tui quit --lane prj-security && yugao tui --lane prj-security
  yugao tui quit --to "$(tmux display -p -t {last} '#{pane_pid}')" --json`,
		Args:          cobra.ArbitraryArgs, // the count is checked below: a wrong form is 2
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			o := tuiOpen{e: e, cmd: cmd, json: asJSON}
			lane, toSet := string(cli.LaneOf(cmd)), cmd.Flags().Changed("to")
			switch {
			case len(args) > 0:
				return o.fail(2, i18n.Errorf(tuiopen.TextQuitArgs))
			case lane != "" && toSet:
				return o.fail(2, i18n.Errorf(tOpenLaneAndTo))
			case toSet && to <= 0: // (0 too: it must not mean the only one running)
				return o.fail(2, i18n.Errorf(tOpenBadTo))
			}
			return o.quit(lane, to)
		},
	}
	cli.MarkLane(cmd, cli.LaneFlag) // the TUI to close: --lane only, YUGAO_LANE not read
	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		fmt.Fprintln(c.ErrOrStderr(), "Error:", termsafe.Clip(err.Error(), 200))
		return &cli.ExitError{Code: 2, Err: err} // (a wrong form; 1 would say it may be closing)
	})
	hTUIQuit.set(cmd)
	cmd.Flags().IntVar(&to, "to", 0, hl(hTUIOpenTo))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hTUIOpenJSON))
	return cmd
}

// quit chooses the TUI, asks it to close and says what came of it.
func (o tuiOpen) quit(lane string, to int) error {
	ctx := o.cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	var (
		r   tuiopen.Running
		out readmodel.TUIQuit
		ok  bool
		err error
	)
	if lane != "" {
		r, out, ok, err = tuiopen.QuitLane(ctx, o.dir(), lane, o.home())
	} else {
		list := tuiopen.List(ctx, o.dir(), o.home())
		r, out, ok = tuiopen.ChooseQuit(list, tuiopen.Silent(ctx, o.dir(), o.home(), list), to)
	}
	if ok {
		out, err = tuiopen.Quit(ctx, r)
	}
	if err != nil {
		return o.fail(1, i18n.Errorf(tOpenFailed, termsafe.Clip(err.Error(), 120)))
	}
	code := tuiopen.QuitCode(out.State)
	var line string
	if o.json {
		if err := o.writeJSON(out); err != nil {
			return err
		}
	} else {
		line = o.quitLine(out, r, ok)
		fmt.Fprintln(o.cmd.ErrOrStderr(), line)
	}
	if code == 0 {
		return nil
	}
	return &cli.ExitError{Code: code, Err: errors.New(line)}
}

// quitLine is out in words; r is the TUI asked (asked: there was one).
func (o tuiOpen) quitLine(out readmodel.TUIQuit, r tuiopen.Running, asked bool) string {
	l := o.lang()
	name := "pid " + strconv.Itoa(out.PID)
	if asked {
		name = o.label(r)
	}
	switch {
	case out.State == tuiopen.QuitNotRunning && out.Lane != "":
		return tOpenNoLane.F(l, out.Lane)
	case out.State == tuiopen.QuitNotRunning:
		return tOpenNone.In(l)
	case out.State == tuiopen.QuitClosed:
		return tuiopen.TextQuitClosed.F(l, name)
	case out.State == tuiopen.QuitClosing:
		return tuiopen.TextQuitClosing.F(l, name)
	case out.Reason == tuiopen.QuitAmbiguous:
		return tuiopen.TextQuitAmbiguous.F(l, out.Candidates)
	case !asked && out.Reason == tuiopen.QuitOff:
		return tOpenOff.In(l)
	case !asked && out.Lane != "":
		return tOpenNotAnswering.F(l, out.Lane)
	}
	if t, ok := quitTexts[out.Reason]; ok {
		return t.F(l, name)
	}
	return tuiopen.TextQuitKept.F(l, name)
}
