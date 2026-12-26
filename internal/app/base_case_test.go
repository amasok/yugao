package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The spelling of a base (Git.CheckBase) is asked of one somebody names, not of one that is
// recorded already or that GitHub names (#416).

var errCase = errors.New("another case")

func TestBaseSpellingOfANamedBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	f.branchOn("feat/z", "feat/y")
	z := f.start(t, "feat/z", "feat/y")
	f.branchOn("feat/w", "feat/z")
	f.git.baseErr = map[string]error{"feat/x": errCase, "feat/y": errCase}

	var ie *InputError
	if _, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: "feat/w", Base: "feat/x", Title: "w"}); !errors.Is(err, errCase) || !errors.As(err, &ie) {
		t.Errorf("StartReview = %v", err)
	}
	if _, err := f.review.SetBase(ctx, pubUser, string(z.ID), "feat/x"); !errors.Is(err, errCase) || !errors.As(err, &ie) {
		t.Errorf("SetBase = %v", err)
	}
	// The recorded one is read as before, and stays as it is.
	head := f.git.commit("feat/z", "z 2")
	f.refreshOf(t, z.ID)
	if got := f.change(t, z.ID); got.BaseBranch != "feat/y" || got.HeadOID != head {
		t.Errorf("refreshed: base %s, head %s, want %s", got.BaseBranch, got.HeadOID, head)
	}
	if _, err := f.review.SetBase(ctx, pubUser, string(z.ID), "feat/y"); err != nil {
		t.Errorf("SetBase to the one it has = %v", err)
	}
}

// CheckStart asks it only when told to: GitHub's base is not asked of.
func TestBaseSpellingAtCheckStart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	f.branchOn("feat/z", "feat/y")
	f.git.baseErr = map[string]error{"feat/y": errCase}
	if err := CheckStart(ctx, f.git, "feat/z", "feat/y", true); !errors.Is(err, errCase) {
		t.Errorf("with the spelling: %v", err)
	}
	if err := CheckStart(ctx, f.git, "feat/z", "feat/y", false); err != nil {
		t.Errorf("without: %v", err)
	}
}

func TestBaseSpellingOfGitHubsBase(t *testing.T) {
	t.Parallel()
	t.Run("start", func(t *testing.T) {
		t.Parallel()
		f := newSyncFix(t)
		f.branchY()
		f.offer(mine(2, "feat/y", "main", "y"))
		f.git.baseErr = map[string]error{"main": errCase}
		if c, err := f.startMine(2, "feat/y", "main", "octo/hello"); err != nil || c.BaseBranch != "main" {
			t.Errorf("StartMine = %q, %v", c.BaseBranch, err)
		}
	})
	t.Run("propose", func(t *testing.T) {
		t.Parallel()
		f := readyForMCP(t)
		f.reg.set("octo/hello")
		f.git.setBranch("mine", f.git.oid("main"))
		f.git.commit("mine", "mine")
		f.reads.setEdit(func(r *review.PRRead) {
			r.Theirs.ViewerDidAuthor = true
			r.Theirs.HeadRepo = "octo/hello"
			r.Theirs.HeadRef = "mine"
		})
		f.git.baseErr = map[string]error{"main": errCase}
		if c, _, err := f.mcp(fakeLinks{}).StartTheirs(context.Background(), syncMCP, "", 2, nil); err != nil || c.BaseBranch != "main" {
			t.Errorf("StartTheirs = %q, %v", c.BaseBranch, err)
		}
	})
}
