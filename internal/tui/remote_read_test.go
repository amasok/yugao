package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// A place the view went to by itself (`yugao tui open`): nothing is marked read till the
// user's first key (#255).

const (
	readChange = "chg_fake0000001" // fakeFixture's
	readTarget = "acme/api:" + readChange
)

// pumpCross runs cmd and all that it brings back, going into a repository included.
func pumpCross(c *CrossModel, cmd tea.Cmd) {
	var run func(cmd tea.Cmd, depth int)
	run = func(cmd tea.Cmd, depth int) {
		if cmd == nil || depth > 40 {
			return
		}
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, x := range msg {
				run(x, depth+1)
			}
		default:
			_, next := c.Update(msg)
			run(next, depth+1)
		}
	}
	run(cmd, 0)
}

// remoteReadModel is remoteModel whose api opens the fake change, with two says of an
// agent's not read; last is the later's time.
func remoteReadModel(t *testing.T) (c *CrossModel, k *remoteClock, ch *fakeChange, seen *fakeSeen, last time.Time) {
	t.Helper()
	q, ch := fakeFixture()
	seen = &fakeSeen{q: q}
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	last = at.Add(time.Minute)
	ch.msgs = []readmodel.Message{
		{ID: "msg_1", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say", Body: "見ました", CreatedAt: at},
		{ID: "msg_2", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say", Body: "直しました", CreatedAt: last},
	}
	ch.ov.Unread = 2
	c, _, k = remoteModel(t, func(o *CrossOptions) {
		o.Cross = &hereCross{rows: []readmodel.CrossRow{xrow("api", readChange, "user")}} // read again on leaving
		o.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
			opt := q.options()
			opt.Seen, opt.Poll, opt.SyncPoll = seen, -1, -1
			return opt, func() error { return nil }, nil
		}
	})
	givePeek(c, peekOf{name: "api", repo: okRepo("api", xrow("api", readChange, "user"))})
	return c, k, ch, seen, last
}

// openRead gives readTarget with tab from cli, and runs all it starts.
func openRead(t *testing.T, c *CrossModel, tab string) {
	t.Helper()
	got, cmd := giveTab(c, readTarget, tab, "cli")
	if got.state != remoteOpened {
		t.Fatalf("answer %+v", got)
	}
	pumpCross(c, cmd)
	if c.inner == nil || c.inner.changeID != readChange || c.inner.ov == nil {
		t.Fatal("the change is not open")
	}
}

func pressCross(c *CrossModel, key string) {
	_, cmd := c.Update(keyMsg(key))
	pumpCross(c, cmd)
}

func TestRemoteReadsOnFirstKey(t *testing.T) {
	t.Parallel()
	c, k, ch, seen, last := remoteReadModel(t)
	openRead(t, c, "agent")
	if !onTop[*agentTab](c.inner) || !c.inner.convHere() {
		t.Fatal("the agent tab is not on show with its conversation")
	}
	// Messages of its own, the focus, and a key dropped just after the move are no key.
	pumpCross(c, c.wrap(c.gen, c.inner.reload()))
	c.Update(tea.FocusMsg{})
	pressCross(c, "j")
	if len(seen.reads) != 0 || len(seen.heads) != 0 {
		t.Fatalf("marked before a key: read %v, heads %v", seen.reads, seen.heads)
	}
	if c.inner.ov.Unread != 2 || !strings.Contains(crossScreen(c), "未読 2") {
		t.Errorf("the unread count is gone (%d):\n%s", c.inner.ov.Unread, crossScreen(c))
	}
	k.add(time.Second)
	pressCross(c, "j")
	if len(seen.reads) != 1 || !seen.reads[0].Equal(last) || !slices.Equal(seen.heads, []string{readChange}) {
		t.Fatalf("after a key: read %v, heads %v", seen.reads, seen.heads)
	}
	if strings.Contains(crossScreen(c), "未読") {
		t.Errorf("still unread:\n%s", crossScreen(c))
	}
	// From then on as ever: what comes is read with no key.
	next := last.Add(time.Minute)
	ch.msgs = append(ch.msgs, readmodel.Message{ID: "msg_3", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say",
		Body: "もう 1 つ", CreatedAt: next})
	pumpCross(c, c.wrap(c.gen, tea.Batch(c.inner.reload(), c.inner.loadConv())))
	if len(seen.reads) != 2 || !seen.reads[1].Equal(next) {
		t.Errorf("a later say: read %v", seen.reads)
	}
}

// The first key leaves the screen: what was on show is read all the same.
func TestRemoteReadsOnEsc(t *testing.T) {
	t.Parallel()
	c, k, _, seen, last := remoteReadModel(t)
	openRead(t, c, "agent")
	k.add(time.Second)
	pressCross(c, "esc")
	if len(seen.reads) != 1 || !seen.reads[0].Equal(last) || len(seen.heads) != 1 {
		t.Errorf("read %v, heads %v", seen.reads, seen.heads)
	}
}

// The same on the screen of the repository the TUI started in, which is never made anew:
// what a visit from outside left does not come to the next one.
func TestRemoteReadsHere(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c := h.c
	q, ch := fakeFixture()
	seen := &fakeSeen{q: q}
	ch.msgs = []readmodel.Message{{ID: "msg_1", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say", Body: "見ました",
		CreatedAt: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)}}
	h.q.changes, c.here.opt.Seen = q.changes, seen
	seen.q = h.q
	h.cross.rows = []readmodel.CrossRow{xrow("api", readChange, "user")}
	pumpCross(c, c.loadReg())

	openRead(t, c, "agent")
	if c.inner != c.here || len(seen.reads) != 0 || len(seen.heads) != 0 {
		t.Fatalf("here %v: marked before a key: read %v, heads %v", c.inner == c.here, seen.reads, seen.heads)
	}
	c.given.settleUntil = time.Time{}
	pressCross(c, "esc")
	if len(seen.reads) != 1 || len(seen.heads) != 1 {
		t.Errorf("after a key: read %v, heads %v", seen.reads, seen.heads)
	}
	if c.here.unlooked || c.here.headLater != "" {
		t.Errorf("left on its screen: %v %q", c.here.unlooked, c.here.headLater)
	}
}

