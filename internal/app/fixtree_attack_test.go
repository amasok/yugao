package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
)

// The attack side of the fixes (@f, tui-redesign stage 11): a commit and a note an agent
// makes up, the order of asking again, canceling and throwing away, and what is pushed
// after the user accepted something else than what is there now.

func TestFixAttackFinishBadCommits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f0, _, _ := fixAsked(t)
	head := f0.git.oid("feat/x")
	bad := []string{"HEAD", "main", "yugao/fix-1", "feat/x", head[:7], strings.ToUpper(head), head + "0", head + "\n",
		"--all", "\x1b[2J" + head, strings.Repeat("0", 40), "zz" + head[2:], " " + head}
	for _, c := range bad {
		f, _, req := fixAsked(t)
		got, err := f.review.Finish(ctx, respMCP, FinishInput{Request: req.ID, Result: "done", Commit: c, Note: "x"})
		if err == nil {
			t.Errorf("commit %q: finished %+v", c, got)
			continue
		}
		if got.ResultOID != "" || got.State == review.RequestDone {
			t.Errorf("commit %q: %+v", c, got)
		}
		cur, qerr := f.query.Requests(ctx, pubUser, f.change)
		if qerr != nil || len(cur.Requests) != 1 || cur.Requests[0].State == string(review.RequestDone) {
			t.Errorf("commit %q: requests %+v %v", c, cur, qerr)
		}
		if _, err := f.review.AcceptFix(ctx, pubUser, req.ID); err == nil {
			t.Errorf("commit %q: accepted", c)
		}
	}
	// The head itself has no commit over it.
	f, _, req := fixAsked(t)
	if got, err := f.review.Finish(ctx, respMCP, FinishInput{Request: req.ID, Result: "done", Commit: head}); err == nil || got.ResultOID != "" {
		t.Errorf("the head as the fix: %+v %v", got, err)
	}
	// A commit with a result that is not done is not kept.
	f, _, req = fixAsked(t)
	oid := f.git.commit("yugao/fix-1", "x")
	for _, res := range []string{"failed", "withdraw"} {
		g, _, r := fixAsked(t)
		o := g.git.commit("yugao/fix-1", "x")
		got, err := g.review.Finish(ctx, respMCP, FinishInput{Request: r.ID, Result: res, Commit: o})
		if err != nil || got.ResultOID != "" {
			t.Errorf("%s with a commit: %+v %v", res, got, err)
		}
	}
	if got, err := f.review.Finish(ctx, respMCP, FinishInput{Request: req.ID, Result: "done"}); err != nil || got.ResultOID != "" {
		t.Errorf("a fix done with no commit: %+v %v (%s)", got, err, oid)
	} else if _, err := f.review.AcceptFix(ctx, pubUser, req.ID); !errors.Is(err, review.ErrFixNotAcceptable) {
		t.Errorf("accepted with no commit: %v", err)
	}
}

func TestFixAttackFailNoteIsBounded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, note := range []string{
		strings.Repeat("あ", review.MaxRequestResultBytes/3),
		strings.Repeat("x", review.MaxRequestResultBytes),
		strings.Repeat("😀", review.MaxRequestResultBytes/4),
		"\x1b[2J‮ forged",
	} {
		f, _, req := fixAsked(t)
		other := f.git.commit("elsewhere", "x")
		got, err := f.review.Finish(ctx, respMCP, FinishInput{Request: req.ID, Result: "done", Commit: other, Note: note})
		if err == nil || got.State != review.RequestFailed {
			t.Fatalf("finish = %+v %v", got, err)
		}
		if len(got.ResultNote) > review.MaxRequestResultBytes || !utf8.ValidString(got.ResultNote) {
			t.Errorf("note of %d bytes, valid %v", len(got.ResultNote), utf8.ValidString(got.ResultNote))
		}
		if strings.ContainsAny(got.ResultNote, "\x1b‮") {
			t.Errorf("controls in the note: %q", got.ResultNote)
		}
	}
	// One past the limit is refused before anything is checked.
	f, fg, req := fixAsked(t)
	adds := fg.adds
	if _, err := f.review.Finish(ctx, respMCP, FinishInput{Request: req.ID, Result: "done", Commit: f.git.oid("yugao/fix-1"), Note: strings.Repeat("a", review.MaxRequestResultBytes+1)}); err == nil {
		t.Error("a note over the limit was taken")
	}
	if fg.adds != adds {
		t.Error("git was asked")
	}
}

