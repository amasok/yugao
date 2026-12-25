package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// A fix (@f, openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 5 章) on the ports' fakes: the
// worktree's git is fakeFixGit over the fake repository's history.

// fakeFixGit is FixGit over g's history: a worktree is a path recorded made, its branch
// one of g's branches.
type fakeFixGit struct {
	g         *fakeGit
	top       string
	made      map[string]string // path → branch
	addErr    error
	dirty     bool
	dirtyErr  error
	removed   []string
	removedAt []string // the madeAt of each removal
	adds      int
	warns     []review.FixWarn
	afterAdd  func() // runs once a worktree is made (another process meanwhile)
}

func newFakeFixGit(g *fakeGit) *fakeFixGit {
	return &fakeFixGit{g: g, top: "/work/hello", made: map[string]string{}}
}

func (f *fakeFixGit) FixTop() (string, error)         { return f.top, nil }
func (f *fakeFixGit) FixIgnored(context.Context) bool { return true }

func (f *fakeFixGit) AddFixWorktree(_ context.Context, path, branch, oid string, known, again bool) (bool, error) {
	f.adds++
	if f.addErr != nil {
		return false, f.addErr
	}
	if _, ok := f.made[path]; ok {
		if !known {
			return false, review.ErrFixPlaceTaken(path)
		}
		return false, nil
	}
	if cur := f.g.oid(branch); cur != "" && cur != oid && !again {
		return false, review.ErrFixBranchMoved(branch)
	}
	made := f.g.oid(branch) == ""
	if made {
		f.g.setBranch(branch, oid)
	}
	f.made[path] = branch
	if f.afterAdd != nil {
		f.afterAdd()
	}
	return made, nil
}

func (f *fakeFixGit) RemoveFixWorktree(_ context.Context, path, branch string, keepBranch bool, madeAt string) error {
	if _, ok := f.made[path]; !ok {
		return review.ErrFixPlaceTaken(path)
	}
	delete(f.made, path)
	f.removed = append(f.removed, path)
	f.removedAt = append(f.removedAt, madeAt)
	if !keepBranch {
		f.g.mu.Lock()
		if madeAt == "" || f.g.branches[branch] == madeAt {
			delete(f.g.branches, branch)
		}
		f.g.mu.Unlock()
	}
	return nil
}

func (f *fakeFixGit) FixDirty(context.Context, string) (bool, error) { return f.dirty, f.dirtyErr }

func (f *fakeFixGit) FixState(_ context.Context, head, commit, branch string) (review.FixInfo, error) {
	info := review.FixInfo{Head: head, OID: commit}
	if f.g.oid(branch) != commit {
		return info, review.ErrFixNotBranch(branch)
	}
	f.g.mu.Lock()
	between := f.g.between(head, commit)
	anc := f.g.ancestors(commit)[head]
	f.g.mu.Unlock()
	if !anc {
		return info, review.ErrFixNotDescendant
	}
	if err := review.CheckFixSize(len(between), 1, 0); err != nil {
		return info, err
	}
	for _, o := range between {
		info.Commits = append(info.Commits, review.Commit{OID: o, Subject: "fix"})
	}
	info.Files = []review.FixFile{{Path: "a.go", Status: "M", OldMode: "100644", NewMode: "100644", Added: 1, Deleted: 1}}
	info.Warns = f.warns
	return info, nil
}

// fixAsked is a handed-off change of one's own pull request with the line thread asked to
// be fixed (@f), the request taken by the agent.
func fixAsked(t *testing.T) (*sendFix, *fakeFixGit, review.Request) {
	t.Helper()
	ctx := context.Background()
	f := handedOff(t, true)
	fg := newFakeFixGit(f.git)
	f.review.WithFixTrees(fg)
	f.publish.WithFixTrees(fg)
	line := f.lineThread(t)
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{line.ID}})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if _, err := f.review.Take(ctx, respMCP, req.ID); err != nil {
		t.Fatalf("take: %v", err)
	}
	return f, fg, req
}

