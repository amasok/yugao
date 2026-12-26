package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Helpers of the cross-repo view's tests (the dashboard and R's screen 1).

// enterLog records what the view asked to go into; going in fails, so the view stays.
type enterLog struct {
	mu    sync.Mutex
	calls []string // "name change migrate"
}

func (l *enterLog) enter(_ context.Context, name string, migrate bool, _ int) (Options, func() error, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	m := ""
	if migrate {
		m = " migrate"
	}
	l.calls = append(l.calls, name+m)
	return Options{}, nil, errors.New("not in the test")
}

func (l *enterLog) got() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.calls...)
}

// runAll runs cmd and gives the view what it brings back, a batch's each (one level of
// batches deep is enough here: no timers fire in these views).
func runAll(c *CrossModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, x := range b {
			runAll(c, x)
		}
		return
	}
	if msg == nil {
		return
	}
	_, next := c.Update(msg)
	if _, ok := msg.(enteredMsg); ok {
		return // what a failed way in reads again is not followed
	}
	runAll(c, next)
}

// press2 presses keys, running what each brings back.
func press2(c *CrossModel, keys ...string) {
	for _, k := range keys {
		_, cmd := c.Update(keyMsg(k))
		runAll(c, cmd)
	}
}

// secondPassed is the second a question that came late waits before it takes a y, passed
// (late_ask_test.go tests the second itself).
func secondPassed(c *CrossModel) {
	c.asks.noYTill = time.Time{}
	if c.inner != nil && c.inner.confirm != nil {
		c.inner.confirm.after = time.Time{}
	}
}

// toRow puts the cursor on the row of R's screen 1 whose key starts with prefix.
func toRow(t *testing.T, c *CrossModel, prefix string) {
	t.Helper()
	items, _ := c.layout(max(c.width, 20))
	for i, it := range items {
		if strings.HasPrefix(it.key(), prefix) {
			c.cursor, c.selKey, c.picked = i, it.key(), true
			return
		}
	}
	t.Fatalf("no row %q in:\n%s", prefix, crossScreen(c))
}

// moveTo puts the cursor on the row of key: a repository's row of R's screen 1 (shown), or
// the dashboard's row (shown) that enter opens as the row of key (crossItem.key: the rows
// of the summary the tests were written on, gone since tui-redesign stage 12).
func moveTo(t *testing.T, c *CrossModel, key string) {
	t.Helper()
	items, _ := c.layout(max(c.width, 20))
	for i, it := range items {
		// The summary's state row of a repository is its row of R's screen 1 now.
		if it.key() == key || (strings.HasPrefix(key, "s\x00") && it.key() == "R\x00"+key[2:]) {
			c.page = pageRepos
			c.cursor, c.selKey, c.picked = i, it.key(), true
			return
		}
	}
	if c.dash != nil {
		back := c.dash.sec
		for _, sec := range readmodel.DashSections {
			c.dash.sec = sec
			for _, r := range c.dashRows() {
				if dashItemKey(r) == key {
					c.page = pageDash
					c.dash.sel[sec] = r.ID()
					return
				}
			}
		}
		c.dash.sec = back
	}
	t.Fatalf("no row %q:\n%s", key, crossScreen(c))
}

// dashItemKey is the key of the row of R's screen 1 or of the summary that the dashboard's
// row r is entered as (dashEnterOn's crossItem); "" for the rows of no such row.
func dashItemKey(r readmodel.DashRow) string {
	it := crossItem{repo: r.Key}
	switch r.Kind {
	case readmodel.DashOther:
		it.kind, it.pr = itemOther, r.Other
	case readmodel.DashTheirs:
		it.kind, it.th = itemTheirs, r.Theirs
	case readmodel.DashChange, readmodel.DashApproval:
		it.kind, it.row = itemChange, r.Change
	case readmodel.DashMinePR:
		it.kind, it.mine = itemMine, r.Mine
	case readmodel.DashPlanned:
		it.kind, it.plan = itemPlanned, r.Plan
	default:
		return ""
	}
	return it.key()
}

func typeFilter(c *CrossModel, s string) {
	crossPress(c, "/")
	for _, r := range s {
		crossPress(c, string(r))
	}
	crossPress(c, "enter")
}

// cursorKey is the key of the cursor's row.
func cursorKey(t *testing.T, c *CrossModel) string {
	t.Helper()
	items, _ := c.layout(max(c.width, 20))
	if c.cursor < 0 || c.cursor >= len(items) {
		t.Fatalf("cursor %d of %d rows", c.cursor, len(items))
	}
	return items[c.cursor].key()
}

// dashCurID is the ID of the dashboard's row the cursor is on ("" with no row).
func dashCurID(c *CrossModel) string {
	rows := c.dashRows()
	if len(rows) == 0 {
		return ""
	}
	return rows[c.dash.cursor(rows)].ID()
}

func otherPR(repo string, n int, title, ask string) readmodel.OtherPR {
	return readmodel.OtherPR{Repo: repo, Number: n, Title: termsafe.TextOf(title), Author: "bob", Ask: ask, UpdatedAt: reposNow}
}

// countCross counts what the view asks of the repositories and of GitHub.
type countCross struct {
	CrossRepos
	n atomic.Int64
}

func (c *countCross) Peek(context.Context, string) readmodel.CrossRepo {
	c.n.Add(1)
	return readmodel.CrossRepo{Status: readmodel.CrossOK}
}
func (c *countCross) Others(context.Context) (readmodel.Others, error) {
	c.n.Add(1)
	return readmodel.Others{}, nil
}
func (c *countCross) OthersTryOrg(context.Context) (readmodel.Others, error) {
	c.n.Add(1)
	return readmodel.Others{}, nil
}
func (c *countCross) Planned(context.Context) (readmodel.StatusPlanned, error) {
	c.n.Add(1)
	return readmodel.StatusPlanned{}, nil
}
func (c *countCross) SyncOwn(context.Context, actor.Actor, bool) (readmodel.CrossSync, error) {
	c.n.Add(1)
	return readmodel.CrossSync{}, nil
}
func (c *countCross) SyncNotes() []readmodel.CrossSyncNote { return nil }
func (c *countCross) SyncProgress() (int, int)             { return 0, 0 }
