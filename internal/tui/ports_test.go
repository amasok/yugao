package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// fakeReads is a Reads made in the test (#147): only Board is answered; the other
// methods are the nil interface's and are not called here.
type fakeReads struct {
	Reads
	board []readmodel.BoardItem
	asked []actor.Actor
}

func (f *fakeReads) Board(_ context.Context, viewer actor.Actor) ([]readmodel.BoardItem, error) {
	f.asked = append(f.asked, viewer)
	return f.board, nil
}

// fakeFF is a FastForwarder that is there: the overview offers F on it.
type fakeFF struct{ FastForwarder }

// The screens run on the small interfaces, so a fake makes their state without wire: the
// list drawn from a fake's board, read as the TUI's user, and j moving on it.
func TestFakeReadsDrawsList(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	q := &fakeReads{board: []readmodel.BoardItem{
		item("chg_1", "feat/fake-one", "user", "open", now.Add(-time.Minute)),
		item("chg_2", "feat/fake-two", "user", "open", now.Add(-2*time.Minute)),
	}}
	m := New(context.Background(), Options{Poll: -1, SyncPoll: -1, Query: q, FastForward: fakeFF{},
		Now: func() time.Time { return now }})
	m.width, m.height = 120, 30
	m.Update(m.loadBoard()())
	if len(q.asked) != 1 || q.asked[0] != me {
		t.Fatalf("board read as %v, want once as %v", q.asked, me)
	}
	s := screenOf(m)
	if !strings.Contains(s, "feat/fake-one") || !strings.Contains(s, "feat/fake-two") {
		t.Fatalf("the fake's board is not drawn:\n%s", s)
	}
	if m.opt.FastForward == nil || m.opt.Publish != nil || m.opt.Sync != nil {
		t.Fatal("a given fake is nil, or a field not given is not")
	}
	press(m, "j")
	if m.list.sel != "chg_2" {
		t.Fatalf("j moved to %q, want chg_2", m.list.sel)
	}
}
