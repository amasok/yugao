package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// The cleanup after a merge (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 3 章): what
// may remove and what keeps, on the real store and a fake git that says what was removed.
// What git itself looks at is gitrepo's tests; wire runs the whole on real repositories.

const (
	cleanPlace = "/src/hello/.worktrees"
	cleanTree  = cleanPlace + "/feat-x"
	cleanFix   = "/src/hello/.worktrees/yugao-fix-octo-hello-1"
)

type cleanGit struct {
	*hubGit
	mu      sync.Mutex
	trees   map[string]string // branch → worktree
	check   review.WorktreeCheck
	removed []string        // worktrees and branches, in order
	failing error           // RemoveWorktree fails so
	during  func()          // called by RemoveWorktree before it removes
	half    func()          // called by RemoveWorktree, which then leaves half of it
	lost    map[string]bool // worktrees and branches removed by hand

	// The base's fast-forward (cleanup_remote_test.go): without base there is no local base.
	base    bool
	runs    []outbox.PushRun
	state   error // WorktreeState's
	ff      []outbox.FFRequest
	ffErr   error
	ffCalls func() // called by FastForward
}

func (g *cleanGit) BranchOID(ctx context.Context, name string) (string, error) {
	if name == "main" && !g.base {
		return "", errors.New("no branch main")
	}
	return g.hubGit.BranchOID(ctx, name)
}

func (g *cleanGit) FastForwardRuns(context.Context, outbox.FFWorktree) ([]outbox.PushRun, error) {
	return g.runs, nil
}

func (g *cleanGit) WorktreeState(context.Context, outbox.FFWorktree, []outbox.PushRun) error {
	return g.state
}

func (g *cleanGit) FastForward(_ context.Context, req outbox.FFRequest) error {
	if g.ffCalls != nil {
		g.ffCalls()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ffErr != nil {
		return g.ffErr
	}
	g.ff = append(g.ff, req)
	g.removed = append(g.removed, "ff:"+req.Branch)
	return nil
}

func (g *cleanGit) WorktreeGone(path string) bool { return g.lost[path] }

func (g *cleanGit) FixTop() (string, error) { return "/src/hello", nil }

func (g *cleanGit) BranchWorktree(_ context.Context, branch string) (outbox.FFWorktree, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.trees[branch]
	return outbox.FFWorktree{CheckedOut: ok, Path: p, Main: p == "/src/hello"}, nil
}

func (g *cleanGit) CheckRemovable(_ context.Context, path, branch, _ string, keep ...string) (review.WorktreeCheck, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.trees[branch] != path || slices.Contains(keep, branch) {
		return review.WorktreeCheck{Reason: review.KeptOutside}, nil
	}
	return g.check, nil
}

func (g *cleanGit) RemoveWorktree(ctx context.Context, a review.RemoveAsk) (review.WorktreeCheck, error) {
	if g.during != nil {
		g.during()
	}
	if g.failing != nil {
		return review.WorktreeCheck{}, g.failing
	}
	if g.half != nil {
		g.half()
		return review.WorktreeCheck{Half: true}, errors.New("half")
	}
	c, err := g.CheckRemovable(ctx, a.Path, a.Branch, a.Head, a.Keep...)
	if err != nil || c.Reason != "" {
		return c, err
	}
	if c.Ignored.Count != a.IgnoredCount || c.Ignored.Digest != a.IgnoredDigest {
		c.Reason = review.KeptIgnored
		return c, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.trees, a.Branch)
	g.removed = append(g.removed, a.Path)
	return c, nil
}

func (g *cleanGit) BranchMerged(ctx context.Context, branch, head string) (string, bool, error) {
	if g.lost[branch] {
		return "", true, nil
	}
	if branch != "feat/x" {
		return head, true, nil
	}
	oid, err := g.BranchOID(ctx, branch)
	if err != nil {
		return "", false, err
	}
	ok, err := g.IsAncestor(ctx, oid, head)
	return oid, ok || oid == head, err
}

func (g *cleanGit) DeleteBranchIf(_ context.Context, branch, _ string) (review.CleanupReason, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.trees[branch]; ok {
		return review.KeptBusy, nil
	}
	g.removed = append(g.removed, branch)
	return "", nil
}

func (g *cleanGit) gone() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return strings.Join(g.removed, " ")
}

