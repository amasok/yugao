package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Merging the pull request (openspec/changes/archive/2026-12-04-review-response design.md 5.5, 6.6, 10 章の
// 「merge」, tasks 4.1〜4.4), through the fake GitHub.

// mergeable is a published change whose pull request GitHub says may be merged: approved
// by rev, its checks passed, its head the local one.
func mergeable(t *testing.T) *pubFixture {
	t.Helper()
	f := published(t)
	head := f.repo.OID("feat/x")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.HeadOID = head
		r.ReviewDecision = "APPROVED"
		r.ChecksState = "SUCCESS"
		r.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "APPROVED"}}
	})
	return f
}

func (f *pubFixture) prepareMerge(t *testing.T) readmodel.MergePreview {
	t.Helper()
	pv, err := f.s.Publish.PrepareMerge(ctx, user, f.change)
	if err != nil {
		t.Fatalf("prepare merge: %v", err)
	}
	return pv
}

func (f *pubFixture) approveMerge(t *testing.T, method string) readmodel.MergePreview {
	t.Helper()
	pv := f.prepareMerge(t)
	if method != "" {
		pv.Method = method
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatalf("approve merge: %v", err)
	}
	return pv
}

// blockedBy is why the merge screen does not open.
func (f *pubFixture) blockedBy(t *testing.T) string {
	t.Helper()
	_, err := f.s.Publish.PrepareMerge(ctx, user, f.change)
	var be *app.MergeBlockedError
	if !errors.As(err, &be) {
		t.Fatalf("prepare merge = %v, want it blocked", err)
	}
	return strings.Join(be.Reasons, " / ")
}

// Approved and the checks passed: squash at first, the merge goes with the approved head,
// and the change is closed; a second send sends nothing more.
func TestMergeRoundTrip(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	head := f.repo.OID("feat/x")
	pv := f.prepareMerge(t)
	if pv.Method != "SQUASH" || strings.Join(pv.Methods, ",") != "MERGE,SQUASH,REBASE" || pv.HeadOID != head ||
		pv.Base != "main" || pv.BaseRepo != "octo/hello" || len(pv.Approvers) != 1 || pv.Approvers[0] != "rev" {
		t.Fatalf("preview = %+v", pv)
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, agent, pv); !errors.Is(err, actor.ErrUserOnly) {
		t.Fatalf("an agent approved: %v", err)
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	res := f.send(t)
	if len(res.Merged) != 1 || res.Merged[0] != f.change || res.Stopped != "" {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	ms := f.pulls.Merges()
	if len(ms) != 1 || ms[0].PRID != "PR_1" || ms[0].HeadOID != head || ms[0].Method != "SQUASH" {
		t.Fatalf("merges = %+v", ms)
	}
	if c := f.changeState(t); c.State != "closed" {
		t.Errorf("change = %s, want closed", c.State)
	}
	f.send(t)
	if n := len(f.pulls.Merges()); n != 1 {
		t.Errorf("%d merges after a second send", n)
	}
}

// The screen opens only when everything is as it must be; else it says what is not.
func TestMergeScreenConditions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		edit func(*fakegithub.ReviewData)
		want string // a reason; "" when the screen opens
		warn string
	}{
		{name: "clean", edit: func(*fakegithub.ReviewData) {}},
		{name: "has hooks", edit: func(r *fakegithub.ReviewData) { r.MergeState = "HAS_HOOKS" }},
		{name: "no review needed", edit: func(r *fakegithub.ReviewData) { r.ReviewDecision, r.Latest = "", nil }},
		{name: "no checks", edit: func(r *fakegithub.ReviewData) { r.ChecksState = "" }},
		{name: "unstable", edit: func(r *fakegithub.ReviewData) {
			r.MergeState, r.ChecksState = "UNSTABLE", "FAILURE"
			r.Checks = []fakegithub.Check{{Name: "lint", Conclusion: "FAILURE"}}
		}, warn: "必須でない check が失敗しています: lint"},
		{name: "unstable, one still running", edit: func(r *fakegithub.ReviewData) {
			r.MergeState, r.ChecksState = "UNSTABLE", "PENDING"
			r.Checks = []fakegithub.Check{{Name: "lint", Conclusion: "FAILURE"}, {Name: "e2e", Status: "IN_PROGRESS"}}
		}, warn: "必須でない check が失敗しています: lint"},
		// GitHub says UNSTABLE while a check not required is still running (#37).
		{name: "unstable, only running", edit: func(r *fakegithub.ReviewData) {
			r.MergeState, r.ChecksState = "UNSTABLE", "PENDING"
			r.Checks = []fakegithub.Check{{Name: "e2e", Status: "IN_PROGRESS"}}
		}, warn: "必須でない check が実行中です: e2e"},
		{name: "blocked", edit: func(r *fakegithub.ReviewData) { r.MergeState = "BLOCKED" }, want: "保護のルールで止まっています"},
		{name: "behind", edit: func(r *fakegithub.ReviewData) { r.MergeState = "BEHIND" }, want: "base より遅れています"},
		{name: "dirty", edit: func(r *fakegithub.ReviewData) { r.MergeState, r.Mergeable = "DIRTY", "CONFLICTING" }, want: "conflict があります"},
		{name: "draft", edit: func(r *fakegithub.ReviewData) { r.MergeState = "DRAFT" }, want: "draft の PR です"},
		{name: "unknown", edit: func(r *fakegithub.ReviewData) { r.MergeState, r.Mergeable = "UNKNOWN", "UNKNOWN" }, want: "GitHub が計算中です"},
		{name: "changes requested", edit: func(r *fakegithub.ReviewData) { r.ReviewDecision = "CHANGES_REQUESTED" }, want: "変更の依頼が残っています"},
		{name: "not given, all well", edit: func(r *fakegithub.ReviewData) { r.NoMergeState = true }},
		{name: "not given, review required", edit: func(r *fakegithub.ReviewData) {
			r.NoMergeState, r.ReviewDecision = true, "REVIEW_REQUIRED"
		}, want: "必須のレビューが残っています"},
		{name: "not given, checks failed", edit: func(r *fakegithub.ReviewData) {
			r.NoMergeState, r.ChecksState = true, "FAILURE"
		}, want: "CI が成功していません"},
		{name: "not given, checks pending", edit: func(r *fakegithub.ReviewData) {
			r.NoMergeState, r.ChecksState = true, "PENDING"
		}, want: "CI が成功していません"},
		{name: "not given, conflicting", edit: func(r *fakegithub.ReviewData) {
			r.NoMergeState, r.Mergeable = true, "CONFLICTING"
		}, want: "merge できると言っていません"},
		{name: "no method", edit: func(r *fakegithub.ReviewData) { r.NoMerge, r.NoSquash, r.NoRebase = true, true, true },
			want: "使える merge の方法がありません"},
		{name: "github ahead", edit: func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("e", 40) },
			want: "GitHub のブランチに手元にないコミットがあります"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := mergeable(t)
			f.pulls.EditReview(1, tc.edit)
			if tc.want != "" {
				if got := f.blockedBy(t); !strings.Contains(got, tc.want) {
					t.Errorf("blocked by %q, want %q", got, tc.want)
				}
				return
			}
			pv := f.prepareMerge(t)
			if got := strings.Join(pv.Warnings, " / "); got != tc.warn {
				t.Errorf("warnings = %q, want %q", got, tc.warn)
			}
		})
	}
}

