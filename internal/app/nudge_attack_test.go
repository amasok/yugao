package app

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// lockedTargets is memTargets for calls from several goroutines.
type lockedTargets struct {
	mu sync.Mutex
	m  memTargets
}

func (l *lockedTargets) Target(c review.ChangeID) (NudgeTarget, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.m.Target(c)
}

func (l *lockedTargets) All() []NudgeTarget {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.m.All()
}

func (l *lockedTargets) Set(t NudgeTarget) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.m.Set(t)
}

func (l *lockedTargets) Forget(c review.ChangeID) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.m.Forget(c)
}

// Many goroutines tick at once while the TUI's other calls run: the line is put once. The
// fake terminal is not safe for concurrent use, so -race also sees two calls reaching it.
func TestAttackNudgeTicksPutOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 20 {
		targets := &lockedTargets{m: memTargets{}}
		f := newDesk(t, func(o *NudgeDeskOptions) { o.Targets = targets }, pane("w1:t1p1"))
		f.Start(nudgeHanded(), f.see)
		var wg sync.WaitGroup
		for range 6 {
			wg.Go(func() { f.Tick(ctx) })
			wg.Go(func() {
				f.Waiting(nudgeChange, NudgeHandOff)
				f.Picked(nudgeChange)
				f.Cancel(otherChange, NudgeHandOff)
				_ = f.Forget(otherChange)
			})
			wg.Go(func() { f.Choices(ctx, nudgeHanded(), true) })
			wg.Go(func() { f.View(ctx, nudgeHanded()) })
		}
		wg.Wait()
		if n := len(f.panes.puts); n != 1 {
			t.Fatalf("put %d times: %q", n, f.panes.puts)
		}
	}
}

// Stop and Start race the calls that put: once Stop is done, nothing more is put.
func TestAttackNudgeNothingAfterStop(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 30 {
		targets := &lockedTargets{m: memTargets{}}
		f := newDesk(t, func(o *NudgeDeskOptions) { o.Targets = targets }, pane("w1:t1p1"))
		shown := f.View(ctx, nudgeHanded())
		var wg sync.WaitGroup
		wg.Go(func() { f.Start(nudgeHanded(), f.see) })
		wg.Go(func() { f.Tick(ctx) })
		wg.Go(func() { f.Paste(ctx, shown, f.see) })
		wg.Go(func() { f.Start(requested(), f.see) })
		wg.Go(func() { f.Stop() })
		wg.Wait()
		n := len(f.panes.puts)
		f.Start(nudgeNumbered(1), f.see)
		f.tick(time.Minute)
		if got, _ := f.Paste(ctx, f.View(ctx, nudgeHanded()), f.see); got.Why != NudgeChanged {
			t.Fatalf("y after Stop: %+v", got)
		}
		if len(f.panes.puts) != n {
			t.Fatalf("put after Stop: %q", f.panes.puts)
		}
	}
}

