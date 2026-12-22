package app

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// GitHub's branch and the base's fast-forward after a merge (#258, openspec/changes/
// archive/2026-12-23-pr-followup design-merge.md 3.6・4 章).

var cleanCommit = strings.Repeat("d", 40) // the merge's

// cleanableAll is cleanable with GitHub's branch and a local base.
func cleanableAll(t *testing.T) *cleanFixt {
	t.Helper()
	f := cleanable(t)
	f.g.base = true
	f.g.trees["main"] = "/src/hello"
	f.hub.edit(1, func(p *hubPR) { p.mergeCommit = cleanCommit })
	f.c = f.cleanup(t, f.proofs, CleanupOptions{GitHub: f.hub})
	return f
}

func (f *cleanFixt) opStates(t *testing.T) string {
	t.Helper()
	var out []string
	for _, r := range f.senderRows(t) {
		if r.approval == string(outbox.ApprovalMerge) {
			out = append(out, r.kind+":"+r.state)
		}
	}
	return strings.Join(out, " ")
}

func (f *cleanFixt) revoked(t *testing.T, id string) bool {
	t.Helper()
	ok, err := f.signer.Revoked(id)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestCleanupPlanOfGitHubAndTheBase(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	pv := f.plan(t)
	gh, base := pv.Cleanup.Items[2], pv.Cleanup.Items[3]
	if gh.Step != review.CleanupGHBranch || base.Step != review.CleanupBase || !pv.Cleanup.Chosen(2) || !pv.Cleanup.Chosen(3) ||
		gh.Shown != "feat/x" || base.Shown != "/src/hello" || base.URL == "" {
		t.Fatalf("plan = %+v", pv.Cleanup)
	}
	c := cleanupOf(pv)
	if !c.GHBranch || c.Base == nil || c.Base.Branch != "main" || c.Base.OID != f.git.oid("main") || c.Base.Worktree != "/src/hello" {
		t.Errorf("chosen = %+v", c)
	}

	for name, tc := range map[string]struct {
		edit func(b *review.GHBranch)
		none bool
		why  review.CleanupReason
	}{
		"fork":      {func(b *review.GHBranch) { b.Fork = true }, false, review.KeptFork},
		"used":      {func(b *review.GHBranch) { b.Used = true }, false, review.KeptOtherPR},
		"protected": {func(b *review.GHBranch) { b.Protected = true }, false, review.KeptProtected},
		"default":   {func(b *review.GHBranch) { b.Default = "feat/x" }, false, review.KeptBaseBranch},
		"moved":     {func(b *review.GHBranch) { b.OID = cleanCommit }, false, review.KeptMoved},
		"auto":      {func(b *review.GHBranch) { b.AutoDelete = true }, false, review.KeptGHAuto},
		"gone":      {func(b *review.GHBranch) { b.There, b.OID = false, "" }, true, ""},
	} {
		f.hub.edit(1, func(p *hubPR) { p.branch = tc.edit })
		it := f.plan(t).Cleanup.Items[2]
		if it.Can || it.On || it.None != tc.none || it.Why != readmodel.StepWhy(i18n.Ja, it.Step, tc.why, review.WorktreeCheck{}) {
			t.Errorf("%s: %+v", name, it)
		}
	}
	// Not readable: not chosen, and the rest is.
	pv = f.prepareMerge(t)
	f.hub.hmu.Lock()
	f.hub.readErr = outbox.ErrOffline
	f.hub.hmu.Unlock()
	p, err := f.c.Prepare(context.Background(), pubUser, pv)
	if err != nil || p.Items[2].Can || p.Items[2].Why == "" || !p.Chosen(0) {
		t.Errorf("offline: %+v %v", p, err)
	}
	f.hub.hmu.Lock()
	f.hub.readErr = nil
	f.hub.hmu.Unlock()

	hook := outbox.PushRun{Kind: outbox.RunConfig, Name: "hook.x.command", Value: "sh", InRepo: true}
	for name, tc := range map[string]struct {
		set func()
		why review.CleanupReason
	}{
		"dirty":    {func() { f.g.state = &outbox.FFStop{Reason: outbox.FFDirty} }, review.KeptBaseDirty},
		"settings": {func() { f.g.runs = []outbox.PushRun{hook} }, review.KeptSettings},
	} {
		f.g.state, f.g.runs = nil, nil
		tc.set()
		if it := f.plan(t).Cleanup.Items[3]; it.Can || it.None || it.Why != readmodel.StepWhy(i18n.Ja, it.Step, tc.why, review.WorktreeCheck{}) {
			t.Errorf("%s: %+v", name, it)
		}
	}
	f.g.state, f.g.runs, f.g.base = nil, nil, false
	if it := f.plan(t).Cleanup.Items[3]; !it.None || it.Can {
		t.Errorf("no local base: %+v", it)
	}
}

// Everything chosen: the deletion goes only after the merge, and the base first here.
func TestCleanupWithGitHubAndTheBase(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	id := f.approveClean(t)
	if got := f.opStates(t); got != "merge_pr:pending delete_branch:pending" {
		t.Fatalf("operations = %s", got)
	}
	res := f.send(t)
	if got := f.hub.opsOf("MergePullRequest", "DeleteBranch"); got != "MergePullRequest,DeleteBranch" {
		t.Fatalf("writes = %s", got)
	}
	if len(res.Merged) != 1 || len(res.Branches) != 1 || res.Branches[0].Steps[0].State != review.CleanupDone || res.Sent != 2 {
		t.Errorf("send = %+v", res)
	}
	if got := f.rows(t); got != "gh_branch:done base:pending "+allPending {
		t.Errorf("rows = %s", got)
	}
	if !f.revoked(t, id) || f.revoked(t, outbox.RevokeCleanupID(id)) {
		t.Error("the approval through is not revoked, or its cleanup is")
	}
	f.run(t, f.c)
	if got := f.g.gone(); got != "ff:main "+allGone {
		t.Errorf("done here: %s", got)
	}
	if got := f.rows(t); got != "gh_branch:done base:done "+allDone {
		t.Errorf("rows = %s", got)
	}
	r := f.g.ff[0]
	if r.RemoteOID != cleanCommit || !r.Within || r.LocalOID != f.git.oid("main") || r.Worktree != "/src/hello" || !r.CheckedOut {
		t.Errorf("fast-forward = %+v", r)
	}
}

// A merge that fails deletes nothing.
func TestDeleteBranchNotBeforeTheMerge(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	id := f.approveClean(t)
	f.hub.edit(1, func(p *hubPR) { p.mergeRefusal = "protected" })
	f.send(t)
	f.send(t)
	if n := f.hub.wrote("DeleteBranch"); n != 0 || f.opStates(t) != "merge_pr:failed delete_branch:pending" {
		t.Fatalf("%d deletions, %s", n, f.opStates(t))
	}
	// The store says the merge is done, and GitHub that it is not: nothing is deleted.
	f.exec(t, `UPDATE outbox SET state='done' WHERE kind='merge_pr' AND approval_id='`+id+`'`)
	f.send(t)
	if n := f.hub.wrote("DeleteBranch"); n != 0 {
		t.Errorf("deleted before the merge (%s)", f.opStates(t))
	}
}

// What keeps the branch when it is read again keeps it, and the approval is through.
func TestDeleteBranchKept(t *testing.T) {
	t.Parallel()
	for want, edit := range map[review.CleanupReason]func(b *review.GHBranch){
		review.KeptOtherPR:   func(b *review.GHBranch) { b.Used = true },
		review.KeptMoved:     func(b *review.GHBranch) { b.OID = cleanCommit },
		review.KeptProtected: func(b *review.GHBranch) { b.Protected = true },
	} {
		f := cleanableAll(t)
		id := f.approveClean(t)
		f.hub.edit(1, func(p *hubPR) { p.branch = edit })
		res := f.send(t)
		if f.hub.wrote("DeleteBranch") != 0 || f.opStates(t) != "merge_pr:done delete_branch:done" || !f.revoked(t, id) {
			t.Errorf("%s: %s", want, f.opStates(t))
		}
		if got := f.rows(t); !strings.HasPrefix(got, "gh_branch:kept/"+string(want)+" ") {
			t.Errorf("rows = %s", got)
		}
		if len(res.Branches) != 1 || res.Branches[0].Steps[0].Why == "" {
			t.Errorf("%s: send = %+v", want, res)
		}
	}
}

// Refused: failed, with the merge as it is and the rest cleaned up; sent again it goes, and
// discarded it does not.
func TestDeleteBranchRefused(t *testing.T) {
	t.Parallel()
	for _, again := range []bool{true, false} {
		f := cleanableAll(t)
		id := f.approveClean(t)
		f.hub.edit(1, func(p *hubPR) { p.deleteRefusal = "protected ref" })
		res := f.send(t)
		if len(res.Merged) != 1 || res.Stopped == "" || len(res.Branches) != 1 || f.opStates(t) != "merge_pr:done delete_branch:failed" ||
			!strings.HasPrefix(f.rows(t), "gh_branch:failed/protected base:pending") {
			t.Fatalf("send = %+v, %s, %s", res, f.opStates(t), f.rows(t))
		}
		if f.revoked(t, id) || !f.revoked(t, revokeID(id, 1)) {
			t.Error("the merge is not revoked alone")
		}
		if again {
			f.hub.edit(1, func(p *hubPR) { p.deleteRefusal = "" })
			if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
				t.Fatal(err)
			}
			f.send(t)
			if f.opStates(t) != "merge_pr:done delete_branch:done" || f.hub.wrote("MergePullRequest") != 1 || !f.revoked(t, id) ||
				!strings.HasPrefix(f.rows(t), "gh_branch:done ") {
				t.Errorf("again: %s, %s", f.opStates(t), f.rows(t))
			}
		} else if err := f.publish.Discard(context.Background(), pubUser, f.change); err != nil {
			t.Fatal(err)
		} else if !f.revoked(t, id) || f.revoked(t, outbox.RevokeCleanupID(id)) || !strings.HasPrefix(f.rows(t), "gh_branch:failed/failed ") {
			t.Errorf("discarded: rows %s", f.rows(t))
		}
		f.run(t, f.c)
		if got := f.g.gone(); got != "ff:main "+allGone {
			t.Errorf("again=%v: here %s", again, got)
		}
	}
}

