package tui

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
)

// The attacks on a place given through the socket (tui-open design-tui.md 1・4・5 章): the
// edges of the waits, what is refused while busy, and what is kept.

// The edges of 2 seconds (a key), 1 second (gone to), 1.5 seconds (late): the wait is
// "less than", so the very edge goes.
func TestAttackRemoteEdges(t *testing.T) {
	t.Parallel()
	// A key exactly remoteBusy ago: gone to; a millisecond less: kept.
	for d, want := range map[time.Duration]string{
		remoteBusy:                        remoteOpened,
		remoteBusy - time.Millisecond:     remoteHeld,
		remoteBusy + time.Millisecond:     remoteOpened,
		time.Duration(0):                  remoteHeld,
		remoteBusy - 100*time.Millisecond: remoteHeld,
		remoteBusy + 24*time.Hour:         remoteOpened,
	} {
		c, _, k := remoteModel(t, nil)
		press2(c, "j")
		k.add(d)
		if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != want {
			t.Errorf("key %v ago = %q, want %s", d, got.state, want)
		}
	}
	// Gone to exactly remoteAgain ago: the next goes; a millisecond less it is kept.
	for d, want := range map[time.Duration]string{
		remoteAgain:                    remoteOpened,
		remoteAgain - time.Millisecond: remoteHeld,
		0:                              remoteHeld,
	} {
		c, _, k := remoteModel(t, nil)
		if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != remoteOpened {
			t.Fatalf("first = %+v", got)
		}
		k.add(d)
		if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != want {
			t.Errorf("gone to %v ago = %q, want %s", d, got.state, want)
		}
	}
	// A place that reached the view exactly remoteLate after it was given: gone to.
	for d, want := range map[time.Duration]string{
		remoteLate:                    remoteOpened,
		remoteLate + time.Millisecond: remoteHeld,
		0:                             remoteOpened,
		-time.Hour:                    remoteOpened, // (stamped ahead of the view's clock)
	} {
		c, _, k := remoteModel(t, nil)
		if got := give(c, remoteChange, "cli", false, k.Now().Add(-d)); got.state != want {
			t.Errorf("given %v ago = %q, want %s", d, got.state, want)
		}
	}
}

// Keys and clicks are dropped for remoteSettle after going: the very end is not.
func TestAttackRemoteSettleEdges(t *testing.T) {
	t.Parallel()
	for d, dropped := range map[time.Duration]bool{
		0:                               true,
		remoteSettle - time.Millisecond: true,
		remoteSettle:                    false,
		remoteSettle + time.Millisecond: false,
	} {
		c, _, k := remoteModel(t, nil)
		give(c, remoteChange, "cli", false, time.Time{})
		k.add(d)
		if got := c.noteInput(tea.KeyPressMsg{Code: 'j', Text: "j"}); got != dropped {
			t.Errorf("a key %v after going: dropped %v, want %v", d, got, dropped)
		}
		if got := c.noteInput(tea.MouseClickMsg{}); got != dropped {
			t.Errorf("a click %v after going: dropped %v, want %v", d, got, dropped)
		}
		if got := c.noteInput(tea.MouseWheelMsg{}); got != dropped {
			t.Errorf("a wheel %v after going: dropped %v, want %v", d, got, dropped)
		}
		if c.noteInput(tea.FocusMsg{}) {
			t.Errorf("the focus %v after going was dropped", d)
		}
	}
	// A place kept (held) or refused does not start a settle: the next key is taken.
	c, _, _ := remoteModel(t, nil)
	give(c, remoteChange, "mcp:claude", false, time.Time{})
	give(c, "nope", "cli", false, time.Time{})
	if c.noteInput(tea.KeyPressMsg{Code: 'j', Text: "j"}) {
		t.Error("a key was dropped after a place only kept")
	}
}

// Dropped keys still count as the user's use (the last key, the last input).
func TestAttackRemoteDroppedKeyCounts(t *testing.T) {
	t.Parallel()
	r := NewRemote()
	c, _, k := remoteModel(t, nil)
	give(c, remoteChange, "cli", false, time.Time{})
	c.opt.Remote = r // (after: with a socket the view's commands wait for its places)
	k.add(100 * time.Millisecond)
	before := c.lastKey
	if !c.noteInput(tea.KeyPressMsg{Code: 'j', Text: "j"}) {
		t.Fatal("not dropped")
	}
	if !c.lastKey.After(before) {
		t.Error("a dropped key was not counted as the last key")
	}
	if _, _, last := r.Info(); last.IsZero() {
		t.Error("a dropped key was not counted as the last input")
	}
}

// Refusals come before the wait: a bad place, another repository's or one not registered
// is refused even while the user types, and keeps nothing.
func TestAttackRemoteRefusesWhileBusy(t *testing.T) {
	t.Parallel()
	for target, want := range map[string]string{
		"nope":       remoteBadTarget,
		"acme/zzz#1": remoteNotRegistered,
		"acme/web#1": remoteOtherRepo,
	} {
		c, _, _ := remoteModel(t, func(o *CrossOptions) {
			if want == remoteOtherRepo {
				o.StartRepo = "api"
			}
		})
		c.dash.typing = true
		press2(c, "j")
		if got := give(c, target, "cli", false, time.Time{}); got.refusal != want || got.state != "" {
			t.Errorf("%q = %+v, want %s", target, got, want)
		}
		if c.arrived != nil {
			t.Errorf("%q was kept", target)
		}
	}
}

