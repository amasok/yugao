package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// A branch may be named with a leading '+', which git push reads as a forced refspec of
// the branch named after it ("+main" forces main, past the lease taken for "+main"). No
// refspec of the push command may be read that way.
func TestAttackRestackPushNeverForcesByName(t *testing.T) {
	t.Parallel()
	const odd = "+main"
	f := &stackFix{refFix: newRefStart(t)}
	f.git.setBranch(odd, f.git.oid("feat/x"))
	f.git.commit(odd, "y 1")
	f.y = f.start(t, odd, "feat/x")
	f.lowerAdded(t)
	f.pullOf(t, f.y.ID, 12, review.PROpen, strings.Repeat("7", 40))
	r := f.restack(t, f.y.ID)
	if r.Push == "" {
		return // (no push offered for such a name is fine too)
	}
	words, ok := shWords(r.Push)
	if !ok {
		t.Fatalf("push is not all quoted: %q", r.Push)
	}
	for _, w := range words[2:] {
		if strings.HasPrefix(w, "+") {
			t.Errorf("push has a forced refspec %q: %s", w, r.Push)
		}
	}
}

// noDiffGit is the fixture's git with every diff failing.
type noDiffGit struct{ *refGit }

func (noDiffGit) Diff(context.Context, string, string) ([]anchor.File, error) {
	return nil, errors.New("git failed")
}

// git's answers that fail leave the screen with its commands, without what git could not
// tell.
func TestAttackRestackGitCannotDiff(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	f.lowerAdded(t)
	_, f.query = New(testStore{f.st}, noDiffGit{f.git}, f.clock, fakeLinks{})
	r := f.restack(t, f.y.ID)
	if len(r.Commands) == 0 || len(r.Commits) != 1 || len(r.Conflicts) != 0 {
		t.Errorf("commands %q, commits %d, conflicts %+v", r.Commands, len(r.Commits), r.Conflicts)
	}
}

// Exactly the most commits are all listed with none left out, and the files that may
// conflict are cut at their limit.
func TestAttackRestackLimits(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	x := f.git.oid("feat/x")
	f.refreshOf(t, f.y.ID)
	var last string
	for range readmodel.MaxRestackCommits {
		last = f.git.commit("feat/x", "more")
	}
	f.refreshOf(t, f.c.ID)
	var files []anchor.File
	for i := range readmodel.MaxRestackConflicts + 5 {
		files = append(files, changedLine(fmt.Sprintf("f%02d.go", i)))
	}
	f.git.setDiff(x, last, files...)
	f.git.setDiff(x, f.git.oid("feat/y"), files...)
	r := f.restack(t, f.y.ID)
	if len(r.Commits) != readmodel.MaxRestackCommits || r.MoreCommits != 0 {
		t.Errorf("%d commits (+%d)", len(r.Commits), r.MoreCommits)
	}
	if len(r.Conflicts) != readmodel.MaxRestackConflicts {
		t.Errorf("%d conflicts", len(r.Conflicts))
	}
}

// A merged pull request from the base whose branch is gone (or cannot be told) does not
// stop the merge, and an open one is refused whatever is merged beside it.
func TestAttackMergeGuardMixed(t *testing.T) {
	t.Parallel()
	a := strings.Repeat("a", 40)
	f := stackedMergeable(t)
	f.headPullsOf("main", review.HeadPulls{Pulls: []review.HeadPull{{Number: 7, Merged: true, HeadOID: a}}})
	f.prepareMerge(t)
	f.headPullsOf("main", review.HeadPulls{Pulls: []review.HeadPull{{Number: 7, Merged: true}}})
	f.prepareMerge(t)
	f.headPullsOf("main", review.HeadPulls{Pulls: []review.HeadPull{{Number: 8, Merged: true, HeadOID: a}, {Number: 7}}, BranchOID: a})
	_, err := f.publish.PrepareMerge(context.Background(), pubUser, f.change)
	if !errors.Is(err, ErrMergeLowerOpen) {
		t.Errorf("err = %v", err)
	}
}
