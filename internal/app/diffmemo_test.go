package app

import (
	"context"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
)

// diffCounting is refGit counting its diffs.
type diffCounting struct {
	*refGit
	n atomic.Int64
}

func (g *diffCounting) Diff(ctx context.Context, from, to string) ([]anchor.File, error) {
	g.n.Add(1)
	return g.refGit.Diff(ctx, from, to)
}

// DiffRange reads git once for the pages of the same base and head (#157 段 b), gives each
// caller its own copy, and reads git again for another head or another path.
func TestDiffRangeKeepsTheLastDiff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clock := newClock(time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC))
	clock.tick = time.Millisecond
	g := &diffCounting{refGit: newRefGit()}
	rev, q := New(testStore{openStore(t)}, g, clock, fakeLinks{})
	c, err := rev.StartReview(ctx, pubAgent, StartInput{Title: "X を足す"})
	if err != nil {
		t.Fatal(err)
	}
	in := DiffInput{Change: string(c.ID)}
	first, err := q.DiffRange(ctx, pubUser, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Files) != 1 || first.Files[0].Path != "a.go" {
		t.Fatalf("diff = %+v", first)
	}
	// What one caller changes is not what the next gets.
	first.Files[0].Hunks[0].Lines[0].Text = "changed by the caller"
	first.Files[0].Path = "changed.go"
	second, err := q.DiffRange(ctx, pubUser, in)
	if err != nil {
		t.Fatal(err)
	}
	if n := g.n.Load(); n != 1 {
		t.Errorf("git diff run %d times for the same base and head, want 1", n)
	}
	if second.Files[0].Path != "a.go" || second.Files[0].Hunks[0].Lines[0].Text != "line 41" {
		t.Errorf("the kept diff was changed by a caller: %+v", second.Files[0])
	}
	second.Files[0].Hunks[0].Lines = nil
	third, _ := q.DiffRange(ctx, pubUser, in)
	if len(third.Files[0].Hunks[0].Lines) != 4 {
		t.Errorf("the kept diff was changed by a caller: %+v", third.Files[0])
	}

	// Another path is read again.
	if _, err := q.DiffRange(ctx, pubUser, DiffInput{Change: string(c.ID), Path: "a.go"}); err != nil {
		t.Fatal(err)
	}
	if n := g.n.Load(); n != 2 {
		t.Errorf("git diff run %d times after another path, want 2", n)
	}

	// A new head is read again, and its diff is given, not the one kept.
	head := g.commit("feat/x", "more")
	g.setDiff(g.base, head, addedFile("b.go", 3))
	if _, err := rev.Refresh(ctx, pubAgent, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	moved, err := q.DiffRange(ctx, pubUser, in)
	if err != nil {
		t.Fatal(err)
	}
	if n := g.n.Load(); n != 3 {
		t.Errorf("git diff run %d times after the head moved, want 3", n)
	}
	if moved.HeadOID != head || len(moved.Files) != 1 || moved.Files[0].Path != "b.go" {
		t.Errorf("diff after the head moved = %+v, want b.go at %s", moved, head)
	}
	again, _ := q.DiffRange(ctx, pubUser, in)
	if !reflect.DeepEqual(again, moved) || g.n.Load() != 3 {
		t.Errorf("the new head's diff is not kept: %+v (%d runs)", again, g.n.Load())
	}
}

// Only full object ids are kept: a base or head that is not one names something that may
// change.
func TestDiffMemoOnlyFullOIDs(t *testing.T) {
	t.Parallel()
	var m diffMemo
	m.put(RangeAll, "main", "feat/x", "", nil)
	if _, ok := m.get(RangeAll, "main", "feat/x", ""); ok {
		t.Error("a diff of branch names was kept")
	}
	var nilMemo *diffMemo
	nilMemo.put(RangeAll, "a", "b", "", nil)
	if _, ok := nilMemo.get(RangeAll, "a", "b", ""); ok {
		t.Error("a nil memo kept a diff")
	}
}
