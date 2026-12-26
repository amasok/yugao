package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
)

// A base in another case than its branch is not recorded, when a review starts or when its
// base is set: the layers are joined by the branches' names (#416).
func TestBaseInAnotherCaseIsNotRecorded(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	r.Branch("feat/top")
	r.Write("top.txt", "top\n")
	r.Commit("top")

	refused := func(what string, err error, name string) {
		t.Helper()
		if err == nil {
			t.Errorf("%s was taken", what)
		} else if got := i18n.Message(i18n.En, err); !strings.Contains(got, "but there is "+name+",") {
			t.Errorf("%s: %q does not name %s", what, got, name)
		}
	}
	_, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/top", Base: "MAIN", Title: "top"})
	refused("a start on MAIN", err, "main")
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/top", Base: "main", Title: "top"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Review.SetBase(ctx, agent, string(c.ID), "feat/X")
	refused("the base feat/X", err, "feat/x")
	// Its own branch in another case is not a way past the refusal of itself.
	_, err = s.Review.SetBase(ctx, agent, string(c.ID), "feat/TOP")
	refused("the base feat/TOP", err, "feat/top")
	if d, err := s.Query.Detail(ctx, user, string(c.ID)); err != nil || d.Base != "main" {
		t.Errorf("base = %q, %v", d.Base, err)
	}
	if c, err = s.Review.SetBase(ctx, agent, string(c.ID), "feat/x"); err != nil || c.BaseBranch != "feat/x" {
		t.Errorf("SetBase(feat/x) = %q, %v", c.BaseBranch, err)
	}

	// One recorded in another case (here the branch is renamed after) is still read where
	// the file system finds the branch by it, and is not rewritten.
	r.Git("branch", "-M", "feat/x", "feat/X")
	if _, err := r.TryGit("rev-parse", "-q", "--verify", "refs/heads/feat/x"); err != nil {
		return // the file system tells the cases apart: the branch is gone
	}
	r.Write("top.txt", "top 2\n")
	head := r.Commit("top 2")
	if _, err := s.Review.Refresh(ctx, agent, string(c.ID)); err != nil {
		t.Errorf("Refresh = %v", err)
	}
	if d, err := s.Query.Detail(ctx, user, string(c.ID)); err != nil || d.Base != "feat/x" || d.HeadOID != head {
		t.Errorf("after the refresh: base %q, head %s, %v", d.Base, d.HeadOID, err)
	}
}
