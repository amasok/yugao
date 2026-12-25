package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Merging the pull request (openspec/changes/archive/2026-12-04-review-response design.md 5.5, 6.6, 10 章の
// 「merge」, tasks 4.1〜4.4) on the ports' fakes and the real store. GitHub's values reach
// the use case as ghsync reads them (merge states, checks, methods); wire sends them
// through the fake GitHub.

// mergeable is a published change whose pull request GitHub says may be merged: approved
// by rev, its checks passed, its head the local one.
func mergeable(t *testing.T) *sendFix {
	t.Helper()
	f := newSendFix(t)
	f.published(t)
	head := f.git.oid("feat/x")
	f.hub.edit(1, func(p *hubPR) {
		p.headOID = head
		p.decision = "APPROVED"
		p.checks = review.Checks{State: "SUCCESS"}
		p.latest = []hubLatest{{login: "rev", association: "MEMBER", state: "APPROVED"}}
	})
	return f
}

func (f *sendFix) prepareMerge(t *testing.T) readmodel.MergePreview {
	t.Helper()
	pv, err := f.publish.PrepareMerge(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatalf("prepare merge: %v", err)
	}
	return pv
}

func (f *sendFix) approveMerge(t *testing.T, method string) readmodel.MergePreview {
	t.Helper()
	pv := f.prepareMerge(t)
	if method != "" {
		pv.Method = method
	}
	if _, err := f.publish.ApproveMerge(context.Background(), pubUser, pv); err != nil {
		t.Fatalf("approve merge: %v", err)
	}
	return pv
}

// blockedBy is why the merge screen does not open.
func (f *sendFix) blockedBy(t *testing.T) string {
	t.Helper()
	_, err := f.publish.PrepareMerge(context.Background(), pubUser, f.change)
	var be *MergeBlockedError
	if !errors.As(err, &be) {
		t.Fatalf("prepare merge = %v, want it blocked", err)
	}
	return strings.Join(be.Reasons, " / ")
}

// mergeShown is whether the overview says the pull request can be merged.
func (f *sendFix) mergeShown(t *testing.T) *readmodel.MergeState {
	t.Helper()
	st := f.overview(t).Merge
	if st == nil {
		t.Fatal("the overview says nothing of merging")
	}
	return st
}

func whyShown(st *readmodel.MergeState) string {
	var why []string
	for _, w := range st.Why {
		why = append(why, w.String())
	}
	return strings.Join(why, " / ")
}

func (f *sendFix) noMerge(t *testing.T) {
	t.Helper()
	if n := len(f.hub.mergesOf()); n != 0 {
		t.Errorf("%d merges were sent: %+v", n, f.hub.mergesOf())
	}
}

// Approved and the checks passed: squash at first, the merge goes with the approved head,
// and the change is closed; a second send sends nothing more.
func TestMergeRoundTrip(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	head := f.git.oid("feat/x")
	pv := f.prepareMerge(t)
	if pv.Method != "SQUASH" || strings.Join(pv.Methods, ",") != "MERGE,SQUASH,REBASE" || pv.HeadOID != head ||
		pv.Base != "main" || pv.BaseRepo != "octo/hello" || len(pv.Approvers) != 1 || pv.Approvers[0] != "rev" {
		t.Fatalf("preview = %+v", pv)
	}
	if _, err := f.publish.ApproveMerge(context.Background(), pubAgent, pv); !errors.Is(err, actor.ErrUserOnly) {
		t.Fatalf("an agent approved: %v", err)
	}
	if _, err := f.publish.ApproveMerge(context.Background(), pubUser, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	res := f.send(t)
	if len(res.Merged) != 1 || res.Merged[0] != f.change || res.Stopped != "" {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	ms := f.hub.mergesOf()
	if len(ms) != 1 || ms[0].prID != "PR_1" || ms[0].headOID != head || ms[0].method != "SQUASH" {
		t.Fatalf("merges = %+v", ms)
	}
	if c := f.changeState(t); c.State != "closed" {
		t.Errorf("change = %s, want closed", c.State)
	}
	f.send(t)
	if n := len(f.hub.mergesOf()); n != 1 {
		t.Errorf("%d merges after a second send", n)
	}
}

// The screen opens only when everything is as it must be; else it says what is not.
func TestMergeScreenConditions(t *testing.T) {
	t.Parallel()
	failed := func(items ...review.CheckItem) review.Checks { return review.Checks{State: "FAILURE", Items: items} }
	for _, tc := range []struct {
		name string
		edit func(*hubPR)
		want string // a reason; "" when the screen opens
		warn string
	}{
		{name: "clean", edit: func(*hubPR) {}},
		{name: "has hooks", edit: func(p *hubPR) { p.mergeState = "HAS_HOOKS" }},
		{name: "no review needed", edit: func(p *hubPR) { p.decision, p.latest = "", nil }},
		{name: "no checks", edit: func(p *hubPR) { p.checks = review.Checks{} }},
		{name: "unstable", edit: func(p *hubPR) {
			p.mergeState, p.checks = "UNSTABLE", failed(review.CheckItem{Name: "lint", State: "FAILURE"})
		}, warn: "必須でない check が失敗しています: lint"},
		{name: "unstable, one still running", edit: func(p *hubPR) {
			p.mergeState = "UNSTABLE"
			p.checks = review.Checks{State: "PENDING", Items: []review.CheckItem{{Name: "lint", State: "FAILURE"}, {Name: "e2e", State: "IN_PROGRESS"}}}
		}, warn: "必須でない check が失敗しています: lint"},
		// GitHub says UNSTABLE while a check not required is still running (#37).
		{name: "unstable, only running", edit: func(p *hubPR) {
			p.mergeState = "UNSTABLE"
			p.checks = review.Checks{State: "PENDING", Items: []review.CheckItem{{Name: "e2e", State: "IN_PROGRESS"}}}
		}, warn: "必須でない check が実行中です: e2e"},
		{name: "blocked", edit: func(p *hubPR) { p.mergeState = "BLOCKED" }, want: "保護のルールで止まっています"},
		{name: "behind", edit: func(p *hubPR) { p.mergeState = "BEHIND" }, want: "base より遅れています"},
		{name: "dirty", edit: func(p *hubPR) { p.mergeState, p.mergeable = "DIRTY", "CONFLICTING" }, want: "conflict があります"},
		{name: "draft", edit: func(p *hubPR) { p.mergeState = "DRAFT" }, want: "draft の PR です"},
		{name: "unknown", edit: func(p *hubPR) { p.mergeState, p.mergeable = "UNKNOWN", "UNKNOWN" }, want: "GitHub が計算中です"},
		{name: "changes requested", edit: func(p *hubPR) { p.decision = "CHANGES_REQUESTED" }, want: "変更の依頼が残っています"},
		{name: "not given, all well", edit: func(p *hubPR) { p.noMergeState = true }},
		{name: "not given, review required", edit: func(p *hubPR) {
			p.noMergeState, p.decision = true, "REVIEW_REQUIRED"
		}, want: "必須のレビューが残っています"},
		{name: "not given, checks failed", edit: func(p *hubPR) {
			p.noMergeState, p.checks = true, review.Checks{State: "FAILURE"}
		}, want: "CI が成功していません"},
		{name: "not given, checks pending", edit: func(p *hubPR) {
			p.noMergeState, p.checks = true, review.Checks{State: "PENDING"}
		}, want: "CI が成功していません"},
		{name: "not given, conflicting", edit: func(p *hubPR) {
			p.noMergeState, p.mergeable = true, "CONFLICTING"
		}, want: "merge できると言っていません"},
		{name: "no method", edit: func(p *hubPR) { p.methods = []string{} }, want: "使える merge の方法がありません"},
		{name: "github ahead", edit: func(p *hubPR) { p.headOID = strings.Repeat("e", 40) },
			want: "GitHub のブランチに手元にないコミットがあります"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := mergeable(t)
			f.hub.edit(1, tc.edit)
			// The overview says the same before M reads GitHub again (openspec/changes/
			// archive/2026-12-23-pr-followup design-respond.md 4.1).
			f.syncPR(t)
			st := f.mergeShown(t)
			if tc.want != "" {
				got := f.blockedBy(t)
				if !strings.Contains(got, tc.want) {
					t.Errorf("blocked by %q, want %q", got, tc.want)
				}
				if st.Ready || whyShown(st) != got {
					t.Errorf("the overview: %+v, the screen: %q", st, got)
				}
				return
			}
			pv := f.prepareMerge(t)
			if !st.Ready || len(st.Why) != 0 || st.Warning.String() != tc.warn || st.State != pv.MergeState {
				t.Errorf("the overview: %+v, the screen: %+v", st, pv)
			}
			if got := strings.Join(strs(pv.Warnings), " / "); got != tc.warn {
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
		t.Parallel()
		f := handedOff(t, false)
		f.hub.edit(1, func(p *hubPR) { p.decision, p.checks = "APPROVED", review.Checks{State: "SUCCESS"} })
		got := f.blockedBy(t)
		if !strings.Contains(got, "エージェントの番です") {
			t.Errorf("blocked by %q", got)
		}
		if st := f.mergeShown(t); st.Ready || whyShown(st) != got {
			t.Errorf("the overview: %+v, the screen: %q", st, got)
		}
	})
	t.Run("not pushed", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.commitOnHead("fix")
		if got := f.blockedBy(t); !strings.Contains(got, "push していないコミットがあります") {
			t.Errorf("blocked by %q", got)
		}
	})
	t.Run("an approval not sent", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.approveMerge(t, "")
		if got := f.blockedBy(t); !strings.Contains(got, "終わっていない送り出しの操作があります") {
			t.Errorf("blocked by %q", got)
		}
	})
	t.Run("no squash", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.hub.edit(1, func(p *hubPR) { p.methods = []string{"MERGE", "REBASE"} })
		pv := f.prepareMerge(t)
		if pv.Method != "MERGE" || strings.Join(pv.Methods, ",") != "MERGE,REBASE" {
			t.Fatalf("methods = %v %s", pv.Methods, pv.Method)
		}
		pv.Method = "SQUASH"
		if _, err := f.publish.ApproveMerge(context.Background(), pubUser, pv); err == nil {
			t.Error("a method the repository does not allow was approved")
		}
	})
}

// A sandbox writing the store's copy of the pull request does not open the screen: it is
// what the sync it runs reads that counts (design.md 8 章).
func TestMergeScreenIgnoresTheStoresCopy(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.hub.edit(1, func(p *hubPR) { p.mergeState, p.checks = "BLOCKED", review.Checks{State: "FAILURE"} })
	f.syncPR(t)
	f.exec(t, `UPDATE pr_snapshots SET merge_state = 'CLEAN', checks = '{"state":"SUCCESS","items":[]}'`)
	if got := f.blockedBy(t); !strings.Contains(got, "保護のルール") {
		t.Errorf("blocked by %q", got)
	}
}

// After the approval GitHub's head moved (a push elsewhere): held, nothing merged.
func TestMergeHeldWhenGitHubHeadMoves(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.hub.edit(1, func(p *hubPR) { p.headOID = strings.Repeat("d", 40) })
	f.send(t)
	if s, m := f.held(t); s != "held" || !strings.Contains(m, "head / base が変わりました") {
		t.Fatalf("ops = %s (%s)", s, m)
	}
	f.noMerge(t)
	if c := f.changeState(t); c.State != "published" {
		t.Errorf("change = %s", c.State)
	}
}

// After the approval the pull request's base was changed: nothing merged, and the merge is
// thrown away with why, not held (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章: a
// held one keeps the change from being closed); once the base is back a new approval
// merges.
func TestMergeDiscardedWhenBaseMoves(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.hub.edit(1, func(p *hubPR) { p.base = "release" })
	if res := f.send(t); !strings.Contains(res.Stopped, "base が変わりました") {
		t.Errorf("send = %+v", res)
	}
	if s, m := f.held(t); s != "discarded" || !strings.Contains(m, "base が変わりました") {
		t.Fatalf("ops = %s (%s)", s, m)
	}
	f.noMerge(t)
	f.hub.edit(1, func(p *hubPR) { p.base = "main" })
	pv := f.prepareMerge(t)
	if pv.Reapprove {
		t.Errorf("approving again what was thrown away: %+v", pv)
	}
	if _, err := f.publish.ApproveMerge(context.Background(), pubUser, pv); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); len(res.Merged) != 1 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	if s := f.states(t); s != "done" {
		t.Errorf("the latest approval = %s", s)
	}
	if n := len(f.hub.mergesOf()); n != 1 {
		t.Errorf("%d merges", n)
	}
}

