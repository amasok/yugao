package wire

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/rex"
)

// The bounds of reading all of rex's screens, which takes two runs or more for each
// (openspec/changes/archive/2026-12-26-agent-nudge design-rex.md).
const (
	rexListTimeout = 10 * time.Second
	maxRexScreens  = 100
	rexAtOnce      = 8
)

// rexPanes makes rex an app.AgentPanes, on the server at socket ("": the one rex takes by
// itself). Its server is told by rex.Server's String, so one started again is another.
type rexPanes struct {
	c      *rex.Client
	socket string
	far    bool   // REX_SERVER names a server that is not on this computer: rex is not run
	self   string // the block yugao runs in ("" outside): its window and session are read first
	most   int    // the screens read at once (maxRexScreens)
}

var _ app.AgentPanes = rexPanes{}

// rexPanesOf is the rex that at, of terminalOf, tells, for a program with the environment e.
func rexPanesOf(e env.Env, home string, at terminalAt) rexPanes {
	r := rexPanes{c: rex.New(e, home), socket: at.socket, far: at.far, most: maxRexScreens}
	if at.inside {
		r.self, _, _ = rexSelf(e)
	}
	return r
}

// rexSelf is the block and the server's socket the environment of a program in rex gives.
// far reports a server that is not a UNIX socket on this computer.
func rexSelf(e env.Env) (block, socket string, far bool) {
	at := env.Get(e, "REX_SERVER")
	socket = rex.SocketOf(at)
	return env.Get(e, "REX_BLOCK"), socket, at != "" && socket == ""
}

func (r rexPanes) List(ctx context.Context, names bool) (app.PaneList, error) {
	if r.far {
		return app.PaneList{}, rexErr(rex.ErrFar)
	}
	ctx, cancel := context.WithTimeout(ctx, rexListTimeout)
	defer cancel()
	sv, err := r.c.Server(ctx, r.socket)
	if err != nil {
		return app.PaneList{}, rexErr(err)
	}
	ids, whole, err := r.c.Sessions(ctx, sv)
	if err != nil {
		return app.PaneList{}, rexErr(err)
	}
	sessions, errs := make([]rex.Session, len(ids)), make([]error, len(ids))
	eachAtOnce(len(ids), func(i int) { sessions[i], errs[i] = r.c.Session(ctx, sv, ids[i]) })
	var blocks []rex.Block
	for i, s := range sessions {
		if errors.Is(errs[i], rex.ErrGone) {
			continue // (closed since)
		}
		if errs[i] != nil {
			if ctx.Err() != nil || errors.Is(errs[i], rex.ErrNoServer) {
				return app.PaneList{}, rexErr(errs[i])
			}
			whole = false
			continue
		}
		whole = whole && s.Whole
		for _, b := range s.Blocks {
			if b.Host == sv.Host { // (another computer's folders are not to be compared)
				blocks = append(blocks, b)
			}
		}
	}
	// (a block may have been moved to another session between the two reads)
	seen := map[string]bool{}
	blocks = slices.DeleteFunc(blocks, func(b rex.Block) bool {
		twice := seen[b.ID]
		seen[b.ID] = true
		whole = whole && !twice
		return twice
	})
	if len(blocks) > r.most {
		blocks, whole = nearestFirst(blocks, r.self)[:r.most], false
	}

	panes, errs := make([]app.Pane, len(blocks)), make([]error, len(blocks))
	eachAtOnce(len(blocks), func(i int) {
		panes[i], errs[i] = r.pane(ctx, sv, blocks[i])
		if names && errs[i] == nil && panes[i].Agent != "" {
			// (it only helps to tell the screens apart)
			panes[i].Title, _ = r.c.Title(ctx, sv, blocks[i].ID)
		}
	})
	out := app.PaneList{Server: sv.String(), Socket: sv.Socket, Whole: whole}
	for i, p := range panes {
		switch err := errs[i]; {
		case errors.Is(err, rex.ErrGone):
			continue
		case err != nil && ctx.Err() != nil, errors.Is(err, rex.ErrNoServer):
			return app.PaneList{}, rexErr(err)
		case err != nil:
			out.Whole = false // (it may be an agent's)
		}
		out.Panes = append(out.Panes, p)
	}
	return out, nil
}

