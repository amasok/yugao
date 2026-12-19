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
	"github.com/amasok/yugao/internal/domain/review"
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
// given to a running `yugao tui` through its socket; --approvals (#221, approval-lane
// design-ui.md 2.1) gives its section 4 instead.

var (
	tOpenOpened          = tuiopen.TextOpened
	tOpenOpenedApprovals = tuiopen.TextOpenedApprovals
	tOpenDelivered       = tuiopen.TextDelivered
	tOpenRefused         = tuiopen.TextRefused
	tOpenNotAnswering    = tuiopen.TextNotAnswering
	tOpenNoLane          = tuiopen.TextNoLane
	tOpenNone            = tuiopen.TextNone
	tOpenOff             = tuiopen.TextOff
	tOpenLaneAndTo       = tuiopen.TextLaneAndTo
	tOpenListArgs        = tuiopen.TextListArgs
	tOpenNoTarget        = tuiopen.TextNoTarget
	tOpenApprovalsAnd    = tuiopen.TextApprovalsAndTarget
	tOpenBadApprLane     = tuiopen.TextBadApprovalsLane
	tOpenBadTo           = tuiopen.TextBadTo
	tOpenFailed          = tuiopen.TextFailed
	tOpenNoTUIs          = tuiopen.TextNone
	tOpenListHdr         = tuiopen.TextListHead
)

func tuiOpenCommand(e env.Env) *cobra.Command {
	var (
		to                                int
		approval, approvals, asJSON, list bool
		approvalsLane                     string
	)
	cmd := &cobra.Command{
		Use:   "open [--lane <lane> | --to <pid>] [--approval] [--json] <owner/name>:<change> | <owner/name>#<number> | --approvals [--approvals-lane <lane>]",
		Short: "Give a running yugao tui a place to open (a change, a pull request or the approvals)",
		Long: `Give a running yugao tui a place to open, through its socket: <owner/name>:<change> or
<owner/name>#<number> of a registered repository, or --approvals (the dashboard's
section 4, narrowed to lane:<lane> with --approvals-lane, which alone means --approvals
too; without it the TUI's filter stays). The TUI goes there, or only keeps it when the
user is busy (typing, a key in the last 2 seconds) and asks later.

The TUI is chosen: --lane (the root's: one started with yugao tui --lane; YUGAO_LANE is
not read), --to (the TUI of that pid, or whose parent is that pid: the shell of a pane),
else among the TUIs with no lane that did not start in another repository (any, for
--approvals), the only one, else the last used of those started in the place's
repository, else the last used. --lane chooses the TUI, --approvals-lane narrows its
section 4: they are not the same. --approval opens the change's confirmation screen (not
the same as yugao tui --approvals, nor --approvals here). --list lists the running TUIs
and gives nothing.

One line goes to the standard error; with --json one line of JSON to the standard
output (the same as MCP's open_in_tui): v, delivered, state, reason, detail, pid, lane,
scope, chosen_by, candidates, tui.

Exit codes: 0 opened or given (held, queued); 2 refused by the TUI (off, too many, bad
target, other repo, not registered), the TUI of the lane not answering, a wrong form (a
place over 300 bytes, a lane too), --lane with --to, or --approvals (--approvals-lane)
with a place or --approval; 3 no TUI runs (of the lane, or of --to; also on Windows); 1
otherwise (an answer of a wrong form, no answer in 5 seconds).`,
		Example: `  yugao tui open acme/api:add-limiter
  yugao tui open --lane prj-security acme/api#42
  yugao tui open --to "$(tmux display -p -t {last} '#{pane_pid}')" acme/api#42
  yugao tui open --approval --json acme/api:add-limiter
  yugao tui open --approvals-lane prj-security
  yugao tui open --list --json`,
		Args:          cobra.ArbitraryArgs, // the count is checked below: a wrong form is 2
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			o := tuiOpen{e: e, cmd: cmd, json: asJSON}
			lane := string(cli.LaneOf(cmd))
			if approvalsLane != "" {
				approvals = true
			}
			if list {
				if len(args) > 0 || lane != "" || to != 0 || approval || approvals {
					return o.fail(2, i18n.Errorf(tOpenListArgs))
				}
				return o.list()
			}
			switch {
			case approvals && (len(args) > 0 || approval):
				return o.fail(2, i18n.Errorf(tOpenApprovalsAnd))
			case !approvals && len(args) != 1:
				return o.fail(2, i18n.Errorf(tOpenNoTarget))
			case lane != "" && to != 0:
				return o.fail(2, i18n.Errorf(tOpenLaneAndTo))
			case to < 0:
				return o.fail(2, i18n.Errorf(tOpenBadTo))
			case approvalsLane != "" && !review.ValidLane(approvalsLane):
				return o.fail(2, i18n.Errorf(tOpenBadApprLane, readmodel.StartTyped(approvalsLane)))
			}
			p := tuiopen.Place{Approvals: approvals, ApprovalsLane: approvalsLane}
			if !approvals {
				if _, err := readmodel.ParseRemoteTarget(args[0]); err != nil {
					return o.fail(2, err)
				}
				p = tuiopen.Place{Target: args[0], Approval: approval}
			}
			return o.open(p, lane, to)
		},
	}
	cli.MarkLane(cmd, cli.LaneFlag) // the TUI to give it to (#221): --lane only
	// A flag not known (the --name of before, #221) is said too: SilenceErrors would not.
	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		fmt.Fprintln(c.ErrOrStderr(), "Error:", termsafe.Clip(err.Error(), 200))
		return err
	})
	cmd.Flags().IntVar(&to, "to", 0, "the TUI of this pid, or whose parent is this pid")
	cmd.Flags().BoolVar(&approval, "approval", false, "open the change's confirmation screen")
	cmd.Flags().BoolVar(&approvals, "approvals", false, "open the dashboard's section 4, the approvals (no place)")
	cmd.Flags().StringVar(&approvalsLane, "approvals-lane", "", "with --approvals (alone, it means it too): narrow section 4 to lane:<lane>")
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

