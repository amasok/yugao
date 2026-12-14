package wire

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// The base an approval to publish binds is checked against GitHub's base (ADR 0100). In a
// bare repository without remote-tracking refs it is the local branch: a commit made on it
// that GitHub has not refuses the screen, and nothing reaches the remote.
func TestBarePublishRefusesLocalBaseOffGitHub(t *testing.T) {
	t.Parallel()
	g := newBareGH(t)
	b := g.b
	b.Main.Write("base.go", "not on GitHub\n")
	extra := b.Main.Commit("local base commit")
	gitRun(t, b.Feature.Dir, "rebase", "-q", "main")
	b.Feature.Write("a.go", "feature\n")
	b.Feature.Commit("feature work")
	s := g.open(t, b.Feature.Dir)
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Title: "T", Body: "B"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish.Prepare(ctx, user, string(c.ID), false); !errors.Is(err, app.ErrBaseNotOnGitHub) {
		t.Fatalf("Prepare = %v, want ErrBaseNotOnGitHub", err)
	}
	if gitErr(g.remote, "cat-file", "-e", extra+"^{commit}") == nil {
		t.Error("the local base's commit reached the remote")
	}
}

// The same repository whose local base is GitHub's publishes as before, and so does one
// whose base GitHub moved on since (not fetched).
func TestBarePublishLocalBaseOnGitHub(t *testing.T) {
	t.Parallel()
	for _, ahead := range []bool{false, true} {
		t.Run(map[bool]string{false: "same", true: "GitHub ahead"}[ahead], func(t *testing.T) {
			t.Parallel()
			publishBareBase(t, ahead)
		})
	}
}

func publishBareBase(t *testing.T, ahead bool) {
	g := newBareGH(t)
	b := g.b
	if ahead {
		other := filepath.Join(t.TempDir(), "other")
		gitRun(t, "", "clone", "-q", "-b", "main", g.remote, other)
		if err := os.WriteFile(filepath.Join(other, "m.go"), []byte("merged\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(t, other, "add", "m.go")
		gitRun(t, other, "commit", "-q", "-m", "merged on GitHub")
		gitRun(t, other, "push", "-q", "origin", "main")
	}
	b.Feature.Write("a.go", "feature\n")
	head := b.Feature.Commit("feature work")
	s := g.open(t, b.Feature.Dir, WithPRLinks(fakeLinks{link: app.PRLink{Owner: "octo", Name: "hello", Number: 1}}))
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Title: "T", Body: "B"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Publish.Prepare(ctx, user, string(c.ID), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish.Approve(ctx, user, approveInput(p)); err != nil {
		t.Fatal(err)
	}
	res, err := s.Publish.Send(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 2 {
		t.Fatalf("send = %+v", res)
	}
	if got := gitRun(t, g.remote, "rev-parse", "refs/heads/feat/x"); got != head {
		t.Errorf("remote feat/x = %s, want %s", got, head)
	}
}
