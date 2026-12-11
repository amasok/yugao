package tui

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// Opening an overview syncs its change only 60 seconds after the last sync, by this TUI
// or by anyone (openspec/changes/archive/2026-12-04-review-response design.md 2.1 の b, #16).
func TestSyncOnOpenGap(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		mine   time.Duration // this TUI's last sync, ago (0: none)
		stored time.Duration // the store's last sync, ago (0: none)
		want   bool
	}{
		{"never synced", 0, 0, true},
		{"this TUI, 30 seconds ago", 30 * time.Second, 0, false},
		{"this TUI, 59 seconds ago", 59 * time.Second, 0, false},
		{"this TUI, 61 seconds ago", 61 * time.Second, 0, true},
		{"another process, 20 seconds ago", 0, 20 * time.Second, false},
		{"another process, 2 minutes ago", 0, 2 * time.Minute, true},
		{"a time ahead of the clock", 0, -time.Hour, true},
	} {
		m := New(context.Background(), Options{Poll: -1, Sync: &app.Sync{}, Now: func() time.Time { return now }})
		it := item("chg_1", "feat/x", "user", "published", now)
		it.GH = &readmodel.GHBoard{State: "OPEN"}
		if tc.stored != 0 {
			at := now.Add(-tc.stored)
			it.GH.SyncedAt = &at
		}
		m.board = []readmodel.BoardItem{it}
		m.gh.init()
		if tc.mine != 0 {
			m.gh.synced["chg_1"] = now.Add(-tc.mine)
		}
		if got := m.syncOnOpen("chg_1") != nil; got != tc.want {
			t.Errorf("%s: syncs = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// While its overview is open, a change is synced every 30 seconds when its checks run or
// GitHub has not worked out whether it may be merged (design.md 5.5: UNKNOWN), else every 5
// minutes.
func TestDueSyncsWhileUnknown(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name          string
		checks, merge string
		open          bool
		want          bool
	}{
		{"merge state unknown, overview open", "SUCCESS", "UNKNOWN", true, true},
		{"checks running, overview open", "PENDING", "CLEAN", true, true},
		{"clean, overview open", "SUCCESS", "CLEAN", true, false},
		{"merge state unknown, overview closed", "SUCCESS", "UNKNOWN", false, false},
	} {
		m := New(context.Background(), Options{Poll: -1, Sync: &app.Sync{}, Now: func() time.Time { return now }})
		it := item("chg_1", "feat/x", "user", "published", now)
		it.GH = &readmodel.GHBoard{State: "OPEN", ChecksState: tc.checks, MergeState: tc.merge}
		m.board = []readmodel.BoardItem{it}
		m.gh.init()
		m.gh.synced["chg_1"] = now.Add(-40 * time.Second)
		if tc.open {
			m.ov = &readmodel.Overview{BoardItem: it}
			m.push(scrOverview)
		}
		if got := m.dueSyncs() != nil; got != tc.want {
			t.Errorf("%s: syncs = %v, want %v", tc.name, got, tc.want)
		}
	}
}