// After the approval the local branch moved: held (the fingerprint), nothing merged.
func TestMergeHeldWhenLocalHeadMoves(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.commitOnHead("more")
	f.send(t)
	if s, m := f.held(t); s != "held" || !strings.Contains(m, "手元の head") {
		t.Fatalf("ops = %s (%s)", s, m)
	}
	f.noMerge(t)
}

// The answer of the merge was lost after GitHub merged and deleted the branch: the next
// send reads the pull request again, finds it merged and does not send it twice.
func TestMergeAnswerLost(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.hub.cutAfter("MergePullRequest", 1)
	if res := f.send(t); len(res.Merged) != 0 {
		t.Fatalf("send = %+v", res)
	}
	if s := f.states(t); s != "pending" {
		t.Fatalf("after the lost answer: %s", s)
	}
	f.remote.setBranch("feat/x", "") // deleted on merge
	res := f.send(t)
	if len(res.Merged) != 1 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	if s, m := f.held(t); s != "done" || m != "" {
		t.Errorf("ops = %s (%s)", s, m)
	}
	if n := len(f.hub.mergesOf()); n != 1 {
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
		t.Parallel()
		f := mergeable(t)
		f.approveMerge(t, "")
		f.hub.edit(1, func(p *hubPR) { p.state = review.PRMerged })
		if res := f.send(t); len(res.Merged) != 1 {
			t.Fatalf("send = %+v", res)
		}
		f.noMerge(t)
		if c := f.changeState(t); c.State != "closed" {
			t.Errorf("change = %s", c.State)
		}
	})
	t.Run("another head", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.approveMerge(t, "")
		f.hub.edit(1, func(p *hubPR) { p.headOID, p.state = strings.Repeat("c", 40), review.PRMerged })
		if res := f.send(t); len(res.Merged) != 1 {
			t.Fatalf("send = %+v", res)
		}
		ops := f.ops(t)
		if len(ops) != 1 || ops[0].State != "done" || !strings.Contains(string(ops[0].Warning), "承認したものと違う head (ccccccc)") {
			t.Errorf("ops = %+v", ops)
		}
		f.noMerge(t)
	})
}

