package wire

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/herdr"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// NudgeDesk is what puts the line in an agent's terminal for a TUI started in dir, as cfg's
// [agent] notify and terminal say (#433, openspec/changes/archive/2026-12-26-agent-nudge design.md 1 章): nil
// when notify is "wait", or is not used. refused is a whole line to show, "" for none: why
// the setting is not used.
//
// The setting is used only on the conditions of [open] command (OpenCommand): from a
// config.toml that is the user's, no one else can write, and whose way passes no repository.
// Only `yugao tui` is given a desk (internal/archtest).
func NudgeDesk(ctx context.Context, dir string, cfg settings.Config, opts ...Option) (desk *app.NudgeDesk, refused string) {
	l := i18n.Default()
	no := func(why string) (*app.NudgeDesk, string) { return nil, tNotifyUnused.F(l, why) }
	switch {
	case cfg.NotifyRefused != "":
		return no(termsafe.Visible(cfg.NotifyRefused))
	case cfg.Agent.NotifyMode() == settings.NotifyWait:
		return nil, ""
	}
	o := newOptions(opts)
	reg, err := o.registry()
	if err != nil {
		return no(tApproveNoRegistry.In(l))
	}
	here, err := placesOf(ctx, o, dir)
	if err != nil {
		return no(tApproveNoPlaces.In(l))
	}
	switch bad := settingsOutside(cfg.ReadChain, reg, here, o.home); {
	case bad == nil:
	case bad.entry != "":
		return nil, tNotifyUnusedFor.F(l, bad.why.In(l), bad.entry)
	default:
		return no(bad.why.In(l))
	}
	state, err := stateDirOf(o)
	if err != nil {
		return no(tNotifyNoHome.In(l))
	}
	log := watchReaderOf(o)
	d := app.NudgeDeskOptions{
		Places:  repoPlaces{},
		Targets: agentTargets{path: filepath.Join(state, approvalkey.AgentTargetsFile), reg: reg, here: here},
		Watches: log.Watches,
		Clock:   app.SystemClock{},
		Enter:   cfg.Agent.NotifyMode() == settings.NotifySubmit,
		Alone:   app.NudgeAlone,
	}
	if o.nudge != nil {
		o.nudge(&d)
	}
	switch at := terminalOf(o.env, cfg.Agent.Terminal); {
	case at.missing != "":
		d.Missing = at.missing
	case at.kind == settings.TerminalRex:
		d.Kind = at.kind
		r := rexPanesOf(o.env, o.home, at)
		d.Panes = r
		d.Self = app.NudgeSelf{Inside: at.inside, Pane: r.self, Group: ownGroup()}
	default:
		d.Kind = at.kind
		d.Panes = herdrPanes{c: herdr.New(o.env, o.home), socket: at.socket}
		d.Self.Group = ownGroup()
		if at.inside {
			d.Self.Inside, d.Self.Pane = true, env.Get(o.env, "HERDR_PANE_ID")
		}
	}
	return app.NewNudgeDesk(d), refused
}

// NudgeRepo is the repository an ask of these services' Query is of (app.NudgeAsk.Repo).
func (s *Services) NudgeRepo() string { return s.common.String() }

// terminalAt is the terminal program the agents are looked for in.
type terminalAt struct {
	kind    string       // settings.TerminalHerdr or TerminalRex
	inside  bool         // yugao runs in it
	socket  string       // the server yugao runs in ("" outside herdr, or not of its form)
	far     bool         // rex's server is not on this computer
	missing app.NudgeWhy // why there is none ("" when there is)
}

