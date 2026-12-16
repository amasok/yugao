package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Opening a thread (openspec/changes/tui-redesign design-review.md 3.3, tasks.md 4.3) takes
// its new mark off, and only the user may: an agent, the browser and the CLI are refused.
func TestMarkSeenTakesNewOff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if !slices.Contains(statusOfThread(t, f, pubUser, line.ID).Status, string(review.StatusNew)) {
		t.Fatalf("not new before it is opened: %v", line.Status)
	}
	for _, by := range []actor.Actor{pubAgent, actor.AgentCLI, actor.UserWeb} {
		if err := f.review.MarkSeen(ctx, by, line.ID); !errors.Is(err, actor.ErrUserOnly) && err == nil {
			t.Errorf("%s marked the thread seen", by)
		}
	}
	if !slices.Contains(statusOfThread(t, f, pubUser, line.ID).Status, string(review.StatusNew)) {
		t.Fatal("a refused mark took the new mark off")
	}
	if err := f.review.MarkSeen(ctx, pubUser, line.ID); err != nil {
		t.Fatal(err)
	}
	if got := statusOfThread(t, f, pubUser, line.ID).Status; slices.Contains(got, string(review.StatusNew)) {
		t.Fatalf("still new after it was opened: %v", got)
	}
	if n := f.countRows(t, `SELECT count(*) FROM thread_marks WHERE thread_id = ? AND seen_at IS NOT NULL AND touched_seen = 1`, line.ID); n != 1 {
		t.Fatalf("thread_marks rows = %d, want the seen_at written", n)
	}
	if err := f.review.MarkSeen(ctx, pubUser, "t_nothere"); err == nil {
		t.Fatal("a thread not there was marked")
	}
}

// Opening the review screen records the head; the head recorded before comes back (what
// the screen shows as the head seen last), and only the user may write it.
func TestMarkHeadSeen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	for _, by := range []actor.Actor{pubAgent, actor.AgentCLI, actor.UserWeb} {
		if _, err := f.review.MarkHeadSeen(ctx, by, f.change); err == nil {
			t.Errorf("%s recorded the head seen", by)
		}
	}
	prev, err := f.review.MarkHeadSeen(ctx, pubUser, f.change)
	if err != nil || prev != "" {
		t.Fatalf("first = %q, %v; want none recorded before", prev, err)
	}
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	head := ov.HeadOID
	prev, err = f.review.MarkHeadSeen(ctx, pubUser, f.change)
	if err != nil || prev != head {
		t.Fatalf("second = %q, %v; want the head %s", prev, err, head)
	}
	if _, err := f.db(t).Exec(`UPDATE changes SET seen_head_oid = 'not an oid'`); err != nil {
		t.Fatal(err)
	}
	if prev, err = f.review.MarkHeadSeen(ctx, pubUser, f.change); err != nil || prev != "" {
		t.Fatalf("a value of no oid's form = %q, %v; want none", prev, err)
	}
}

// A thread with no commit that changed its lines gives a note, no files; a thread the
// viewer may not read is not found.
func TestTouchedDiffNone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	d, err := f.query.TouchedDiff(ctx, pubUser, line.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.OID != "" || len(d.Diff.Files) != 0 || d.Diff.Note == "" {
		t.Fatalf("TouchedDiff = %+v, want a note only", d)
	}
	if _, err := f.query.TouchedDiff(ctx, pubAgent, line.ID); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("an agent not handed the thread read it: %v", err)
	}
}