// GitHub refusing the merge (a protection rule): failed, with GitHub's words; closed: failed.
func TestMergeRefused(t *testing.T) {
	t.Parallel()
	t.Run("protection", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.approveMerge(t, "")
		f.hub.edit(1, func(p *hubPR) { p.mergeRefusal = `Required status check "ci" is expected.` })
		f.send(t)
		if s, m := f.held(t); s != "failed" || !strings.Contains(m, "Required status check") {
			t.Fatalf("ops = %s (%q)", s, m)
		}
		if c := f.changeState(t); c.State != "published" {
			t.Errorf("change = %s", c.State)
		}
	})
	t.Run("closed", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		f.approveMerge(t, "")
		f.hub.edit(1, func(p *hubPR) { p.state = review.PRClosed })
		f.send(t)
		if s, m := f.held(t); s != "failed" || !strings.Contains(m, "PR は閉じられています") {
			t.Fatalf("ops = %s (%s)", s, m)
		}
		f.noMerge(t)
	})
}

// A merge approval written to the store (no signature of the host's key) is not sent.
func TestMergeForgedApprovalNotSent(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.exec(t, `UPDATE outbox SET payload = replace(payload, '"SQUASH"', '"MERGE"')`)
	f.send(t)
	if s, _ := f.held(t); s != "held" {
		t.Errorf("ops = %s", s)
	}
	f.noMerge(t)
}