// open chooses the TUI, gives it p and says what came of it.
func (o tuiOpen) open(p tuiopen.Place, lane string, to int) error {
	ctx := o.cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	out, r, cands, err := giveTUI(ctx, o.dir(), o.home(), p, lane, to, "cli")
	if err != nil {
		return o.failed(err, lane, cands)
	}
	if o.json {
		return o.writeJSON(out)
	}
	text := tOpenDelivered
	switch {
	case out.State == tuiopen.StateOpened && p.Approvals:
		text = tOpenOpenedApprovals
	case out.State == tuiopen.StateOpened:
		text = tOpenOpened
	}
	fmt.Fprintln(o.cmd.ErrOrStderr(), text.F(o.lang(), o.label(r)))
	return nil
}

// giveTUI chooses the TUI (by lane, or among those running: design.md 4 章; any of them
// for section 4, which names no repository), gives it p from from, and is what --json
// says of it. err is a *tuiopen.Failure when it was not given (cands: the TUIs it was
// chosen among).
func giveTUI(ctx context.Context, dir, home string, p tuiopen.Place, lane string, to int, from string) (out readmodel.TUIOpened, r tuiopen.Running, cands int, err error) {
	var by string
	if lane != "" {
		r, err = tuiopen.ByLane(ctx, dir, lane, home)
		if err == nil {
			by, cands = tuiopen.ChosenLane, 1
		}
	} else {
		scope := ""
		if !p.Approvals {
			scope = scopeOf(p.Target)
		}
		r, by, cands, err = tuiopen.Choose(tuiopen.List(ctx, dir, home), scope, to)
	}
	if err != nil {
		return out, r, cands, err
	}
	state, err := tuiopen.Send(ctx, r, p, from)
	if err != nil {
		return out, r, cands, err
	}
	view := r.View()
	scope := r.Scope
	return readmodel.TUIOpened{V: 1, Delivered: true, State: state, PID: r.PID, Lane: r.Lane,
		Scope: &scope, ChosenBy: by, Candidates: cands, TUI: &view}, r, cands, nil
}

// failedJSON is what --json (and open_in_tui) says of f.
func failedJSON(f *tuiopen.Failure, lane string, cands int) readmodel.TUIOpened {
	out := readmodel.TUIOpened{V: 1, Reason: f.Reason, Detail: f.Detail, Lane: lane, Candidates: cands}
	if f.Running != nil {
		scope := f.Running.Scope
		out.PID, out.Lane, out.Scope = f.Running.PID, f.Running.Lane, &scope
	}
	return out
}

// mcpOpenInTUI is open_in_tui's way to the running TUIs: as `yugao tui open --json`, from
// mcp:<the client's name>. A TUI not reached is an answer, not an error.
func mcpOpenInTUI(e env.Env) func(ctx context.Context, req mcpserver.TUIOpenRequest) (readmodel.TUIOpened, error) {
	return func(ctx context.Context, req mcpserver.TUIOpenRequest) (readmodel.TUIOpened, error) {
		p := tuiopen.Place{Target: req.Target, Approval: req.Approval, Approvals: req.Approvals, ApprovalsLane: req.ApprovalsLane}
		out, _, cands, err := giveTUI(ctx, tuiopen.Dir(xdg.StateDir(e)), localsock.HomeMark(e), p, req.Lane, req.ToPID, req.From)
		var f *tuiopen.Failure
		if errors.As(err, &f) {
			return failedJSON(f, req.Lane, cands), nil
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
	if r.Lane != "" {
		return r.Lane + ", pid " + strconv.Itoa(r.PID)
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
func (o tuiOpen) failed(err error, lane string, cands int) error {
	var f *tuiopen.Failure
	if !errors.As(err, &f) {
		return o.fail(1, i18n.Errorf(tOpenFailed, termsafe.Clip(err.Error(), 120)))
	}
	if o.json {
		if err := o.writeJSON(failedJSON(f, lane, cands)); err != nil {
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
		line = tOpenNotAnswering.F(l, lane)
	case f.Reason == tuiopen.ReasonRefused:
		line = tOpenOff.In(l)
	case lane != "":
		line = tOpenNoLane.F(l, lane)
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
		lane, scope := r.Lane, r.Scope
		if lane == "" {
			lane = "-"
		}
		if scope == "" {
			scope = "-"
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\n", lane, r.PID, scope, o.short(r.Folder), r.LastInputAt)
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
