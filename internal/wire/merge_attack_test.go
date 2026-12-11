package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on merging the pull request (design.md 5.5, 6.6, 8 章): a sandbox that writes the
// store, answers that are lost or refused, the order of sync and send, and strings GitHub
// sends.

func (f *pubFixture) noMerge(t *testing.T) {
	t.Helper()
	if n := len(f.pulls.Merges()); n != 0 {
		t.Errorf("%d merges were sent: %+v", n, f.pulls.Merges())
	}
}

// A merge row written or changed from elsewhere is not sent.
func TestAttackMergeTamperedRows(t *testing.T) {
	t.Parallel()
	zeros := strings.Repeat("0", 64)
	for _, tc := range []struct {
		name string
		sql  []string
	}{
		{"method", []string{`UPDATE outbox SET payload = json_set(payload, '$.method', 'REBASE')`}},
		{"head oid", []string{`UPDATE outbox SET payload = json_set(payload, '$.head_oid', '` + strings.Repeat("a", 40) + `')`}},
		{"pr node id", []string{`UPDATE outbox SET payload = json_set(payload, '$.pr_node_id', 'PR_other')`}},
		{"base branch", []string{`UPDATE outbox SET payload = json_set(payload, '$.base_branch', 'release')`}},
		{"digest", []string{`UPDATE outbox SET digest = '` + zeros + `'`}},
		{"signature", []string{`UPDATE outbox SET signature = ''`}},
		{"viewer", []string{`UPDATE outbox SET viewer_id = 'U_other', viewer_login = 'other'`}},
		{"approval id", []string{`UPDATE outbox SET approval_id = 'apr_other' || approval_id`}},
		{"another change", []string{`PRAGMA foreign_keys = OFF`, `UPDATE outbox SET change_id = 'chg_other'`}},
		{"payload and digest both", []string{`UPDATE outbox SET payload = json_set(payload, '$.method', 'MERGE')`,
			`UPDATE outbox SET digest = '` + zeros + `'`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := mergeable(t)
			f.approveMerge(t, "")
			conn, err := f.rawDB(t).Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			for _, q := range tc.sql {
				if _, err := conn.ExecContext(ctx, q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			_, _ = f.s.Publish.Send(ctx) // the rows may have moved out of the change: an error is fine
			f.noMerge(t)
			if c := f.changeState(t); c.State == "closed" {
				t.Errorf("change closed")
			}
		})
	}
}

// A merge discarded, or done, is not brought back to pending by writing its state.
func TestAttackMergeStateRewrite(t *testing.T) {
	t.Parallel()
	t.Run("discarded by approving again", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("d", 40) })
		f.send(t) // held
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("feat/x") })
		f.approveMerge(t, "MERGE")
		// the first approval (held, then discarded) is put back as pending; the new one is
		// made discarded, so that only the old one could be sent
		if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE outbox SET state = CASE state WHEN 'discarded' THEN 'pending' ELSE 'discarded' END`); err != nil {
			t.Fatal(err)
		}
		f.send(t)
		f.noMerge(t)
	})
	t.Run("done put back to pending", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.send(t)
		if n := len(f.pulls.Merges()); n != 1 {
			t.Fatalf("%d merges", n)
		}
		// GitHub's pull request is reopened (a revert, say); the done approval is made pending.
		f.pulls.SetState(1, "OPEN")
		if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE outbox SET state = 'pending'`); err != nil {
			t.Fatal(err)
		}
		f.send(t)
		if n := len(f.pulls.Merges()); n != 1 {
			t.Errorf("%d merges after the done one was made pending", n)
		}
	})
	t.Run("discarded by the user", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("d", 40) })
		f.send(t) // held
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("feat/x") })
		if err := f.s.Publish.Discard(ctx, user, f.change); err != nil {
			t.Fatal(err)
		}
		if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE outbox SET state = 'pending'`); err != nil {
			t.Fatal(err)
		}
		f.send(t)
		f.noMerge(t)
	})
}

// A sandbox writing the store's copy of the pull request, or the change's link, does not
// make a merge reach another pull request or be held back from the real one.
func TestAttackMergeStoreCopies(t *testing.T) {
	t.Parallel()
	t.Run("snapshot says merged", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE pr_snapshots SET state = 'MERGED'`); err != nil {
			t.Fatal(err)
		}
		f.send(t)
		// GitHub says open: the merge is still made (the store's copy is not trusted to skip it).
		if n := len(f.pulls.Merges()); n != 1 {
			t.Errorf("%d merges, want 1", n)
		}
	})
	t.Run("pr number and node id rewritten", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE changes SET pr_node_id = 'PR_evil', pr_number = 99`); err != nil {
			t.Fatal(err)
		}
		f.send(t)
		for _, m := range f.pulls.Merges() {
			if m.PRID != "PR_1" {
				t.Errorf("merged %s", m.PRID)
			}
		}
		if n := len(f.pulls.Merges()); n != 0 {
			t.Errorf("%d merges after the link was rewritten", n)
		}
	})
	t.Run("pr number and node id rewritten, screen", func(t *testing.T) {
		f := mergeable(t)
		if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE changes SET pr_node_id = 'PR_evil', pr_number = 99`); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Publish.PrepareMerge(ctx, user, f.change); err == nil {
			t.Error("the screen opened for a rewritten link")
		}
	})
}