// While NudgeAlone is false, and with "submit" whatever it is, nothing is put by itself,
// whichever way the line's turn comes.
func TestAttackNudgeAloneOffOnEveryWay(t *testing.T) {
	t.Parallel()
	settings := map[string]func(*NudgeDeskOptions){
		"paste, not alone":  func(o *NudgeDeskOptions) { o.Alone, o.Enter = false, false },
		"submit, not alone": func(o *NudgeDeskOptions) { o.Alone, o.Enter = false, true },
		"submit, alone":     func(o *NudgeDeskOptions) { o.Alone, o.Enter = true, true },
	}
	for name, do := range map[string]func(f *deskFix){
		"free at once": func(f *deskFix) {},
		"done":         func(f *deskFix) { f.panes.at("w1:t1p1").Status = PaneDone },
		"after work": func(f *deskFix) {
			f.panes.at("w1:t1p1").Status = PaneWorking
			f.tick(0)
			f.panes.at("w1:t1p1").Status = PaneIdle
		},
		"moved while waited for": func(f *deskFix) {
			f.panes.at("w1:t1p1").Status = PaneWorking
			f.tick(0)
			p := f.panes.at("w1:t1p1")
			p.ID, p.Status = "w1:t9p9", PaneIdle
		},
		"picked": func(f *deskFix) {
			f.targets[nudgeChange] = NudgeTarget{Change: nudgeChange, Kind: "herdr", Server: "/run/h.sock",
				Terminal: "term-w1-t1p1", Agent: "claude", Group: 100, Folder: "/src/api"}
		},
		"held, then not taken": func(f *deskFix) {
			f.watches = []Watch{waits(WatchViaReview, nudgeAt(-30), nil)}
		},
		"after a question": func(f *deskFix) {
			for _, s := range []PaneStatus{PaneWorking, PaneBlocked, PaneWorking} {
				f.panes.at("w1:t1p1").Status = s
				f.tick(5 * time.Second)
			}
			f.panes.at("w1:t1p1").Status = PaneIdle
		},
		"a request": func(f *deskFix) { f.Cancel(nudgeChange, NudgeHandOff); f.Start(requested(), f.see) },
	} {
		for set, change := range settings {
			t.Run(name+", "+set, func(t *testing.T) {
				t.Parallel()
				f := newDesk(t, change, pane("w1:t1p1"))
				f.Start(nudgeHanded(), f.see)
				do(f)
				var news []string
				for range 8 {
					if s := f.tick(5 * time.Second); s != "" {
						news = append(news, s)
					}
				}
				if len(f.panes.puts) != 0 {
					t.Errorf("put %q", f.panes.puts)
				}
				if len(news) == 0 || news[len(news)-1][:len(NudgeByHand)] != string(NudgeByHand) {
					t.Errorf("news %q", news)
				}
			})
		}
	}
}

// The agent leaves the folder between the choice of the screen and the last look.
func TestAttackNudgeFolderChangesAtTheLastLook(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		picked bool
		want   string
	}{"nearest": {false, "folder_out w1:t1p1"}, "picked": {true, "gone w1:t1p1"}} {
		f := newDesk(t, nil, pane("w1:t1p1"))
		if tc.picked {
			f.targets[nudgeChange] = NudgeTarget{Change: nudgeChange, Kind: "herdr", Server: "/run/h.sock",
				Terminal: "term-w1-t1p1", Agent: "claude", Group: 100, Folder: "/src/api"}
		}
		f.panes.onLook = func() { f.panes.at("w1:t1p1").FrontCwd = "/src/api/inner" }
		f.Start(nudgeHanded(), f.see)
		f.want(name, f.tick(0), tc.want)
		if len(f.panes.puts) != 0 {
			t.Errorf("%s: put %q", name, f.panes.puts)
		}
	}
}

// What others chose (the branch, folders, the repository's name, the request's id) never
// reaches the terminal.
func TestAttackNudgeLineHoldsNoOnesWords(t *testing.T) {
	t.Parallel()
	const evil = "y\r\n$(x) `x` ; 1\x1b[201~\u202e"
	for _, kind := range []NudgeAsk{nudgeHanded(), requested()} {
		f := newDesk(t, nil, pane("w1:t1p1", func(p *Pane) { p.Label, p.Name, p.Title = evil, evil, evil }))
		a := kind
		a.Branch, a.Worktree, a.Scope, a.Request = evil, evil, evil, evil
		f.Start(a, f.see)
		f.tick(0)
		want, err := NudgeText(i18n.Default(), kind, false)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(f.panes.puts, []string{"paste /run/h.sock w1:t1p1 " + want}) {
			t.Errorf("%s: put %q", kind.Kind, f.panes.puts)
		}
	}
}

// A wait's times from a clock ahead of yugao's neither hold the line back for ever nor
// count as taken.
func TestAttackNudgeNextClockAhead(t *testing.T) {
	t.Parallel()
	ahead := 24 * 365 * 3600
	for name, w := range map[string]Watch{
		"began ahead": waits(WatchViaReview, nudgeAt(ahead), nil),
		"ended ahead": waits(WatchViaReview, nudgeAt(-30), endedAt(nudgeAt(ahead), true)),
		"given ahead": waits(WatchViaReview, nudgeAt(-600), func(w *Watch) {
			w.Ended, w.Idle, w.Got = nudgeAt(-500), true, nudgeAt(ahead)
		}),
	} {
		if step, until := NudgeNext(nudgeHanded(), NudgeLook{}, []Watch{w}, nudgeAt(1)); step != NudgeStepPaste {
			t.Errorf("%s: step %d until %v", name, step, until)
		}
	}
}
