package wire

import (
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on "only the one who started a thread resolves it" (Issue #23): GitHub's reading
// decides, not what the store says.

// handOffWith is handedOff with the line thread's comments as GitHub gives them.
func handOffWith(t *testing.T, comments func(rev fakegithub.Comment) []fakegithub.Comment) *pubFixture {
	t.Helper()
	f := published(t)
	f.reviewed(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads[0].Comments = comments(r.Threads[0].Comments[0])
	})
	f.sync(t)
	// Nothing to hand over when the viewer wrote last: the confirmation screen is the same.
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err == nil {
		f.takeBack(t)
	}
	return f
}

// resolveAlone forces the choice into the store, as a sandbox can, and sends what the
// confirmation screen offers; it returns how many ResolveThread reached GitHub.
func (f *pubFixture) resolveAlone(t *testing.T) (pv readmodel.RespondPreview, resolves int) {
	t.Helper()
	if _, err := f.rawDB(t).Exec(`UPDATE threads SET resolve_on_send = 1`); err != nil {
		t.Fatal(err)
	}
	pv = f.prepareRespond(t)
	selected := false
	for _, r := range append(append([]readmodel.RespondItem{}, pv.Replies...), pv.Resolves...) {
		selected = selected || r.Selected
	}
	if selected {
		if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
			t.Fatalf("approve: %v", err)
		}
		f.send(t)
	}
	return pv, countWrites(f, "ResolveThread")
}

// What GitHub says of the first comment decides: a first comment that was not kept (a
// deleted account, pending, not of an id's form) makes the thread nobody's the viewer's,
// whatever the viewer wrote later or the store says; the viewer's login in another case
// is the viewer's.
func TestAttackResolveStarterFromGitHub(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		make func(rev fakegithub.Comment) []fakegithub.Comment
		want int
	}{
		{"the viewer first", func(rev fakegithub.Comment) []fakegithub.Comment {
			return []fakegithub.Comment{{Author: "me", Body: "メモ", CreatedAt: at}, rev}
		}, 1},
		{"the viewer's login in another case", func(rev fakegithub.Comment) []fakegithub.Comment {
			return []fakegithub.Comment{{Author: "ME", AuthorID: "U_me", Body: "メモ", CreatedAt: at}, rev}
		}, 1},
		{"a deleted account first", func(rev fakegithub.Comment) []fakegithub.Comment {
			return []fakegithub.Comment{{Author: "", Body: "消えた人", CreatedAt: at}, {Author: "me", Body: "直しました", CreatedAt: at.Add(time.Minute)}}
		}, 0},
		{"a pending first comment", func(rev fakegithub.Comment) []fakegithub.Comment {
			return []fakegithub.Comment{{Author: "rev", Body: "下書き", CreatedAt: at, ReviewState: "PENDING"}, {Author: "me", Body: "直しました", CreatedAt: at.Add(time.Minute)}}
		}, 0},
		{"a first comment of no id's form", func(rev fakegithub.Comment) []fakegithub.Comment {
			return []fakegithub.Comment{{ID: "not an id", Author: "rev", Body: "x", CreatedAt: at}, {Author: "me", Body: "直しました", CreatedAt: at.Add(time.Minute)}}
		}, 0},
		{"the viewer's comment after rev's", func(rev fakegithub.Comment) []fakegithub.Comment {
			return []fakegithub.Comment{rev, {Author: "me", Body: "直しました", CreatedAt: at.Add(time.Hour)}}
		}, 0},
		{"the viewer's comment first but dated after rev's", func(rev fakegithub.Comment) []fakegithub.Comment {
			return []fakegithub.Comment{{Author: "me", Body: "メモ", CreatedAt: at.Add(time.Hour)}, rev}
		}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := handOffWith(t, tc.make)
			pv, n := f.resolveAlone(t)
			if n != tc.want {
				t.Errorf("resolved %d times, want %d: %+v (%+v)", n, tc.want, f.pulls.Writes(), pv.Resolves)
			}
		})
	}
}