func TestFixAttackWhoMayDoWhat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, req, _ := acceptedFix(t)
	if _, err := f.review.Request(ctx, respMCP, RequestInput{Change: f.change, Kind: "fix", Threads: []string{string(req.Threads[0])}}); err == nil {
		t.Error("an agent asked for a fix")
	}
	if _, err := f.review.Cancel(ctx, respMCP, req.ID); err == nil {
		t.Error("an agent canceled")
	}
	if _, err := f.review.Finish(ctx, pubUser, FinishInput{Request: req.ID, Result: "done"}); err == nil {
		t.Error("the user finished a request as the agent")
	}
	// A cancel after the fix is done does not take back what the user accepted.
	if _, err := f.review.Cancel(ctx, pubUser, req.ID); !errors.Is(err, review.ErrRequestNotOpen) {
		t.Errorf("cancel of a done request: %v", err)
	}
	if pv := f.prepareRespond(t); pv.Fix == nil {
		t.Error("the accepted fix was lost")
	}
	// A reply request is not a fix: neither accepted nor thrown away.
	g := handedOff(t, true)
	gfg := newFakeFixGit(g.git)
	g.review.WithFixTrees(gfg)
	rr, _ := g.askReply(t)
	if _, err := g.review.AcceptFix(ctx, pubUser, rr.ID); !errors.Is(err, review.ErrFixNotFix) {
		t.Errorf("accept a reply: %v", err)
	}
	if err := g.review.DiscardFix(ctx, pubUser, rr.ID); !errors.Is(err, review.ErrFixNotFix) {
		t.Errorf("discard a reply: %v", err)
	}
	for _, id := range []string{"", "x", "req_", "req_../../x", reqID(9)} {
		if _, err := f.review.AcceptFix(ctx, pubUser, id); err == nil {
			t.Errorf("accept %q", id)
		}
		if err := f.review.DiscardFix(ctx, pubUser, id); err == nil {
			t.Errorf("discard %q", id)
		}
	}
}

func TestFixAttackDiscardOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("not while the agent is on it", func(t *testing.T) {
		f, fg, req := fixAsked(t) // taken
		if err := f.review.DiscardFix(ctx, pubUser, req.ID); !errors.Is(err, review.ErrFixStillOpen) {
			t.Fatalf("taken: %v", err)
		}
		if len(fg.removed) != 0 || f.git.oid("yugao/fix-1") == "" {
			t.Fatalf("removed %v", fg.removed)
		}
		// Canceled, it may be: the worktree is there still until then.
		if _, err := f.review.Cancel(ctx, pubUser, req.ID); err != nil {
			t.Fatal(err)
		}
		if _, ok := fg.made[fixPath]; !ok {
			t.Fatal("the worktree went with the cancel")
		}
		if err := f.review.DiscardFix(ctx, pubUser, req.ID); err != nil {
			t.Fatalf("canceled: %v", err)
		}
	})
	t.Run("not while another fix is queued", func(t *testing.T) {
		f, fg, req, _ := acceptedFix(t)
		again, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{string(req.Threads[0])}})
		if err != nil {
			t.Fatal(err)
		}
		if again.Worktree != req.Worktree {
			t.Fatalf("worktrees: %q %q", again.Worktree, req.Worktree)
		}
		// The first request is done, the new one queued: the worktree is shared.
		if err := f.review.DiscardFix(ctx, pubUser, req.ID); !errors.Is(err, review.ErrFixStillOpen) {
			t.Fatalf("err = %v", err)
		}
		if len(fg.removed) != 0 {
			t.Fatalf("removed %v", fg.removed)
		}
	})
	t.Run("twice", func(t *testing.T) {
		f, fg, req, _ := acceptedFix(t)
		if err := f.review.DiscardFix(ctx, pubUser, req.ID); err != nil {
			t.Fatal(err)
		}
		if err := f.review.DiscardFix(ctx, pubUser, req.ID); err == nil {
			t.Fatal("thrown away twice")
		}
		if len(fg.removed) != 1 {
			t.Fatalf("removed %v", fg.removed)
		}
	})
	t.Run("what was accepted cannot be accepted after it", func(t *testing.T) {
		f, _, req, _ := acceptedFix(t)
		if err := f.review.DiscardFix(ctx, pubUser, req.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.review.AcceptFix(ctx, pubUser, req.ID); err == nil {
			t.Fatal("accepted a fix whose worktree is gone")
		}
		if pv := f.prepareRespond(t); pv.Fix != nil {
			t.Fatalf("pushed: %+v", pv.Fix)
		}
	})
	t.Run("asked again after it", func(t *testing.T) {
		f, fg, req, _ := acceptedFix(t)
		if err := f.review.DiscardFix(ctx, pubUser, req.ID); err != nil {
			t.Fatal(err)
		}
		again, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{string(req.Threads[0])}})
		if err != nil {
			t.Fatalf("ask again: %v", err)
		}
		if _, ok := fg.made[fixPath]; !ok || again.Worktree != fixPath {
			t.Fatalf("worktree = %q, made %v", again.Worktree, fg.made)
		}
		if f.git.oid("yugao/fix-1") != f.git.oid("feat/x") {
			t.Fatal("the new branch is not at the head")
		}
	})
	t.Run("two asked at once", func(t *testing.T) {
		f, _, req := fixAsked(t)
		if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{string(req.Threads[0])}}); err == nil {
			t.Fatal("two fixes are open")
		}
	})
}

// What the user accepted is what is pushed, and nothing else the agent does afterwards.
func TestFixAttackNothingPastTheAccepted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("the branch moved on after accepting", func(t *testing.T) {
		f, _, _, oid := acceptedFix(t)
		more := f.git.commit("yugao/fix-1", "sneaked in")
		pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false)
		if err == nil && pv.Fix != nil && (pv.Fix.OID != oid || pv.LocalOID == more) {
			t.Fatalf("the screen shows %+v, local %s", pv.Fix, pv.LocalOID)
		}
		if err == nil && pv.Push && pv.LocalOID == more {
			t.Fatalf("pushes %s", more)
		}
	})
	t.Run("the branch rewound to the head", func(t *testing.T) {
		f, _, _, _ := acceptedFix(t)
		f.git.setBranch("yugao/fix-1", f.git.oid("feat/x"))
		pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false)
		if err == nil && pv.Fix != nil {
			t.Fatalf("a fix is shown: %+v", pv.Fix)
		}
	})
	t.Run("the branch is gone", func(t *testing.T) {
		f, fg, _, _ := acceptedFix(t)
		f.git.mu.Lock()
		delete(f.git.branches, "yugao/fix-1")
		f.git.mu.Unlock()
		_ = fg
		pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false)
		if err == nil && pv.Fix != nil {
			t.Fatalf("a fix is shown: %+v", pv.Fix)
		}
	})
	t.Run("the branch moved between the screen and the approval", func(t *testing.T) {
		f, _, _, oid := acceptedFix(t)
		pv := f.prepareRespond(t)
		more := f.git.commit("yugao/fix-1", "sneaked in")
		if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err == nil {
			// Approved only if what is pushed is still the accepted one.
			f.send(t)
			if got, _ := f.remote.remoteOID("feat/x"); got == more {
				t.Fatalf("pushed %s", more)
			}
		}
		if got, _ := f.remote.remoteOID("feat/x"); got != oid && got != f.git.oid("feat/x") {
			t.Fatalf("remote = %s", got)
		}
	})
	t.Run("never forced", func(t *testing.T) {
		f, _, _, oid := acceptedFix(t)
		pv := f.prepareRespond(t)
		if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
			t.Fatal(err)
		}
		// Someone pushed to the PR's branch after the approval: not on the fix's history.
		theirs := f.git.commit("other", "theirs")
		f.remote.setBranch("feat/x", theirs)
		before := len(f.remote.pushed())
		f.send(t)
		if got, _ := f.remote.remoteOID("feat/x"); got != theirs {
			t.Fatalf("remote = %s (the fix %s)", got, oid)
		}
		if len(f.remote.pushed()) != before {
			t.Fatalf("pushes = %+v", f.remote.pushed()[before:])
		}
	})
}