// The local side of the conditions: the agent's turn, commits not pushed, an operation not
// finished; and the method when squash is not allowed.
func TestMergeScreenLocalConditions(t *testing.T) {
	t.Parallel()
	t.Run("agent's turn", func(t *testing.T) {
		f := handedOff(t)
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.ReviewDecision, r.ChecksState = "APPROVED", "SUCCESS" })
		if got := f.blockedBy(t); !strings.Contains(got, "エージェントの番です") {
			t.Errorf("blocked by %q", got)
		}
	})
	t.Run("not pushed", func(t *testing.T) {
		f := mergeable(t)
		f.repo.Write("a.go", "1\n2\n3\n")
		f.repo.Commit("fix")
		if got := f.blockedBy(t); !strings.Contains(got, "push していないコミットがあります") {
			t.Errorf("blocked by %q", got)
		}
	})
	t.Run("an approval not sent", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		if got := f.blockedBy(t); !strings.Contains(got, "終わっていない送り出しの操作があります") {
			t.Errorf("blocked by %q", got)
		}
	})
	t.Run("no squash", func(t *testing.T) {
		f := mergeable(t)
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.NoSquash = true })
		pv := f.prepareMerge(t)
		if pv.Method != "MERGE" || strings.Join(pv.Methods, ",") != "MERGE,REBASE" {
			t.Fatalf("methods = %v %s", pv.Methods, pv.Method)
		}
		pv.Method = "SQUASH"
		if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err == nil {
			t.Error("a method the repository does not allow was approved")
		}
	})
}

// A sandbox writing the store's copy of the pull request does not open the screen: it is
// what the sync it runs reads that counts (design.md 8 章).
func TestMergeScreenIgnoresTheStoresCopy(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.MergeState, r.ChecksState = "BLOCKED", "FAILURE" })
	f.sync(t)
	if _, err := f.db(t).Exec(`UPDATE pr_snapshots SET merge_state = 'CLEAN', checks = '{"state":"SUCCESS","items":[]}'`); err != nil {
		t.Fatal(err)
	}
	if got := f.blockedBy(t); !strings.Contains(got, "保護のルール") {
		t.Errorf("blocked by %q", got)
	}
}

// After the approval GitHub's head moved (a push elsewhere): held, nothing merged.
func TestMergeHeldWhenGitHubHeadMoves(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("d", 40) })
	f.send(t)
	if s, m := f.held(t); s != "held" || !strings.Contains(m, "head / base が変わりました") {
		t.Fatalf("ops = %s (%s)", s, m)
	}
	if n := len(f.pulls.Merges()); n != 0 {
		t.Errorf("%d merges sent", n)
	}
	if c := f.changeState(t); c.State != "published" {
		t.Errorf("change = %s", c.State)
	}
}