const fixPath = "/work/hello/.worktrees/yugao-fix-octo-hello-1"

// A fix not asked after all (the change moved while its worktree was made) removes the
// worktree it made, and the branch only when it was made then: a fix branch there before
// (the user's, or one left) stays.
func TestFixNotAskedKeepsABranchThereBefore(t *testing.T) {
	t.Parallel()
	for _, before := range []bool{false, true} {
		f := handedOff(t, true)
		fg := newFakeFixGit(f.git)
		f.review.WithFixTrees(fg)
		if before {
			f.git.setBranch("yugao/fix-1", f.git.oid("feat/x"))
		}
		fg.afterAdd = func() {
			fg.afterAdd = nil
			f.exec(t, "UPDATE changes SET head_oid = '"+strings.Repeat("e", 40)+"'")
		}
		line := f.lineThread(t)
		_, err := f.review.Request(context.Background(), pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{line.ID}})
		if err == nil {
			t.Fatalf("before %v: asked on a change that moved", before)
		}
		if len(fg.removed) != 1 || fg.removed[0] != fixPath {
			t.Fatalf("before %v: removed %v", before, fg.removed)
		}
		if got := f.git.oid("yugao/fix-1") != ""; got != before {
			t.Fatalf("before %v: the branch is there: %v", before, got)
		}
		// The branch made goes only while it is at the head it was made at.
		if len(fg.removedAt) != 1 || fg.removedAt[0] != f.git.oid("feat/x") {
			t.Fatalf("before %v: removed at %v, head %s", before, fg.removedAt, f.git.oid("feat/x"))
		}
	}
}

func TestFixAskMakesTheWorktree(t *testing.T) {
	t.Parallel()
	f, fg, req := fixAsked(t)
	if req.Worktree != fixPath || fg.made[fixPath] != "yugao/fix-1" {
		t.Fatalf("worktree = %q, made %v", req.Worktree, fg.made)
	}
	if got := f.git.oid("yugao/fix-1"); got != f.git.oid("feat/x") {
		t.Fatalf("branch at %s, head %s", got, f.git.oid("feat/x"))
	}
	rs, err := f.query.Requests(context.Background(), pubUser, f.change)
	if err != nil || len(rs.Requests) != 1 || rs.Requests[0].Worktree.String() != fixPath || rs.Requests[0].Branch != "yugao/fix-1" {
		t.Fatalf("requests = %+v %v", rs, err)
	}
}

func TestFixAskRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("the worktree cannot be made", func(t *testing.T) {
		f := handedOff(t, true)
		fg := newFakeFixGit(f.git)
		fg.addErr = review.ErrFixSettings("filter.lfs.process")
		f.review.WithFixTrees(fg)
		line := f.lineThread(t)
		_, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{line.ID}})
		if err == nil || !strings.Contains(err.Error(), "filter.lfs.process") {
			t.Fatalf("err = %v", err)
		}
		if rs, _ := f.query.Requests(ctx, pubUser, f.change); len(rs.Requests) != 0 {
			t.Fatalf("asked: %+v", rs)
		}
	})
	t.Run("a fork", func(t *testing.T) {
		m := review.RepoMeta{Owner: "octo", Name: "hello"}
		if err := checkFixChange(review.Change{HeadRepo: "someone/hello"}, m); !errors.Is(err, review.ErrFixFork) {
			t.Fatalf("a fork: %v", err)
		}
		if err := checkFixChange(review.Change{HeadRepo: "Octo/Hello"}, m); err != nil {
			t.Fatalf("the same repository: %v", err)
		}
		if err := checkFixChange(review.Change{}, review.RepoMeta{}); !errors.Is(err, review.ErrFixFork) {
			t.Fatalf("no repository: %v", err)
		}
	})
	t.Run("a reply's own refusals come first", func(t *testing.T) {
		f := handedOff(t, true)
		fg := newFakeFixGit(f.git)
		f.review.WithFixTrees(fg)
		_, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix"})
		if !errors.Is(err, review.ErrRequestNeedsThreads) || fg.adds != 0 {
			t.Fatalf("err = %v, adds %d", err, fg.adds)
		}
	})
}