// The store's file is writable by whoever can write .git: a row made up pushes nothing.
func TestFixAttackForgedRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("an accepted commit that is not the result", func(t *testing.T) {
		f, _, req, _ := acceptedFix(t)
		other := f.git.oid("feat/x")
		if _, err := f.sqlDB(t).Exec(`UPDATE agent_requests SET accepted_oid = ? WHERE id = ?`, other, req.ID); err != nil {
			t.Fatal(err)
		}
		if pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false); err == nil && pv.Fix != nil {
			t.Fatalf("fix = %+v", pv.Fix)
		}
	})
	t.Run("a result and an accepted commit of another branch", func(t *testing.T) {
		f, _, req, _ := acceptedFix(t)
		f.git.setBranch("elsewhere", "")
		other := f.git.commit("elsewhere", "not the fix's")
		if _, err := f.sqlDB(t).Exec(`UPDATE agent_requests SET result_oid = ?, accepted_oid = ? WHERE id = ?`, other, other, req.ID); err != nil {
			t.Fatal(err)
		}
		if pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false); err == nil && pv.Fix != nil {
			t.Fatalf("fix = %+v", pv.Fix)
		}
	})
	t.Run("oids that are not oids", func(t *testing.T) {
		for _, bad := range []string{"HEAD", "main", "--all", "xyz", strings.Repeat("A", 40), "a\x1b[2J"} {
			f, _, req, _ := acceptedFix(t)
			if _, err := f.sqlDB(t).Exec(`UPDATE agent_requests SET result_oid = ?, accepted_oid = ? WHERE id = ?`, bad, bad, req.ID); err != nil {
				t.Fatal(err)
			}
			if pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false); err == nil && pv.Fix != nil {
				t.Fatalf("%q: fix = %+v", bad, pv.Fix)
			}
		}
	})
	t.Run("a worktree that is not the fix's place", func(t *testing.T) {
		for _, p := range []string{"/", "/etc", "/work/hello", "/work/hello/.worktrees/other", "/work/hello/.worktrees/yugao-fix-octo-hello-1/..",
			"../x", "/work/hello/.worktrees/yugao-fix-octo-hello-2"} {
			f, fg, req, _ := acceptedFix(t)
			if _, err := f.sqlDB(t).Exec(`UPDATE agent_requests SET worktree = ? WHERE id = ?`, p, req.ID); err != nil {
				t.Fatal(err)
			}
			fg.made[p] = "x"
			if pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false); err == nil && pv.Fix != nil {
				t.Fatalf("%q: fix = %+v", p, pv.Fix)
			}
			if _, err := f.review.AcceptFix(ctx, pubUser, req.ID); err == nil {
				t.Errorf("%q: accepted", p)
			}
			if err := f.review.DiscardFix(ctx, pubUser, req.ID); err == nil {
				t.Errorf("%q: thrown away", p)
			}
			if len(fg.removed) != 0 {
				t.Errorf("%q: removed %v", p, fg.removed)
			}
		}
	})
	t.Run("a fix on a reply request", func(t *testing.T) {
		f, _, _, _ := acceptedFix(t)
		line := f.lineThread(t)
		_ = line
		if _, err := f.sqlDB(t).Exec(`UPDATE agent_requests SET kind = 'reply'`); err != nil {
			t.Fatal(err)
		}
		if pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false); err == nil && pv.Fix != nil {
			t.Fatalf("fix = %+v", pv.Fix)
		}
	})
}
