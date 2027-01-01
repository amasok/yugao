package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/storefile"
)

// The fakes of the ports to the anticorruption layers (ADR 0006 の決めたこと 3): one set,
// one fake a port, each embedding its interface and writing only the methods the tests
// use (a method not written stops the test that reaches it). The store is not faked: the
// tests that read or write it open the real one (openStore).
//
// Not yet so (#132 3①a moved the publish tests and the fakes of the anticorruption ports
// only): the stub stores of github_lang_test.go and github_lang_attack_test.go (rows of
// another language or tampered, which the real store and exec can make) move onto
// openStore with 3①b's tests of responding; those of startmine_attack_test.go and
// sync_mine_test.go change rows in the middle of a use case's transactions (TOCTOU), which
// the real store cannot be made to do, and stay.
//
// A fake answers as plainly as it can, and does not check what its adapter checks (a push
// that is not a fast-forward, a remote branch that moved before the create, a URL that is
// not GitHub's): a test that needs such an answer gives it with a hook. What the fakes
// keep is the state the use cases read back (the branches, the pull requests made, the
// revoked approvals), so that a test reads as the same story on the real adapters.

// ---- the clock (app.Clock) ----

// fakeClock is a clock the test moves (and that moves tick at each read, when set: the ids
// and the times written in order then sort as they were made).
type fakeClock struct {
	mu   sync.Mutex
	now  time.Time
	tick time.Duration
}

func newClock(now time.Time) *fakeClock { return &fakeClock{now: now} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.now
	c.now = c.now.Add(c.tick)
	return t
}

func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// ---- git (gitrepo.Repo: Git, PublishGit) ----

// fakeCommit is a commit of fakeGit's history.
type fakeCommit struct {
	parents  []string
	subject  string
	trailers []string
}

// fakeGit is a repository: its branches and remote-tracking branches over a history of
// commits, and what publishing reads (the push URL, what runs on push, .asana.json).
// The fields are set before the fake is shared; the methods that change it (commit,
// setBranch, setPushURL) lock.
type fakeGit struct {
	PublishGit

	mu    sync.Mutex
	calls int // every call of a method of the port

	remote        string // DefaultRemote
	remoteErr     error
	defaultBranch string // DefaultBranch
	current       string // CurrentBranch
	owner, name   string // Identity of the remote

	branches  map[string]string // local branch → oid
	branchErr map[string]error  // CheckBranch and BranchOID of a branch fail so
	oidErr    map[string]error  // BranchOID alone fails so (a branch whose ref cannot be read)
	baseErr   map[string]error  // CheckBase of a base fails so (one in another case than its branch)
	tracking  map[string]string // "<remote>/<branch>" → oid
	localBase bool              // LocalBase's answer
	commits   map[string]fakeCommit
	seq       int

	localBaseErr error // LocalBase fails so
	aheadErr     error // Ahead fails so

	// mergeBase are merge bases given by base branch, before the history's; mergeBaseErr
	// fail; mergeBases are the bases asked, in order.
	mergeBase    map[string]string
	mergeBaseErr map[string]error
	mergeBases   []string

	touched     map[string]review.Commit // LastTouched
	touchedErr  error
	touchedRuns int

	pushURL    string // the remote's push URL as PushURL checked it
	pushURLErr error  // PushURL refuses (gitrepo.ErrNotTheRepository and the like)
	runs       []outbox.PushRun
	runsErr    error
	taskFile   outbox.TaskFile
	taskErr    error      // outbox.ErrNoTaskFile when there is none (newGit)
	checkErr   error      // CheckObjects fails so (an object that does not match its id)
	checked    [][]string // what CheckObjects was asked: base, head, from…

	diff      []anchor.File
	diffErr   error
	worktrees map[string]bool // the branches checked out somewhere (Tips)
	tipsErr   error
	// blames are Blame's answers by path, blameRuns those read.
	blames    map[string][]string
	blameRuns int
}

// The repository the use cases' tests start from: origin is github.com/octo/hello.
const (
	testOwner   = "octo"
	testName    = "hello"
	testPushURL = "https://github.com/octo/hello.git"
)

