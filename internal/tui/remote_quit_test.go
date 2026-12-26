package tui

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// The TUI closed from outside (#308, openspec/changes/archive/2026-12-24-tui-quit design.md 3.3・3.4 章).

// askQuit gives the view a request to close till until, as the socket does, and returns its
// answer (nil: none) and the command it left.
func askQuit(c *CrossModel, until time.Time) (*quitReply, tea.Cmd) {
	return giveQuit(c, quitMsg{until: until, state: new(atomic.Int32), reply: make(chan quitReply, 1)})
}

func giveQuit(c *CrossModel, q quitMsg) (*quitReply, tea.Cmd) {
	_, cmd := c.Update(q)
	select {
	case a := <-q.reply:
		return &a, cmd
	default:
		return nil, cmd
	}
}

// quitModel is remoteModel with a socket's side.
func quitModel(t *testing.T) (*CrossModel, *Remote, *remoteClock) {
	t.Helper()
	r := NewRemote()
	c, _, k := remoteModel(t, func(o *CrossOptions) { o.Remote = r })
	return c, r, k
}

// stillWaits checks that the view waits for the next one by cmd, what a request to close left
// when the TUI stayed: a place given reaches it, and another request to close after that.
func stillWaits(t *testing.T, name string, r *Remote, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatalf("%s: nothing waits for the next one", name)
	}
	r.ch <- remoteMsg{target: "acme/api#1", reply: make(chan remoteReply, 1)}
	if m, ok := cmd().(remoteMsg); !ok || m.target != "acme/api#1" {
		t.Errorf("%s: the next place came as %#v", name, m)
	}
	got := make(chan tea.Msg, 1)
	go func() { got <- r.next(context.Background())() }()
	r.quits <- quitMsg{}
	if _, ok := (<-got).(quitMsg); !ok {
		t.Errorf("%s: the next request to close did not come", name)
	}
}

func TestQuitIdle(t *testing.T) {
	t.Parallel()
	c, r, k := quitModel(t)
	a, cmd := askQuit(c, k.Now().Add(time.Second))
	if a == nil || !a.closing || a.why != "" || !quits(cmd) || !c.quitting || c.after.moving {
		t.Fatalf("answer %+v, quitting %v, moving %v", a, c.quitting, c.after.moving)
	}
	// Every request after it is answered closing, with the word busy too (closed already).
	c.Close()
	if closing, why := r.Quit(time.Now().Add(-time.Second)); !closing || why != "" || r.Activity() != activityBusy {
		t.Errorf("a second one: %v %q", closing, why)
	}
	// Used 2 seconds ago: closed.
	c, _, k = quitModel(t)
	press2(c, "j")
	k.add(remoteBusy)
	if a, _ := askQuit(c, k.Now().Add(time.Second)); a == nil || !a.closing {
		t.Errorf("2 seconds after a key: %+v", a)
	}
	// The terminal's focus is no use of it.
	c, _, k = quitModel(t)
	c.Update(tea.FocusMsg{})
	if a, _ := askQuit(c, k.Now().Add(time.Second)); a == nil || !a.closing {
		t.Errorf("the focus: %+v", a)
	}
}

// behind is the screen of the repository started in, put behind c's dashboard.
func behind(c *CrossModel) *Model {
	c.opt.Here, c.here = &HereRepo{Key: "/r/here", Registered: func() bool { return true }}, bareModel()
	return c.here
}