// finishFix commits on the fix's branch and finishes the request with it.
func finishFix(t *testing.T, f *sendFix, req review.Request) string {
	t.Helper()
	oid := f.git.commit("yugao/fix-1", "fix: two to 2")
	got, err := f.review.Finish(context.Background(), respMCP, FinishInput{Request: req.ID, Result: "done", Note: "tests pass", Commit: oid})
	if err != nil || got.ResultOID != oid || got.State != review.RequestDone {
		t.Fatalf("finish = %+v %v", got, err)
	}
	return oid
}

func TestFixFinishChecksTheCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("not the branch's", func(t *testing.T) {
		f, _, req := fixAsked(t)
		other := f.git.commit("elsewhere", "x")
		got, err := f.review.Finish(ctx, respMCP, FinishInput{Request: req.ID, Result: "done", Commit: other})
		if err == nil || got.State != review.RequestFailed || got.ResultOID != "" || !strings.Contains(got.ResultNote, "yugao") {
			t.Fatalf("finish = %+v %v", got, err)
		}
	})
	t.Run("not after the head", func(t *testing.T) {
		f, _, req := fixAsked(t)
		f.git.setBranch("yugao/fix-1", "")
		oid := f.git.commit("yugao/fix-1", "root")
		got, err := f.review.Finish(ctx, respMCP, FinishInput{Request: req.ID, Result: "done", Commit: oid})
		if err == nil || got.State != review.RequestFailed {
			t.Fatalf("finish = %+v %v", got, err)
		}
	})
	t.Run("21 commits", func(t *testing.T) {
		f, _, req := fixAsked(t)
		var oid string
		for i := 0; i <= review.MaxFixTreeCommits; i++ {
			oid = f.git.commit("yugao/fix-1", "c")
		}
		got, err := f.review.Finish(ctx, respMCP, FinishInput{Request: req.ID, Result: "done", Commit: oid})
		if err == nil || got.State != review.RequestFailed {
			t.Fatalf("finish = %+v %v", got, err)
		}
	})
	t.Run("a commit on a reply", func(t *testing.T) {
		f := handedOff(t, true)
		line := f.lineThread(t)
		req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.review.Take(ctx, respMCP, req.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.review.Finish(ctx, respMCP, FinishInput{Request: req.ID, Result: "done", Commit: f.git.oid("feat/x")}); !errors.Is(err, review.ErrRequestCommit) {
			t.Fatalf("err = %v", err)
		}
	})
}

// acceptedFix is a fix finished, the turn the user's, and the fix accepted.
func acceptedFix(t *testing.T) (*sendFix, *fakeFixGit, review.Request, string) {
	t.Helper()
	ctx := context.Background()
	f, fg, req := fixAsked(t)
	oid := finishFix(t, f, req)
	if _, _, err := f.review.RequestReview(ctx, respMCP, "", f.change, "直しました"); err != nil {
		t.Fatalf("request review: %v", err)
	}
	if _, err := f.review.AcceptFix(ctx, respMCP, req.ID); err == nil {
		t.Fatal("an agent accepted")
	}
	if _, err := f.review.AcceptFix(ctx, pubUser, req.ID); err != nil {
		t.Fatalf("accept: %v", err)
	}
	return f, fg, req, oid
}