// newGit is a repository of origin (github.com/octo/hello) with no commit yet.
func newGit() *fakeGit {
	return &fakeGit{
		remote: "origin", defaultBranch: "main", current: "main", owner: testOwner, name: testName,
		branches: map[string]string{}, tracking: map[string]string{}, commits: map[string]fakeCommit{},
		pushURL: testPushURL, taskErr: outbox.ErrNoTaskFile,
	}
}

// stubGit is a repository whose main (and origin/main) is base and feat/x head, a commit
// on base (head may be base).
func stubGit(head, base string) *fakeGit {
	g := newGit()
	if base != "" {
		g.commits[base] = fakeCommit{subject: "base"}
		g.branches["main"], g.tracking["origin/main"] = base, base
	}
	if head != "" && head != base {
		g.commits[head] = fakeCommit{parents: []string{base}, subject: "head"}
	}
	if head != "" {
		g.branches["feat/x"] = head
	}
	return g
}

func (g *fakeGit) call() {
	g.mu.Lock()
	g.calls++
	g.mu.Unlock()
}

// commit makes a commit on branch (made from the commit it points at, or a root) and
// points the branch at it.
func (g *fakeGit) commit(branch, subject string, trailers ...string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seq++
	sum := sha256.Sum256([]byte(fmt.Sprintf("commit %d %s", g.seq, subject)))
	oid := hex.EncodeToString(sum[:20])
	var parents []string
	if p, ok := g.branches[branch]; ok {
		parents = []string{p}
	}
	g.commits[oid] = fakeCommit{parents: parents, subject: subject, trailers: trailers}
	g.branches[branch] = oid
	return oid
}

func (g *fakeGit) setBranch(name, oid string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.branches[name] = oid
}

func (g *fakeGit) setTracking(ref, oid string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if oid == "" {
		delete(g.tracking, ref)
		return
	}
	g.tracking[ref] = oid
}

func (g *fakeGit) setPushURL(u string, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pushURL, g.pushURLErr = u, err
}

func (g *fakeGit) oid(branch string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.branches[branch]
}

// ancestors are oid and every commit it comes from (locked).
func (g *fakeGit) ancestors(oid string) map[string]bool {
	seen := map[string]bool{}
	next := []string{oid}
	for len(next) > 0 {
		o := next[0]
		next = next[1:]
		if seen[o] {
			continue
		}
		if _, ok := g.commits[o]; !ok {
			continue
		}
		seen[o] = true
		next = append(next, g.commits[o].parents...)
	}
	return seen
}

// between are the commits of base..head, oldest first (locked; first parents only).
func (g *fakeGit) between(base, head string) []string {
	not := g.ancestors(base)
	var out []string
	for o := head; o != "" && !not[o]; {
		c, ok := g.commits[o]
		if !ok {
			break
		}
		out = append([]string{o}, out...)
		o = ""
		if len(c.parents) > 0 {
			o = c.parents[0]
		}
	}
	return out
}

func (g *fakeGit) DefaultRemote(context.Context) (string, error) {
	g.call()
	return g.remote, g.remoteErr
}

func (g *fakeGit) DefaultBranch(context.Context, string) string {
	g.call()
	return g.defaultBranch
}

func (g *fakeGit) Identity(context.Context, string) (string, string) {
	g.call()
	return g.owner, g.name
}

func (g *fakeGit) CurrentBranch(context.Context) (string, error) {
	g.call()
	return g.current, nil
}

// CheckBranch checks the name's form only, as gitrepo's (check-ref-format): a branch that
// is not here passes, and BranchOID fails for it.
func (g *fakeGit) CheckBranch(_ context.Context, name string) error {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.branchErr[name]; err != nil {
		return err
	}
	if name == "" || strings.HasPrefix(name, "-") || strings.ContainsAny(name, " \t\n\x00") || strings.Contains(name, "..") {
		return review.ErrBadBranch
	}
	return nil
}

func (g *fakeGit) BranchOID(_ context.Context, name string) (string, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.branchErr[name]; err != nil {
		return "", err
	}
	if err := g.oidErr[name]; err != nil {
		return "", err
	}
	if oid, ok := g.branches[name]; ok {
		return oid, nil
	}
	return "", &review.NoBranchError{Name: name}
}

