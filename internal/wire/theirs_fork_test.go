package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The head of another person's pull request from a fork is shown as owner:branch, as
// GitHub shows it (#42 の 5). Here: a head repository from GitHub that is not of its form,
// through the Importer, the store and the MCP server as wire assembles them. The rules of
// the label (a fork, the same repository, a sync that fills, clears or follows it, a
// head_repo written outside yugao) are tested in internal/app (#137).

// heads is what the TUI's overview (Detail), the list (Changes) and the MCP server show
// of pr:2's head.
func (w *theirsFixture) heads(t *testing.T) []string {
	t.Helper()
	d, err := w.s.Query.Detail(ctx, agent, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	out := []string{string(d.Head)}
	list, err := w.s.Query.Changes(ctx, agent)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.PRNumber == 2 {
			out = append(out, string(c.Head))
		}
	}
	md, err := w.openMCP(t).Query.Detail(ctx, mcp, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	return append(out, string(md.Head))
}

func wantHeads(t *testing.T, got []string, want string) {
	t.Helper()
	if len(got) != 3 {
		t.Fatalf("heads = %q", got)
	}
	for _, h := range got {
		if h != want {
			t.Errorf("head = %q, want %q (all: %q)", h, want, got)
		}
	}
}

// A head repository not of GitHub's form (control characters, no owner, a fork gone) is
// not shown: the branch is. Through the fake GitHub and ghsync: a name with a control
// character (which ghsync's reads take through termsafe) and one of another form. The
// other forms are tried in app (TestTheirsHeadRepoNotOfTheFormIsNotShown there, with these).
func TestTheirsHeadRepoNotOfTheFormIsNotShown(t *testing.T) {
	t.Parallel()
	for _, repo := range []string{"ev\x1b[31mil/hello", "a/b/c"} {
		t.Run(repo, func(t *testing.T) {
			w := newTheirs(t)
			w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.HeadRepo = repo })
			c := w.start(t)
			if c.HeadRepo != "" {
				t.Errorf("head repo = %q", c.HeadRepo)
			}
			wantHeads(t, w.heads(t), "fix")
		})
	}
}
