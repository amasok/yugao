package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// The fakes of the tests of refreshing a change and of its fix commits (#136, ADR 0006 の
// 段 3 ③): refGit is fakeGit with merges, a log of every commit of a range (not the first
// parents only) in the order they were made, ResolveCommit, and diffs given by their two
// ends. What the real git does with a commit's message (the trailers it reads, the record
// separators) and with the files (where a line moved, a rename) is tested in wire.

// refGit is fakeGit with merges and the diffs of a range.
type refGit struct {
	*fakeGit

	rmu   sync.Mutex
	order map[string]int              // oid → when it was made (the log's order)
	next  int                         // the next order
	diffs map[[2]string][]anchor.File // by (from, to)
	base  string                      // main's commit the change starts from
	// diffBase is the diff of base to any head (the change's own line: a.go's line 42).
	diffBase []anchor.File
	diffRuns int // the diffs read
}

// changed42 is the diff of a.go whose line 42 changed (of 60 lines).
func changed42() anchor.File {
	h := anchor.Hunk{OldStart: 41, OldLines: 3, NewStart: 41, NewLines: 3, Lines: []anchor.Line{
		{Kind: anchor.Context, Old: 41, New: 41, Text: "line 41"},
		{Kind: anchor.Del, Old: 42, Text: "line 42"},
		{Kind: anchor.Add, New: 42, Text: "changed 42"},
		{Kind: anchor.Context, Old: 43, New: 43, Text: "line 43"},
	}}
	return anchor.File{Path: "a.go", Status: anchor.Modified, Hunks: []anchor.Hunk{h}, Additions: 1, Deletions: 1}
}

// newRefGit is a repository whose main (and origin/main) is a commit, and feat/x (checked
// out) one commit on it that changes line 42 of a.go.
func newRefGit() *refGit {
	g := &refGit{fakeGit: newGit(), order: map[string]int{}, diffs: map[[2]string][]anchor.File{}}
	g.base = g.commit("main", "base")
	g.setTracking("origin/main", g.base)
	g.setBranch("feat/x", g.base)
	g.commit("feat/x", "change 42")
	g.current = "feat/x"
	g.diffBase = []anchor.File{changed42()}
	return g
}

// commit makes a commit on branch, as fakeGit's, made after every other.
func (g *refGit) commit(branch, subject string, trailers ...string) string {
	oid := g.fakeGit.commit(branch, subject, trailers...)
	g.rmu.Lock()
	defer g.rmu.Unlock()
	g.order[oid] = g.next
	g.next++
	return oid
}

// merge makes a merge of other into branch.
func (g *refGit) merge(branch, other, subject string, trailers ...string) string {
	g.mu.Lock()
	g.seq++
	sum := sha256.Sum256([]byte(fmt.Sprintf("merge %d %s", g.seq, subject)))
	oid := hex.EncodeToString(sum[:20])
	g.commits[oid] = fakeCommit{parents: []string{g.branches[branch], g.branches[other]}, subject: subject, trailers: trailers}
	g.branches[branch] = oid
	g.mu.Unlock()
	g.rmu.Lock()
	defer g.rmu.Unlock()
	g.order[oid] = g.next
	g.next++
	return oid
}

// parentOf is oid's first parent.
func (g *refGit) parentOf(oid string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.commits[oid].parents[0]
}

// madeFirst makes oid the oldest commit of the log (its date before every other's).
func (g *refGit) madeFirst(oid string) {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	g.order[oid] = -1
}

// setDiff makes the diff of from to to be files.
func (g *refGit) setDiff(from, to string, files ...anchor.File) {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	g.diffs[[2]string{from, to}] = files
}

// rangeOf are the commits head has and base has not, every parent followed, oldest first.
func (g *refGit) rangeOf(base, head string) []string {
	g.mu.Lock()
	not, in := g.ancestors(base), g.ancestors(head)
	g.mu.Unlock()
	var out []string
	for o := range in {
		if !not[o] {
			out = append(out, o)
		}
	}
	g.rmu.Lock()
	defer g.rmu.Unlock()
	sort.Slice(out, func(i, j int) bool { return g.order[out[i]] < g.order[out[j]] })
	return out
}

// MergeBase is the newest commit both head and remote/base (the local base without it)
// have, every parent followed.
func (g *refGit) MergeBase(_ context.Context, remote, base, headOID string) (string, error) {
	g.call()
	g.mu.Lock()
	b, ok := g.tracking[remote+"/"+base]
	if !ok {
		b, ok = g.branches[base]
	}
	if !ok {
		g.mu.Unlock()
		return "", &review.NoMergeBaseError{Why: errors.New("no base branch " + base)}
	}
	inBase, inHead := g.ancestors(b), g.ancestors(headOID)
	g.mu.Unlock()
	g.rmu.Lock()
	defer g.rmu.Unlock()
	best := ""
	for o := range inHead {
		if inBase[o] && (best == "" || g.order[o] > g.order[best]) {
			best = o
		}
	}
	if best == "" {
		return "", &review.NoMergeBaseError{Why: errors.New("no merge base with " + base)}
	}
	return best, nil
}

// mainMoves is a commit on main that the remote has too (origin/main follows it).
func (g *refGit) mainMoves(subject string) string {
	oid := g.commit("main", subject)
	g.setTracking("origin/main", oid)
	return oid
}

