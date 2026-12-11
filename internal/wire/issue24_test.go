package wire

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// #24: a merge held because GitHub's branch moved after the approval. F refused it for the
// unfinished operation and M sent the user to F; both now say to discard the held merge
// with x first, and nothing is sent or discarded on its own.
func TestHeldMergeGuidesToDiscard(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	// A commit on GitHub's branch the local one does not have (a suggestion applied).
	other := filepath.Join(t.TempDir(), "other")
	gitRun(t, "", "clone", "-q", "-b", "feat/x", f.bare, other)
	if err := os.WriteFile(filepath.Join(other, "b.go"), []byte("suggested\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, other, "add", "b.go")
	gitRun(t, other, "commit", "-q", "-m", "Apply suggestions from code review")
	gitRun(t, other, "push", "-q", "origin", "feat/x")
	remote := gitRun(t, other, "rev-parse", "HEAD")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = remote })
	f.send(t)
	if s, _ := f.held(t); s != "held" {
		t.Fatalf("ops = %s, want the merge held", s)
	}
	const discard = "x で保留の merge を捨ててから F で取り込んでください"

	// M: GitHub's branch is ahead, and F is not the next key while the merge is held.
	if got := f.blockedBy(t); !strings.Contains(got, discard) {
		t.Errorf("M blocked by %q, want it to say %q", got, discard)
	}
	// F: refused for the held merge, in words that say how to move on.
	_, err := f.s.FastForward.PrepareFastForward(ctx, user, f.change)
	if !errors.Is(err, app.ErrUnfinished) || !strings.Contains(err.Error(), discard) {
		t.Errorf("F = %v, want ErrUnfinished saying %q", err, discard)
	}
	// S: the same.
	_, err = f.s.Publish.PrepareRespond(ctx, user, f.change, true)
	if !errors.Is(err, app.ErrGitHubAhead) || !strings.Contains(err.Error(), discard) {
		t.Errorf("S = %v, want ErrGitHubAhead saying %q", err, discard)
	}
	// Nothing was sent or put aside by asking.
	if s, _ := f.held(t); s != "held" {
		t.Errorf("ops = %s after the refusals, want the merge still held", s)
	}
	if n := len(f.pulls.Merges()); n != 0 {
		t.Errorf("%d merges sent", n)
	}

	// x (the user's) discards it: F no longer refuses for an unfinished operation.
	if err := f.s.Publish.Discard(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	(&ffWire{pubFixture: f}).answerHead(t, "OPEN", remote, []string{f.repo.OID("feat/x"), remote})
	if _, err := f.s.FastForward.PrepareFastForward(ctx, user, f.change); errors.Is(err, app.ErrUnfinished) {
		t.Errorf("F after x = %v", err)
	}
}
