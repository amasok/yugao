package wire

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the fork's head label (#42 の 5): a head_repo written outside yugao, a sync
// that changes it, and a change of mine.

func (w *theirsFixture) rawExec(t *testing.T, q string, args ...any) error {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+w.s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(q, args...)
	return err
}

// The store's driver strips control, bidi and zero-width characters on read, so a head_repo
// that is "owner/name" once stripped shows the clean owner only.
func TestAttackTamperedHeadRepoStrippedShowsCleanOwner(t *testing.T) {
	t.Parallel()
	for _, repo := range []string{"evil/hel\x07lo", "‮evil/hello", "evil​/hello"} {
		w := newTheirs(t)
		c := w.start(t)
		if err := w.rawExec(t, `UPDATE changes SET head_repo = ? WHERE id = ?`, repo, c.ID); err != nil {
			t.Fatal(err)
		}
		for _, h := range w.heads(t) {
			if strings.ContainsAny(h, "\x1b\x07‮​[") || !strings.HasSuffix(h, ":fix") {
				t.Errorf("%q shows %q", repo, h)
			}
		}
	}
}

// A head_repo written outside yugao that is not "owner/name" never reaches the screens or
// the JSON (the MCP server's and approval show's).
func TestAttackTamperedHeadRepoIsNotShown(t *testing.T) {
	t.Parallel()
	for _, repo := range []string{
		"a/b/c", "evil", "/hello", "evil/", "evil/hel lo",
		"evil/hello\n", "eé/hello",
		strings.Repeat("a", 100) + "/hello", "evil/" + strings.Repeat("n", 101), "evil/..", "evil:x/hello",
	} {
		t.Run(repo, func(t *testing.T) {
			w := newTheirs(t)
			c := w.start(t)
			if err := w.rawExec(t, `UPDATE changes SET head_repo = ? WHERE id = ?`, repo, c.ID); err != nil {
				t.Skipf("the store refuses it: %v", err) // length > 200 etc.
			}
			wantHeads(t, w.heads(t), "fix")
			raw, err := json.Marshal(w.s.mustDetail(t))
			if err != nil {
				t.Fatal(err)
			}
			if strings.ContainsAny(string(raw), "\x1b\x07‮​") || strings.Contains(string(raw), "evil") {
				t.Errorf("detail JSON shows the head repo: %s", raw)
			}
		})
	}
}

func (s *Services) mustDetail(t *testing.T) any {
	t.Helper()
	d, err := s.Query.Detail(ctx, agent, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The store refuses a head_repo over 200 characters, however it is written.
func TestAttackHeadRepoOver200IsRefused(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	long := "evil/" + strings.Repeat("n", 196)
	if err := w.rawExec(t, `UPDATE changes SET head_repo = ? WHERE id = ?`, long, c.ID); err == nil {
		t.Error("201 characters were written")
	}
	if err := w.rawExec(t, `UPDATE changes SET head_repo = ? WHERE id = ?`, strings.Repeat("x", 200), c.ID); err != nil {
		t.Errorf("200 characters refused: %v", err)
	}
	wantHeads(t, w.heads(t), "fix")
}

// A change of mine (role mine) shows its branch, whatever head_repo was written to it:
// "owner:branch" is for another person's pull request.
func TestAttackMineWithHeadRepoShowsTheBranch(t *testing.T) {
	t.Parallel()
	f := published(t)
	db, err := sql.Open("sqlite", "file:"+f.s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE changes SET head_repo = 'evil/hello' WHERE id = ?`, f.change); err != nil {
		t.Fatal(err)
	}
	d, err := f.s.Query.Detail(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if d.Head != "feat/x" {
		t.Errorf("my change's head = %q, want feat/x", d.Head)
	}
	list, err := f.s.Query.Changes(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Head != "feat/x" {
			t.Errorf("listed head = %q, want feat/x", c.Head)
		}
	}
}

// The fork's owner renamed: the sync still verifies the signed link, and the label follows.
// The same fork in other letters is the same value written again, not an error.
func TestAttackSyncFollowsAForkRenameAndKeepsTheLink(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	for _, repo := range []string{"newowner/hello", "NewOwner/Hello", "octocat/other-name"} {
		w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.HeadRepo = repo })
		if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
			t.Fatalf("sync with %s: %v", repo, err)
		}
		owner, _, _ := strings.Cut(repo, "/")
		wantHeads(t, w.heads(t), owner+":fix")
	}
	// The fork's name becomes garbage: what was kept stays, and the sync still passes. (An
	// empty HeadRepo is the base repository in the fake, not a fork that is gone.)
	for _, repo := range []string{"a/b/c", "x/y/z", "-"} {
		w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.HeadRepo = repo })
		if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
			t.Fatalf("sync with %q: %v", repo, err)
		}
		wantHeads(t, w.heads(t), "octocat:fix")
	}
}

// The head repository's owner in other letters than the base's is the same repository.
func TestAttackSameRepositoryInOtherLettersAtSync(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.HeadRepo = "OCTO/HELLO" })
	if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	// A head that is the base repository itself is not a fork: the sync clears what was
	// kept, and the branch alone is shown.
	wantHeads(t, w.heads(t), "fix")
}
