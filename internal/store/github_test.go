package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 3 moves a store of the first stage on: its threads and comments are local, its
// comments seen and handed to the agents as before, and a published change has no signed
// link (it is not synced until L links it again).
func TestMigration3KeepsTheFirstStage(t *testing.T) {
	t.Parallel()
	all := migrations
	o := under(all[:2])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	for _, q := range []string{
		`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, state, title, pr_number,
  pr_node_id, pr_url, created_by, created_at, updated_at) VALUES ('` + chg1 + `', 'mine', 'main', 'feat/x', '` + oid("a") + `', '` +
			oid("b") + `', '` + oid("a") + `', 'user', 'published', '題', 1, 'PR_1', 'https://github.com/octocat/hello/pull/1',
  'agent:cli', '` + ts + `', '` + ts + `')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) VALUES ('` + th1 + `', '` + chg1 +
			`', 'open', 'user:tui', '` + ts + `', '` + ts + `')`,
		`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at) VALUES ('` + cm1 + `', '` + th1 +
			`', 'agent:cli', 'sent_local', 'はい', 1, '` + ts + `', '` + ts + `')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	err = s.View(ctx, func(tx *Tx) error {
		c, err := tx.Change(chg1)
		if err != nil {
			return err
		}
		if c.State != review.StatePublished || c.PRNumber != 1 || c.PRLinkSig != "" {
			t.Errorf("change = %+v", c)
		}
		th, err := tx.Thread(th1)
		if err != nil {
			return err
		}
		if th.IsGitHub() {
			t.Errorf("thread = %+v", th)
		}
		cms, err := tx.Comments(th1)
		if err != nil {
			return err
		}
		if len(cms) != 1 || cms[0].IsGitHub() || !cms[0].Seen || !cms[0].AgentVisible {
			t.Errorf("comments = %+v", cms)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Migration 3 (openspec/changes/archive/2026-12-04-review-response design.md 3.1): the GitHub rows, the pull
// request's snapshot and the pause, written and read back; the GitHub text goes through
// termsafe like any other.
func TestGitHubRowsRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	c := sampleChange(chg1, "feat/x")
	a := &anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 2, Line: 3, CommitOID: oid("a")}
	th := review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, Anchor: a, Origin: review.OriginGitHub,
		CreatedBy: "github:rev", CreatedAt: t0, UpdatedAt: t0,
		GH: review.GHThread{NodeID: "PRRT_1", Subject: review.SubjectLine, CanReply: true, Awaiting: true}}
	file := review.Thread{ID: "th_01J00000000000000000000002", ChangeID: chg1, State: review.ThreadOpen, Origin: review.OriginGitHub,
		CreatedBy: "github:rev", CreatedAt: t0, UpdatedAt: t0, GH: review.GHThread{NodeID: "PRRT_2", Subject: review.SubjectFile, Path: "dir/b.go"}}
	cm := review.Comment{ID: cm1, ThreadID: th1, Author: "github:rev", State: review.SentLocal, Body: "直して\x1b]52;c;aGk=\x07",
		CreatedAt: t0, UpdatedAt: t0, Origin: review.OriginGitHub,
		GH: review.GHComment{NodeID: "PRRC_1", URL: "https://github.com/octocat/hello/pull/1#discussion_r1", Kind: review.KindReviewComment,
			AuthorType: "User", Insider: true, HiddenHTML: true}}
	snap := review.PRSnapshot{ChangeID: chg1, Number: 1, NodeID: "PR_1", State: review.PROpen, HeadOID: oid("c"), BaseBranch: "main",
		ReviewDecision: "CHANGES_REQUESTED", MergeMethods: []string{"MERGE"},
		Checks:    review.Checks{State: "FAILURE", Items: []review.CheckItem{{Name: "test\x1b[31m", State: "FAILURE"}}},
		Reviewers: []review.Reviewer{{Login: "rev", State: "CHANGES_REQUESTED"}}, ViewerLogin: "me", Complete: true,
		ReadAt: t0, SyncedAt: t0.Add(time.Second)}
	until := t0.Add(time.Minute)
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InitRepoMeta(review.RepoMeta{Owner: "octocat", Name: "hello", Remote: "origin", UpdatedAt: t0}); err != nil {
			return err
		}
		if err := tx.InsertChange(c); err != nil {
			return err
		}
		if err := tx.SetPRLink(review.SignedPRLink{ChangeID: chg1, Number: 1, NodeID: "PR_1", URL: "https://github.com/octocat/hello/pull/1", Sig: "sig"}, t0); err != nil {
			return err
		}
		for _, x := range []review.Thread{th, file} {
			if err := tx.InsertGHThread(x); err != nil {
				return err
			}
		}
		if err := tx.InsertGHComment(cm); err != nil {
			return err
		}
		if err := tx.PutPRSnapshot(snap); err != nil {
			return err
		}
		return tx.SetBackoff(until, 60)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.View(ctx, func(tx *Tx) error {
		ch, err := tx.Change(chg1)
		if err != nil {
			return err
		}
		if ch.State != review.StatePublished || ch.PRLinkSig != "sig" || ch.PRNumber != 1 {
			t.Errorf("change = %+v", ch)
		}
		got, err := tx.Thread(th1)
		if err != nil {
			return err
		}
		if !got.IsGitHub() || got.GH.NodeID != "PRRT_1" || !got.GH.Awaiting || got.Anchor == nil || got.Anchor.Line != 3 {
			t.Errorf("thread = %+v", got)
		}
		f, err := tx.Thread(file.ID)
		if err != nil {
			return err
		}
		if f.Anchor != nil || f.GH.Path != "dir/b.go" || f.GH.Subject != review.SubjectFile {
			t.Errorf("file thread = %+v", f)
		}
		cms, err := tx.Comments(th1)
		if err != nil {
			return err
		}
		if len(cms) != 1 || cms[0].Body != "直して]52;c;aGk=" || cms[0].Seen || cms[0].AgentVisible || !cms[0].GH.Insider ||
			cms[0].GH.NodeID != "PRRC_1" {
			t.Errorf("comments = %+v", cms)
		}
		sn, ok, err := tx.PRSnapshot(chg1)
		if err != nil {
			return err
		}
		if !ok || sn.Checks.Items[0].Name != "test[31m" || sn.Reviewers[0].Login != "rev" || !sn.ReadAt.Equal(t0) || !sn.Complete {
			t.Errorf("snapshot = %+v", sn)
		}
		u, sec, ok, err := tx.Backoff()
		if err != nil || !ok || !u.Equal(until) || sec != 60 {
			t.Errorf("backoff = %v %d %v %v", u, sec, ok, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The use cases' own writes do not reach GitHub's rows.
	err = s.Update(ctx, func(tx *Tx) error {
		local := review.Thread{ID: "th_01J00000000000000000000003", ChangeID: chg1, State: review.ThreadOpen, CreatedBy: actor.UserTUI,
			CreatedAt: t0, UpdatedAt: t0}
		if err := tx.InsertThread(local); err != nil {
			return err
		}
		local.GH.NodeID = "PRRT_9"
		if err := tx.UpdateGHThread(local); err == nil {
			t.Error("UpdateGHThread wrote a local thread")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
