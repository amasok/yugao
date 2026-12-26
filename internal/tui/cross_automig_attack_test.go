package tui

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the migration on opening (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md
// 3・4 章): what arrives while it waits to begin, and that it runs once.

// autoWorkCross answers the view's background work too, counting it.
type autoWorkCross struct {
	*autoCross
	others, syncs atomic.Int32
}

func (a *autoWorkCross) Others(context.Context) (readmodel.Others, error) {
	a.others.Add(1)
	return readmodel.Others{}, nil
}

func (a *autoWorkCross) SyncOwn(context.Context, actor.Actor, bool) (readmodel.CrossSync, error) {
	a.syncs.Add(1)
	return readmodel.CrossSync{}, nil
}

// autoWaiting is a view whose first reading ended while the sync of the user's own pull
// requests still runs: the migration has stopped the view's work and waits for it, and no
// store is being migrated.
func autoWaiting(t *testing.T, opt CrossOptions) *CrossModel {
	t.Helper()
	c := NewCross(context.Background(), opt)
	c.width, c.height = 140, 40
	c.syncBusy = true
	pumpCross(c, c.loadReg())
	if c.auto == nil || !c.auto.waiting {
		t.Fatalf("auto = %+v, want waiting for the view's work", c.auto)
	}
	return c
}

// ctrl+c before the first store is begun: nothing is being migrated, so nothing is
// (design.md 3 章: the one being migrated is finished, the rest are left).
func TestAttackAutoMigrateCtrlCWhileWaiting(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web"}, "api", "web")
	c := autoWaiting(t, f.options())
	_, cmd := c.Update(keyMsg("ctrl+c"))
	quit := pumpTillQuit(c, cmd)
	// The sync stopped comes back.
	_, cmd = c.Update(crossSyncMsg{})
	quit = pumpTillQuit(c, cmd) || quit
	if len(f.calls) != 0 {
		t.Errorf("migrated %q after ctrl+c, want nothing: no store was being migrated", f.called())
	}
	if !quit {
		t.Error("the TUI did not end")
	}
}

// The same for `yugao tui quit`.
func TestAttackAutoMigrateQuitWhileWaiting(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web"}, "api", "web")
	opt := f.options()
	opt.Remote = NewRemote()
	c := autoWaiting(t, opt)
	q := quitMsg{until: reposNow.Add(time.Hour), state: new(atomic.Int32), reply: make(chan quitReply, 1)}
	_, cmd := c.Update(q)
	quit := pumpTillQuit(c, cmd)
	_, cmd = c.Update(crossSyncMsg{})
	quit = pumpTillQuit(c, cmd) || quit
	if len(f.calls) != 0 {
		t.Errorf("migrated %q after a request to quit, want nothing", f.called())
	}
	if !quit {
		t.Error("the TUI did not end")
	}
}

// A place given from outside before the first reading ended (answered "opened") is not
// dropped by the migration beginning first: it is gone to, or said on the line why not, as
// without the setting.
func TestAttackAutoMigrateKeepsPlaceGivenBefore(t *testing.T) {
	t.Parallel()
	for name, auto := range map[string]bool{"without the setting": false, "with auto": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newAutoFake([]string{"api", "web"}, "web")
			opt := f.options()
			if !auto {
				opt.AutoMigrate = nil
			}
			c := NewCross(context.Background(), opt)
			c.width, c.height = 200, 40
			reply := make(chan remoteReply, 1)
			c.Update(remoteMsg{target: remoteChange, from: "cli", at: c.opt.Now(), reply: reply})
			if r := <-reply; r.state != remoteOpened || c.start == nil {
				t.Fatalf("answered %+v (start %v), want opened and to be gone to", r, c.start)
			}
			var during bool
			f.during = func(string) { during = c.start != nil || c.given.kept != nil }
			pumpCross(c, c.loadReg())
			said := strings.Contains(c.status, "という変更がありません")
			if for_ := c.given.kept != nil || during; !said && !for_ {
				t.Errorf("the place given is gone: status %q, start %v, kept %v", c.status, c.start, c.given.kept)
			}
		})
	}
}