// terminalOf tells it from the setting [agent] terminal, else from what yugao runs in
// (design.md 1 章, design-agents.md 1.1): in both, or in neither, there is none.
func terminalOf(e env.Env, set string) terminalAt {
	inHerdr, inRex := env.Get(e, "HERDR_ENV") == "1", env.Get(e, "REX_BLOCK") != ""
	kind := set
	if kind == "" {
		switch {
		case inHerdr && inRex:
			return terminalAt{missing: app.NudgeTwo}
		case inHerdr:
			kind = settings.TerminalHerdr
		case inRex:
			kind = settings.TerminalRex
		default:
			return terminalAt{missing: app.NudgeNoTerminal}
		}
	}
	at := terminalAt{kind: kind, inside: kind == settings.TerminalHerdr && inHerdr || kind == settings.TerminalRex && inRex}
	if kind == settings.TerminalRex {
		// (a block's id is no other's, on any server: without REX_SERVER it is only not found)
		_, at.socket, at.far = rexSelf(e)
	} else if s := env.Get(e, "HERDR_SOCKET_PATH"); kind == settings.TerminalHerdr && inHerdr && herdr.ValidSocket(s) {
		at.socket = s
	} else if kind == settings.TerminalHerdr {
		at.inside = false // (which server it is in is not known: the user chooses)
	}
	return at
}

// herdrPanes makes herdr an app.AgentPanes, on the server at socket ("": herdr's default).
type herdrPanes struct {
	c      *herdr.Client
	socket string
}

var _ app.AgentPanes = herdrPanes{}

func (h herdrPanes) List(ctx context.Context, names bool) (app.PaneList, error) {
	server := h.socket
	if server == "" {
		var err error
		if server, err = h.c.Server(ctx); err != nil {
			return app.PaneList{}, herdrErr(err)
		}
	}
	agents, err := h.c.Agents(ctx, server)
	if err != nil {
		return app.PaneList{}, herdrErr(err)
	}
	panes, err := h.c.Panes(ctx, server)
	if err != nil {
		return app.PaneList{}, herdrErr(err)
	}
	out := app.PaneList{Server: server, Whole: agents.Whole && panes.Whole}
	tabs := map[string]string{}
	if names {
		// (the names only help to tell the screens apart: without them all else is shown)
		ts, _ := h.c.Tabs(ctx, server)
		for _, t := range ts {
			tabs[t.ID] = t.Label
		}
	}
	at := map[string]int{} // by terminal
	for _, s := range agents.Screens {
		if _, twice := at[s.Terminal]; twice {
			out.Whole = false
			continue
		}
		at[s.Terminal] = len(out.Panes)
		out.Panes = append(out.Panes, paneOf(s))
	}
	for _, s := range panes.Screens {
		if i, ok := at[s.Terminal]; ok {
			if out.Panes[i].Label == "" {
				out.Panes[i].Label = s.Label
			}
			continue
		}
		at[s.Terminal] = len(out.Panes)
		p := paneOf(s)
		// The list of the agents is what says that one is there; one that waits for an answer
		// is still not to be written to.
		p.Agent = ""
		if p.Status != app.PaneBlocked {
			p.Status = app.PaneUnknown
		}
		out.Panes = append(out.Panes, p)
	}
	for i := range out.Panes {
		out.Panes[i].TabName = tabs[out.Panes[i].Tab]
	}
	return out, nil
}

func (h herdrPanes) Look(ctx context.Context, server, pane string) (app.Pane, error) {
	s, err := h.c.Agent(ctx, server, pane)
	if err != nil {
		return app.Pane{}, herdrErr(err)
	}
	return paneOf(s), nil
}

func (h herdrPanes) Front(ctx context.Context, server, pane string) (app.PaneFront, error) {
	f, err := h.c.Front(ctx, server, pane)
	return app.PaneFront{Group: f.Group, Shell: f.Shell}, herdrErr(err)
}

func (h herdrPanes) Paste(ctx context.Context, server, pane, text string) error {
	return herdrErr(h.c.Paste(ctx, server, pane, text))
}

func (h herdrPanes) Submit(ctx context.Context, server, pane, text string) error {
	return herdrErr(h.c.Submit(ctx, server, pane, text))
}

func paneOf(s herdr.Screen) app.Pane {
	p := app.Pane{ID: s.ID, Terminal: s.Terminal, Tab: s.Tab, Workspace: s.Workspace, Agent: s.Agent, Status: app.PaneUnknown,
		Focused: s.Focused, Cwd: s.Cwd, FrontCwd: s.ForegroundCwd, Label: s.Label, Name: s.Name, Title: s.Title}
	switch s.Status {
	case herdr.Idle:
		p.Status = app.PaneIdle
	case herdr.Done:
		p.Status = app.PaneDone
	case herdr.Working:
		p.Status = app.PaneWorking
	case herdr.Blocked:
		p.Status = app.PaneBlocked
	}
	return p
}