// CheckBase refuses only those of baseErr: a base that is not here is MergeBase's to refuse.
func (g *fakeGit) CheckBase(_ context.Context, _, base string) error {
	g.call()
	return g.baseErr[base]
}

// MergeBase is the merge base of head and remote/base (the local base without it), as
// gitrepo's: the given one first.
func (g *fakeGit) MergeBase(_ context.Context, remote, base, headOID string) (string, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.mergeBases = append(g.mergeBases, base)
	if err := g.mergeBaseErr[base]; err != nil {
		return "", err
	}
	if oid, ok := g.mergeBase[base]; ok {
		return oid, nil
	}
	b, ok := g.tracking[remote+"/"+base]
	if !ok {
		if b, ok = g.branches[base]; !ok {
			return "", &review.NoMergeBaseError{Why: errors.New("no base branch " + base)}
		}
	}
	in := g.ancestors(b)
	// The newest commit of head's first parents that base has.
	for o := headOID; o != ""; {
		if in[o] {
			return o, nil
		}
		c, ok := g.commits[o]
		if !ok || len(c.parents) == 0 {
			break
		}
		o = c.parents[0]
	}
	return "", &review.NoMergeBaseError{Why: errors.New("no merge base with " + base)}
}

// Tips are the branches (checked out: worktrees) and the tracking refs in headOID's history.
func (g *fakeGit) Tips(_ context.Context, remote, headOID string) ([]review.BranchTip, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	in := g.ancestors(headOID)
	var out []review.BranchTip
	for name, oid := range g.branches {
		if in[oid] {
			out = append(out, review.BranchTip{Name: name, OID: oid, Worktree: g.worktrees[name]})
		}
	}
	for ref, oid := range g.tracking {
		if name, ok := strings.CutPrefix(ref, remote+"/"); ok && in[oid] {
			out = append(out, review.BranchTip{Name: name, OID: oid})
		}
	}
	return out, g.tipsErr
}

func (g *fakeGit) IsAncestor(_ context.Context, a, b string) (bool, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ancestors(b)[a], nil
}

func (g *fakeGit) HasCommit(_ context.Context, oid string) (bool, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.commits[oid]
	return ok, nil
}

func (g *fakeGit) Commits(_ context.Context, base, head string) ([]review.Commit, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []review.Commit
	for _, o := range g.between(base, head) {
		out = append(out, review.Commit{OID: o, Subject: g.commits[o].subject})
	}
	return out, nil
}

func (g *fakeGit) Log(_ context.Context, base, head string) ([]review.LogCommit, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []review.LogCommit
	for _, o := range g.between(base, head) {
		c := g.commits[o]
		out = append(out, review.LogCommit{OID: o, Parents: c.parents, Trailers: c.trailers, Subject: c.subject})
	}
	return out, nil
}

// LastTouched is what the test set (touched, touchedErr), counted.
func (g *fakeGit) LastTouched(context.Context, string, string) (map[string]review.Commit, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.touchedRuns++
	return g.touched, g.touchedErr
}

func (g *fakeGit) Subjects(_ context.Context, oids []string) (map[string]string, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	out := map[string]string{}
	for _, o := range oids {
		if c, ok := g.commits[o]; ok {
			out[o] = c.subject
		}
	}
	return out, nil
}

// Diff is the files the test set (none by default): the fakes do not keep the files.
func (g *fakeGit) Diff(context.Context, string, string) ([]anchor.File, error) {
	g.call()
	return g.diff, g.diffErr
}

// Blame is what the test set for the path (blames), counted.
func (g *fakeGit) Blame(_ context.Context, _, _, path string) ([]string, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.blameRuns++
	return g.blames[path], nil
}

func (g *fakeGit) PushURL(context.Context, string, string, string) (string, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.pushURL, g.pushURLErr
}

func (g *fakeGit) TrackingOID(_ context.Context, remote, branch string) (string, bool, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	oid, ok := g.tracking[remote+"/"+branch]
	return oid, ok, nil
}

// LocalBase reports whether the remote's branches are read from the local ones (a bare
// repository with no remote-tracking refs).
func (g *fakeGit) LocalBase(context.Context, string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.localBase, g.localBaseErr
}