// Only the first reading begins it: not the 5-minute reading, g, ctrl+r, the 2-second tick
// or coming back from a repository, whatever is of an older yugao by then.
func TestAttackAutoMigrateRunsOnce(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web", "docs"}, "api")
	f.each["api"] = AutoMigrated{Why: "失敗"}
	work := &autoWorkCross{autoCross: f.cross}
	opt := f.options()
	opt.Cross = work
	c := f.open(t, opt)
	if f.called() != "api" {
		t.Fatalf("migrated %q", f.called())
	}
	f.cross.set("docs", readmodel.CrossOlder)
	for _, msg := range []tea.Msg{crossAutoMsg{}, crossTickMsg{}, keyMsg("g"), keyMsg("ctrl+r")} {
		_, cmd := c.Update(msg)
		if _, auto := msg.(crossAutoMsg); !auto {
			pumpCross(c, cmd)
		}
	}
	c.inner, c.into.cancel = diffModel(nil), func() {}
	c.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	c.inner = nil
	pumpCross(c, c.loadReg())
	if f.called() != "api" {
		t.Errorf("migrated %q, want api alone and once", f.called())
	}
}

// The first reading of GitHub stopped for the migration is read again after it.
func TestAttackAutoMigrateReadsOthersAgain(t *testing.T) {
	t.Parallel()
	for name, duringIt := range map[string]bool{"comes back during": true, "comes back after": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newAutoFake([]string{"api"}, "api")
			work := &autoWorkCross{autoCross: f.cross}
			opt := f.options()
			opt.Cross, opt.Auto = work, time.Hour
			c := NewCross(context.Background(), opt)
			c.width, c.height = 140, 40
			c.othBusy = true // (the reading of GitHub on opening, still out)
			if duringIt {
				f.during = func(string) {
					_, cmd := c.Update(othersMsg{})
					pumpCross(c, cmd)
				}
			}
			pumpCross(c, c.loadReg())
			if !duringIt {
				_, cmd := c.Update(othersMsg{})
				pumpCross(c, cmd)
			}
			if f.called() != "api" || work.others.Load() == 0 || c.others == nil {
				t.Errorf("migrated %q, GitHub read %d times, shown %v", f.called(), work.others.Load(), c.others != nil)
			}
		})
	}
}

// With ? or a question open when the first reading ends it does not begin; it does once
// closed, and the key that closes it migrates nothing by itself.
func TestAttackAutoMigrateWaitsForWhatIsOpen(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(c *CrossModel){
		"help":     func(c *CrossModel) { c.help = true },
		"question": func(c *CrossModel) { c.confirm = &confirmState{yes: func() tea.Cmd { return nil }} },
		"X":        func(c *CrossModel) { c.after.busy = true },
		"a write":  func(c *CrossModel) { c.writes = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newAutoFake([]string{"api"}, "api")
			c := NewCross(context.Background(), f.options())
			c.width, c.height = 140, 40
			open(c)
			pumpCross(c, c.loadReg())
			if len(f.calls) != 0 || c.way.line != "" {
				t.Fatalf("began over it: %v %q", f.calls, c.way.line)
			}
			c.help, c.confirm, c.after.busy, c.writes = false, nil, false, 0
			_, cmd := c.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
			pumpCross(c, cmd)
			if f.called() != "api" {
				t.Errorf("migrated %q once closed, want api", f.called())
			}
		})
	}
}

// Started inside a registered repository (its screen behind the view): the others' stores
// are migrated as on the view, and the one started in is left (it is open).
func TestAutoMigrateBehindTheRepositoryStartedIn(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web"}, "api", "web")
	opt := f.options()
	opt.Here = &HereRepo{Key: "api", Registered: func() bool { return true },
		Options: Options{Query: &fakeQuery{}, Review: noWrites{}, Publish: &hereSender{}, Poll: -1, SyncPoll: -1}}
	c := NewCross(context.Background(), opt)
	t.Cleanup(c.Close)
	c.width, c.height = 140, 40
	pumpCross(c, c.loadReg())
	if f.called() != "web" {
		t.Errorf("migrated %q, want web", f.called())
	}
}

// Control characters in why a store was left do not reach the terminal, on either height.
func TestAttackAutoMigrateHostileWhy(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api"}, "api")
	f.each["api"] = AutoMigrated{Why: "x\x1b[2J\r\ny\x1b]52;c;aGk=\x07z‮w"}
	c := f.open(t, f.options())
	c.toPage(pageRepos)
	c.reposOpen = true
	for _, h := range []int{40, 12} {
		c.height = h
		screen := crossScreen(c)
		for _, bad := range []string{"\x1b[2J", "\x1b]52", "\x07", "\r", "‮"} {
			if strings.Contains(screen, bad) || strings.Contains(c.status, bad) {
				t.Errorf("height %d: %q reaches the screen", h, bad)
			}
		}
	}
}
