package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/localsock"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tuiopen"
	"github.com/amasok/yugao/internal/xdg"
)

// `yugao tui open` (Issue #217, openspec/changes/archive/2026-12-18-tui-open design.md 5 章): a place to open
// given to a running `yugao tui` through its socket.

var (
	tOpenOpened       = tuiopen.TextOpened
	tOpenDelivered    = tuiopen.TextDelivered
	tOpenRefused      = tuiopen.TextRefused
	tOpenNotAnswering = tuiopen.TextNotAnswering
	tOpenNoNamed      = tuiopen.TextNoNamed
	tOpenNone         = tuiopen.TextNone
	tOpenOff          = tuiopen.TextOff
	tOpenNameAndTo    = tuiopen.TextNameAndTo
	tOpenListArgs     = tuiopen.TextListArgs
	tOpenNoTarget     = tuiopen.TextNoTarget
	tOpenBadTo        = tuiopen.TextBadTo
	tOpenFailed       = tuiopen.TextFailed
	tOpenNoTUIs       = tuiopen.TextNone
	tOpenListHdr      = tuiopen.TextListHead
)

func tuiOpenCommand(e env.Env) *cobra.Command {
	var (
		name                   string
		to                     int
		approval, asJSON, list bool
	)
	cmd := &cobra.Command{
		Use:   "open [--name <name> | --to <pid>] [--approval] [--json] <owner/name>:<change> | <owner/name>#<number>",
		Short: "Give a running yugao tui a place to open (a change or a pull request)",
		Long: `Give a running yugao tui a place to open, through its socket: <owner/name>:<change> or
<owner/name>#<number> of a registered repository. The TUI goes there, or only keeps it
when the user is busy (typing, a key in the last 2 seconds) and asks later.

The TUI is chosen: --name (one started with yugao tui --name), --to (the TUI of that
pid, or whose parent is that pid: the shell of a pane), else among the TUIs with no name
that did not start in another repository, the only one, else the last used of those
started in the place's repository, else the last used. --approval opens the change's
confirmation screen (not the same as yugao tui --approvals, the dashboard's section 4).
--list lists the running TUIs and gives nothing.

One line goes to the standard error; with --json one line of JSON to the standard
output (the same as MCP's open_in_tui): v, delivered, state, reason, detail, pid, name,
scope, chosen_by, candidates, tui.

Exit codes: 0 opened or given (held, queued); 2 refused by the TUI (off, too many, bad
target, other repo, not registered), the named TUI not answering, a wrong form (a
place over 300 bytes too) or --name with --to; 3 no TUI runs (named, or of --to; also
on Windows); 1 otherwise (an answer of a wrong form, no answer in 5 seconds).`,
		Example: `  yugao tui open acme/api:add-limiter
  yugao tui open --name prj-security acme/api#42
  yugao tui open --to "$(tmux display -p -t {last} '#{pane_pid}')" acme/api#42
  yugao tui open --approval --json acme/api:add-limiter
  yugao tui open --list --json`,
		Args:          cobra.ArbitraryArgs, // the count is checked below: a wrong form is 2
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			o := tuiOpen{e: e, cmd: cmd, json: asJSON}
			if list {
				if len(args) > 0 || name != "" || to != 0 || approval {
					return o.fail(2, i18n.Errorf(tOpenListArgs))
				}
				return o.list()
			}
			switch {
			case len(args) != 1:
				return o.fail(2, i18n.Errorf(tOpenNoTarget))
			case name != "" && to != 0:
				return o.fail(2, i18n.Errorf(tOpenNameAndTo))
			case name != "" && !readmodel.ValidTUIName(name):
				return o.fail(2, i18n.Errorf(tTUIBadName, readmodel.StartTyped(name)))
			case to < 0:
				return o.fail(2, i18n.Errorf(tOpenBadTo))
			}
			if _, err := readmodel.ParseRemoteTarget(args[0]); err != nil {
				return o.fail(2, err)
			}
			return o.open(args[0], name, to, approval)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "the TUI started with yugao tui --name <name>")
	cmd.Flags().IntVar(&to, "to", 0, "the TUI of this pid, or whose parent is this pid")
	cmd.Flags().BoolVar(&approval, "approval", false, "open the change's confirmation screen")
	cmd.Flags().BoolVar(&asJSON, "json", false, "one line of JSON on the standard output")
	cmd.Flags().BoolVar(&list, "list", false, "list the running TUIs, give nothing")
	return cmd
}

// tuiOpen is one run of yugao tui open.
type tuiOpen struct {
	e    env.Env
	cmd  *cobra.Command
	json bool
}

func (o tuiOpen) lang() i18n.Lang { return cli.Lang(o.cmd) }
func (o tuiOpen) dir() string     { return tuiopen.Dir(xdg.StateDir(o.e)) }
func (o tuiOpen) home() string    { return localsock.HomeMark(o.e) }

// open chooses the TUI, gives it target and says what came of it.
func (o tuiOpen) open(target, name string, to int, approval bool) error {
	ctx := o.cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	out, r, cands, err := giveTUI(ctx, o.dir(), o.home(), target, name, to, approval, "cli")
	if err != nil {
		return o.failed(err, name, cands)
	}
	if o.json {
		return o.writeJSON(out)
	}
	text := tOpenDelivered
	if out.State == tuiopen.StateOpened {
		text = tOpenOpened
	}
	fmt.Fprintln(o.cmd.ErrOrStderr(), text.F(o.lang(), o.label(r)))
	return nil
}