// ctrl+o as the first key goes to the place kept meanwhile: no write of its own holds it.
func TestRemoteUnlookedCtrlO(t *testing.T) {
	t.Parallel()
	c, k, _, _, _ := remoteReadModel(t)
	openRead(t, c, "agent")
	k.add(3 * time.Second)
	if got, _ := giveTab(c, readTarget, "", "mcp:claude"); got.state != remoteHeld {
		t.Fatalf("%+v", got)
	}
	_, cmd := c.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	if c.given.kept != nil {
		t.Fatal("ctrl+o did not go to the place kept")
	}
	pumpCross(c, cmd)
	if c.given.unlooked || c.inner == nil || c.inner.unlooked {
		t.Error("gone to by the user's key, but not taken as looked at")
	}
}

// ctrl+o with no place kept is a key as any other; the answer of the y/N asked of a place
// starts no write on the screen it may leave.
func TestRemoteUnlookedOtherKeys(t *testing.T) {
	t.Parallel()
	c, k, _, seen, _ := remoteReadModel(t)
	openRead(t, c, "agent")
	k.add(3 * time.Second)
	_, cmd := c.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	pumpCross(c, cmd)
	if len(seen.reads) != 1 || len(seen.heads) != 1 {
		t.Errorf("ctrl+o with nothing kept: read %v, heads %v", seen.reads, seen.heads)
	}

	c, k, _, _, _ = remoteReadModel(t)
	openRead(t, c, "agent")
	k.add(3 * time.Second)
	in := c.inner
	c.given.ask = &remoteAskState{a: remoteArrived{at: StartAt{Approvals: true}, when: k.Now()}, since: k.Now().Add(-time.Second)}
	c.Update(keyMsg("y"))
	if c.inner != nil || in.inflight != 0 {
		t.Errorf("y: left %v with %d writes running", c.inner == nil, in.inflight)
	}
}

// A place gone to by the user's ctrl+o, and a change the user opened, are read at once.
func TestRemoteReadsAtOnceByUser(t *testing.T) {
	t.Parallel()
	c, k, _, seen, _ := remoteReadModel(t)
	if got, _ := giveTab(c, readTarget, "agent", "mcp:claude"); got.state != remoteHeld {
		t.Fatalf("%+v", got)
	}
	k.add(3 * time.Second)
	_, cmd := c.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	pumpCross(c, cmd)
	if len(seen.reads) != 1 || len(seen.heads) != 1 {
		t.Errorf("ctrl+o: read %v, heads %v", seen.reads, seen.heads)
	}
}

// Opened from outside on the diff (the preview's tab), the agent's thread under the cursor
// is not marked seen before a key either.
func TestUnlookedSeesNoThread(t *testing.T) {
	t.Parallel()
	q, ch := fakeFixture()
	ch.ov.Threads = []readmodel.Thread{fakeLineThread("th_agent", "a.go", "RIGHT", 3, 3,
		fakeComment("cm_1", actor.Actor("agent:mcp:claude"), "ここは直した方がよい"))}
	m := fakeModel(q, ch)
	of := &m.ov.Threads[0]
	of.Role, of.Unseen, of.Talk = "agent", true, &readmodel.ThreadTalk{State: "open"}
	seen := &fakeSeen{q: q}
	m.opt.Seen = seen
	m.dview.build(m)
	m.dview.setOpen(m, "th_agent", true)
	m.dview.build(m)
	m.dview.cursor = slices.IndexFunc(m.dview.rows, func(r row) bool { return r.inThread() })
	if m.dview.cursor < 0 {
		t.Fatal("no thread in the diff")
	}
	m.unlooked = true
	if m.markShown() != nil {
		t.Error("marked before a key")
	}
	m.unlooked = false
	if m.markShown() == nil {
		t.Error("not marked after it")
	}
}
