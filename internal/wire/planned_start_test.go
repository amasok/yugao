package wire

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The start of a planned branch from the cross-repo view (openspec/changes/cross-planned
// design.md 4.2, 8 章の 4): the worktree and git checked again before any store is
// opened, the store made only when the user was shown there was none.

// plannedCross is newPlanned's folder with its cross-repo services, and a commit on
// repo's add-cache and on web's feat/search (so that their reviews may start).
func plannedCross(t *testing.T) (*plannedFixture, *CrossServices) {
	t.Helper()
	f := newPlanned(t, ".worktrees")
	for _, wt := range []string{filepath.Join(f.repo.Dir, ".worktrees", "add-cache"), filepath.Join(f.folder, "web", ".worktrees", "search")} {
		g := gitfixture.At(t, wt)
		g.Write("new.txt", "new\n")
		g.Commit("add new")
	}
	cs, err := OpenCross(ctx, f.folder, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	return f, cs
}

// y on a planned branch of a repository with a store: user:tui's change of it, the
// worktree's files left as they were, and the branch no longer planned.
func TestOpenPlannedStarts(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	wt := filepath.Join(f.repo.Dir, ".worktrees", "add-cache")
	before := fileSums(t, wt)
	s, err := cs.OpenPlanned(ctx, f.repo.Dir, ".worktrees/add-cache", "add-cache", false)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Review.StartReview(ctx, actor.UserTUI, app.StartInput{Head: "add-cache", Title: "add-cache"})
	s.Close()
	if err != nil {
		t.Fatal(err)
	}
	if c.HeadBranch != "add-cache" || c.CreatedBy != actor.UserTUI || c.Role != review.RoleMine {
		t.Errorf("change = %+v", c)
	}
	if fileSums(t, wt) != before {
		t.Error("the worktree changed")
	}
	st := f.read(t, f.folder, app.StatusAsk{Planned: true}, WithStatusPlanned())
	if got := plannedRows(st.Planned); strings.Contains(got, "add-cache") {
		t.Errorf("still planned: %s", got)
	}
}

// The worktree's HEAD rewritten after the confirmation: refused, nothing opened.
func TestOpenPlannedBranchChanged(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	gitfixture.At(t, filepath.Join(f.repo.Dir, ".worktrees", "add-cache")).Git("checkout", "-q", "-b", "other")
	_, err := cs.OpenPlanned(ctx, f.repo.Dir, ".worktrees/add-cache", "add-cache", false)
	if !errors.Is(err, app.ErrBranchChanged) {
		t.Fatalf("err = %v", err)
	}
	if msg := cs.PlannedError(f.repo.Dir, err); !strings.Contains(msg, "ブランチが変わりました") {
		t.Errorf("message = %q", msg)
	}
	// A worktree no longer there, or another one's folder, is refused the same.
	for _, dir := range []string{".worktrees/none", ".worktrees/x"} {
		if _, err := cs.OpenPlanned(ctx, f.repo.Dir, dir, "add-cache", false); !errors.Is(err, app.ErrBranchChanged) {
			t.Errorf("%s: err = %v", dir, err)
		}
	}
}

// A branch without commits of its own: refused by git before the store is made.
func TestOpenPlannedNoCommitsMakesNothing(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	cs, err := OpenCross(ctx, f.folder, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	web := filepath.Join(f.folder, "web")
	_, err = cs.OpenPlanned(ctx, web, ".worktrees/search", "feat/search", true)
	if !errors.Is(err, review.ErrNoCommits) {
		t.Fatalf("err = %v", err)
	}
	if msg := cs.PlannedError(web, err); !strings.Contains(msg, "hello で始められません") {
		t.Errorf("message = %q", msg)
	}
	if _, err := os.Lstat(filepath.Join(f.folder, "web", ".git", "yugao")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("web/.git/yugao was made: %v", err)
	}
}

// A repository without a store: made when the user was shown so, then refused (not
// opened) once there.
func TestOpenPlannedCreatesOnlyNew(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	web := filepath.Join(f.folder, "web")
	s, err := cs.OpenPlanned(ctx, web, ".worktrees/search", "feat/search", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.StartReview(ctx, actor.UserTUI, app.StartInput{Head: "feat/search", Title: "feat/search"}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := os.Lstat(filepath.Join(f.folder, "web", ".git", "yugao", "yugao.db")); err != nil {
		t.Fatal(err)
	}
	gitfixture.At(t, filepath.Join(f.folder, "web", ".worktrees", "search")).Git("checkout", "-q", "-b", "feat/more")
	g := gitfixture.At(t, filepath.Join(f.folder, "web", ".worktrees", "search"))
	g.Write("more.txt", "more\n")
	g.Commit("more")
	_, err = cs.OpenPlanned(ctx, web, ".worktrees/search", "feat/more", true)
	if !errors.Is(err, store.ErrNotNew) {
		t.Fatalf("err = %v", err)
	}
	if msg := cs.PlannedError(web, err); msg != "hello にデータができました。読み直します" {
		t.Errorf("message = %q", msg)
	}
	// Without create, the store there is opened.
	s, err = cs.OpenPlanned(ctx, web, ".worktrees/search", "feat/more", false)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}

// An old store put in place after the confirmation showed none: neither opened nor
// migrated.
func TestOpenPlannedOldStorePutAfter(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	old := oldStore(t)
	dst := filepath.Join(f.folder, "web", ".git", "yugao")
	if err := os.Mkdir(dst, 0o700); err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(filepath.Dir(old.db))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if !e.Type().IsRegular() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(filepath.Dir(old.db), e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	web := filepath.Join(f.folder, "web")
	_, err = cs.OpenPlanned(ctx, web, ".worktrees/search", "feat/search", true)
	if !errors.Is(err, store.ErrNotNew) {
		t.Fatalf("err = %v", err)
	}
	if v := userVersion(t, filepath.Join(dst, "yugao.db")); v != StoreVersion()-1 {
		t.Errorf("user_version = %d", v)
	}
	// Without create (the store was read as older): refused, not migrated.
	_, err = cs.OpenPlanned(ctx, web, ".worktrees/search", "feat/search", false)
	if msg := cs.PlannedError(web, err); !strings.Contains(msg, "先に enter で移してください") {
		t.Errorf("err = %v, message = %q", err, msg)
	}
	if v := userVersion(t, filepath.Join(dst, "yugao.db")); v != StoreVersion()-1 {
		t.Errorf("user_version = %d", v)
	}
}

func userVersion(t *testing.T, db string) int {
	t.Helper()
	d, err := sql.Open("sqlite", "file:"+db+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var v int
	if err := d.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(fmt.Errorf("%s: %w", db, err))
	}
	return v
}