// When the TUI stays, nothing of what it shows changes, and it waits for the next one.
func TestQuitStays(t *testing.T) {
	t.Parallel()
	use := func(msg tea.Msg) func(c *CrossModel, k *remoteClock) {
		return func(c *CrossModel, k *remoteClock) {
			c.Update(msg)
			k.add(remoteBusy - time.Millisecond)
		}
	}
	for name, tc := range map[string]struct {
		set   func(c *CrossModel, k *remoteClock)
		until time.Duration
		want  string
	}{
		"writing":                {func(c *CrossModel, k *remoteClock) { press2(c, "/"); press2(c, "a"); k.add(time.Minute) }, time.Second, activityWriting},
		"sending behind":         {func(c *CrossModel, _ *remoteClock) { behind(c).sending = true }, time.Second, activityBusy},
		"to leave the work tree": {func(c *CrossModel, _ *remoteClock) { behind(c).moveOut = true }, time.Second, activityBusy},
		"both":                   {func(c *CrossModel, _ *remoteClock) { c.confirm, c.syncBusy = &confirmState{}, true }, time.Second, activityWriting},
		"busy, a key just now":   {func(c *CrossModel, _ *remoteClock) { press2(c, "j"); c.syncBusy = true }, time.Second, activityBusy},
		"a key":                  {use(keyMsg("j")), time.Second, quitWhyInput},
		"a paste":                {use(tea.PasteMsg{Content: "x"}), time.Second, quitWhyInput},
		"a click":                {use(tea.MouseClickMsg{}), time.Second, quitWhyInput},
		"the wheel":              {use(tea.MouseWheelMsg{}), time.Second, quitWhyInput},
		"a key dropped":          {func(c *CrossModel, k *remoteClock) { c.given.settleUntil = k.Now().Add(time.Second); press2(c, "j") }, time.Second, quitWhyInput},
		"just past its time":     {func(*CrossModel, *remoteClock) {}, 0, quitWhyMute},
		"long past its time":     {func(*CrossModel, *remoteClock) {}, -time.Minute, quitWhyMute},
	} {
		c, r, k := quitModel(t)
		tc.set(c, k)
		c.given.kept = nil
		before, status := c.render(), c.status
		a, cmd := askQuit(c, k.Now().Add(tc.until))
		if a == nil || a.closing || a.why != tc.want {
			t.Errorf("%s: %+v, want %s", name, a, tc.want)
		}
		if c.quitting || c.after.moving || r.isEnding() || c.given.kept != nil || c.given.ask != nil || c.status != status {
			t.Errorf("%s: changed: quitting %v, moving %v, arrived %v, status %q", name, c.quitting, c.after.moving, c.given.kept, c.status)
		}
		if after := c.render(); after != before {
			t.Errorf("%s: the screen changed\n%s\n---\n%s", name, before, after)
		}
		stillWaits(t, name, r, cmd)
	}
}

// Once it decided to close, no message starts anything: the keys and the paste that come
// before the end open no input, and a work tree to leave does not open it elsewhere.
func TestQuitDropsWhatComesAfter(t *testing.T) {
	t.Parallel()
	c, _, k := quitModel(t)
	if a, _ := askQuit(c, k.Now().Add(time.Second)); a == nil || !a.closing {
		t.Fatalf("%+v", a)
	}
	for _, msg := range []tea.Msg{keyMsg("/"), tea.PasteMsg{Content: "abc"}, keyMsg("a"), tea.MouseClickMsg{},
		remoteMsg{target: "acme/api#1", reply: make(chan remoteReply, 1)}} {
		if _, cmd := c.Update(msg); cmd != nil {
			t.Errorf("%T started something", msg)
		}
	}
	if c.activity() != activityIdle || c.given.kept != nil || c.start != nil {
		t.Errorf("after the decision: %s, %v, %v", c.activity(), c.given.kept, c.start)
	}
	behind(c).moveOut = true
	if _, cmd := c.Update(crossWatchMsg{}); cmd != nil || c.after.moving {
		t.Errorf("it moves: %v", c.after.moving)
	}
}