// Ahead is how far the local branch is from oid (both counted on the history).
func (g *fakeGit) Ahead(_ context.Context, branch, oid string) (int, int, bool, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.aheadErr != nil {
		return 0, 0, false, g.aheadErr
	}
	local, ok := g.branches[branch]
	if !ok {
		return 0, 0, false, nil
	}
	return len(g.between(oid, local)), len(g.between(local, oid)), true, nil
}

func (g *fakeGit) PushRuns(context.Context, string) ([]outbox.PushRun, error) {
	g.call()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.runs, g.runsErr
}

func (g *fakeGit) TaskFile(context.Context, string) (outbox.TaskFile, error) {
	g.call()
	return g.taskFile, g.taskErr
}

// CheckObjects records what it was asked to check, and fails with checkErr. It is not
// counted in calls: it reads what the other methods read already.
func (g *fakeGit) CheckObjects(_ context.Context, base, head string, from ...string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.checked = append(g.checked, append([]string{base, head}, from...))
	return g.checkErr
}

// ---- GitHub and the remote (ghsync: Remote, PRReader) ----

// fakePull is a pull request the fake GitHub has.
type fakePull struct {
	number     int
	head, base string
	marker     string // the token of the marker at the end of its body ("" none)
	authorID   string
	open       bool
}

// fakeRemote is GitHub and the remote pushed to: the remote's branches, the pull requests,
// and the account of the token. Every method counts its calls (calls, by name). A write's
// answer is Sent unless a hook (on) answers it; a hook's answer leaves the branches and the
// pull requests as they are (the hook changes them if it says it made something).
type fakeRemote struct {
	RemoteReader
	RemoteSender

	mu        sync.Mutex
	clock     Clock // GitHub's time (nil: zero)
	viewer    outbox.Viewer
	viewerErr error
	branchErr map[string]error // RemoteBranch's answer for a branch (setBranchErr)
	commits   map[string]bool  // the commits GitHub has (CommitExists; addCommit)
	commitErr error            // CommitExists's error
	inStack   outbox.StackState
	// headPulls are HeadPulls's answers by branch (none: no pull request from it),
	// headPullsErr its error.
	headPulls    map[string]review.HeadPulls
	headPullsErr error
	repoID       string
	branches     map[string]string // the remote's branches
	pulls        []fakePull        // oldest first
	seen         outbox.Seen       // what Look and LookReview see
	calls        map[string]int
	pushes       []outbox.PushPayload
	creates      []outbox.Op
	tokens       []string   // the markers the last create was given
	ensuredOp    *outbox.Op // the body the last EnsurePending was given

	hooks map[string]func(o outbox.Op) (outbox.Report, bool) // by method (Push: o.Push)
	find  func(o outbox.Op, tokens []string, firstSent time.Time) (outbox.Lookup, bool)

	onViewer func() // run on every Viewer before it answers (setOnViewer)
}

// writeCalls are the methods of the fake that write to GitHub or the remote.
var writeCalls = []string{"Push", "Create", "Reply", "Resolve", "RequestReviews", "EnsurePending", "ReviewBody",
	"SubmitReview", "AddReviewThread", "Merge", "RequestPublished"}

// newRemote is GitHub with the account me (U_me), the repository R_1 and no branch.
func newRemote(clock Clock) *fakeRemote {
	return &fakeRemote{clock: clock, viewer: outbox.Viewer{ID: "U_me", Login: "me"}, repoID: "R_1",
		branches: map[string]string{}, calls: map[string]int{}}
}

// stubRemote is GitHub at now (newRemote) whose feat/x is head.
func stubRemote(now time.Time, head string) *fakeRemote {
	r := newRemote(newClock(now))
	if head != "" {
		r.branches["feat/x"] = head
	}
	return r
}

// on makes fn answer the method's calls (Push, Create, Reply...) while it says so (true).
func (r *fakeRemote) on(method string, fn func(o outbox.Op) (outbox.Report, bool)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hooks == nil {
		r.hooks = map[string]func(outbox.Op) (outbox.Report, bool){}
	}
	r.hooks[method] = fn
}

