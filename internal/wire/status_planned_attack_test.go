package wire

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The status's planned branches beyond status_planned_test.go (openspec/changes/
// cross-planned design.md 3・5・7・8 章).

// A worktree whose gitfile names a record of a repository outside the registration: no
// row, and that repository's .git is not touched (no store made or opened there).
func TestStatusPlannedAttackUnregisteredRecord(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	outside := gitfixture.New(t)
	outside.Git("worktree", "add", "-q", "-b", "o", filepath.Join(outside.Dir, "ow"))
	outsideGit := filepath.Join(outside.Dir, ".git")
	before := fileSums(t, outsideGit)
	gitfile := filepath.Join(f.repo.Dir, ".worktrees", "add-cache", ".git")
	if err := os.WriteFile(gitfile, []byte("gitdir: "+filepath.Join(outsideGit, "worktrees", "ow")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := f.read(t, f.folder, app.StatusAsk{Planned: true}, WithStatusPlanned())
	want := `ok [{"repo":"hello","branch":"feat/search","worktree":".worktrees/search"}]`
	if got := plannedRows(st.Planned); got != want {
		t.Errorf("planned = %s", got)
	}
	if fileSums(t, outsideGit) != before {
		t.Error("the other repository's .git changed")
	}
	if _, err := os.Lstat(filepath.Join(outsideGit, "yugao")); err == nil {
		t.Error("a yugao folder in the other repository")
	}
	for _, r := range st.Planned.Rows {
		if strings.Contains(string(r.Worktree), outside.Dir) || filepath.IsAbs(string(r.Worktree)) {
			t.Errorf("an absolute path in a row: %+v", r)
		}
	}
}

// A place that is a link: no row, no error; what it points to is not read.
func TestStatusPlannedAttackPlaceALink(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	wts := filepath.Join(f.repo.Dir, ".worktrees")
	moved := filepath.Join(t.TempDir(), "wts")
	if err := os.Rename(wts, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, wts); err != nil {
		t.Fatal(err)
	}
	st := f.read(t, f.repo.Dir, app.StatusAsk{Planned: true}, WithStatusPlanned())
	if got := plannedRows(st.Planned); got != "ok []" {
		t.Errorf("planned = %s", got)
	}
}

// A branch that one repository has a change of is not one of another repository's: the
// stores are the repositories' own.
func TestStatusPlannedAttackSameBranchInAnotherRepository(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	web := gitfixture.At(t, filepath.Join(f.folder, "web"))
	web.Git("worktree", "add", "-q", "-b", "feat/x", filepath.Join(".worktrees", "x"))
	st := f.read(t, f.folder, app.StatusAsk{Planned: true}, WithStatusPlanned())
	want := `ok [{"repo":"hello","branch":"add-cache","worktree":".worktrees/add-cache"},` +
		`{"repo":"hello","branch":"feat/search","worktree":".worktrees/search"},{"repo":"hello","branch":"feat/x","worktree":".worktrees/x"}]`
	if got := plannedRows(st.Planned); got != want {
		t.Errorf("planned = %s", got)
	}
}

// The same line from the folder, from the repository, from a worktree of it and from the
// MCP server, when no worktree of the repository is a plan: ok with nothing, the same.
func TestStatusPlannedAttackAllEntrancesWithNothing(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	f.repo.Git("worktree", "remove", "--force", filepath.Join(".worktrees", "add-cache"))
	want := "ok []"
	for _, dir := range []string{f.repo.Dir, filepath.Join(f.repo.Dir, ".worktrees", "x")} {
		if got := plannedRows(f.read(t, dir, app.StatusAsk{Planned: true}, WithStatusPlanned()).Planned); got != want {
			t.Errorf("%s: %s", dir, got)
		}
	}
	mcp, err := f.openMCP(t).Status.ReadWith(ctx, app.StatusAsk{Planned: true})
	if err != nil || plannedRows(mcp.Planned) != want {
		t.Errorf("mcp = %s, %v", plannedRows(mcp.Planned), err)
	}
}

// With no place: the MCP server, the repository and the folder all say unavailable with
// the same reason; and asking again after the place is set reads again (not remembered).
func TestStatusPlannedAttackPlaceSetLater(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, "")
	mcp := f.openMCP(t)
	st, err := mcp.Status.ReadWith(ctx, app.StatusAsk{Planned: true})
	if err != nil || st.Planned.State != readmodel.PlannedUnavailable {
		t.Fatalf("mcp = %+v, %v", st.Planned, err)
	}
	if err := registration(t, f.folder).SetWorktrees(".worktrees"); err != nil {
		t.Fatal(err)
	}
	st, err = mcp.Status.ReadWith(ctx, app.StatusAsk{Planned: true})
	if err != nil || plannedRows(st.Planned) != `ok [{"repo":"repo","branch":"add-cache","worktree":".worktrees/add-cache"}]` {
		t.Errorf("mcp after = %s, %v", plannedRows(st.Planned), err)
	}
}

// A place with a repository that is not registered under it: only registered ones are
// looked at.
func TestStatusPlannedAttackUnregisteredSibling(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	sib := filepath.Join(f.folder, "sibling")
	mkRepo(t, sib)
	gitfixture.At(t, sib).Git("worktree", "add", "-q", "-b", "sib-b", filepath.Join(".worktrees", "s"))
	st := f.read(t, f.folder, app.StatusAsk{Planned: true}, WithStatusPlanned())
	for _, r := range st.Planned.Rows {
		if r.Repo == "sibling" {
			t.Errorf("an unregistered repository's row: %+v", r)
		}
	}
	if _, err := os.Lstat(filepath.Join(sib, ".git", "yugao")); err == nil {
		t.Error("the unregistered repository's store was made")
	}
}

// Many readings at once: the same rows each time, and the repositories unchanged.
func TestStatusPlannedAttackConcurrent(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	before := fileSums(t, filepath.Join(f.repo.Dir, ".git"))
	var wg sync.WaitGroup
	want := plannedRows(f.read(t, f.folder, app.StatusAsk{Planned: true}, WithStatusPlanned()).Planned)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := OpenStatus(ctx, f.folder, WithEnv(tenv(t)), WithStatusPlanned())
			if err != nil {
				t.Error(err)
				return
			}
			st, err := s.ReadWith(ctx, app.StatusAsk{Planned: true})
			if err != nil || plannedRows(st.Planned) != want {
				t.Errorf("planned = %s, %v", plannedRows(st.Planned), err)
			}
		}()
	}
	wg.Wait()
	if fileSums(t, filepath.Join(f.repo.Dir, ".git")) != before {
		t.Error(".git changed")
	}
}

// folders.toml with a place of the wrong shape written by hand: unavailable or nothing,
// no worktree looked for outside the repository.
func TestStatusPlannedAttackPlaceEscapes(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	for _, bad := range []string{"..", "../repo/.worktrees", "/", ".git", ".git/worktrees"} {
		if err := registration(t, f.folder).SetWorktrees(bad); err == nil {
			t.Errorf("%q was set", bad)
		}
	}
	st := f.read(t, f.folder, app.StatusAsk{Planned: true}, WithStatusPlanned())
	if st.Planned.State != readmodel.PlannedOK || len(st.Planned.Rows) != 2 {
		t.Errorf("planned = %+v", st.Planned)
	}
}