type fakeWatches []Watch

func (w fakeWatches) Mark(Watch) (bool, error) { return false, nil }
func (w fakeWatches) Watches() []Watch         { return w }

type cleanFixt struct {
	*sendFix
	g      *cleanGit
	places []string
	open   map[string]bool
	proofs *MergeProofs
	c      *Cleanup
}

// cleanable is a mergeable change with its worktree and @f's.
func cleanable(t *testing.T) *cleanFixt {
	t.Helper()
	f := &cleanFixt{sendFix: mergeable(t), places: []string{cleanPlace}, open: map[string]bool{}, proofs: &MergeProofs{}}
	f.g = &cleanGit{hubGit: f.hgit, trees: map[string]string{"feat/x": cleanTree, "yugao/fix-1": cleanFix}}
	f.publish.WithMergeProofs(f.proofs)
	f.c = f.cleanup(t, f.proofs, CleanupOptions{})
	return f
}

func (f *cleanFixt) cleanup(t *testing.T, proofs *MergeProofs, opt CleanupOptions) *Cleanup {
	t.Helper()
	opt.Places = func(context.Context) ([]string, error) { return f.places, nil }
	opt.OpenAt = func(_ context.Context, p string) bool { return f.open[p] }
	c, err := NewCleanup(testStore{f.st}, f.g, f.clock, f.signer, f.sync, proofs, opt)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *cleanFixt) plan(t *testing.T) readmodel.MergePreview {
	t.Helper()
	pv := f.prepareMerge(t)
	var err error
	if pv.Cleanup, err = f.c.Prepare(context.Background(), pubUser, pv); err != nil {
		t.Fatal(err)
	}
	return pv
}

func (f *cleanFixt) approveClean(t *testing.T) string {
	t.Helper()
	ops, err := f.publish.ApproveMerge(context.Background(), pubUser, f.plan(t))
	if err != nil {
		t.Fatal(err)
	}
	return ops[0].ApprovalID
}

// merged is the change merged with every step approved, nothing removed yet.
func (f *cleanFixt) merged(t *testing.T) string {
	t.Helper()
	id := f.approveClean(t)
	if res := f.send(t); len(res.Merged) != 1 {
		t.Fatalf("send = %+v", res)
	}
	if g := f.g.gone(); g != "" {
		t.Fatalf("removed by the send: %s", g)
	}
	return id
}