// A preview made up by the caller (the in-process TUI is the caller) that resolves rev's
// thread is not approved, with a reply or alone.
func TestAttackResolveForgedPreview(t *testing.T) {
	t.Parallel()
	f, _ := othersReply(t)
	if _, err := f.rawDB(t).Exec(`UPDATE threads SET resolve_on_send = 1`); err != nil {
		t.Fatal(err)
	}
	pv := f.prepareRespond(t)
	if len(pv.Replies) != 1 {
		t.Fatalf("replies = %+v", pv.Replies)
	}
	forged := pv
	forged.Replies = append([]readmodel.RespondItem{}, pv.Replies...)
	forged.Replies[0].Resolve, forged.Replies[0].CanResolve, forged.Replies[0].Mine = true, true, true
	_, err := f.s.Publish.ApproveRespond(ctx, user, forged)
	if err == nil {
		f.send(t)
	}
	if n := countWrites(f, "ResolveThread"); n != 0 {
		t.Errorf("rev's thread was resolved %d times through a forged preview (approve: %v)", n, err)
	}

	f2 := handedOff(t)
	f2.takeBack(t)
	if _, err := f2.rawDB(t).Exec(`UPDATE threads SET resolve_on_send = 1`); err != nil {
		t.Fatal(err)
	}
	pv2 := f2.prepareRespond(t)
	if len(pv2.Resolves) < 1 || pv2.Resolves[0].NodeID == "" {
		t.Fatalf("resolves = %+v", pv2.Resolves)
	}
	pv2.Resolves = append([]readmodel.RespondItem{}, pv2.Resolves...)
	pv2.Resolves[0].Selected, pv2.Resolves[0].CanSend, pv2.Resolves[0].CanResolve, pv2.Resolves[0].Mine = true, true, true, true
	_, err = f2.s.Publish.ApproveRespond(ctx, user, pv2)
	if err == nil {
		f2.send(t)
	}
	if n := countWrites(f2, "ResolveThread"); n != 0 {
		t.Errorf("rev's thread was resolved %d times through a forged resolve-alone preview (approve: %v)", n, err)
	}
}

// The store is rewritten after the approval and before sending: nothing more is sent than
// was approved.
func TestAttackResolveWrittenAfterApproval(t *testing.T) {
	t.Parallel()
	f, _ := othersReply(t)
	pv := f.prepareRespond(t)
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	db := f.rawDB(t)
	for _, q := range []string{
		`UPDATE threads SET resolve_on_send = 1`,
		`UPDATE comments SET author = 'github:me', created_at = '2000-01-01T00:00:00Z' WHERE author = 'github:rev'`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	f.send(t)
	if n := countWrites(f, "ResolveThread"); n != 0 {
		t.Errorf("resolved rev's thread %d times", n)
	}
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
	}
}

// The comments' dates and authors rewritten in the store, as the store's copy decides what
// x accepts: whatever it accepts, what is sent follows GitHub's reading.
func TestAttackResolveStoreCopyRewritten(t *testing.T) {
	t.Parallel()
	f := handedOff(t)
	f.takeBack(t)
	line := f.lineThread(t)
	if _, err := f.rawDB(t).Exec(`UPDATE comments SET author = 'github:me', created_at = '2000-01-01T00:00:00Z' WHERE author = 'github:rev'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.SetResolveOnSend(ctx, user, line.ID, true); err != nil && !errors.Is(err, review.ErrNotStarter) {
		t.Fatal(err)
	}
	pv := f.prepareRespond(t)
	if len(pv.Resolves) != 1 || pv.Resolves[0].Selected || pv.Resolves[0].Mine {
		t.Fatalf("resolves = %+v", pv.Resolves)
	}
	if pv.Resolves[0].Why != review.ErrNotStarter.Error() {
		t.Errorf("why = %q", pv.Resolves[0].Why)
	}
	if n := countWrites(f, "ResolveThread"); n != 0 {
		t.Errorf("resolved %d times", n)
	}
}

// The viewer's thread rewritten to look like rev's in the store still resolves as GitHub
// says it is the viewer's (no regression when a store copy is odd), and the agent sees the
// thread a choice to resolve is kept for.
func TestAttackResolveOwnThreadStoreRewritten(t *testing.T) {
	t.Parallel()
	f := handedOffMine(t)
	f.takeBack(t)
	line := f.lineThread(t)
	if _, err := f.s.Review.SetResolveOnSend(ctx, user, line.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rawDB(t).Exec(`UPDATE comments SET author = 'github:rev' WHERE author = 'github:me'`); err != nil {
		t.Fatal(err)
	}
	pv := f.prepareRespond(t)
	if len(pv.Resolves) != 1 || !pv.Resolves[0].Selected || !pv.Resolves[0].Mine {
		t.Fatalf("resolves = %+v", pv.Resolves)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := countWrites(f, "ResolveThread"); n != 1 {
		t.Errorf("resolved %d times", n)
	}
}

// A resolve choice written for rev's thread does not hide the thread from the agent (the
// choice counts for nothing), and the agent sees it as needing an answer.
func TestAttackResolveWrittenDoesNotHideThread(t *testing.T) {
	t.Parallel()
	f := handedOff(t)
	if _, err := f.rawDB(t).Exec(`UPDATE threads SET resolve_on_send = 1`); err != nil {
		t.Fatal(err)
	}
	yes := true
	ths := f.agentThreads(t, mcp, app.ThreadFilter{NeedsAgent: &yes})
	found := false
	for _, th := range ths {
		if th.ID == f.lineThread(t).ID {
			found = true
		}
	}
	if !found {
		t.Errorf("the thread is hidden from the agent: %+v", ths)
	}
}
