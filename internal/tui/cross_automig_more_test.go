package tui

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The migration on opening beside the view's other work (#377, store-auto-migrate
// design.md 3 章): the reading of GitHub it stopped, a request to close while something
// else would be lost, and the line it leaves.

// Inside a repository GitHub is read on opening and g only: the reading the migration
// stopped is begun again all the same, once.
func TestAutoMigrateReadsOthersAgainInsideARepository(t *testing.T) {
	t.Parallel()
	for name, duringIt := range map[string]bool{"comes back during": true, "comes back after": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newAutoFake([]string{"api", "web"}, "web")
			work := &autoWorkCross{autoCross: f.cross}
			opt := f.options()
			opt.Cross, opt.Auto = work, time.Hour
			opt.Here = &HereRepo{Key: "api", Registered: func() bool { return true },
				Options: Options{Query: &fakeQuery{}, Review: noWrites{}, Publish: &hereSender{}, Poll: -1, SyncPoll: -1}}
			c := NewCross(context.Background(), opt)
			t.Cleanup(c.Close)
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
			if f.called() != "web" || work.others.Load() != 1 || c.others == nil {
				t.Errorf("migrated %q, GitHub read %d times (want once), shown %v", f.called(), work.others.Load(), c.others != nil)
			}
		})
	}
}

// A reading of GitHub that was not out is not begun by the migration.
func TestAutoMigrateReadsNoOthersUnasked(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api"}, "api")
	work := &autoWorkCross{autoCross: f.cross}
	opt := f.options()
	opt.Cross = work
	c := NewCross(context.Background(), opt)
	pumpCross(c, c.loadReg())
	if f.called() != "api" || work.others.Load() != 0 {
		t.Errorf("migrated %q, GitHub read %d times, want none", f.called(), work.others.Load())
	}
}

// A request to close from outside while something else would be lost keeps the TUI as
// ever, and the migration goes on: only the migration alone is ended as by ctrl+c.
func TestAttackAutoMigrateQuitKeptForOtherWork(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		busy  func(c *CrossModel)
		until time.Duration
		why   string
	}{
		"a write of the view": {func(c *CrossModel) { c.writes = 1 }, time.Hour, activityBusy},
		"a cleanup":           {func(c *CrossModel) { c.after.busy = true }, time.Hour, activityBusy},
		"a question waiting":  {func(c *CrossModel) { c.asks.late = &crossLate{} }, time.Hour, activityWriting},
		"asked too long ago":  {func(*CrossModel) {}, 0, quitWhyMute},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newAutoFake([]string{"api", "web"}, "api", "web")
			var c *CrossModel
			var reply quitReply
			f.during = func(repo string) {
				if repo != "api" {
					return
				}
				tc.busy(c)
				q := quitMsg{until: reposNow.Add(tc.until), state: new(atomic.Int32), reply: make(chan quitReply, 1)}
				c.Update(q)
				reply = <-q.reply
				c.writes, c.after.busy, c.asks.late = 0, false, nil
			}
			opt := f.options()
			opt.Remote = NewRemote()
			c = NewCross(context.Background(), opt)
			quit := pumpTillQuit(c, c.loadReg())
			if reply.closing || reply.why != tc.why {
				t.Errorf("answered %+v, want kept for %q", reply, tc.why)
			}
			if quit || c.quitting || f.called() != "api,web" {
				t.Errorf("quit %v, migrated %q: want the migration to go on", quit, f.called())
			}
		})
	}
}

// What the line said on opening stays before what the migration says.
func TestAutoMigrateKeepsTheLine(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web"}, "api", "web")
	f.each["web"] = AutoMigrated{Why: "x"}
	c := NewCross(context.Background(), f.options())
	c.setStatus("設定の注意")
	pumpCross(c, c.loadReg())
	if want := "設定の注意。1 個の store を移しました。1 個は移せませんでした (R で見られます)"; c.status != want || !c.isErr {
		t.Errorf("status = %q (err %v), want %q", c.status, c.isErr, want)
	}
}

// Not promised for the next time: a bare repository's store, never migrated unasked.
func TestAutoMigrateSkippedCountsNoBare(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web", "notes"}, "web", "notes")
	f.cross.bare["notes"] = true
	opt := f.options()
	opt.Start = StartAt{Scope: "acme/api", Number: 42, Typed: "acme/api#42"}
	c := NewCross(context.Background(), opt)
	pumpCross(c, c.loadReg())
	said := c.status + strings.Join(c.opt.StartNotes, "\n")
	if !strings.Contains(said, "版の古い store が 1 個あります") || len(f.calls) != 0 {
		t.Errorf("said %q, migrated %v", said, f.calls)
	}
}