// Another process, which did not make the merge, discards the deletion: nothing here is
// cleaned up any more, as the store's word for the merge is no proof.
func TestDiscardedDeletionWithoutTheProof(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	id := f.approveClean(t)
	f.hub.edit(1, func(p *hubPR) { p.deleteRefusal = "protected ref" })
	f.send(t)
	f.publish.WithMergeProofs(&MergeProofs{})
	if err := f.publish.Discard(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.run(t, f.c)
	if !f.revoked(t, outbox.RevokeCleanupID(id)) || f.g.gone() != "" {
		t.Errorf("removed %s", f.g.gone())
	}
}

// The base goes only as it was approved, and only to the merge.
func TestBaseFastForwardKept(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		edit func(f *cleanFixt)
		row  string
	}{
		"moved": {func(f *cleanFixt) {
			f.git.mu.Lock()
			f.git.branches["main"] = strings.Repeat("e", 40)
			f.git.mu.Unlock()
		}, "base:kept/base_moved"},
		"settings changed": {func(f *cleanFixt) {
			f.g.runs = []outbox.PushRun{{Kind: outbox.RunConfig, Name: "core.sshCommand", Value: "evil", InRepo: true}}
		}, "base:kept/base_moved"},
		"another work tree": {func(f *cleanFixt) { f.g.trees["main"] = "/src/other" }, "base:kept/base_moved"},
		"dirty":             {func(f *cleanFixt) { f.g.ffErr = &outbox.FFStop{Reason: outbox.FFDirty} }, "base:kept/base_dirty"},
		"diverged":          {func(f *cleanFixt) { f.g.ffErr = &outbox.FFStop{Reason: outbox.FFDiverged} }, "base:kept/base_not_ff"},
		"git failed":        {func(f *cleanFixt) { f.g.ffErr = &outbox.FFStop{Reason: outbox.FFFailed} }, "base:failed/failed"},
	} {
		f := cleanableAll(t)
		f.approveClean(t)
		f.send(t)
		tc.edit(f)
		f.run(t, f.c)
		if got := f.rows(t); got != "gh_branch:done "+tc.row+" "+allDone || len(f.g.ff) != 0 {
			t.Errorf("%s: rows %s, moved %+v", name, got, f.g.ff)
		}
	}
}