// count counts a call and is the hook of method (locked by the caller).
func (r *fakeRemote) count(method string) func(o outbox.Op) (outbox.Report, bool) {
	if r.calls == nil {
		r.calls = map[string]int{}
	}
	r.calls[method]++
	return r.hooks[method]
}

// answer is a write's answer: the hook's, else Sent.
func (r *fakeRemote) answer(method string, o outbox.Op) outbox.Report {
	rep, _ := r.hooked(method, o)
	return rep
}

// hooked is a write's answer, and whether a hook gave it (the fake then does nothing of
// its own).
func (r *fakeRemote) hooked(method string, o outbox.Op) (outbox.Report, bool) {
	r.mu.Lock()
	h := r.count(method)
	r.mu.Unlock()
	if h != nil {
		if rep, ok := h(o); ok {
			return rep, true
		}
	}
	return outbox.Report{Outcome: outbox.Sent}, false
}

// setFind makes fn answer the looks for a create while it says so (true); nil: none.
func (r *fakeRemote) setFind(fn func(o outbox.Op, tokens []string, firstSent time.Time) (outbox.Lookup, bool)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.find = fn
}

// createOps are the creates asked, in order.
func (r *fakeRemote) createOps() []outbox.Op {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]outbox.Op(nil), r.creates...)
}

// lastTokens are the markers the last create was given.
func (r *fakeRemote) lastTokens() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.tokens...)
}

// pushed are the pushes asked, in order.
func (r *fakeRemote) pushed() []outbox.PushPayload {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]outbox.PushPayload(nil), r.pushes...)
}

func (r *fakeRemote) called(method string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[method]
}

// writes are the calls that write to GitHub or the remote.
func (r *fakeRemote) writes() int {
	n := 0
	for _, m := range writeCalls {
		n += r.called(m)
	}
	return n
}

func (r *fakeRemote) setViewer(id, login string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.viewer = outbox.Viewer{ID: id, Login: login}
}

func (r *fakeRemote) remoteOID(branch string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	oid, ok := r.branches[branch]
	return oid, ok
}

func (r *fakeRemote) setBranch(branch, oid string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if oid == "" {
		delete(r.branches, branch)
		return
	}
	r.branches[branch] = oid
}

// addCommit puts commit oid on GitHub (with its history, as CommitExists reads it).
func (r *fakeRemote) addCommit(oid string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.commits == nil {
		r.commits = map[string]bool{}
	}
	r.commits[oid] = true
}

func (r *fakeRemote) CommitExists(_ context.Context, _, _, oid string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count("CommitExists")
	if r.commitErr != nil {
		return false, r.commitErr
	}
	return r.commits[oid], nil
}

func (r *fakeRemote) HeadPulls(_ context.Context, _, _, branch string) (review.HeadPulls, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count("HeadPulls")
	return r.headPulls[branch], r.headPullsErr
}

// StackPulls finds the pull requests in no stack, unless a test sets inStack.
func (r *fakeRemote) StackPulls(context.Context, []string, string) (outbox.StackState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count("StackPulls")
	return r.inStack, nil
}

// setBranchErr makes RemoteBranch of branch fail with err (nil: answer again).
func (r *fakeRemote) setBranchErr(branch string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.branchErr == nil {
		r.branchErr = map[string]error{}
	}
	r.branchErr[branch] = err
}

// addPull puts a pull request on GitHub (made elsewhere): its number.
func (r *fakeRemote) addPull(p fakePull) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	p.number = len(r.pulls) + 1
	r.pulls = append(r.pulls, p)
	return p.number
}

func (r *fakeRemote) pullCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.pulls)
}

func (r *fakeRemote) Now() time.Time {
	if r.clock == nil {
		return time.Time{}
	}
	return r.clock.Now()
}