// herdrErr is err as app tells it, or in words the user reads.
func herdrErr(err error) error {
	var f *herdr.Failure
	switch {
	case err == nil:
		return nil
	case errors.Is(err, herdr.ErrNoProgram):
		return app.ErrNoPaneProgram
	case errors.Is(err, herdr.ErrNoServer):
		return app.ErrNoPaneServer
	case errors.Is(err, herdr.ErrGone):
		return app.ErrPaneGone
	case errors.Is(err, herdr.ErrBlocked):
		return app.ErrPaneBlocked
	case errors.Is(err, herdr.ErrUnsure):
		return app.ErrPaneUnsure
	case errors.Is(err, herdr.ErrStopped):
		return i18n.Errorf(tHerdrStopped)
	case errors.Is(err, herdr.ErrAnswer):
		return i18n.Errorf(tHerdrAnswer)
	case errors.Is(err, herdr.ErrNoHome):
		return i18n.Errorf(tNotifyNoHome)
	case errors.As(err, &f):
		return err // (herdr's own words, made safe)
	}
	return i18n.Errorf(tHerdrRefused)
}

// agentTargets makes approvalkey's record an app.NudgeTargets.
// The file may be inside none of
// the registered repositories, their work trees, nor the one the TUI started in, where an
// agent in a sandbox could write it: looked at anew at every use.
type agentTargets struct {
	path string
	reg  *workspace.Registry
	here func() ([]string, bool) // placesOf's (nil: in no repository)
}

var _ app.NudgeTargets = agentTargets{}

func (t agentTargets) file() (*approvalkey.AgentTargets, error) {
	es, ok := wholeEntries(t.reg)
	if !ok {
		return nil, i18n.Errorf(tApproveNoRegistry)
	}
	inside := entriesInside(es)
	dirs, _, ok := registeredWorktrees(es)
	if ok && t.here != nil {
		var here []string
		here, ok = t.here()
		dirs = append(dirs, here...)
	}
	if !ok {
		return nil, i18n.Errorf(tApproveNoPlaces)
	}
	for _, d := range dirs {
		inside = append(inside, approvalkey.Inside{Common: d})
	}
	return approvalkey.NewAgentTargets(t.path, inside), nil
}

func (t agentTargets) Target(change review.ChangeID) (app.NudgeTarget, bool, error) {
	a, err := t.file()
	if err != nil {
		return app.NudgeTarget{}, false, err
	}
	r, ok, err := a.Target(string(change))
	if err != nil || !ok {
		return app.NudgeTarget{}, false, err
	}
	n, err := targetOf(r)
	return n, err == nil, err
}

func (t agentTargets) All() []app.NudgeTarget {
	a, err := t.file()
	if err != nil {
		return nil // (only a mark in the list)
	}
	var out []app.NudgeTarget
	for _, r := range a.All() {
		if n, err := targetOf(r); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func (t agentTargets) Set(n app.NudgeTarget) error {
	a, err := t.file()
	if err != nil {
		return err
	}
	return a.Set(approvalkey.AgentTarget{Change: string(n.Change), Kind: n.Kind, Socket: n.Server, Terminal: n.Terminal,
		Pane: n.Pane, Agent: n.Agent, Folder: n.Folder, Group: n.Group, At: n.At})
}

func (t agentTargets) Forget(change review.ChangeID) error {
	a, err := t.file()
	if err != nil {
		return err
	}
	return a.Forget(string(change))
}

func targetOf(r approvalkey.AgentTarget) (app.NudgeTarget, error) {
	id, err := review.ParseChangeID(r.Change)
	return app.NudgeTarget{Change: id, Kind: r.Kind, Server: r.Socket, Terminal: r.Terminal,
		Pane: r.Pane, Agent: r.Agent, Folder: r.Folder, Group: r.Group, At: r.At}, err
}
