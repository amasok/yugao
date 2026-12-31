package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on merging the pull request (design.md 5.5, 6.6, 8 章) on the ports' fakes: a
// sandbox that writes the store, answers that are lost or refused, the order of sync and
// send. The strings GitHub sends (control characters in check names, states, logins and
// refusals) are made safe by ghsync and the store: wire sends them through the fake GitHub.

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
			t.Parallel()
			ctx := context.Background()
			f := mergeable(t)
			f.approveMerge(t, "")
			conn, err := f.db(t).Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			for _, q := range tc.sql {
				if _, err := conn.ExecContext(ctx, q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			_, _ = f.publish.Send(ctx) // the rows may have moved out of the change: an error is fine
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
		t.Parallel()
		f := mergeable(t)
		head := f.git.oid("feat/x")
		f.approveMerge(t, "")
		f.hub.edit(1, func(p *hubPR) { p.headOID = strings.Repeat("d", 40) })
		f.send(t) // held
		f.hub.edit(1, func(p *hubPR) { p.headOID = head })
		f.approveMerge(t, "MERGE")
		// the first approval (held, then discarded) is put back as pending; the new one is
		// made discarded, so that only the old one could be sent
		f.exec(t, `UPDATE outbox SET state = CASE state WHEN 'discarded' THEN 'pending' ELSE 'discarded' END`)
		f.send(t)
		f.noMerge(t)
	})
	t.Run("done put back to pending", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.approveMerge(t, "")
		f.send(t)
		if n := len(f.hub.mergesOf()); n != 1 {
			t.Fatalf("%d merges", n)
		}
		// GitHub's pull request is reopened (a revert, say); the done approval is made pending.
		f.hub.edit(1, func(p *hubPR) { p.state = review.PROpen })
		f.exec(t, `UPDATE outbox SET state = 'pending'`)
		f.send(t)
		if n := len(f.hub.mergesOf()); n != 1 {
			t.Errorf("%d merges after the done one was made pending", n)
		}
	})
	t.Run("discarded by the user", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		head := f.git.oid("feat/x")
		f.approveMerge(t, "")
		f.hub.edit(1, func(p *hubPR) { p.headOID = strings.Repeat("d", 40) })
		f.send(t) // held
		f.hub.edit(1, func(p *hubPR) { p.headOID = head })
		if err := f.publish.Discard(context.Background(), pubUser, f.change); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE outbox SET state = 'pending'`)
		f.send(t)
		f.noMerge(t)
	})
}

// A sandbox writing the store's copy of the pull request, or the change's link, does not
// make a merge reach another pull request or be held back from the real one.
func TestAttackMergeStoreCopies(t *testing.T) {
	t.Parallel()
	t.Run("snapshot says merged", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.approveMerge(t, "")
		f.exec(t, `UPDATE pr_snapshots SET state = 'MERGED'`)
		f.send(t)
		// GitHub says open: the merge is still made (the store's copy is not trusted to skip it).
		if n := len(f.hub.mergesOf()); n != 1 {
			t.Errorf("%d merges, want 1", n)
		}
	})
	t.Run("pr number and node id rewritten", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.approveMerge(t, "")
		f.exec(t, `UPDATE changes SET pr_node_id = 'PR_evil', pr_number = 99`)
		f.send(t)
		f.noMerge(t)
	})
	t.Run("the link's signature broken", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.approveMerge(t, "")
		f.exec(t, `UPDATE changes SET pr_link_sig = 'bad'`)
		f.send(t)
		f.noMerge(t)
		if s, _ := f.held(t); s != "held" {
			t.Errorf("ops = %s, want held", s)
		}
	})
	t.Run("pr number and node id rewritten, screen", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.exec(t, `UPDATE changes SET pr_node_id = 'PR_evil', pr_number = 99`)
		if _, err := f.publish.PrepareMerge(context.Background(), pubUser, f.change); err == nil {
			t.Error("the screen opened for a rewritten link")
		}
	})
}

// A merge approved while the link was as it is, then the screen's values changed before
// it: ErrChanged, nothing approved.
func TestAttackMergeApproveWithStalePreview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := mergeable(t)
	pv := f.prepareMerge(t)
	f.commitOnHead("more")
	if _, err := f.publish.ApproveMerge(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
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
	if _, err := f.publish.ApproveMerge(ctx, pubUser, bad); !errors.Is(err, ErrChanged) {
		t.Errorf("empty node id: %v", err)
	}
	bad = pv
	bad.Method = "FAST_FORWARD"
	if _, err := f.publish.ApproveMerge(ctx, pubUser, bad); err == nil {
		t.Error("a made-up method was approved")
	}
	bad = pv
	bad.PRNodeID = "PR_other"
	if _, err := f.publish.ApproveMerge(ctx, pubUser, bad); !errors.Is(err, ErrChanged) {
		t.Errorf("another node id: %v", err)
	}
	bad = pv
	bad.BaseRepo = "evil/hello"
	if _, err := f.publish.ApproveMerge(ctx, pubUser, bad); !errors.Is(err, ErrChanged) {
		t.Errorf("another base repo: %v", err)
	}
	f.noMerge(t)
}

// prepareMerge2 is the screen again after the local branch got a commit that GitHub has
// (pushed, here by moving GitHub's head to the local one).
func (f *sendFix) prepareMerge2(t *testing.T) readmodel.MergePreview {
	t.Helper()
	head := f.git.oid("feat/x")
	f.remote.setBranch("feat/x", head)
	f.hub.edit(1, func(p *hubPR) { p.headOID = head })
	return f.prepareMerge(t)
}

// The answer is lost: sent again while the pull request is open and its head is the same;
// a head that moved meanwhile is not merged.
func TestAttackMergeLostAnswerHeadMoved(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.hub.cutAfter("MergePullRequest", 1)
	f.send(t)
	// The fake merged it before the cut; make it as if it had not, and the head moved.
	f.hub.edit(1, func(p *hubPR) { p.state, p.headOID = review.PROpen, strings.Repeat("b", 40) })
	f.send(t)
	if n := len(f.hub.mergesOf()); n != 1 {
		t.Errorf("%d merges, want only the first", n)
	}
	if s, _ := f.held(t); s != "held" {
		t.Errorf("ops = %s", s)
	}
}

// A merge whose answer is never sure (GitHub's server errors) stops as failed, and is not
// sent for ever (wire: the statuses as ghsync reads them).
func TestAttackMergeServerErrorStops(t *testing.T) {
	t.Parallel()
	for name, r := range map[string]outbox.Report{
		"unsure":    {Outcome: outbox.Unsure, Message: "送れたか分からないので確かめています"},
		"retryable": {Outcome: outbox.Retryable, Message: "boom"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mergeable(t)
			f.approveMerge(t, "")
			f.hub.fail("MergePullRequest", &r)
			for i := 0; i < 12; i++ {
				f.send(t)
			}
			if n := len(f.hub.mergesOf()); n > 6 {
				t.Errorf("%d merges tried", n)
			}
			if s, m := f.held(t); s != "failed" {
				t.Errorf("ops = %s (%s)", s, m)
			}
			if c := f.changeState(t); c.State == "closed" {
				t.Error("change closed")
			}
		})
	}
}

// The pull request cannot be read before the merge: nothing is merged blind.
func TestAttackMergeStateReadFails(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.hub.failRead("PullRequestState", &outbox.Report{Outcome: outbox.Retryable, Message: "bad gateway"})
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
	ctx := context.Background()
	t.Run("sync first", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		pv := f.approveMerge(t, "")
		f.hub.edit(1, func(p *hubPR) { p.state = review.PRMerged })
		f.syncPR(t) // the merge is still to be sent: the change stays open until it is through
		f.send(t)
		f.noMerge(t)
		if c := f.changeState(t); c.State != "closed" {
			t.Errorf("after send: %s", c.State)
		}
		if _, err := f.publish.PrepareMerge(ctx, pubUser, f.change); !errors.Is(err, review.ErrChangeClosed) {
			t.Errorf("prepare on a closed change = %v", err)
		}
		if _, err := f.publish.ApproveMerge(ctx, pubUser, pv); !errors.Is(err, review.ErrChangeClosed) {
			t.Errorf("approve on a closed change = %v", err)
		}
	})
	t.Run("send first", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.approveMerge(t, "")
		f.hub.edit(1, func(p *hubPR) { p.state = review.PRMerged })
		f.send(t)
		f.noMerge(t)
		if c := f.changeState(t); c.State != "closed" {
			t.Errorf("change = %s", c.State)
		}
	})
	t.Run("done then sync", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.approveMerge(t, "")
		f.send(t)
		f.send(t)
		if n := len(f.hub.mergesOf()); n != 1 {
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
	f.hub.edit(1, func(p *hubPR) { p.mergeRefusal = "no" })
	f.send(t)
	if s, _ := f.held(t); s != "failed" {
		t.Fatalf("ops = %s", s)
	}
	f.hub.edit(1, func(p *hubPR) { p.mergeRefusal = "" })
	pv := f.prepareMerge(t)
	if !pv.Reapprove {
		t.Fatalf("not approving again: %+v", pv)
	}
	f.approveMerge(t, "")
	// the old row, made pending, is not sent (its approval was revoked); only one merge goes
	f.exec(t, `UPDATE outbox SET state = 'pending' WHERE state = 'discarded'`)
	f.send(t)
	if n := len(f.hub.mergesOf()); n != 2 { // the refused one, then one merge at most
		t.Errorf("%d merges: %+v", n, f.hub.mergesOf())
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
	f.hub.edit(1, func(p *hubPR) { p.decision, p.checks = "APPROVED", review.Checks{State: "SUCCESS"} })
	if got := f.blockedBy(t); !strings.Contains(got, "終わっていない送り出しの操作があります") {
		t.Errorf("blocked by %q", got)
	}
	if _, err := f.publish.PrepareMerge(context.Background(), pubAgent, f.change); err == nil {
		t.Error("an agent opened the merge screen")
	}
}