func (r *fakeRemote) Viewer(context.Context) (outbox.Viewer, error) {
	r.mu.Lock()
	r.count("Viewer")
	hook := r.onViewer
	r.mu.Unlock()
	// While GitHub is asked, before it answers (fakegithub's OnViewer).
	if hook != nil {
		hook()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.viewer, r.viewerErr
}

// setOnViewer runs fn on every Viewer, while GitHub is asked (nil: none).
func (r *fakeRemote) setOnViewer(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onViewer = fn
}

func (r *fakeRemote) RepositoryID(context.Context, string, string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count("RepositoryID")
	return r.repoID, nil
}

func (r *fakeRemote) RemoteBranch(_ context.Context, _, branch string) (string, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count("RemoteBranch")
	if err := r.branchErr[branch]; err != nil {
		return "", false, err
	}
	oid, ok := r.branches[branch]
	return oid, ok, nil
}

// trustAll takes every signature and revokes nothing: for a test that hands an operation
// to a fake Remote itself.
type trustAll struct{}

func (trustAll) Verify([]byte, string) (bool, error) { return true, nil }
func (trustAll) Revoked(string) (bool, error)        { return false, nil }

// trusted is o verified by trustAll.
func trusted(t testing.TB, o outbox.Op) outbox.Verified {
	t.Helper()
	v, err := outbox.Verify(o, trustAll{})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Push points the remote's branch at the commit pushed.
func (r *fakeRemote) Push(_ context.Context, v outbox.Verified) outbox.Report {
	p, ok := v.PushPayload()
	if !ok {
		return outbox.Report{Outcome: outbox.Refused, Message: "not a push"}
	}
	rep, hooked := r.hooked("Push", outbox.Op{Push: &p})
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pushes = append(r.pushes, p)
	if !hooked {
		r.branches[p.Branch] = p.OID
	}
	return rep
}

// Create makes a pull request of the create's head and base, with its marker, by the
// create's viewer.
func (r *fakeRemote) Create(_ context.Context, v outbox.Verified, tokens []string) outbox.Report {
	o := v.Op()
	r.mu.Lock()
	r.creates = append(r.creates, o)
	r.tokens = append([]string(nil), tokens...)
	r.mu.Unlock()
	rep, hooked := r.hooked("Create", o)
	if hooked || o.Create == nil {
		return rep
	}
	n := r.addPull(fakePull{head: o.Create.Head, base: o.Create.Base, marker: o.Marker, authorID: o.Viewer.ID, open: true})
	rep.Result = pullResult(n)
	return rep
}

func pullResult(n int) outbox.Result {
	return outbox.Result{Number: n, NodeID: fmt.Sprintf("PR_%d", n), URL: fmt.Sprintf("https://github.com/octo/hello/pull/%d", n)}
}

// Find looks for the oldest pull request of the create's head and base with the marker of
// one of tokens, by the create's viewer; every pull request is read.
func (r *fakeRemote) Find(_ context.Context, v outbox.Verified, tokens []string, firstSent time.Time) outbox.Lookup {
	o := v.Op()
	r.mu.Lock()
	r.count("Find")
	h := r.find
	pulls := append([]fakePull(nil), r.pulls...)
	r.mu.Unlock()
	if h != nil {
		if lk, ok := h(o, tokens, firstSent); ok {
			return lk
		}
	}
	ours := map[string]bool{}
	for _, t := range tokens {
		ours[t] = true
	}
	lk := outbox.Lookup{Complete: true}
	for _, p := range pulls {
		if o.Create == nil || p.head != o.Create.Head || p.base != o.Create.Base {
			continue
		}
		if p.marker != "" && ours[p.marker] && p.authorID == o.Viewer.ID {
			res := pullResult(p.number)
			return outbox.Lookup{Found: &res}
		}
		if p.open && lk.Other == 0 {
			lk.Other = p.number
		}
	}
	return lk
}

func (r *fakeRemote) RequestPublished(_ context.Context, v outbox.Verified, _ string) outbox.Report {
	return r.answer("RequestPublished", v.Op())
}

// The responding and reviewing calls (the fakes 3①b builds on).

func (r *fakeRemote) Look(context.Context, outbox.Verified) outbox.Seen {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count("Look")
	return r.seen
}

// LookPR finds no pull request: the simple remote has none (the hub answers with its own).
func (r *fakeRemote) LookPR(context.Context, outbox.Verified) outbox.Seen { return outbox.Seen{} }

// LookLinked is the pull request Create made as prID, with the base it was made on.
func (r *fakeRemote) LookLinked(_ context.Context, _ outbox.Verified, prID string) outbox.Seen {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.pulls {
		if pullResult(p.number).NodeID == prID {
			return outbox.Seen{Found: true, PullRequestID: prID, Open: p.open, CanReply: true, BaseBranch: p.base}
		}
	}
	return outbox.Seen{}
}

func (r *fakeRemote) LookReview(context.Context, outbox.Verified) outbox.Seen {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count("LookReview")
	return r.seen
}

func (r *fakeRemote) Reply(_ context.Context, v outbox.Verified) outbox.Report {
	return r.answer("Reply", v.Op())
}

func (r *fakeRemote) Resolve(_ context.Context, v outbox.Verified) outbox.Report {
	return r.answer("Resolve", v.Op())
}

func (r *fakeRemote) RequestReviews(_ context.Context, v outbox.Verified) outbox.Report {
	return r.answer("RequestReviews", v.Op())
}

// EnsurePending makes the viewer's pending review (seen from then on), with body's text.
func (r *fakeRemote) EnsurePending(_ context.Context, v outbox.Verified, body *outbox.Verified) outbox.Report {
	rep := r.answer("EnsurePending", v.Op())
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensuredOp = nil
	if body != nil {
		b := body.Op()
		r.ensuredOp = &b
	}
	if rep.Outcome == outbox.Sent {
		r.seen.Pending = &outbox.PendingReview{ID: "PRR_1"}
	}
	return rep
}

func (r *fakeRemote) ReviewBody(_ context.Context, v outbox.Verified) outbox.Report {
	return r.answer("ReviewBody", v.Op())
}

func (r *fakeRemote) SubmitReview(_ context.Context, v outbox.Verified) outbox.Report {
	return r.answer("SubmitReview", v.Op())
}

func (r *fakeRemote) AddReviewThread(_ context.Context, v outbox.Verified) outbox.Report {
	return r.answer("AddReviewThread", v.Op())
}

func (r *fakeRemote) Merge(_ context.Context, v outbox.Verified) outbox.Report {
	return r.answer("Merge", v.Op())
}

// LookupReviewers finds no one (none is offered unless a test says so).
func (r *fakeRemote) LookupReviewers(context.Context, string, []review.ReviewerName) []review.FoundReviewer {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count("LookupReviewers")
	return nil
}

// fakeReader reads pull requests on GitHub (ghsync.Importer): what the test set.
type fakeReader struct {
	PRReader

	mu      sync.Mutex
	clock   Clock
	calls   int
	prs     []review.OpenPR // FindOpenPRs
	err     error
	got     struct{ owner, name, head, base string }
	onFind  func() // runs at each FindOpenPRs, before it answers
	read    review.PRRead
	rate    review.GitHubRate
	readErr error
}

func (r *fakeReader) FindOpenPRs(_ context.Context, owner, name, head, base string) ([]review.OpenPR, error) {
	r.mu.Lock()
	r.calls++
	r.got.owner, r.got.name, r.got.head, r.got.base = owner, name, head, base
	f := r.onFind
	r.mu.Unlock()
	if f != nil {
		f()
	}
	return r.prs, r.err
}

// OpenPRsOfHead is prs as the pull requests of head (a head and base left out are the ones
// asked).
func (r *fakeReader) OpenPRsOfHead(ctx context.Context, owner, name, head string) (review.HeadPRs, review.GitHubRate, error) {
	prs, err := r.FindOpenPRs(ctx, owner, name, head, "")
	out := review.HeadPRs{Complete: true}
	for _, p := range prs {
		out.PRs = append(out.PRs, review.LinkRead{ViewerID: "U_me", ViewerLogin: "me", Repo: owner + "/" + name, Number: p.Number, NodeID: p.NodeID,
			State: review.PROpen, Title: p.Title, HeadBranch: p.Head, BaseBranch: p.Base, ViewerDidAuthor: p.ByViewer, AuthorLogin: p.AuthorLogin, Commits: 1})
	}
	return out, review.GitHubRate{}, err
}

func (r *fakeReader) ReadPR(context.Context, review.PRLink) (review.PRRead, review.GitHubRate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	return r.read, r.rate, r.readErr
}

func (r *fakeReader) Now() time.Time {
	if r.clock == nil {
		return time.Time{}
	}
	return r.clock.Now()
}

// ---- the keys (approvalkey: Signer, LinkVerifier, LinkSigner, TheirsSigner) and the send lock ----

// fakeSigner signs approvals with a key of its own (HMAC), and keeps the revoked ones.
type fakeSigner struct {
	mu      sync.Mutex
	any     bool // Verify passes every signature (the rows of a stub store are not signed)
	revoked map[string]bool
	// revokeErr is what Revoke fails with (nil: none); revokes counts the calls.
	revokeErr error
	revokes   int
	nearFull  bool // RevokedNearFull's answer
}

func (s *fakeSigner) RevokedNearFull() bool { return s.nearFull }

var (
	testApprovalKey = []byte("the approvals' key of the tests")
	testLinkKey     = []byte("the links' key of the tests")
	testSeenKey     = []byte("the records' key of the tests")
)

// fakeSeen signs and checks the records of what the user saw, with a key of its own; with
// err it does neither.
type fakeSeen struct{ err error }

func (s fakeSeen) SignSeen(msg []byte) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return mac(testSeenKey, msg), nil
}

func (s fakeSeen) VerifySeen(msg []byte, sig string) (bool, error) {
	return s.err == nil && hmac.Equal([]byte(sig), []byte(mac(testSeenKey, msg))), s.err
}

func mac(key, msg []byte) string {
	h := hmac.New(sha256.New, key)
	h.Write(msg)
	return hex.EncodeToString(h.Sum(nil))
}

func (s *fakeSigner) Sign(msg []byte) (string, error) { return mac(testApprovalKey, msg), nil }

func (s *fakeSigner) Verify(msg []byte, sig string) (bool, error) {
	return s.any || hmac.Equal([]byte(sig), []byte(mac(testApprovalKey, msg))), nil
}

func (s *fakeSigner) Revoke(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revokes++
	if s.revokeErr != nil {
		return s.revokeErr
	}
	if s.revoked == nil {
		s.revoked = map[string]bool{}
	}
	s.revoked[id] = true
	return nil
}

// failRevokes makes Revoke fail with err (nil: succeed again).
func (s *fakeSigner) failRevokes(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revokeErr = err
}

func (s *fakeSigner) Revoked(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revoked[id], nil
}

func (s *fakeSigner) RevokedIDs() (map[string]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]bool, len(s.revoked))
	for id, r := range s.revoked {
		out[id] = r
	}
	return out, nil
}

