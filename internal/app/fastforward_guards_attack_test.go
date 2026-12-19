package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Issue #162: the fast-forward's checks that git (gitrepo) or the store also guard, so that
// wire's tests, with the real git, cannot tell them apart. Here the git is a fake that
// lets everything through, so each check alone refuses.

type ffFakeGit struct {
	local     string
	has       bool
	ancestor  bool
	ancErr    error
	hasCalls  int
	ancCalls  int
	ffCalls   int
	lastReqID string
}

func (g *ffFakeGit) BranchOID(context.Context, string) (string, error) { return g.local, nil }
func (g *ffFakeGit) HasCommit(context.Context, string) (bool, error) {
	g.hasCalls++
	return g.has, nil
}
func (g *ffFakeGit) IsAncestor(context.Context, string, string) (bool, error) {
	g.ancCalls++
	return g.ancestor, g.ancErr
}
func (g *ffFakeGit) PushURL(context.Context, string, string, string) (string, error) {
	return "", errors.New("none")
}
func (g *ffFakeGit) BranchWorktree(context.Context, string) (outbox.FFWorktree, error) {
	return outbox.FFWorktree{}, nil
}
func (g *ffFakeGit) FastForwardRuns(context.Context, outbox.FFWorktree) ([]outbox.PushRun, error) {
	return nil, nil
}
func (g *ffFakeGit) WorktreeState(context.Context, outbox.FFWorktree, []outbox.PushRun) error {
	return nil
}
func (g *ffFakeGit) FastForward(_ context.Context, req outbox.FFRequest) error {
	g.ffCalls++
	g.lastReqID = req.ChangeID
	return nil
}
func (g *ffFakeGit) CleanFastForward(context.Context) error { return nil }

type ffFakeRemote struct{ head outbox.FFHead }

func (r ffFakeRemote) PRHead(context.Context, string, string, int) (outbox.FFHead, error) {
	return r.head, nil
}

type ffFakeLinks struct{}

func (ffFakeLinks) LinkedPR(context.Context, review.ChangeID) (PRLink, error) {
	return PRLink{Owner: "octo", Name: "hello", Number: 1}, nil
}

type ffFix struct {
	*sendFix
	git *ffFakeGit
	ff  *FastForward
}

// newFFFix is a published change feat/x, and the fast-forward on a git that accepts any
// object id, for a pull request whose head is remote.
func newFFFix(t *testing.T, remote string) *ffFix {
	t.Helper()
	s := newSendFix(t)
	s.published(t)
	local := strings.Repeat("a", 40)
	g := &ffFakeGit{local: local, has: true}
	head := outbox.FFHead{Open: true, HeadBranch: "feat/x", HeadOID: remote, Total: 2,
		Commits: []outbox.FFCommit{{OID: local, Headline: "mine", Author: "me"}, {OID: remote, Headline: "suggestion", Author: "octocat"}}}
	ff := NewFastForward(testStore{s.st}, s.hgit, g, s.clock, ffFakeRemote{head}, ffFakeLinks{}, s.lock, "")
	return &ffFix{sendFix: s, git: g, ff: ff}
}

// A head that is not a whole lower-case object id is refused by the check in
// PrepareFastForward itself, before git is asked anything (the real git's check is
// another guard, which is why this is app's test).
func TestAttackFFPrepareRefusesHeadThatIsNoOID(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", "abc123", strings.Repeat("A", 40), strings.Repeat("a", 39), "--upload-pack=x", strings.Repeat("b", 41)} {
		f := newFFFix(t, bad)
		pv, err := f.ff.PrepareFastForward(context.Background(), pubUser, f.change)
		if err == nil {
			t.Errorf("head %q opened a screen: %+v", bad, pv.Request)
		}
		if f.git.hasCalls != 0 || f.git.ancCalls != 0 {
			t.Errorf("head %q: git was asked (%d, %d)", bad, f.git.hasCalls, f.git.ancCalls)
		}
	}
}

// What PrepareFastForward makes of the answers of HasCommit and IsAncestor.
func TestAttackFFPrepareAncestorJudgement(t *testing.T) {
	t.Parallel()
	remote := strings.Repeat("c", 40)
	for _, tc := range []struct {
		name      string
		has, anc  bool
		ancErr    error
		wantNoth  bool
		wantErr   bool
		wantCalls int // IsAncestor calls
	}{
		{"known and behind the local branch: nothing to take in", true, true, nil, true, true, 1},
		{"known but not behind it (on another branch): the screen opens", true, false, nil, false, false, 1},
		{"unknown: the screen opens, ancestry not asked", false, true, nil, false, false, 0},
		{"git fails: the error comes out", true, false, errors.New("boom"), false, true, 1},
	} {
		f := newFFFix(t, remote)
		f.git.has, f.git.ancestor, f.git.ancErr = tc.has, tc.anc, tc.ancErr
		_, err := f.ff.PrepareFastForward(context.Background(), pubUser, f.change)
		if errors.Is(err, ErrNothingToFastForward) != tc.wantNoth || (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if f.git.ancCalls != tc.wantCalls {
			t.Errorf("%s: IsAncestor called %d times, want %d", tc.name, f.git.ancCalls, tc.wantCalls)
		}
	}
}

// The request's change id must be the screen's own: a request of another change, on a
// screen of a real published change, is not run, and git is not touched.
func TestAttackFFRunRequestChangeIDMustBeTheScreens(t *testing.T) {
	t.Parallel()
	f := newFFFix(t, strings.Repeat("c", 40))
	f.git.ancestor = false
	pv, err := f.ff.PrepareFastForward(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if pv.Request.ChangeID != f.change || pv.ChangeID != f.change {
		t.Fatalf("screen ids %q %q, change %q", pv.ChangeID, pv.Request.ChangeID, f.change)
	}
	bad := pv
	bad.Request.ChangeID = "ch_other"
	if res, err := f.ff.RunFastForward(context.Background(), pubUser, bad); err == nil || res.Done {
		t.Errorf("a request of another change ran: %+v, %v", res, err)
	}
	if f.git.ffCalls != 0 {
		t.Error("git was asked to fast-forward")
	}
	if res, err := f.ff.RunFastForward(context.Background(), pubUser, pv); err != nil || !res.Done || f.git.ffCalls != 1 {
		t.Errorf("the screen as it was: %+v, %v, calls %d", res, err, f.git.ffCalls)
	}
}

// The run reads the change again: one that is no longer published (closed, or open again)
// since the screen is not fast-forwarded.
func TestAttackFFRunReadsTheChangeAgain(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"closed", "open"} {
		f := newFFFix(t, strings.Repeat("c", 40))
		pv, err := f.ff.PrepareFastForward(context.Background(), pubUser, f.change)
		if err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE changes SET state = '`+state+`'`)
		if res, err := f.ff.RunFastForward(context.Background(), pubUser, pv); err == nil || res.Done {
			t.Errorf("%s: ran: %+v, %v", state, res, err)
		}
		if f.git.ffCalls != 0 {
			t.Errorf("%s: git was asked to fast-forward", state)
		}
	}
}