func (g *refGit) Log(_ context.Context, base, head string) ([]review.LogCommit, error) {
	g.call()
	var out []review.LogCommit
	for _, o := range g.rangeOf(base, head) {
		g.mu.Lock()
		c := g.commits[o]
		g.mu.Unlock()
		out = append(out, review.LogCommit{OID: o, Parents: c.parents, Trailers: c.trailers, Subject: c.subject})
	}
	return out, nil
}

func (g *refGit) Commits(_ context.Context, base, head string) ([]review.Commit, error) {
	g.call()
	var out []review.Commit
	for _, o := range g.rangeOf(base, head) {
		g.mu.Lock()
		out = append(out, review.Commit{OID: o, Subject: g.commits[o].subject})
		g.mu.Unlock()
	}
	return out, nil
}

// ResolveCommit is the commit whose oid rev starts, as gitrepo's for a hex rev: the
// fake names no branch.
func (g *refGit) ResolveCommit(_ context.Context, rev string) (string, error) {
	g.call()
	if !review.ValidRev(rev) {
		return "", review.ErrBadCommit
	}
	rev = strings.ToLower(rev)
	g.mu.Lock()
	defer g.mu.Unlock()
	found := ""
	for o := range g.commits {
		if strings.HasPrefix(o, rev) {
			if found != "" {
				return "", errors.New("ambiguous " + rev)
			}
			found = o
		}
	}
	if found == "" {
		return "", errors.New("no commit " + rev)
	}
	return found, nil
}

// Diff is the diff set for from and to; from the change's base, a.go's line 42 changed;
// else nothing.
func (g *refGit) Diff(_ context.Context, from, to string) ([]anchor.File, error) {
	g.call()
	g.rmu.Lock()
	defer g.rmu.Unlock()
	g.diffRuns++
	if d, ok := g.diffs[[2]string{from, to}]; ok {
		return d, nil
	}
	if from == g.base {
		return g.diffBase, nil
	}
	return nil, nil
}

// ---- the fixture ----

// refFix is a change of feat/x started by the agent, with a thread of the user's on line 42
// of a.go and the turn handed to the agent (wire's setup60), on refGit and the real store.
type refFix struct {
	st     *store.Store
	git    *refGit
	clock  *fakeClock
	review *Review
	query  *Query
	c      review.Change
	th     review.Thread
}

func newRefFix(t *testing.T) *refFix {
	t.Helper()
	ctx := context.Background()
	f := newRefStart(t)
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: string(f.c.ID), Body: "42 行目", Path: "a.go", Line: 42})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	f.th = th
	return f
}

// newRefStart is the change started by the agent, nothing more.
func newRefStart(t *testing.T) *refFix {
	t.Helper()
	clock := newClock(time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC))
	clock.tick = time.Millisecond
	f := &refFix{st: openStore(t), git: newRefGit(), clock: clock}
	f.review, f.query = New(testStore{f.st}, f.git, f.clock, fakeLinks{})
	c, err := f.review.StartReview(context.Background(), pubAgent, StartInput{Title: "X を足す"})
	if err != nil {
		t.Fatal(err)
	}
	f.c = c
	return f
}

// fix is a commit on feat/x naming threads in its trailers.
func (f *refFix) fix(subject string, threads ...string) string {
	return f.git.commit("feat/x", subject, threads...)
}

// request is the agent giving the turn back (it refreshes): its warnings.
func (f *refFix) request(t *testing.T) []string {
	t.Helper()
	_, warnings, err := f.review.RequestReview(context.Background(), pubAgent, "", string(f.c.ID), "直しました")
	if err != nil {
		t.Fatal(err)
	}
	return warnings
}

// refresh is the agent's refresh.
func (f *refFix) refresh(t *testing.T) {
	t.Helper()
	if _, err := f.review.Refresh(context.Background(), pubAgent, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
}

func (f *refFix) thread(t *testing.T, id string) readmodel.Thread {
	t.Helper()
	th, err := f.query.Thread(context.Background(), pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

// links are thread id's fix commits by oid.
func (f *refFix) links(t *testing.T, id string) map[string]readmodel.FixCommit {
	t.Helper()
	m := map[string]readmodel.FixCommit{}
	for _, fc := range f.thread(t, id).FixCommits {
		m[fc.OID] = fc
	}
	return m
}

// threadDiff is the range thread's diff of thread id, read by the user.
func (f *refFix) threadDiff(t *testing.T, id string) readmodel.Diff {
	t.Helper()
	d, err := f.query.DiffRange(context.Background(), pubUser, DiffInput{Range: RangeThread, Thread: id})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// otherChange starts a change of feat/y (a commit on main) and puts a thread of the agent's
// on it.
func (f *refFix) otherChange(t *testing.T) (review.Change, review.Thread) {
	t.Helper()
	ctx := context.Background()
	f.git.setBranch("feat/y", f.git.base)
	y := f.git.commit("feat/y", "y")
	f.git.setDiff(f.git.base, y, addedFile("y.go", 5))
	c, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: "feat/y", Title: "Y"})
	if err != nil {
		t.Fatal(err)
	}
	th, err := f.review.AddComment(ctx, pubAgent, CommentInput{Change: string(c.ID), Body: "y", Path: "y.go", Line: 1})
	if err != nil {
		t.Fatal(err)
	}
	return c, th
}
