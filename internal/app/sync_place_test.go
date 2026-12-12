package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// placeGit is a repository with the commits gh and local whose diff fails (only HasCommit
// and Diff are used by place).
func placeGit(gh, local string, diffErr error) *fakeGit {
	g := newGit()
	g.commits[gh] = fakeCommit{subject: "gh"}
	g.commits[local] = fakeCommit{parents: []string{gh}, subject: "local"}
	g.diffErr = diffErr
	return g
}

// A diff git cannot give leaves the positions out, marked as changed locally, instead of
// failing every sync (openspec/changes/archive/2026-12-04-review-response design.md 2.4 の 4); a cancel still
// stops it.
func TestPlaceWithoutDiff(t *testing.T) {
	t.Parallel()
	gh, local := strings.Repeat("a", 40), strings.Repeat("b", 40)
	read := review.PRRead{Snapshot: review.PRSnapshot{HeadOID: gh}, Threads: []review.GHThreadRead{{NodeID: "PRRT_1",
		Anchor: &anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 2, Line: 2}, HeadStart: 2, HeadLine: 2}}}
	s := &Sync{deps: deps{git: placeGit(gh, local, errors.New("差分が大きすぎます"))}}
	got, err := s.place(context.Background(), read, local, false)
	if err != nil {
		t.Fatal(err)
	}
	if p := got["PRRT_1"]; p.cur != nil || !p.changed {
		t.Errorf("placed = %+v", p)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.place(ctx, read, local, false); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}

// With NoPlace no git runs (openspec/changes/archive/2026-12-05-cross-repo-view design.md 5.4): a position
// that needs git is left to keep; one that does not (the same heads, the left side) is
// placed as before.
func TestPlaceWithoutGit(t *testing.T) {
	t.Parallel()
	gh, local := strings.Repeat("a", 40), strings.Repeat("b", 40)
	read := review.PRRead{Snapshot: review.PRSnapshot{HeadOID: gh}, Threads: []review.GHThreadRead{
		{NodeID: "right", Anchor: &anchor.Anchor{Path: "a.go", Side: anchor.Right, Line: 2}, HeadLine: 2},
		{NodeID: "left", Anchor: &anchor.Anchor{Path: "a.go", Side: anchor.Left, Line: 3}, HeadLine: 3}}}
	s := &Sync{deps: deps{git: NoGit{}}}
	got, err := s.place(context.Background(), read, local, true)
	if err != nil {
		t.Fatal(err)
	}
	if p := got["right"]; p.cur != nil || !p.changed || !p.keep {
		t.Errorf("right = %+v", p)
	}
	if p := got["left"]; p.cur == nil || p.cur.Line != 3 || p.keep {
		t.Errorf("left = %+v", p)
	}
}