// nearestFirst is blocks with those of self's window first, then those of its session.
func nearestFirst(blocks []rex.Block, self string) []rex.Block {
	i := slices.IndexFunc(blocks, func(b rex.Block) bool { return b.ID == self })
	if i < 0 {
		return blocks
	}
	me := blocks[i]
	far := func(b rex.Block) int {
		switch {
		case b.Window == me.Window:
			return 0
		case b.Session == me.Session:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(blocks, func(a, b rex.Block) int { return cmp.Compare(far(a), far(b)) })
	return blocks
}

// eachAtOnce calls do for 0 to n-1, a few at once, and waits for all.
func eachAtOnce(n int, do func(i int)) {
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(n, rexAtOnce) {
		wg.Go(func() {
			for i := range next {
				do(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
}

// pane is b with what runs in it. On an error it is b alone, with no agent known.
func (r rexPanes) pane(ctx context.Context, sv rex.Server, b rex.Block) (app.Pane, error) {
	out := app.Pane{ID: b.ID, Terminal: b.ID, Tab: b.Window, TabName: b.WindowLabel, Workspace: b.Session,
		Status: app.PaneUnknown, Focused: b.Focused, Label: b.Label}
	p, err := r.c.Program(ctx, sv, b.ID)
	if err != nil {
		return out, err
	}
	out.Cwd, out.FrontCwd = p.ChildCwd, p.Cwd
	if p.PID == 0 || p.Shell {
		return out, nil
	}
	s, err := r.c.Status(ctx, sv, b.ID, p)
	if err != nil {
		return out, err
	}
	out.Agent = p.Agent
	switch s {
	case rex.Blocked: // (of a program not known to be an agent too: nothing is put there)
		out.Status = app.PaneBlocked
	case rex.Working:
		out.Status = app.PaneWorking
	case rex.Idle:
		out.Status = app.PaneIdle
	case rex.Done:
		out.Status = app.PaneDone
	}
	if p.Agent == "" && out.Status != app.PaneBlocked {
		out.Status = app.PaneUnknown
	}
	return out, nil
}

func (r rexPanes) Look(ctx context.Context, server, pane string) (app.Pane, error) {
	sv, err := r.now(ctx, server)
	if err != nil {
		return app.Pane{}, rexErr(err)
	}
	s, err := r.c.Session(ctx, sv, pane)
	if err != nil {
		return app.Pane{}, rexErr(err)
	}
	i := slices.IndexFunc(s.Blocks, func(b rex.Block) bool { return b.ID == pane && b.Host == sv.Host })
	if i < 0 {
		return app.Pane{}, app.ErrPaneGone
	}
	p, err := r.pane(ctx, sv, s.Blocks[i])
	if err != nil {
		return app.Pane{}, rexErr(err)
	}
	return p, nil
}

func (r rexPanes) Front(ctx context.Context, server, pane string) (app.PaneFront, error) {
	sv, err := r.now(ctx, server)
	if err != nil {
		return app.PaneFront{}, rexErr(err)
	}
	p, err := r.c.Program(ctx, sv, pane)
	return app.PaneFront{Group: p.PID, Shell: p.Shell}, rexErr(err)
}

func (r rexPanes) Paste(ctx context.Context, server, pane, text string) error {
	return r.put(ctx, server, pane, text, r.c.Paste)
}

func (r rexPanes) Submit(ctx context.Context, server, pane, text string) error {
	return r.put(ctx, server, pane, text, r.c.Submit)
}

func (r rexPanes) put(ctx context.Context, server, pane, text string, do func(context.Context, rex.Server, string, string) error) error {
	sv, ok := rex.ParseServer(server)
	if r.far || !ok {
		return app.ErrPaneGone
	}
	return rexErr(do(ctx, sv, pane, text))
}

// now is the server of a list, when it still runs.
func (r rexPanes) now(ctx context.Context, server string) (rex.Server, error) {
	sv, ok := rex.ParseServer(server)
	if r.far || !ok {
		return rex.Server{}, rex.ErrGone
	}
	return r.c.Now(ctx, sv)
}

// rexErr is err as app tells it, or in words the user reads.
func rexErr(err error) error {
	var f *rex.Failure
	switch {
	case err == nil:
		return nil
	case errors.Is(err, rex.ErrNoProgram):
		return app.ErrNoPaneProgram
	case errors.Is(err, rex.ErrNoServer):
		return app.ErrNoPaneServer
	case errors.Is(err, rex.ErrGone):
		return app.ErrPaneGone
	case errors.Is(err, rex.ErrBlocked):
		return app.ErrPaneBlocked
	case errors.Is(err, rex.ErrUnsure):
		return app.ErrPaneUnsure
	case errors.Is(err, rex.ErrFar):
		return i18n.Errorf(tRexFar)
	case errors.Is(err, rex.ErrOld):
		return i18n.Errorf(tRexOld)
	case errors.Is(err, rex.ErrStopped):
		return i18n.Errorf(tRexStopped)
	case errors.Is(err, rex.ErrAnswer):
		return i18n.Errorf(tRexAnswer)
	case errors.Is(err, rex.ErrNoHome):
		return i18n.Errorf(tNotifyNoHome)
	case errors.As(err, &f):
		return err // (rex's own words, made safe)
	}
	return i18n.Errorf(tRexRefused)
}