func TestFixPushedFromTheConfirmation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, req, oid := acceptedFix(t)
	head := f.git.oid("feat/x")
	pv := f.prepareRespond(t)
	if !pv.Push || pv.LocalOID != oid || pv.GitHubOID != head || pv.Fix == nil || pv.Fix.Request != req.ID || pv.Fix.OID != oid {
		t.Fatalf("preview = push %v local %s gh %s fix %+v", pv.Push, pv.LocalOID, pv.GitHubOID, pv.Fix)
	}
	if pv.Fix.Note.String() != "tests pass" || len(pv.Fix.Files) != 1 || len(pv.Commits) != 1 {
		t.Fatalf("fix = %+v commits %+v", pv.Fix, pv.Commits)
	}
	before := len(f.remote.pushed())
	ops, err := f.publish.ApproveRespond(ctx, pubUser, pv)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if ops[0].Kind != outbox.KindPush || ops[0].Respond.HeadOID != oid || ops[0].Respond.FixRequest != req.ID ||
		strings.Join(ops[0].Respond.FixCommits, ",") != oid {
		t.Fatalf("push op = %+v", ops[0].Respond)
	}
	res := f.send(t)
	if res.Stopped != "" {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	if got, _ := f.remote.remoteOID("feat/x"); got != oid {
		t.Fatalf("remote = %s, want %s", got, oid)
	}
	for _, p := range f.remote.pushed()[before:] {
		if p.OID != oid || p.Branch != "feat/x" {
			t.Fatalf("pushed %+v", p)
		}
	}
	// The local branch is not moved; the worktree and its branch stay.
	if f.git.oid("feat/x") != head || f.git.oid("yugao/fix-1") != oid {
		t.Fatalf("local %s fix %s", f.git.oid("feat/x"), f.git.oid("yugao/fix-1"))
	}
	// Pushed, it is so recorded: its branch moving on, or the pull request rebased, does
	// not stop the next confirmation, and it is not pushed again.
	rs, err := f.query.Requests(ctx, pubUser, f.change)
	if err != nil || len(rs.Requests) != 1 || !rs.Requests[0].Pushed {
		t.Fatalf("requests = %+v %v", rs, err)
	}
	f.git.commit("yugao/fix-1", "more on the fix's branch")
	f.git.setBranch("rebased", f.git.oid("main"))
	rebased := f.git.commit("rebased", "rebased")
	f.git.setBranch("feat/x", rebased)
	f.remote.setBranch("feat/x", rebased)
	if pv := f.prepareRespond(t); pv.Fix != nil || pv.Push {
		t.Fatalf("after the push: fix %+v push %v", pv.Fix, pv.Push)
	}
}

// The marks (⚠) and the changes not committed are the confirmation's first warnings.
func TestFixWarnedFirst(t *testing.T) {
	t.Parallel()
	f, fg, _, _ := acceptedFix(t)
	fg.dirty = true
	fg.warns = []review.FixWarn{{Path: ".github/workflows/ci.yml", Why: review.FixWhyGitHub}, {Path: "run\x1b[2J.sh", Why: review.FixWhyExec}}
	pv := f.prepareRespond(t)
	if len(pv.Warnings) < 3 || !strings.Contains(pv.Warnings[0].String(), ".github/workflows/ci.yml") ||
		!strings.Contains(pv.Warnings[1].String(), "実行の印") || strings.Contains(pv.Warnings[1].String(), "\x1b") ||
		!strings.Contains(pv.Warnings[2].String(), "書きかけ") {
		t.Fatalf("warnings = %q", pv.Warnings)
	}
	if !pv.Fix.Dirty || len(pv.Fix.Warns) != 2 {
		t.Fatalf("fix = %+v", pv.Fix)
	}
}

func TestFixNotPushedWhenThePRMovedOn(t *testing.T) {
	t.Parallel()
	f, _, _, _ := acceptedFix(t)
	moved := f.git.commit("other", "someone's")
	f.remote.setBranch("feat/x", moved)
	if _, err := f.publish.PrepareRespond(context.Background(), pubUser, f.change, false); !errors.Is(err, review.ErrFixPRMoved) {
		t.Fatalf("err = %v", err)
	}
}