// A request withdrawn closes nothing when it reaches the view later, on time or not.
func TestQuitWithdrawn(t *testing.T) {
	t.Parallel()
	c, r, k := quitModel(t)
	q := quitMsg{until: k.Now().Add(time.Hour), state: new(atomic.Int32), reply: make(chan quitReply, 1)}
	q.state.Store(quitWithdrawn)
	a, cmd := giveQuit(c, q)
	if a != nil || c.quitting || r.isEnding() {
		t.Errorf("withdrawn: %+v, quitting %v", a, c.quitting)
	}
	stillWaits(t, "withdrawn", r, cmd)

	// Taken off the channel, and the view busy past its time.
	got := make(chan tea.Msg, 1)
	go func() { got <- c.remoteWait()() }()
	closing, why := r.Quit(time.Now().Add(50 * time.Millisecond))
	if closing || why != quitWhyMute {
		t.Errorf("= %v %q", closing, why)
	}
	c.Update(<-got)
	if c.quitting {
		t.Error("closed after it was answered not_answering")
	}
	// Nobody waits at all: nothing of it is left for the view that waits next.
	if closing, why := r.Quit(time.Now().Add(20 * time.Millisecond)); closing || why != quitWhyMute {
		t.Errorf("nobody: %v %q", closing, why)
	}
	select {
	case q := <-r.quits:
		t.Errorf("left: %+v", q)
	default:
	}
}

// While $EDITOR has the terminal the view handles nothing: the word noted last is answered at
// once.
func TestQuitWithoutTheView(t *testing.T) {
	t.Parallel()
	r := NewRemote()
	start := time.Now()
	if closing, why := r.Quit(start.Add(time.Minute)); closing || why != activityBusy {
		t.Errorf("before the view: %v %q", closing, why)
	}
	for _, a := range []string{activityWriting, activityBusy} {
		r.setActivity(a)
		if closing, why := r.Quit(start.Add(time.Minute)); closing || why != a {
			t.Errorf("%s: %v %q", a, closing, why)
		}
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("waited %v", d)
	}
}

// The answer and what the view does are one: a request that reaches it as its time ends is
// answered closing when the TUI closes, and never otherwise. The time is the bubble's: the
// view comes to the request at each side of its end, and at the very moment.
func TestQuitRace(t *testing.T) {
	t.Parallel()
	const wait = time.Millisecond
	for name, tc := range map[string]struct {
		after  time.Duration // how long after it got the request the view handles it
		stall  time.Duration // how long it takes from looking at the clock to the answer
		closes bool
	}{
		"at once":                           {0, 0, true},
		"just before its time":              {wait - 1, 0, true},
		"decided before, answered after":    {wait - 1, wait, true},
		"at its time":                       {wait, 0, false}, // (the bubble's Sleep comes back after Quit withdrew it)
		"after its time":                    {wait + 1, 0, false},
		"long after, answered longer after": {5 * wait, wait, false},
	} {
		synctest.Test(t, func(t *testing.T) {
			for range 50 {
				r := NewRemote()
				var stall time.Duration
				now := func() time.Time {
					at := time.Now()
					synctest.Sleep(stall)
					stall = 0
					return at
				}
				c := NewCross(context.Background(), CrossOptions{Remote: r, Now: now, Poll: -1, Auto: -1, PlannedPoll: -1})
				c.Update(crossWatchMsg{})
				if r.Activity() != activityIdle {
					t.Fatalf("%s: not idle: %s", name, r.Activity())
				}
				var wg sync.WaitGroup
				wg.Go(func() {
					msg := r.next(context.Background())()
					synctest.Sleep(tc.after)
					stall = tc.stall
					c.Update(msg)
				})
				// Two at once: both are told the same end.
				type ans struct {
					closing bool
					why     string
				}
				until := time.Now().Add(wait)
				other := make(chan ans, 1)
				go func() { cl, why := r.Quit(until); other <- ans{cl, why} }()
				cl, why := r.Quit(until)
				second := <-other
				wg.Wait()
				c.mu.Lock()
				quitting := c.quitting
				c.mu.Unlock()
				if (cl || second.closing) != quitting || !cl && why != quitWhyMute {
					t.Fatalf("%s: answered %v %q and %+v, quitting %v", name, cl, why, second, quitting)
				}
				if quitting != tc.closes {
					t.Fatalf("%s: quitting %v", name, quitting)
				}
			}
		})
	}
}

