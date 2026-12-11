package wire

import (
	"database/sql"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The head of another person's pull request from a fork is shown as owner:branch, as
// GitHub shows it (#42 の 5); a pull request from the repository's own branch shows the
// branch. The head branch itself (signed in the link, compared with GitHub) is unchanged.

// heads is what the TUI's overview (Detail), the list (Changes) and the MCP server show
// of pr:2's head.
func (w *theirsFixture) heads(t *testing.T) []string {
	t.Helper()
	d, err := w.s.Query.Detail(ctx, agent, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	out := []string{d.Head}
	list, err := w.s.Query.Changes(ctx, agent)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.PRNumber == 2 {
			out = append(out, c.Head)
		}
	}
	md, err := w.openMCP(t).Query.Detail(ctx, mcp, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	return append(out, md.Head)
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

func TestTheirsFromAForkShowsOwnerColonBranch(t *testing.T) {
	t.Parallel()
	w := newTheirs(t) // headRepository octocat/hello
	c := w.start(t)
	if c.HeadBranch != "fix" || c.HeadRepo != "octocat/hello" {
		t.Fatalf("change head %q repo %q", c.HeadBranch, c.HeadRepo)
	}
	wantHeads(t, w.heads(t), "octocat:fix")
	// A sync keeps the branch the link signs: still syncable, still shown the same.
	if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	wantHeads(t, w.heads(t), "octocat:fix")
}

func TestTheirsFromTheSameRepositoryShowsTheBranch(t *testing.T) {
	t.Parallel()
	for _, repo := range []string{"octo/hello", "OCTO/Hello"} {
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

// A head repository not of GitHub's form (control characters, no owner, a fork gone) is
// not shown: the branch is.
func TestTheirsHeadRepoNotOfTheFormIsNotShown(t *testing.T) {
	t.Parallel()
	for _, repo := range []string{"ev\x1b[31mil/hello", "evil", "/hello", "a/b/c", "-x/hello", "x/.."} {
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

// A change taken in before the column (an empty head_repo) takes the fork at its next sync; a
// fork gone later (no headRepository) leaves what was kept.
func TestTheirsSyncFillsTheHeadRepo(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	db, err := sql.Open("sqlite", "file:"+w.s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE changes SET head_repo = '' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	wantHeads(t, w.heads(t), "fix")
	if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	wantHeads(t, w.heads(t), "octocat:fix")

	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.HeadRepo = "-" }) // not of the form
	if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	wantHeads(t, w.heads(t), "octocat:fix")
}

// A head_repo written outside yugao on a pull request from the repository's own branch
// is put right by the next sync.
func TestTheirsSyncClearsAHeadRepoOfTheSameRepository(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.HeadRepo = "octo/hello" })
	c := w.start(t)
	db, err := sql.Open("sqlite", "file:"+w.s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE changes SET head_repo = 'evil/hello' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	wantHeads(t, w.heads(t), "evil:fix")
	if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	wantHeads(t, w.heads(t), "fix")
}