// After the approval the pull request's base was changed: held, nothing merged; approving
// again after the base is back merges, the held one discarded.
func TestMergeHeldWhenBaseMoves(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.BaseRef = "release" })
	f.send(t)
	if s, _ := f.held(t); s != "held" {
		t.Fatalf("ops = %s", s)
	}
	if n := len(f.pulls.Merges()); n != 0 {
		t.Fatalf("%d merges sent", n)
	}
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.BaseRef = "" })
	pv := f.prepareMerge(t)
	if !pv.Reapprove {
		t.Errorf("not approving again: %+v", pv)
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); len(res.Merged) != 1 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	if s := f.states(t); s != "done" {
		t.Errorf("the latest approval = %s", s)
	}
	if n := len(f.pulls.Merges()); n != 1 {
		t.Errorf("%d merges", n)
	}
}

// After the approval the local branch moved: held (the fingerprint), nothing merged.
func TestMergeHeldWhenLocalHeadMoves(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.repo.Write("a.go", "1\n2\n3\n")
	f.repo.Commit("more")
	f.send(t)
	if s, m := f.held(t); s != "held" || !strings.Contains(m, "手元の head") {
		t.Fatalf("ops = %s (%s)", s, m)
	}
	if n := len(f.pulls.Merges()); n != 0 {
		t.Errorf("%d merges sent", n)
	}
}

// The answer of the merge was lost after GitHub merged and deleted the branch: the next
// send reads the pull request again, finds it merged and does not send it twice.
func TestMergeAnswerLost(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.fake.CutAfter("MergePullRequest", 1)
	if res := f.send(t); len(res.Merged) != 0 {
		t.Fatalf("send = %+v", res)
	}
	if s := f.states(t); s != "pending" {
		t.Fatalf("after the lost answer: %s", s)
	}
	f.repo.Git("--git-dir", f.bare, "update-ref", "-d", "refs/heads/feat/x") // deleted on merge
	res := f.send(t)
	if len(res.Merged) != 1 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	if s, m := f.held(t); s != "done" || m != "" {
		t.Errorf("ops = %s (%s)", s, m)
	}
	if n := len(f.pulls.Merges()); n != 1 {
		t.Errorf("%d merges sent", n)
	}
	if c := f.changeState(t); c.State != "closed" {
		t.Errorf("change = %s", c.State)
	}
}

// Merged already (by yugao, or by someone else): done without a merge; at another head,
// done with a warning.
func TestMergeAlreadyMerged(t *testing.T) {
	t.Parallel()
	t.Run("same head", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.SetState(1, "MERGED")
		if res := f.send(t); len(res.Merged) != 1 {
			t.Fatalf("send = %+v", res)
		}
		if n := len(f.pulls.Merges()); n != 0 {
			t.Errorf("%d merges sent", n)
		}
		if c := f.changeState(t); c.State != "closed" {
			t.Errorf("change = %s", c.State)
		}
	})
	t.Run("another head", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		other := strings.Repeat("c", 40)
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = other })
		f.pulls.SetState(1, "MERGED")
		if res := f.send(t); len(res.Merged) != 1 {
			t.Fatalf("send = %+v", res)
		}
		ops := f.ops(t)
		if len(ops) != 1 || ops[0].State != "done" || !strings.Contains(ops[0].Warning, "承認したものと違う head (ccccccc)") {
			t.Errorf("ops = %+v", ops)
		}
		if n := len(f.pulls.Merges()); n != 0 {
			t.Errorf("%d merges sent", n)
		}
	})
}

// GitHub refusing the merge (a protection rule): failed, with GitHub's words; closed: failed.
func TestMergeRefused(t *testing.T) {
	t.Parallel()
	t.Run("protection", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
			r.MergeRefusal = "Required status check \"ci\" is expected.\x1b]52;c;aGk=\x07"
		})
		f.send(t)
		s, m := f.held(t)
		if s != "failed" || !strings.Contains(m, "Required status check") || strings.ContainsRune(m, 0x1b) {
			t.Fatalf("ops = %s (%q)", s, m)
		}
		if c := f.changeState(t); c.State != "published" {
			t.Errorf("change = %s", c.State)
		}
	})
	t.Run("closed", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.SetState(1, "CLOSED")
		f.send(t)
		if s, m := f.held(t); s != "failed" || !strings.Contains(m, "PR は閉じられています") {
			t.Fatalf("ops = %s (%s)", s, m)
		}
		if n := len(f.pulls.Merges()); n != 0 {
			t.Errorf("%d merges sent", n)
		}
	})
}

// A merge approval written to the store (no signature of the host's key) is not sent.
func TestMergeForgedApprovalNotSent(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	if _, err := f.db(t).Exec(`UPDATE outbox SET payload = replace(payload, '"SQUASH"', '"MERGE"')`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if s, _ := f.held(t); s != "held" {
		t.Errorf("ops = %s", s)
	}
	if n := len(f.pulls.Merges()); n != 0 {
		t.Errorf("%d merges sent", n)
	}
}