func (f *cleanFixt) run(t *testing.T, c *Cleanup) readmodel.CleanupResult {
	t.Helper()
	r, err := c.Run(context.Background(), pubUser)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f *cleanFixt) rows(t *testing.T) string {
	t.Helper()
	var out []string
	if err := (testStore{f.st}).View(context.Background(), func(tx ReadTx) error {
		rs, err := tx.Cleanups(review.ChangeID(f.change))
		for _, r := range rs {
			s := string(r.Step) + ":" + string(r.State)
			if r.Reason != "" {
				s += "/" + string(r.Reason)
			}
			out = append(out, s)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, " ")
}

const (
	allGone    = cleanFix + " yugao/fix-1 " + cleanTree + " feat/x"
	allDone    = "fix:done worktree:done branch:done"
	allPending = "fix:pending worktree:pending branch:pending"
)

func TestCleanupAfterMerge(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	if got := f.rows(t); got != allPending {
		t.Fatalf("rows = %s", got)
	}
	r := f.run(t, f.c)
	if got := f.g.gone(); got != allGone {
		t.Errorf("removed %s", got)
	}
	if got := f.rows(t); got != allDone || len(r.Changes) != 1 || len(r.Changes[0].Steps) != 3 || r.Left || r.Move {
		t.Errorf("rows = %s, result %+v", got, r)
	}
	f.run(t, f.c)
	if got := f.g.gone(); got != allGone {
		t.Errorf("again: removed %s", got)
	}
}

// Without the merge this process made, GitHub is asked: not readable, or not merged, and
// nothing is removed and the steps wait.
func TestCleanupAsksGitHub(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	other := f.cleanup(t, &MergeProofs{}, CleanupOptions{}) // another process
	f.hub.hmu.Lock()
	f.hub.readErr = outbox.ErrOffline
	f.hub.hmu.Unlock()
	if r := f.run(t, other); !r.Left || f.g.gone() != "" || f.rows(t) != allPending {
		t.Fatalf("offline: %+v, %s, %s", r, f.g.gone(), f.rows(t))
	}
	f.hub.hmu.Lock()
	f.hub.readErr = nil
	f.hub.hmu.Unlock()
	f.hub.edit(1, func(p *hubPR) { p.state = review.PROpen })
	if r := f.run(t, other); !r.Left || f.g.gone() != "" || f.rows(t) != allPending {
		t.Fatalf("still open: %+v, %s, %s", r, f.g.gone(), f.rows(t))
	}
	f.hub.edit(1, func(p *hubPR) { p.state = review.PRMerged })
	f.run(t, other)
	if f.g.gone() != allGone {
		t.Errorf("merged: removed %q", f.g.gone())
	}
}

func TestCleanupMergedAtAnotherHead(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.approveClean(t)
	f.hub.edit(1, func(p *hubPR) { p.headOID, p.state = strings.Repeat("c", 40), review.PRMerged })
	f.send(t)
	f.run(t, f.c)
	if got := f.rows(t); f.g.gone() != "" || got != "fix:kept/moved worktree:kept/moved branch:kept/moved" {
		t.Errorf("removed %q, rows %s", f.g.gone(), got)
	}
}

func TestCleanupNotAfterAFailedMerge(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.approveClean(t)
	f.hub.edit(1, func(p *hubPR) { p.mergeRefusal = "protected" })
	f.send(t)
	f.run(t, f.c)
	if f.g.gone() != "" || f.rows(t) != "" {
		t.Errorf("removed %q, rows %q", f.g.gone(), f.rows(t))
	}
}

// pendingRows writes rows as whoever can write the store would.
func (f *cleanFixt) pendingRows(t *testing.T, approval string) {
	t.Helper()
	for _, s := range []string{"fix", "worktree", "branch"} {
		f.exec(t, fmt.Sprintf(`INSERT OR REPLACE INTO merge_cleanups (change_id, approval_id, step, state, updated_at)
  VALUES ('%s','%s','%s','pending','2031-05-05T12:00:00Z')`, f.change, approval, s))
	}
}

// A merge the user threw away, said done in the store with steps to do: nothing goes, even
// when the pull request was merged on GitHub.
func TestCleanupOfADiscardedApproval(t *testing.T) {
	t.Parallel()
	for _, again := range []bool{false, true} {
		f := cleanable(t)
		id := f.approveClean(t)
		f.hub.edit(1, func(p *hubPR) { p.mergeRefusal = "protected" })
		f.send(t) // failed: held for the user
		if again {
			f.hub.edit(1, func(p *hubPR) { p.mergeRefusal = "" })
			pv := f.prepareMerge(t) // approved again, with nothing to remove
			if _, err := f.publish.ApproveMerge(context.Background(), pubUser, pv); err != nil {
				t.Fatal(err)
			}
		} else if err := f.publish.Discard(context.Background(), pubUser, f.change); err != nil {
			t.Fatal(err)
		}
		f.hub.edit(1, func(p *hubPR) { p.state = review.PRMerged })
		f.exec(t, `UPDATE outbox SET state='done' WHERE approval_id='`+id+`'`)
		f.pendingRows(t, id)
		f.proofs.add(id, f.git.oid("feat/x"), "")
		f.run(t, f.c)
		if g := f.g.gone(); g != "" {
			t.Errorf("again=%v: removed %s", again, g)
		}
	}
}

// What the store says cannot widen what is removed: steps not approved, another approval,
// a payload changed.
func TestCleanupReadsTheSignedPayloadOnly(t *testing.T) {
	t.Parallel()
	t.Run("steps not approved", func(t *testing.T) {
		t.Parallel()
		f := cleanable(t)
		pv := f.plan(t)
		pv.Cleanup.Toggle(4) // not @f's
		pv.Cleanup.Toggle(0) // nor the worktree, so nor the branch
		ops, err := f.publish.ApproveMerge(context.Background(), pubUser, pv)
		if err != nil {
			t.Fatal(err)
		}
		f.send(t)
		f.pendingRows(t, ops[0].ApprovalID)
		f.run(t, f.c)
		if g := f.g.gone(); g != "" {
			t.Errorf("removed %s", g)
		}
	})
	t.Run("payload rewritten", func(t *testing.T) {
		t.Parallel()
		f := cleanable(t)
		id := f.merged(t)
		f.exec(t, `UPDATE outbox SET payload=replace(payload,'feat-x','feat-y') WHERE approval_id='`+id+`'`)
		f.run(t, f.c)
		if g := f.g.gone(); g != "" {
			t.Errorf("removed %s", g)
		}
	})
	t.Run("not done", func(t *testing.T) {
		t.Parallel()
		f := cleanable(t)
		id := f.approveClean(t)
		f.pendingRows(t, id)
		f.hub.edit(1, func(p *hubPR) { p.state = review.PRMerged })
		f.run(t, f.c)
		if g := f.g.gone(); g != "" {
			t.Errorf("removed %s", g)
		}
	})
}

// Past ten minutes of the merge nothing is done by itself.
func TestCleanupTenMinutes(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	f.clock.add(review.CleanupAuto + time.Minute)
	f.run(t, f.c)
	if f.g.gone() != "" || f.rows(t) != allPending {
		t.Errorf("removed %q, rows %s", f.g.gone(), f.rows(t))
	}
}

// Processes that run at once: each step is one's.
func TestCleanupTogether(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		c := f.cleanup(t, f.proofs, CleanupOptions{})
		wg.Go(func() { _, errs[i] = c.Run(context.Background(), pubUser) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	f.run(t, f.c) // a branch whose worktree another was removing waited
	if got := f.g.gone(); got != allGone {
		t.Errorf("removed %s", got)
	}
}

// A process that stopped in the middle: its step is another's once its lease ends.
func TestCleanupLeaseEnds(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	f.exec(t, `UPDATE merge_cleanups SET state='running', owner='gone', lease_until='`+f.clock.Now().Add(time.Minute).Format(time.RFC3339Nano)+`' WHERE step='worktree'`)
	if r := f.run(t, f.c); strings.Contains(f.g.gone(), cleanTree) || strings.Contains(f.g.gone(), "feat/x") || !r.Left {
		t.Fatalf("removed %s while another has it (left %v)", f.g.gone(), r.Left)
	}
	// The worktree alone, the last to do: looked at again too.
	f.exec(t, `UPDATE merge_cleanups SET state='done' WHERE step='branch'`)
	if r := f.run(t, f.c); !r.Left {
		t.Error("not looked at again, though the process that has it may have stopped")
	}
	f.exec(t, `UPDATE merge_cleanups SET state='pending' WHERE step='branch'`)
	f.clock.add(2 * time.Minute)
	f.run(t, f.c)
	if f.g.gone() != allGone {
		t.Errorf("removed %s", f.g.gone())
	}
}

// The run stopped and git left half a worktree: failed for good, not to be tried again as
// one with changes of the user's; Wait returns only once it is recorded.
func TestCleanupHalfRemoved(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	ctx, stop := context.WithCancel(context.Background())
	begun, waited := make(chan struct{}), make(chan struct{})
	f.g.half = func() {
		stop()
		close(begun)
		if !await.Poll(func() bool {
			select {
			case <-waited:
				t.Error("Wait returned while the worktree was being removed")
				return true
			default:
				return await.Blocked("app.(*Cleanup).Wait", "app.TestCleanupHalfRemoved(")
			}
		}) {
			t.Error("Wait was not called")
		}
	}
	f.exec(t, `UPDATE merge_cleanups SET state='done' WHERE step='fix'`)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_, _ = f.c.Run(ctx, pubUser)
	}()
	<-begun
	f.c.Wait()
	close(waited)
	<-ended
	if got := f.rows(t); !strings.Contains(got, "worktree:failed") {
		t.Errorf("rows %s", got)
	}
}

// What keeps the worktree, looked at again right before it goes, and its branch with it.
func TestCleanupKeeps(t *testing.T) {
	t.Parallel()
	hour := time.Date(2031, 5, 5, 13, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		do   func(*testing.T, *cleanFixt)
		want string // the worktree's reason; "" when it goes
	}{
		{"outside the places", func(_ *testing.T, f *cleanFixt) { f.places = []string{"/src/other"} }, "outside"},
		{"no registration", func(_ *testing.T, f *cleanFixt) { f.places = nil }, "outside"},
		{"the place itself", func(_ *testing.T, f *cleanFixt) { f.places = []string{cleanTree} }, "outside"},
		{"a place of a like name", func(_ *testing.T, f *cleanFixt) { f.places = []string{cleanTree[:len(cleanTree)-1]} }, "outside"},
		{"open in a TUI", func(_ *testing.T, f *cleanFixt) { f.open[cleanTree] = true }, "busy"},
		{"dirty", func(_ *testing.T, f *cleanFixt) { f.g.check.Reason = review.KeptDirty }, "dirty"},
		{"ignored files since", func(_ *testing.T, f *cleanFixt) {
			f.g.check.Ignored = review.IgnoredFiles{Count: 1, Digest: strings.Repeat("a", 64)}
		}, "ignored"},
		{"an agent on a request", func(t *testing.T, f *cleanFixt) {
			f.exec(t, `INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, taken_by, taken_at, created_by, created_at, updated_at)
  VALUES ('`+review.PrefixRequest+strings.Repeat("0", 26)+`','`+f.change+`','review','','[]','`+f.git.oid("feat/x")+`','taken','agent:cli','2031-05-05T12:00:00Z','user:tui','2031-05-05T12:00:00Z','2031-05-05T12:00:00Z')`)
		}, "busy"},
		{"commits not in the merge", func(_ *testing.T, f *cleanFixt) { f.g.check.Reason = review.KeptUnpushed }, "unpushed"},
		{"a watch on the lane", func(_ *testing.T, f *cleanFixt) {
			f.c.opt.Watch = fakeWatches{{Scope: "octo/hello", Lane: "l", Until: hour}, {Scope: "octo/hello", Until: hour}}
		}, ""},
		{"a watch on the change", func(_ *testing.T, f *cleanFixt) {
			f.c.opt.Watch = fakeWatches{{Scope: "Octo/Hello", Change: review.ChangeID(f.change), Until: hour}}
		}, "busy"},
		{"a watch on the change just ended", func(_ *testing.T, f *cleanFixt) {
			n := f.clock.Now()
			f.c.opt.Watch = fakeWatches{{Scope: "octo/hello", Change: review.ChangeID(f.change), Until: n, Ended: n.Add(-time.Minute)}}
		}, "busy"},
		{"a watch on the change long ended", func(_ *testing.T, f *cleanFixt) {
			n := f.clock.Now()
			f.c.opt.Watch = fakeWatches{{Scope: "octo/hello", Change: review.ChangeID(f.change), Until: n, Ended: n.Add(-time.Hour)}}
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := cleanable(t)
			f.merged(t)
			tc.do(t, f)
			f.run(t, f.c)
			rows, gone := f.rows(t), f.g.gone()
			if tc.want == "" {
				if rows != allDone {
					t.Errorf("rows = %s", rows)
				}
				return
			}
			if !strings.Contains(rows, "worktree:kept/"+tc.want+" branch:kept/"+tc.want) || strings.Contains(gone, "feat") {
				t.Errorf("rows = %s, removed %s", rows, gone)
			}
		})
	}
}

// git failing: the step is failed, and the branch stays.
func TestCleanupFails(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	f.g.failing = errors.New("git")
	f.run(t, f.c)
	if got := f.rows(t); got != "fix:failed/failed worktree:failed/failed branch:kept/failed" || f.g.gone() != "" {
		t.Errorf("rows = %s, removed %s", got, f.g.gone())
	}
}

// A run stopped while git works leaves the step to be done, not failed.
func TestCleanupStopped(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	ctx, cancel := context.WithCancel(context.Background())
	f.g.failing, f.g.during = context.Canceled, cancel
	_, _ = f.c.Run(ctx, pubUser)
	if got := f.rows(t); got != allPending {
		t.Fatalf("rows = %s", got)
	}
	f.g.failing, f.g.during = nil, nil
	f.run(t, f.c)
	if f.g.gone() != allGone {
		t.Errorf("removed %s", f.g.gone())
	}
}

// The local branch moved since: it stays, though its worktree went.
func TestCleanupBranchMoved(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	f.commitOnHead("more")
	f.run(t, f.c)
	if got := f.rows(t); got != "fix:done worktree:done branch:kept/moved" {
		t.Errorf("rows = %s", got)
	}
}

// The work tree this process is in is left first, and only when nothing keeps it.
func TestCleanupHere(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.c = f.cleanup(t, f.proofs, CleanupOptions{Here: cleanTree, CanMove: true})
	f.merged(t)
	c := f.c
	f.exec(t, `UPDATE merge_cleanups SET state='done' WHERE step='fix'`)
	r := f.run(t, c)
	if !r.Move || !r.Left || f.g.gone() != "" || f.rows(t) != "fix:done worktree:pending branch:pending" {
		t.Fatalf("result %+v, removed %q, rows %s", r, f.g.gone(), f.rows(t))
	}
	c.Left()
	f.run(t, c)
	if f.g.gone() != cleanTree+" feat/x" {
		t.Errorf("after it left: removed %s", f.g.gone())
	}

	f = cleanable(t)
	f.merged(t)
	f.g.check.Reason = review.KeptDirty
	if r := f.run(t, f.cleanup(t, f.proofs, CleanupOptions{Here: cleanTree, CanMove: true})); r.Move {
		t.Error("asked to leave a work tree that stays")
	}
	f = cleanable(t)
	f.merged(t)
	f.run(t, f.cleanup(t, f.proofs, CleanupOptions{Here: cleanTree}))
	if !strings.Contains(f.rows(t), "worktree:kept/busy") || strings.Contains(f.g.gone(), cleanTree) {
		t.Errorf("a process that cannot leave: rows %s, removed %s", f.rows(t), f.g.gone())
	}
}

func TestCleanupUserOnly(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		if _, err := f.c.Run(context.Background(), by); err == nil {
			t.Errorf("%s ran it", by)
		}
		if _, err := f.c.Prepare(context.Background(), by, readmodel.MergePreview{ChangeID: f.change}); err == nil {
			t.Errorf("%s prepared it", by)
		}
	}
	if f.g.gone() != "" {
		t.Errorf("removed %s", f.g.gone())
	}
	// The user on the page of yugao web does what an approval signed, as at the TUI.
	if _, err := f.c.Run(context.Background(), actor.UserWeb); err != nil || f.g.gone() != allGone {
		t.Errorf("web: %v, removed %s", err, f.g.gone())
	}
}

// The screen: what may go, what the settings choose, and the branch with its worktree.
func TestCleanupPlan(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	pv := f.plan(t)
	p := pv.Cleanup
	if len(p.Items) != 5 || !p.Chosen(0) || !p.Chosen(1) || !p.Items[2].None || !p.Items[3].None || !p.Chosen(4) || !p.Any() {
		t.Fatalf("plan = %+v", p)
	}
	p.Toggle(0)
	if p.Chosen(0) || p.Selectable(1) || p.Chosen(1) || cleanupOf(pv).Branch != "" {
		t.Errorf("the branch goes without its worktree: %+v", p)
	}
	f.g.check.Ignored = review.IgnoredFiles{Count: 3, Digest: strings.Repeat("a", 64), Names: []string{".env"}}
	p = f.plan(t).Cleanup
	if !p.Items[0].Can || p.Items[0].On || len(p.Items[0].Names) != 1 {
		t.Errorf("ignored files: %+v", p.Items[0])
	}
	f.g.check = review.WorktreeCheck{Reason: review.KeptDirty, Names: []string{"notes.md"}, Count: 1}
	p = f.plan(t).Cleanup
	if p.Any() || p.Items[0].Can || p.Selectable(1) || !strings.Contains(string(p.Items[0].Why), "1 ファイル (notes.md)") {
		t.Errorf("dirty: %+v", p)
	}
	f.g.check = review.WorktreeCheck{}
	f.g.trees = map[string]string{"feat/x": "/src/hello"}
	p = f.plan(t).Cleanup
	if !p.Items[4].None || p.Items[0].Can || p.Selectable(1) || p.Items[0].Why == "" {
		t.Errorf("in the main work tree: %+v", p)
	}
	f.g.trees = map[string]string{}
	p = f.plan(t).Cleanup
	if !p.Items[0].None || !p.Chosen(1) {
		t.Errorf("no worktree: %+v", p)
	}
	f.c = f.cleanup(t, f.proofs, CleanupOptions{Steps: []string{}})
	if p = f.plan(t).Cleanup; p.Chosen(1) || !p.Selectable(1) {
		t.Errorf("nothing chosen by the settings: %+v", p)
	}
}

// merged is told once: by yugao's merge, or by the sync that learns of one.
func TestMergedEventOnce(t *testing.T) {
	t.Parallel()
	count := func(f *sendFix) string {
		var out []string
		for _, e := range f.events(t) {
			if kind, rest, _ := strings.Cut(e, "/"); kind == "merged" {
				approval, _, _ := strings.Cut(rest, "/")
				out = append(out, "merged:"+approval)
			}
		}
		return strings.Join(out, " ")
	}
	f := mergeable(t)
	f.approveMerge(t, "")
	f.send(t)
	f.send(t)
	if got := count(f); got != "merged:merge_pr" {
		t.Errorf("yugao's merge: %q", got)
	}
	f = mergeable(t)
	f.hub.edit(1, func(p *hubPR) { p.state = review.PRMerged })
	for range 2 {
		_, _ = f.sync.SyncPR(context.Background(), pubUser, f.change, SyncOptions{Force: true})
	}
	if got := count(f); got != "merged:" {
		t.Errorf("merged elsewhere: %q", got)
	}
	// An approval held before GitHub was asked, and thrown away, did not merge it.
	f = mergeable(t)
	f.approveMerge(t, "")
	// (Held by GitHub's head moved: a base moved throws the merge away by itself, #367.)
	f.hub.edit(1, func(p *hubPR) { p.headOID = strings.Repeat("d", 40) })
	f.send(t)
	f.hub.edit(1, func(p *hubPR) { p.headOID = "" })
	if err := f.publish.Discard(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.hub.edit(1, func(p *hubPR) { p.state = review.PRMerged })
	_, _ = f.sync.SyncPR(context.Background(), pubUser, f.change, SyncOptions{Force: true})
	if got := count(f); got != "merged:" {
		t.Errorf("merged elsewhere after an approval discarded: %q", got)
	}
}