// A merge approved while the link was as it is, then the screen's values changed before
// y: ErrChanged, nothing approved.
func TestAttackMergeApproveWithStalePreview(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	pv := f.prepareMerge(t)
	f.repo.Write("a.go", "1\n2\n3\n")
	f.repo.Commit("more")
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); !errors.Is(err, app.ErrChanged) {
		t.Fatalf("approve = %v", err)
	}
	if got := f.states(t); got != "done" && strings.Contains(got, "pending") {
		t.Errorf("ops = %s", got)
	}
	f.send(t)
	f.noMerge(t)

	// a preview with the ids emptied, or a made-up method
	pv = f.prepareMerge2(t)
	bad := pv
	bad.PRNodeID = ""
	if _, err := f.s.Publish.ApproveMerge(ctx, user, bad); !errors.Is(err, app.ErrChanged) {
		t.Errorf("empty node id: %v", err)
	}
	bad = pv
	bad.Method = "FAST_FORWARD"
	if _, err := f.s.Publish.ApproveMerge(ctx, user, bad); err == nil {
		t.Error("a made-up method was approved")
	}
	bad = pv
	bad.PRNodeID = "PR_other"
	if _, err := f.s.Publish.ApproveMerge(ctx, user, bad); !errors.Is(err, app.ErrChanged) {
		t.Errorf("another node id: %v", err)
	}
	bad = pv
	bad.BaseRepo = "evil/hello"
	if _, err := f.s.Publish.ApproveMerge(ctx, user, bad); !errors.Is(err, app.ErrChanged) {
		t.Errorf("another base repo: %v", err)
	}
	f.noMerge(t)
}

// prepareMerge2 is the screen again after the local branch got a commit that GitHub has
// (pushed, here by moving GitHub's head to the local one).
func (f *pubFixture) prepareMerge2(t *testing.T) (pv readmodel.MergePreview) {
	t.Helper()
	head := f.repo.OID("feat/x")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = head })
	return f.prepareMerge(t)
}

// The answer is lost: sent again while the pull request is open and its head is the same;
// a head that moved meanwhile is not merged.
func TestAttackMergeLostAnswerHeadMoved(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.fake.CutAfter("MergePullRequest", 1)
	f.send(t)
	// The fake merged it before the cut; make it as if it had not, and the head moved.
	f.pulls.SetState(1, "OPEN")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("b", 40) })
	f.send(t)
	if n := len(f.pulls.Merges()); n != 1 {
		t.Errorf("%d merges, want only the first", n)
	}
	if s, _ := f.held(t); s != "held" {
		t.Errorf("ops = %s", s)
	}
}

// A merge GitHub keeps refusing with a server error stops as failed, and is not sent for ever.
func TestAttackMergeServerErrorStops(t *testing.T) {
	t.Parallel()
	for _, status := range []int{500, 502, 429} {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.fake.Fail("MergePullRequest", status, "boom\x1b[31m")
		for i := 0; i < 12; i++ {
			f.send(t)
		}
		if n := len(f.pulls.Merges()); n > 6 {
			t.Errorf("status %d: %d merges tried", status, n)
		}
		s, m := f.held(t)
		if status != 429 && s != "failed" {
			t.Errorf("status %d: ops = %s (%s)", status, s, m)
		}
		if strings.ContainsRune(m, 0x1b) {
			t.Errorf("escape in %q", m)
		}
		if c := f.changeState(t); c.State == "closed" {
			t.Errorf("status %d: change closed", status)
		}
	}
}

// The pull request cannot be read before the merge: nothing is merged blind.
func TestAttackMergeStateReadFails(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.fake.Fail("PullRequestState", 502, "bad gateway")
	for i := 0; i < 8; i++ {
		f.send(t)
	}
	f.noMerge(t)
	if s, _ := f.held(t); s == "done" {
		t.Errorf("ops = %s", s)
	}
}