// Two at once with time enough: one is decided by the view, the other told of it.
func TestQuitTwoAtOnce(t *testing.T) {
	t.Parallel()
	r := NewRemote()
	c, _, _ := remoteModel(t, func(o *CrossOptions) { o.Remote, o.Now = r, time.Now })
	until := time.Now().Add(10 * time.Second)
	got := make(chan bool, 2)
	for range 2 {
		go func() { closing, _ := r.Quit(until); got <- closing }()
	}
	c.Update(c.remoteWait()())
	if a, b := <-got, <-got; !a || !b {
		t.Errorf("closing: %v, %v", a, b)
	}
}

// The program itself ends as with q, without a question and without an error.
func TestQuitProgram(t *testing.T) {
	t.Parallel()
	r := NewRemote()
	c := NewCross(context.Background(), CrossOptions{Remote: r, Cross: &writeCross{}, Poll: -1, Auto: -1, PlannedPoll: -1})
	done := make(chan error, 1)
	go func() {
		_, err := tea.NewProgram(c, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutSignals()).Run()
		done <- err
	}()
	await.Until(t, "the view idle", func() bool { return r.Activity() == activityIdle })
	if closing, why := r.Quit(time.Now().Add(10 * time.Second)); !closing {
		t.Fatalf("stayed: %s", why)
	}
	select {
	case err := <-done:
		if err != nil || c.after.moving {
			t.Errorf("ended with %v, moving %v", err, c.after.moving)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("did not end")
	}
}

// The screen to send of the repository started in, left for the diff and then for the
// dashboard, keeps what was chosen on it: writing, till the user goes back and closes it.
func TestActivityKeptBehind(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c, id := h.c, "c1"
	c.opt.Remote = NewRemote()
	c.here.opt.Publish = &fakeSender{}
	h.q.changes = append(h.q.changes, &fakeChange{ov: readmodel.Overview{ID: id, Title: "題", State: "published", Role: "mine", PRNumber: 7,
		Threads: []readmodel.Thread{fakeLineThread("t1", "a.go", "RIGHT", 3, 3, fakeComment("q1", "github:rev", "?"))}}})
	enter := func() {
		t.Helper()
		givePeek(c, peekOf{name: hereKeyAPI, repo: readmodel.CrossRepo{Key: hereKeyAPI, Name: "api", Status: readmodel.CrossOK, ReadAt: reposNow,
			Rows: []readmodel.CrossRow{{Key: hereKeyAPI, Repo: "api", ChangeID: id, Title: "題", State: "draft", Updated: reposNow}}}})
		press2(c, "3", "enter")
		if c.inner != c.here || !onTop[*overviewView](c.here) {
			t.Fatalf("not in the change: %T", c.here.top())
		}
	}
	send := func() {
		t.Helper()
		press2(c, "S")
		if !onTop[*sendView](c.here) {
			t.Fatalf("no screen to send: %T (%q)", c.here.top(), c.here.status)
		}
	}
	enter()
	send()
	ss := toSendOf(c.here)
	c.here.picks().set(id, ss.list.Rows[0], false, false) // (what the user chose)
	runAll(c, c.wrapHere(ss.jump(c.here, &ss.list.Rows[0])))
	if c.here.toSendKept != ss {
		t.Fatalf("not left for the diff: %T", c.here.top())
	}
	for i := 0; i < 5 && c.inner != nil; i++ {
		press2(c, "esc")
	}
	if c.inner != nil {
		t.Fatalf("still inside: %T", c.here.top())
	}
	if got := c.opt.Remote.Activity(); got != activityWriting {
		t.Errorf("behind the dashboard: %s", got)
	}
	if a, _ := askQuit(c, c.opt.Now().Add(time.Second)); a == nil || a.closing || a.why != activityWriting {
		t.Errorf("closed: %+v", a)
	}
	// Gone back: the choice is there, and closing the screen loses it by the user's own key.
	enter()
	send()
	if toSendOf(c.here).list.Rows[0].Picked {
		t.Error("the choice was lost")
	}
	press2(c, "esc")
	if got := c.opt.Remote.Activity(); got != activityIdle {
		t.Errorf("closed inside: %s", got)
	}
	press2(c, "esc")
	if got := c.opt.Remote.Activity(); got != activityIdle || c.inner != nil {
		t.Errorf("back on the dashboard: %s", got)
	}
}
