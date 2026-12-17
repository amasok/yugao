package app

import (
	"slices"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The sync writes when it copied a comment (imported_at, this computer's clock) for a new
// one and for an edit, and keeps it for one unchanged (openspec/changes/archive/2026-12-17-tui-redesign
// design-store.md 1 章).
func TestPlanSyncImportedAt(t *testing.T) {
	t.Parallel()
	before := planNow.Add(-24 * time.Hour)
	kept := planComment("CM1", "T1", "N1c1")
	kept.ImportedAt = before
	edited := planComment("CM2", "T1", "N1c2")
	edited.ImportedAt = before
	st := syncState{change: review.Change{ID: "CH", State: review.StatePublished}, threads: []review.Thread{ghThread("T1", "N1")},
		comments: []review.Comment{kept, edited}}
	edit := readComment("N1c2", "bob")
	edit.EditedAt = planReadAt.Add(-time.Minute)
	read := review.PRRead{Complete: true, ReadAt: planReadAt,
		Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"), edit, readComment("N1c3", "bob"))}}
	p, err := planSync(st, read, nil, planNow, planIDs())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]time.Time{}
	for _, op := range p.before {
		if op.kind == syncInsertComment || op.kind == syncUpdateComment {
			got[op.comment.GH.NodeID] = op.comment.ImportedAt
		}
	}
	if at, ok := got["N1c1"]; ok && !at.Equal(before) {
		t.Errorf("unchanged comment: imported_at %v, want kept %v", at, before)
	}
	if !got["N1c2"].Equal(planNow) {
		t.Errorf("edited comment: imported_at %v, want now", got["N1c2"])
	}
	if !got["N1c3"].Equal(planNow) {
		t.Errorf("new comment: imported_at %v, want now", got["N1c3"])
	}
}

// What the check of the commits found is written for the thread, after it is inserted (a
// new thread's mark refers to it); a thread not checked gets nothing.
func TestPlanSyncPutsTouched(t *testing.T) {
	t.Parallel()
	head := toid(5)
	st := syncState{change: review.Change{ID: "CH", State: review.StatePublished}, threads: []review.Thread{ghThread("T1", "N1")},
		touch: map[string]touchResult{"N1": {touched: toid(4), checked: head}, "N2": {checked: head}}}
	read := review.PRRead{Complete: true, ReadAt: planReadAt, Threads: []review.GHThreadRead{
		readThread("N1", readComment("N1c1", "bob")), readThread("N2", readComment("N2c1", "bob")),
		readThread("N3", readComment("N3c1", "bob"))}}
	p, err := planSync(st, read, nil, planNow, planIDs())
	if err != nil {
		t.Fatal(err)
	}
	ops := describe(p.before)
	for _, want := range []string{"touched T1 " + toid(4) + " " + head, "touched NT1  " + head} {
		if !slices.Contains(ops, want) {
			t.Errorf("no %q in\n%v", want, ops)
		}
	}
	ins, put := slices.Index(ops, "insert-thread NT1 open"), slices.Index(ops, "touched NT1  "+head)
	if ins < 0 || put < ins {
		t.Errorf("the mark is written before its thread: %v", ops)
	}
	n := 0
	for _, op := range p.before {
		if op.kind == syncPutTouched {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d marks written, want 2 (N3 was not checked)", n)
	}
}