// What is kept: the last of them, only by a place that was kept; a refusal leaves it as it
// was and going to one drops it. A place only kept is not "gone to".
func TestAttackRemoteKept(t *testing.T) {
	t.Parallel()
	c, log, k := remoteModel(t, nil)
	if got := give(c, remoteChange, "mcp:a", false, time.Time{}); got.state != remoteHeld {
		t.Fatalf("%+v", got)
	}
	first := c.arrived
	if first == nil || first.from != "mcp:a" {
		t.Fatalf("kept %+v", first)
	}
	if got := give(c, "acme/zzz#1", "cli", false, time.Time{}); got.refusal != remoteNotRegistered {
		t.Fatalf("%+v", got)
	}
	if c.arrived != first {
		t.Error("a refusal changed what was kept")
	}
	k.add(time.Second)
	if got := give(c, "acme/api#7", "mcp:b", false, time.Time{}); got.state != remoteHeld {
		t.Fatalf("%+v", got)
	}
	if c.arrived == first || c.arrived.from != "mcp:b" || c.arrived.at.Number != 7 {
		t.Errorf("the last was not the one kept: %+v", c.arrived)
	}
	if len(log.got()) != 0 {
		t.Errorf("went into %v", log.got())
	}
	// Kept places do not start the "gone to" wait: a user's own (cli) goes at once.
	if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != remoteOpened {
		t.Errorf("after kept ones = %+v", got)
	}
	if c.arrived != nil {
		t.Errorf("what was kept stays after going to a place: %+v", c.arrived)
	}
}

// An approval place is kept while an approval is on show, a plain place is not; and both
// are gone to otherwise.
func TestAttackRemoteApprovalOnShow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		approval bool
		want     string
	}{{true, remoteHeld}, {false, remoteOpened}} {
		c, _, _ := remoteModel(t, nil)
		c.dashTo(readmodel.DashApprovals)
		if got := give(c, remoteChange, "cli", tc.approval, time.Time{}); got.state != tc.want {
			t.Errorf("approval %v on section 4 = %q, want %s", tc.approval, got.state, tc.want)
		}
	}
	c, _, _ := remoteModel(t, nil)
	if got := give(c, remoteChange, "cli", true, time.Time{}); got.state != remoteOpened {
		t.Errorf("approval off section 4 = %+v", got)
	}
}

// The TUI says where it started, as the registration was read (design.md 3.2).
func TestAttackRemoteInfoPlace(t *testing.T) {
	t.Parallel()
	r := NewRemote()
	c, _, _ := remoteModel(t, func(o *CrossOptions) { o.Remote, o.StartRepo = r, "api" })
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if in, sc, _ := r.Info(); !in || sc != "acme/api" {
		t.Errorf("Info = %v %q", in, sc)
	}
	r2 := NewRemote()
	remoteModel(t, func(o *CrossOptions) { o.Remote = r2 })
	if in, sc, _ := r2.Info(); in || sc != "" {
		t.Errorf("outside a repository: %v %q", in, sc)
	}
}

// The last input moves once a second at most, and never stays zero after one.
func TestAttackRemoteInputOncePerSecond(t *testing.T) {
	t.Parallel()
	r := NewRemote()
	base := time.Unix(1_800_000_000, 0)
	r.input(base)
	r.input(base.Add(900 * time.Millisecond))
	if _, _, last := r.Info(); !last.Equal(base) {
		t.Errorf("moved within the second: %v", last)
	}
	r.input(base.Add(time.Second))
	if _, _, last := r.Info(); !last.Equal(base.Add(time.Second)) {
		t.Errorf("not moved after a second: %v", last)
	}
}

// Many callers at once: each is answered (opened by the view, or queued when replaced or
// late), none hangs, the race detector quiet.
func TestAttackRemoteDeliverConcurrent(t *testing.T) {
	t.Parallel()
	r := NewRemote()
	r.wait = 300 * time.Millisecond
	stop := make(chan struct{})
	var taken atomic.Int32
	var viewWG sync.WaitGroup
	viewWG.Add(1)
	go func() { // the view
		defer viewWG.Done()
		for {
			select {
			case m := <-r.ch:
				taken.Add(1)
				m.reply <- remoteReply{state: remoteOpened}
			case <-stop:
				return
			}
		}
	}()
	var wg sync.WaitGroup
	var opened, queued, other atomic.Int32
	for i := range 60 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, ref := r.Deliver(RemotePlace{Target: "acme/api#1", Approval: i%2 == 0}, "cli", time.Now())
			switch {
			case st == remoteOpened && ref == "":
				opened.Add(1)
			case st == remoteQueued && ref == "":
				queued.Add(1)
			default:
				other.Add(1)
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(slow(10 * time.Second)):
		t.Fatal("a Deliver hung")
	}
	close(stop)
	viewWG.Wait()
	if other.Load() != 0 || opened.Load() != taken.Load() || opened.Load()+queued.Load() != 60 {
		t.Errorf("opened %d (taken %d), queued %d, other %d", opened.Load(), taken.Load(), queued.Load(), other.Load())
	}
}

// A place that waited in vain (queued already) and reaches the view later is answered
// without blocking the view, and its answer goes nowhere.
func TestAttackRemoteLateReply(t *testing.T) {
	t.Parallel()
	r := NewRemote()
	r.wait = 20 * time.Millisecond
	c, log, k := remoteModel(t, nil)
	if st, _ := r.Deliver(RemotePlace{Target: remoteChange, Approval: false}, "cli", k.Now()); st != remoteQueued {
		t.Fatalf("no view yet: %q", st)
	}
	m := <-r.ch
	done := make(chan struct{})
	go func() {
		_, cmd := c.Update(m)
		runAll(c, cmd)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(slow(5 * time.Second)):
		t.Fatal("the view blocked on a reply nobody waits for")
	}
	if c.movedAt.IsZero() {
		t.Errorf("a fresh place that was queued was not gone to (entered %v)", log.got())
	}
}