// giveTUI chooses the TUI (by name, or among those running: design.md 4 章), gives it
// target from from, and is what --json says of it. err is a *tuiopen.Failure when it was
// not given (cands: the TUIs it was chosen among).
func giveTUI(ctx context.Context, dir, home, target, name string, to int, approval bool, from string) (out readmodel.TUIOpened, r tuiopen.Running, cands int, err error) {
	var by string
	if name != "" {
		r, err = tuiopen.ByName(ctx, dir, name, home)
		if err == nil {
			by, cands = tuiopen.ChosenName, 1
		}
	} else {
		r, by, cands, err = tuiopen.Choose(tuiopen.List(ctx, dir, home), scopeOf(target), to)
	}
	if err != nil {
		return out, r, cands, err
	}
	state, err := tuiopen.Send(ctx, r, target, approval, from)
	if err != nil {
		return out, r, cands, err
	}
	view := r.View()
	scope := r.Scope
	return readmodel.TUIOpened{V: 1, Delivered: true, State: state, PID: r.PID, Name: r.Name,
		Scope: &scope, ChosenBy: by, Candidates: cands, TUI: &view}, r, cands, nil
}

// failedJSON is what --json (and open_in_tui) says of f.
func failedJSON(f *tuiopen.Failure, name string, cands int) readmodel.TUIOpened {
	out := readmodel.TUIOpened{V: 1, Reason: f.Reason, Detail: f.Detail, Name: name, Candidates: cands}
	if f.Running != nil {
		scope := f.Running.Scope
		out.PID, out.Name, out.Scope = f.Running.PID, f.Running.Name, &scope
	}
	return out
}

// mcpOpenInTUI is open_in_tui's way to the running TUIs: as `yugao tui open --json`, from
// mcp:<the client's name>. A TUI not reached is an answer, not an error.
func mcpOpenInTUI(e env.Env) func(ctx context.Context, req mcpserver.TUIOpenRequest) (readmodel.TUIOpened, error) {
	return func(ctx context.Context, req mcpserver.TUIOpenRequest) (readmodel.TUIOpened, error) {
		out, _, cands, err := giveTUI(ctx, tuiopen.Dir(xdg.StateDir(e)), localsock.HomeMark(e), req.Target, req.Name, req.ToPID, req.Approval, req.From)
		var f *tuiopen.Failure
		if errors.As(err, &f) {
			return failedJSON(f, req.Name, cands), nil
		}
		return out, err
	}
}

// scopeOf is the owner/name of a place already checked.
func scopeOf(target string) string {
	t, _ := readmodel.ParseRemoteTarget(target)
	return t.Scope
}

// label names a TUI in a line: "prj-security, pid 48213", or "pid 48213, ~/src/acme".
func (o tuiOpen) label(r tuiopen.Running) string {
	if r.Name != "" {
		return r.Name + ", pid " + strconv.Itoa(r.PID)
	}
	return "pid " + strconv.Itoa(r.PID) + ", " + o.short(r.Folder)
}

// short is a folder with the home folder written ~.
func (o tuiOpen) short(p string) string {
	home, err := env.Home(o.e)
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	return homeShort(p, filepath.Clean(home))
}

// failed says why the place was not given, and ends with its code.
func (o tuiOpen) failed(err error, name string, cands int) error {
	var f *tuiopen.Failure
	if !errors.As(err, &f) {
		return o.fail(1, i18n.Errorf(tOpenFailed, termsafe.Clip(err.Error(), 120)))
	}
	if o.json {
		if err := o.writeJSON(failedJSON(f, name, cands)); err != nil {
			return err
		}
		return &cli.ExitError{Code: f.Code, Err: err}
	}
	var line string
	l := o.lang()
	switch {
	case f.Running != nil:
		line = tOpenRefused.F(l, o.label(*f.Running), strings.ReplaceAll(f.Detail, "_", " "))
	case f.Reason == tuiopen.ReasonNotAnswering:
		line = tOpenNotAnswering.F(l, name)
	case f.Reason == tuiopen.ReasonRefused:
		line = tOpenOff.In(l)
	case name != "":
		line = tOpenNoNamed.F(l, name)
	default:
		line = tOpenNone.In(l)
	}
	fmt.Fprintln(o.cmd.ErrOrStderr(), line)
	return &cli.ExitError{Code: f.Code, Err: errors.New(line)}
}

// fail says err on one line of the standard error (nothing on the standard output) and
// ends with code.
func (o tuiOpen) fail(code int, err error) error {
	line := strings.Join(strings.Fields(termsafe.String(i18n.Message(o.lang(), err))), " ")
	fmt.Fprintln(o.cmd.ErrOrStderr(), line)
	return &cli.ExitError{Code: code, Err: errors.New(line)}
}

// list lists the running TUIs, the last used first (design.md 5 章 --list).
func (o tuiOpen) list() error {
	ctx := o.cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	list := tuiopen.List(ctx, o.dir(), o.home())
	tuiopen.SortByUse(list)
	if o.json {
		out := readmodel.TUIList{V: 1, TUIs: []readmodel.TUIInfo{}}
		for _, r := range list {
			out.TUIs = append(out.TUIs, r.View())
		}
		return o.writeJSON(out)
	}
	w := o.cmd.OutOrStdout()
	if len(list) == 0 {
		fmt.Fprintln(o.cmd.ErrOrStderr(), tOpenNoTUIs.In(o.lang()))
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, tOpenListHdr.In(o.lang()))
	for _, r := range list {
		name, scope := r.Name, r.Scope
		if name == "" {
			name = "-"
		}
		if scope == "" {
			scope = "-"
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\n", name, r.PID, scope, o.short(r.Folder), r.LastInputAt)
	}
	return tw.Flush()
}

// writeJSON writes v as one line of JSON on the standard output.
func (o tuiOpen) writeJSON(v any) error {
	return writeJSONLine(o.cmd.OutOrStdout(), v)
}

func writeJSONLine(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}
