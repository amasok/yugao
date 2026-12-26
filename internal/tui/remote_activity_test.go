package tui

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What the TUI is doing, told to its socket (#309, openspec/changes/archive/2026-12-24-tui-quit design.md
// 3.1・3.2 章). The fields typing() looks at are in TestRemoteTypingFields.

func bareModel() *Model {
	return New(context.Background(), Options{Query: &fakeQuery{}, Review: noWrites{}, Poll: -1, SyncPoll: -1})
}

// The rows typing() misses, and what is not counted.
func TestActivityRows(t *testing.T) {
	t.Parallel()
	inner := func(set func(m *Model)) func(c *CrossModel) {
		return func(c *CrossModel) {
			c.inner, c.into.cancel = bareModel(), func() {}
			set(c.inner)
		}
	}
	here := func(set func(m *Model)) func(c *CrossModel) {
		return func(c *CrossModel) { c.here = bareModel(); set(c.here) }
	}
	peek := func(set func(m *Model)) func(c *CrossModel) {
		return func(c *CrossModel) { c.peek.m = bareModel(); set(c.peek.m) }
	}
	for name, tc := range map[string]struct {
		set  func(c *CrossModel)
		want string
	}{
		"what to send":            {inner(func(m *Model) { m.pushView(newSendView("chg_1")) }), activityWriting},
		"the screen to send left": {inner(func(m *Model) { m.toSendKept = newSendView("chg_1") }), activityWriting},
		"a late question":         {func(c *CrossModel) { c.asks.late = &crossLate{} }, activityWriting},
		"a late question inside":  {inner(func(m *Model) { m.late = &lateAsk{} }), activityWriting},
		"a late screen inside":    {inner(func(m *Model) { m.lateScr = &lateScreen{at: &asked{}} }), activityWriting},
		"left behind to send":     {here(func(m *Model) { m.toSendKept = newSendView("chg_1") }), activityWriting},
		"an input left behind":    {here(func(m *Model) { m.input = &inputState{} }), activityWriting},
		"a question left behind":  {here(func(m *Model) { m.confirm = &confirmState{} }), activityWriting},
		"behind another repository's": {func(c *CrossModel) {
			inner(func(*Model) {})(c)
			here(func(m *Model) { m.toSendKept = newSendView("chg_1") })(c)
		}, activityWriting},
		"read again inside":          {inner(func(m *Model) { m.refreshing = 1 }), activityBusy},
		"sending behind":             {here(func(m *Model) { m.sending = true }), activityBusy},
		"syncing behind":             {here(func(m *Model) { m.gh.syncing = map[string]bool{"chg": true} }), activityBusy},
		"writing behind":             {here(func(m *Model) { m.inflight = 1 }), activityBusy},
		"read again behind":          {here(func(m *Model) { m.refreshing = 1 }), activityBusy},
		"to leave the work tree":     {here(func(m *Model) { m.moveOut = true }), activityBusy},
		"to leave the inner one":     {inner(func(m *Model) { m.moveOut = true }), activityBusy},
		"the preview writes":         {peek(func(m *Model) { m.inflight = 1 }), activityBusy},
		"the own PRs' sync":          {func(c *CrossModel) { c.syncBusy = true }, activityBusy},
		"X":                          {func(c *CrossModel) { c.after.busy = true }, activityBusy},
		"moving":                     {func(c *CrossModel) { c.after.moving = true }, activityBusy},
		"a write of the view":        {func(c *CrossModel) { c.writes = 1 }, activityBusy},
		"an approval's to open":      {func(c *CrossModel) { c.start = &StartAt{remote: true, Approval: true} }, activityBusy},
		"an approval's inside":       {inner(func(m *Model) { m.outside = &asked{band: "acme/api:x"} }), activityBusy},
		"both":                       {func(c *CrossModel) { c.confirm, c.syncBusy = &confirmState{}, true }, activityWriting},
		"both, inside and behind":    {func(c *CrossModel) { here(func(m *Model) { m.sending = true })(c); c.place = &placeInput{} }, activityWriting},
		"nothing":                    {func(*CrossModel) {}, activityIdle},
		"inside, doing nothing":      {inner(func(*Model) {}), activityIdle},
		"behind and preview at rest": {func(c *CrossModel) { here(func(*Model) {})(c); peek(func(*Model) {})(c) }, activityIdle},
		// Not counted (design.md 3.1).
		"the keys' list":        {func(c *CrossModel) { c.help = true }, activityIdle},
		"the keys' list inside": {inner(func(m *Model) { m.help = true }), activityIdle},
		"readings": {func(c *CrossModel) {
			c.peeking["api"], c.othBusy, c.planBusy, c.regBusy = true, true, true, 1
		}, activityIdle},
		"a filter left on":   {func(c *CrossModel) { c.filter = "api"; c.dashSetFilter(dashFilter{lane: "prj"}) }, activityIdle},
		"a place kept":       {func(c *CrossModel) { c.given.kept = &remoteArrived{} }, activityIdle},
		"to open a change":   {func(c *CrossModel) { c.start = &StartAt{Change: "x"} }, activityIdle},
		"a range on a diff":  {inner(func(m *Model) { m.dview.anchor = 3 }), activityIdle},
		"the inner readings": {inner(func(m *Model) { m.gitBusy, m.watchBusy = "x", true }), activityIdle},
	} {
		c, _, _ := remoteModel(t, nil)
		tc.set(c)
		if got := c.activity(); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

// writeCross is a registration whose writes end with err.
type writeCross struct {
	hereCross
	err error
}

func (w *writeCross) Registration(context.Context) (app.Registration, error) {
	return app.Registration{Repos: regOf("api", "web")}, nil
}
func (w *writeCross) Peek(_ context.Context, n string) readmodel.CrossRepo { return okRepo(n) }
func (w *writeCross) Register(context.Context, actor.Actor, []app.RegisteredRepo) error {
	return w.err
}
func (w *writeCross) Unregister(context.Context, actor.Actor, string) error   { return w.err }
func (w *writeCross) SetWorktrees(context.Context, actor.Actor, string) error { return w.err }
func (w *writeCross) SetRepoWorktrees(context.Context, actor.Actor, string, []string) error {
	return w.err
}

type writeRepos struct {
	fakeRepoReg
	err error
}

func (w *writeRepos) RegisterRepos(context.Context, []app.RepoAdd, bool) error { return w.err }
func (w *writeRepos) SetFound(context.Context, string, string, bool) error     { return w.err }

type cancelWrites struct {
	noWrites
	err error
}

func (w *cancelWrites) Cancel(context.Context, actor.Actor, string) (review.Request, error) {
	return review.Request{}, w.err
}

// errCleaner is a cleanup that fails.
type errCleaner struct {
	fakeCleaner
	err error
}

func (e *errCleaner) Run(context.Context, actor.Actor) (readmodel.CleanupResult, error) {
	return readmodel.CleanupResult{}, e.err
}

// Each write of the view itself is busy while it runs, and no longer once it came back:
// done, failed or stopped, and on another time of the view too (gone into a repository
// meanwhile), where its message is dropped.
func TestActivityWrites(t *testing.T) {
	t.Parallel()
	writes := map[string]func(c *CrossModel, err error) tea.Cmd{
		"unregister": func(c *CrossModel, _ error) tea.Cmd {
			c.askUnregister("api")
			yes := c.confirm.yes
			c.confirm = nil
			return yes()
		},
		"register here": func(c *CrossModel, _ error) tea.Cmd {
			c.opt.Here = &HereRepo{Key: "/r/here"}
			c.reg.Repos = append(c.reg.Repos, app.RegisteredRepo{Key: "/r/here", Name: "here", Path: "/r/here"})
			cmd := c.registerHere()
			c.opt.Here = nil
			return cmd
		},
		"pick": func(c *CrossModel, _ error) tea.Cmd {
			cd := app.Candidate{Name: "new", Path: "/r/new"}
			c.pick = &regPickState{list: []app.Candidate{cd}, chosen: map[string]bool{pickCandidateKey(cd): true}}
			cmd := c.pickKey(keyMsg("enter"))
			c.pick = nil
			return cmd
		},
		"a repository's places": func(c *CrossModel, _ error) tea.Cmd { return c.writeRepoPlace("api", nil) },
		"the folder's place":    func(c *CrossModel, _ error) tea.Cmd { return c.writePlace("", "done") },
		"register":              func(c *CrossModel, _ error) tea.Cmd { return c.writeRegister(&getPlan{}, false) },
		"found":                 func(c *CrossModel, _ error) tea.Cmd { return c.setFound("acme/x", app.RepoPlace{Path: "/r/x"}, false) },
		"cancel a request": func(c *CrossModel, err error) tea.Cmd {
			c.opt.Peek = func(context.Context, string) (Options, func() error, error) {
				return Options{Review: &cancelWrites{err: err}}, func() error { return nil }, nil
			}
			return c.dashCancel(readmodel.DashRow{Key: "api", Request: &readmodel.CrossRequest{ID: "req_1", State: "queued"}})
		},
		"leave the inner work tree": func(c *CrossModel, err error) tea.Cmd {
			c.inner, c.into.cancel = bareModel(), func() {}
			c.into.close = func() error { return err }
			c.inner.opt.Cleanup, c.inner.moveOut = &errCleaner{err: err}, true
			return c.moveDue()
		},
		"go on elsewhere": func(c *CrossModel, err error) tea.Cmd {
			c.opt.Moved = &Moved{Cleanup: &errCleaner{err: err}}
			return c.goOn()
		},
	}
	for name, start := range writes {
		for how, err := range map[string]error{"done": nil, "failed": errors.New("no"), "stopped": context.Canceled} {
			for _, moved := range []bool{false, true} {
				r := NewRemote()
				c, _, _ := remoteModel(t, func(o *CrossOptions) {
					o.Remote, o.Cross, o.Repos = r, &writeCross{err: err}, &writeRepos{err: err}
				})
				if got := r.Activity(); got != activityIdle {
					t.Fatalf("%s: %s at first", name, got)
				}
				cmd := start(c, err)
				if cmd == nil {
					t.Fatalf("%s: no command (%q)", name, c.status)
				}
				c.Update(crossWatchMsg{})
				if got := r.Activity(); got != activityBusy {
					t.Errorf("%s: %s while it runs", name, got)
				}
				if moved { // gone into a repository meanwhile
					c.gen++
					c.inner, c.into.cancel = bareModel(), func() {}
				}
				tracked := 0
				var run func(tea.Cmd)
				run = func(cmd tea.Cmd) {
					if cmd == nil {
						return
					}
					switch msg := cmd().(type) {
					case tea.BatchMsg:
						for _, x := range msg {
							run(x)
						}
					case crossTrackedMsg:
						tracked++
						c.Update(msg)
					}
				}
				run(cmd)
				if tracked != 1 || c.writes != 0 || r.Activity() != activityIdle {
					t.Errorf("%s, %s, moved %v: %d came back, %d running, %s", name, how, moved, tracked, c.writes, r.Activity())
				}
			}
		}
	}
}

// refreshWrites is a review whose Refresh ends with err.
type refreshWrites struct {
	noWrites
	err error
}

func (w refreshWrites) Refresh(context.Context, actor.Actor, string) ([]string, error) {
	return nil, w.err
}

// Reading the open change again writes: busy till it ended (or failed), once for each asked;
// and a place given is gone to as before (typing() does not see it).
func TestActivityRefresh(t *testing.T) {
	t.Parallel()
	for _, err := range []error{nil, errors.New("no")} {
		c, _, _ := remoteModel(t, nil)
		q, ch := fakeFixture()
		c.inner, c.into.cancel = fakeModel(q, ch), func() {}
		m := c.inner
		m.opt.Review = refreshWrites{err: err}
		if m.changeID == "" {
			m.changeID = "chg"
		}
		first, second := m.refreshThen(nil), m.refreshThen(nil)
		if got := c.activity(); got != activityBusy || c.typing() {
			t.Errorf("read again: %s, typing %v", got, c.typing())
		}
		giveInner(c, first())
		if got := c.activity(); got != activityBusy {
			t.Errorf("one of two ended: %s", got)
		}
		giveInner(c, second())
		if m.refreshing != 0 || c.activity() == activityBusy {
			t.Errorf("both ended (%v): %d, %s", err, m.refreshing, c.activity())
		}
	}
}

// The socket's word: busy before the view's first message and once it is closed; written on
// each way out of Update, the early one of a key dropped too, and the view need not run to
// be asked.
func TestActivityNoted(t *testing.T) {
	t.Parallel()
	r := NewRemote()
	if got := r.Activity(); got != activityBusy {
		t.Errorf("before the view: %s", got)
	}
	c, _, k := remoteModel(t, func(o *CrossOptions) { o.Remote = r })
	if got := r.Activity(); got != activityIdle {
		t.Errorf("on the dashboard: %s", got)
	}
	press2(c, "/")
	if got := r.Activity(); got != activityWriting {
		t.Errorf("a filter typed: %s", got)
	}
	press2(c, "esc")
	if got := r.Activity(); got != activityIdle {
		t.Errorf("closed: %s", got)
	}
	// A key dropped just after going to a place (Update's early way out).
	c.given.settleUntil = k.Now().Add(time.Second)
	c.after.busy = true
	press2(c, "j")
	if got := r.Activity(); got != activityBusy {
		t.Errorf("after a key dropped: %s", got)
	}
	c.after.busy, c.given.settleUntil = false, time.Time{}
	c.Update(crossWatchMsg{})
	c.mu.Lock() // (the view is in the middle of a message)
	if got := r.Activity(); got != activityIdle {
		t.Errorf("at rest: %s", got)
	}
	c.mu.Unlock()
	c.Close()
	if got := r.Activity(); got != activityBusy {
		t.Errorf("closed: %s", got)
	}
	c.Update(crossWatchMsg{}) // (a message still on its way)
	if got := r.Activity(); got != activityBusy {
		t.Errorf("a message after the end: %s", got)
	}
}

// The outbox sent behind the dashboard, as the TUI opened in a repository does on starting:
// busy till it ended.
func TestActivitySendingBehind(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c := h.c
	c.opt.Remote = NewRemote()
	cmd := c.wrapHere(c.here.send())
	c.Update(crossWatchMsg{})
	if got := c.opt.Remote.Activity(); got != activityBusy || c.inner != nil {
		t.Fatalf("while it sends: %s", got)
	}
	runAll(c, cmd)
	if got := c.opt.Remote.Activity(); got != activityIdle {
		t.Errorf("sent: %s", got)
	}
}
