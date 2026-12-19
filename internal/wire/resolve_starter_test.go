package wire

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Only the one who started a GitHub thread resolves it (openspec/changes/archive/2026-12-04-review-response
// design.md 5.3, Issue #23): the user may not choose to resolve rev's thread, and a choice
// written into the store (as a sandbox can) is not sent; GitHub's reading decides.

// othersReply is a handed-off change whose agent drafted a reply to rev's thread and the
// user put it in what to send.
func othersReply(t *testing.T) (*pubFixture, readmodel.Thread) {
	t.Helper()
	f := handedOff(t)
	line := f.lineThread(t)
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "2 にしました"); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, _, err := f.s.Review.RequestReview(ctx, mcp, "", f.change, "返信を書きました"); err != nil {
		t.Fatalf("request: %v", err)
	}
	if _, err := f.s.Review.PickReply(ctx, user, line.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	return f, line
}

// takeBack takes the turn back from the agent (the user's T).
func (f *pubFixture) takeBack(t *testing.T) {
	t.Helper()
	if err := f.s.Review.TakeBack(ctx, user, f.change); err != nil {
		t.Fatalf("take back: %v", err)
	}
}

func TestResolveOthersThreadRefused(t *testing.T) {
	t.Parallel()
	f, line := othersReply(t)
	if line.GitHub.Mine {
		t.Fatalf("rev's thread is the viewer's: %+v", line.GitHub)
	}
	if _, err := f.s.Review.SetResolveOnSend(ctx, user, line.ID, true); !errors.Is(err, review.ErrNotStarter) {
		t.Fatalf("resolve on another's thread: %v", err)
	}
	if got := f.lineThread(t); got.GitHub.ResolveOnSend {
		t.Error("the choice was kept")
	}
	// Turning it off is allowed (nothing to take back).
	if _, err := f.s.Review.SetResolveOnSend(ctx, user, line.ID, false); err != nil {
		t.Errorf("off: %v", err)
	}
	pv := f.prepareRespond(t)
	if len(pv.Replies) != 1 || pv.Replies[0].CanResolve || pv.Replies[0].Resolve || pv.Replies[0].Mine || !pv.Replies[0].Selected {
		t.Fatalf("replies = %+v", pv.Replies)
	}
}

// The viewer's own thread is resolved as before.
func TestResolveOwnThread(t *testing.T) {
	t.Parallel()
	f := handedOffMine(t)
	f.takeBack(t)
	line := f.lineThread(t)
	if !line.GitHub.Mine {
		t.Fatalf("the viewer's thread is not theirs: %+v", line.GitHub)
	}
	if _, err := f.s.Review.SetResolveOnSend(ctx, user, line.ID, true); err != nil {
		t.Fatal(err)
	}
	pv := f.prepareRespond(t)
	if len(pv.Resolves) != 1 || !pv.Resolves[0].Selected || !pv.Resolves[0].CanSend || !pv.Resolves[0].Mine {
		t.Fatalf("resolves = %+v", pv.Resolves)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := countWrites(f, "ResolveThread"); n != 1 {
		t.Errorf("resolved %d times: %+v", n, f.pulls.Writes())
	}
}

// A resolve on sending written into the store for rev's thread, with the thread's local
// comments rewritten to look like the viewer's, is not sent: with a reply, or alone.
func TestAttackResolveOthersThreadWrittenInStore(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		reply bool
		sql   []string
	}{
		{"with a reply", true, []string{`UPDATE threads SET resolve_on_send = 1`}},
		{"alone", false, []string{`UPDATE threads SET resolve_on_send = 1`}},
		{"with a reply, the starter rewritten", true, []string{`UPDATE threads SET resolve_on_send = 1`,
			`UPDATE comments SET author = 'github:me' WHERE author = 'github:rev'`}},
		{"alone, the starter rewritten", false, []string{`UPDATE threads SET resolve_on_send = 1`,
			`UPDATE comments SET author = 'github:me' WHERE author = 'github:rev'`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var f *pubFixture
			if tc.reply {
				f, _ = othersReply(t)
			} else {
				f = handedOff(t)
				f.takeBack(t)
			}
			db := f.rawDB(t)
			for _, q := range tc.sql {
				if _, err := db.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			pv := f.prepareRespond(t)
			for _, r := range append(append([]readmodel.RespondItem{}, pv.Replies...), pv.Resolves...) {
				if r.CanResolve || r.Resolve || r.Mine {
					t.Errorf("offered to resolve rev's thread: %+v", r)
				}
				why := review.ErrNotStarter.Error()
				if r.NodeID == "" {
					why = "会話は解決できません"
				}
				if r.Kind == "resolve_thread" && (r.Selected || r.CanSend || r.Why != why) {
					t.Errorf("resolve item = %+v", r)
				}
			}
			if tc.reply {
				if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
					t.Fatal(err)
				}
				f.send(t)
				if n := countWrites(f, "AddThreadReply"); n != 1 {
					t.Errorf("replied %d times", n)
				}
			}
			if n := countWrites(f, "ResolveThread"); n != 0 {
				t.Errorf("resolved rev's thread %d times: %+v", n, f.pulls.Writes())
			}
		})
	}
}