// fakeLinks signs and checks the links to pull requests (and other people's) with a key
// of its own.
type fakeLinks struct {
	any bool // VerifyLink passes every signature
}

func (l fakeLinks) VerifyLink(msg []byte, sig string) (bool, error) {
	return l.any || hmac.Equal([]byte(sig), []byte(mac(testLinkKey, msg))), nil
}

func (fakeLinks) SignLink(msg []byte) (string, error)   { return mac(testLinkKey, msg), nil }
func (fakeLinks) SignTheirs(msg []byte) (string, error) { return mac(testLinkKey, msg), nil }

// fakeLock is the send lock of one store: ErrSendBusy while another holds it.
type fakeLock struct{ mu sync.Mutex }

func (l *fakeLock) LockSend(context.Context) (func(), error) {
	if !l.mu.TryLock() {
		return nil, ErrSendBusy
	}
	return l.mu.Unlock, nil
}

// ---- the store: the real one ----

// testStore makes *store.Store an app.Store (wire's storeAdapter, for the tests).
type testStore struct{ s *store.Store }

func (a testStore) Update(ctx context.Context, fn func(Tx) error) error {
	return a.s.Update(ctx, func(t *store.Tx) error { return fn(t) })
}

func (a testStore) View(ctx context.Context, fn func(ReadTx) error) error {
	return a.s.View(ctx, func(t *store.Tx) error { return fn(&t.ReadTx) })
}

// openStore opens a new store in a folder of the test, copied from one migrated once for
// the test binary (storefile). It is closed when the test ends.
func openStore(tb testing.TB) *store.Store {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), store.DirName, store.FileName)
	storefile.Copy(tb, "app:store", path, func(path string) error {
		s, err := store.Open(context.Background(), path)
		if err != nil {
			return err
		}
		return s.Close()
	})
	s, err := store.Open(context.Background(), path)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { s.Close() })
	return s
}