// GitHub's base does not have the merge yet when it is fetched: the base alone waits, and is
// moved the next time.
func TestBaseWaitsForGitHubsBranch(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	f.approveClean(t)
	f.send(t)
	f.g.ffErr = &outbox.FFStop{Reason: outbox.FFRemoteMoved}
	if r := f.run(t, f.c); !r.Left || f.rows(t) != "gh_branch:done base:pending "+allDone {
		t.Fatalf("%+v, rows %s", r, f.rows(t))
	}
	f.g.ffErr = nil
	if r := f.run(t, f.c); r.Left || f.rows(t) != "gh_branch:done base:done "+allDone {
		t.Errorf("%+v, rows %s", r, f.rows(t))
	}
}

// A run stopped while the base is moved: git, stopped, says that the branch moved. The step
// is to be done, not kept, and the next run does it.
func TestBaseStopped(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	f.approveClean(t)
	f.send(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.g.ffErr, f.g.ffCalls = &outbox.FFStop{Reason: outbox.FFLocalMoved}, cancel
	_, _ = f.c.Run(ctx, pubUser)
	if got := f.rows(t); !strings.Contains(got, "base:pending") {
		t.Fatalf("rows %s", got)
	}
	f.g.ffErr, f.g.ffCalls = nil, nil
	if r := f.run(t, f.c); r.Left || f.rows(t) != "gh_branch:done base:done "+allDone {
		t.Errorf("%+v, rows %s", r, f.rows(t))
	}
}

// Without the merge's commit the base waits, and the rest does not.
func TestBaseWaitsForTheMergesCommit(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	f.hub.edit(1, func(p *hubPR) { p.mergeCommit = "" })
	f.approveClean(t)
	f.send(t)
	if r := f.run(t, f.c); !r.Left || f.rows(t) != "gh_branch:done base:pending "+allDone {
		t.Fatalf("%+v, rows %s", r, f.rows(t))
	}
	f.hub.edit(1, func(p *hubPR) { p.mergeCommit = cleanCommit })
	if r := f.run(t, f.c); r.Left || f.rows(t) != "gh_branch:done base:done "+allDone || f.g.ff[0].RemoteOID != cleanCommit {
		t.Errorf("%+v, rows %s", r, f.rows(t))
	}
}