// A fix pushed is not pushed again, also when the pull request went on after it; one asked
// again puts the accepted one aside.
func TestFixPushedOnceAndAskedAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, req, oid := acceptedFix(t)
	f.git.setBranch("after", oid)
	more := f.git.commit("after", "more after the fix")
	f.git.setBranch("feat/x", more)
	f.remote.setBranch("feat/x", more)
	pv := f.prepareRespond(t)
	if pv.Fix != nil || pv.Push || pv.LocalOID != more {
		t.Fatalf("after the push: fix %+v push %v local %s", pv.Fix, pv.Push, pv.LocalOID)
	}

	g, _, req2, _ := acceptedFix(t)
	if _, err := g.review.Request(ctx, pubUser, RequestInput{Change: g.change, Kind: "fix", Threads: []string{string(req2.Threads[0])}}); err != nil {
		t.Fatalf("ask again: %v", err)
	}
	if pv := g.prepareRespond(t); pv.Fix != nil {
		t.Fatalf("the earlier fix is pushed: %+v", pv.Fix)
	}
	if req.ID == "" {
		t.Fatal("no request")
	}
}

func TestFixNotPushedPastWhatWasApproved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("the branch moved on after the approval", func(t *testing.T) {
		f, _, _, oid := acceptedFix(t)
		pv := f.prepareRespond(t)
		if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
			t.Fatal(err)
		}
		before := len(f.remote.pushed())
		f.git.commit("yugao/fix-1", "more after the approval")
		f.send(t)
		if got, _ := f.remote.remoteOID("feat/x"); got == oid || got == f.git.oid("yugao/fix-1") {
			t.Fatalf("pushed %s", got)
		}
		if len(f.remote.pushed()) != before {
			t.Fatalf("pushes = %+v", f.remote.pushed())
		}
	})
	t.Run("the PR moved on after the approval", func(t *testing.T) {
		f, _, _, oid := acceptedFix(t)
		pv := f.prepareRespond(t)
		if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
			t.Fatal(err)
		}
		before := len(f.remote.pushed())
		f.remote.setBranch("feat/x", f.git.commit("other", "someone's"))
		f.send(t)
		if len(f.remote.pushed()) != before {
			t.Fatalf("pushed %s: %+v", oid, f.remote.pushed())
		}
	})
	t.Run("a screen of another fix", func(t *testing.T) {
		f, _, _, _ := acceptedFix(t)
		pv := f.prepareRespond(t)
		pv.Fix.OID, pv.LocalOID = f.git.oid("feat/x"), f.git.oid("feat/x")
		if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestFixDiscarded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, fg, req, _ := acceptedFix(t)
	if err := f.review.DiscardFix(ctx, respMCP, req.ID); err == nil {
		t.Fatal("an agent threw it away")
	}
	if err := f.review.DiscardFix(ctx, pubUser, req.ID); err != nil {
		t.Fatal(err)
	}
	if len(fg.removed) != 1 || fg.removed[0] != fixPath || f.git.oid("yugao/fix-1") != "" {
		t.Fatalf("removed %v, branch %s", fg.removed, f.git.oid("yugao/fix-1"))
	}
	pv := f.prepareRespond(t)
	if pv.Fix != nil || pv.Push {
		t.Fatalf("fix after discarding = %+v push %v", pv.Fix, pv.Push)
	}
	// A path the store holds that is not the fix's place is never removed.
	if err := f.st.Update(ctx, func(tx *store.Tx) error { return tx.SetRequestWorktree(req.ID, filepath.Join("/", "elsewhere")) }); err != nil {
		t.Fatal(err)
	}
	fg.made[filepath.Join("/", "elsewhere")] = "x"
	if err := f.review.DiscardFix(ctx, pubUser, req.ID); !errors.Is(err, review.ErrFixNoWorktree) {
		t.Fatalf("err = %v", err)
	}
	if len(fg.removed) != 1 {
		t.Fatalf("removed %v", fg.removed)
	}
}