// The pull request was merged on GitHub: sync, then send (or send, then sync) closes the
// change; a closed change gets no second merge and no new approval.
func TestAttackMergeSyncSendOrder(t *testing.T) {
	t.Parallel()
	t.Run("sync first", func(t *testing.T) {
		f := mergeable(t)
		pv := f.approveMerge(t, "")
		f.pulls.SetState(1, "MERGED")
		f.sync(t) // the merge is still to be sent: the change stays open until it is through
		f.send(t)
		f.noMerge(t)
		if c := f.changeState(t); c.State != "closed" {
			t.Errorf("after send: %s", c.State)
		}
		if _, err := f.s.Publish.PrepareMerge(ctx, user, f.change); !errors.Is(err, review.ErrChangeClosed) {
			t.Errorf("prepare on a closed change = %v", err)
		}
		if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); !errors.Is(err, review.ErrChangeClosed) {
			t.Errorf("approve on a closed change = %v", err)
		}
	})
	t.Run("send first", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.SetState(1, "MERGED")
		f.send(t)
		f.noMerge(t)
		if c := f.changeState(t); c.State != "closed" {
			t.Errorf("change = %s", c.State)
		}
	})
	t.Run("done then sync", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.send(t)
		f.send(t)
		if n := len(f.pulls.Merges()); n != 1 {
			t.Errorf("%d merges", n)
		}
		if c := f.changeState(t); c.State != "closed" {
			t.Errorf("change = %s", c.State)
		}
	})
}

// Approving again discards an earlier merge, held or failed, and takes back its signature.
func TestAttackMergeReapprove(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.MergeRefusal = "no" })
	f.send(t)
	if s, _ := f.held(t); s != "failed" {
		t.Fatalf("ops = %s", s)
	}
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.MergeRefusal = "" })
	pv := f.prepareMerge(t)
	if !pv.Reapprove {
		t.Fatalf("not approving again: %+v", pv)
	}
	f.approveMerge(t, "")
	// the old row, made pending, is not sent (its approval was revoked); only one merge goes
	if _, err := f.rawDB(t).ExecContext(ctx,
		`UPDATE outbox SET state = 'pending' WHERE state = 'discarded'`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := len(f.pulls.Merges()); n != 2 { // the refused one, then one merge at most
		t.Errorf("%d merges: %+v", n, f.pulls.Merges())
	}
	if c := f.changeState(t); c.State != "closed" {
		t.Errorf("change = %s", c.State)
	}
}

// A reply waiting to be sent keeps the merge screen shut.
func TestAttackMergeBlockedByPendingReply(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.ReviewDecision, r.ChecksState = "APPROVED", "SUCCESS" })
	if got := f.blockedBy(t); !strings.Contains(got, "終わっていない送り出しの操作があります") {
		t.Errorf("blocked by %q", got)
	}
	if _, err := f.s.Publish.PrepareMerge(ctx, agent, f.change); err == nil {
		t.Error("an agent opened the merge screen")
	}
}

// Strings GitHub sends do not carry control characters to the screen's values or messages.
func TestAttackMergeControlCharacters(t *testing.T) {
	t.Parallel()
	const esc = "\x1b]52;c;aGk=\x07\x1b[31m‮"
	bad := func(s string) bool { return strings.ContainsAny(s, "\x1b\x07‮") }
	t.Run("check names", func(t *testing.T) {
		f := mergeable(t)
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
			r.MergeState, r.ChecksState = "UNSTABLE", "FAILURE"
			r.Checks = []fakegithub.Check{{Name: "lint" + esc, Conclusion: "FAILURE"}}
		})
		pv := f.prepareMerge(t)
		for _, s := range append(append([]string{pv.MergeState, pv.Mergeable}, pv.Warnings...), append(pv.FailedChecks, pv.Approvers...)...) {
			if bad(s) {
				t.Errorf("control character in %q", s)
			}
		}
	})
	t.Run("merge state", func(t *testing.T) {
		f := mergeable(t)
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.MergeState = "BLOCKED" + esc })
		_, err := f.s.Publish.PrepareMerge(ctx, user, f.change)
		if err != nil && bad(err.Error()) {
			t.Errorf("control character in %q", err)
		}
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.MergeState = "CLEAN" + esc })
		pv, err := f.s.Publish.PrepareMerge(ctx, user, f.change)
		if err != nil {
			if bad(err.Error()) {
				t.Errorf("control character in %q", err)
			}
			return
		}
		if bad(pv.MergeState) {
			t.Errorf("control character in %q", pv.MergeState)
		}
	})
	t.Run("approver login", func(t *testing.T) {
		f := mergeable(t)
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
			r.Latest = []fakegithub.Review{{Author: "rev" + esc, Association: "MEMBER", State: "APPROVED"}}
		})
		pv := f.prepareMerge(t)
		for _, a := range pv.Approvers {
			if bad(a) {
				t.Errorf("control character in %q", a)
			}
		}
	})
	t.Run("refusal", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.MergeRefusal = "no" + esc })
		f.send(t)
		_, m := f.held(t)
		if bad(m) {
			t.Errorf("control character in %q", m)
		}
	})
}
