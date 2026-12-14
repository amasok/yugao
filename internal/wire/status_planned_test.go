package wire

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The status's planned branches (openspec/changes/cross-planned design.md 5・8 章): real
// worktrees made by git worktree add, a folders.toml in the tests' settings, the fake
// GitHub asked nothing.

// plannedFixture is the published fixture's repository "repo" (its change on feat/x) with
// the worktrees .worktrees/add-cache (a new branch) and .worktrees/x (feat/x), and "web"
// (no store) with .worktrees/search, both registered with the place .worktrees.
type plannedFixture struct {
	*pubFixture
	folder string
}

func newPlanned(t *testing.T, place string) *plannedFixture {
	t.Helper()
	f := published(t)
	f.quiesce(t)
	folder := filepath.Dir(f.repo.Dir)
	web := filepath.Join(folder, "web")
	mkRepo(t, web)
	f.repo.Git("worktree", "add", "-q", "-b", "add-cache", filepath.Join(".worktrees", "add-cache"), "main")
	f.repo.Git("worktree", "add", "-q", "-f", filepath.Join(".worktrees", "x"), "feat/x")
	gitfixture.At(t, web).Git("worktree", "add", "-q", "-b", "feat/search", filepath.Join(".worktrees", "search"))
	fo := registration(t, folder)
	f.folderRegistered(t, "repo", "web")
	if place != "" {
		if err := fo.SetWorktrees(place); err != nil {
			t.Fatal(err)
		}
	}
	return &plannedFixture{pubFixture: f, folder: folder}
}

func (f *plannedFixture) read(t *testing.T, dir string, ask app.StatusAsk, opts ...Option) readmodel.Status {
	t.Helper()
	s, err := OpenStatus(ctx, dir, append([]Option{WithEnv(tenv(t))}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.ReadWith(ctx, ask)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func plannedRows(p *readmodel.StatusPlanned) string {
	if p == nil {
		return "<nil>"
	}
	b, _ := json.Marshal(p.Rows)
	return p.State + " " + string(b)
}

// A folder: the worktrees without a change of one's own, in the registration's order;
// the store-less repository's all; nothing written, GitHub not asked.
func TestStatusPlannedOfAFolder(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	before := fileSums(t, filepath.Join(f.repo.Dir, ".git"))
	from := len(f.fake.Queries())
	st := f.read(t, f.folder, app.StatusAsk{Planned: true}, WithStatusPlanned())
	want := `ok [{"repo":"hello","branch":"add-cache","worktree":".worktrees/add-cache"},{"repo":"hello","branch":"feat/search","worktree":".worktrees/search"}]`
	if got := plannedRows(st.Planned); got != want {
		t.Errorf("planned = %s", got)
	}
	if len(st.Planned.Notes) != 0 || st.Planned.More != 0 {
		t.Errorf("planned = %+v", st.Planned)
	}
	if fileSums(t, filepath.Join(f.repo.Dir, ".git")) != before {
		t.Error(".git changed")
	}
	if _, err := os.Lstat(filepath.Join(f.folder, "web", ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("web/.git/yugao was made: %v", err)
	}
	if ops, _ := queriesOf(f.pubFixture, from); len(ops) != 0 {
		t.Errorf("GitHub was asked: %v", ops)
	}
	// Not asked for: no key, as before.
	st = f.read(t, f.folder, app.StatusAsk{}, WithStatusPlanned())
	if st.Planned != nil {
		t.Errorf("planned without asking = %+v", st.Planned)
	}
	b, _ := json.Marshal(st)
	if strings.Contains(string(b), `"planned"`) {
		t.Errorf("the key is there: %s", b)
	}
}

// In the repository, or in one of its worktrees: its own planned branches only, the same
// as the MCP server's get_status gives.
func TestStatusPlannedOfTheRepository(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	want := `ok [{"repo":"repo","branch":"add-cache","worktree":".worktrees/add-cache"}]`
	for _, dir := range []string{f.repo.Dir, filepath.Join(f.repo.Dir, ".worktrees", "add-cache")} {
		st := f.read(t, dir, app.StatusAsk{Planned: true}, WithStatusPlanned())
		if got := plannedRows(st.Planned); got != want {
			t.Errorf("%s: planned = %s", dir, got)
		}
	}
	cli := f.read(t, f.repo.Dir, app.StatusAsk{Planned: true}, WithStatusPlanned())
	s := f.openMCP(t)
	mcp, err := s.Status.ReadWith(ctx, app.StatusAsk{Planned: true})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := fmt.Sprintf("%+v", *mcp.Planned), fmt.Sprintf("%+v", *cli.Planned); a != b {
		t.Errorf("mcp = %s\ncli = %s", a, b)
	}
}

// No place set, or not asked to the opener: unavailable, nothing under .worktrees opened.
func TestStatusPlannedUnavailable(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, "")
	for _, c := range []struct {
		dir  string
		opts []Option
	}{{f.folder, []Option{WithStatusPlanned()}}, {f.repo.Dir, []Option{WithStatusPlanned()}}, {f.repo.Dir, nil}} {
		st := f.read(t, c.dir, app.StatusAsk{Planned: true}, c.opts...)
		if st.Planned == nil || st.Planned.State != readmodel.PlannedUnavailable || len(st.Planned.Rows) != 0 ||
			st.Planned.Reason.String() != app.ErrNoPlannedPlace.Error() {
			t.Errorf("%s: planned = %+v", c.dir, st.Planned)
		}
	}
}

// A repository not registered: unavailable, even with a place set for its folder.
func TestStatusPlannedOfAnUnregisteredRepository(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	fo := registration(t, filepath.Dir(r.Dir))
	if err := fo.SetWorktrees(".worktrees"); err != nil {
		t.Fatal(err)
	}
	r.Git("worktree", "add", "-q", "-b", "w", filepath.Join(".worktrees", "w"))
	s, err := OpenStatus(ctx, r.Dir, WithEnv(tenv(t)), WithStatusPlanned())
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.ReadWith(ctx, app.StatusAsk{Planned: true})
	if err != nil {
		t.Fatal(err)
	}
	if st.Planned.State != readmodel.PlannedUnavailable {
		t.Errorf("planned = %+v", st.Planned)
	}
}

// A store of an older version: no row (nothing is decided), a note; it is not migrated.
func TestStatusPlannedOlderStore(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	db := f.rawDB(t)
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", store.Version()-1)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st := f.read(t, f.folder, app.StatusAsk{Planned: true}, WithStatusPlanned())
	want := `ok [{"repo":"hello","branch":"feat/search","worktree":".worktrees/search"}]`
	if got := plannedRows(st.Planned); got != want {
		t.Errorf("planned = %s", got)
	}
	if len(st.Planned.Notes) != 1 || st.Planned.Notes[0].Repo != "hello" || st.Planned.Notes[0].Text == "" {
		t.Errorf("notes = %+v", st.Planned.Notes)
	}
}

// A gitfile of repo's worktree naming web's record: excluded, and web's store is not
// opened for repo (the row of web is web's own).
func TestStatusPlannedForeignGitfile(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	webRecord := filepath.Join(f.folder, "web", ".git", "worktrees", "search")
	gitfile := filepath.Join(f.repo.Dir, ".worktrees", "add-cache", ".git")
	if err := os.WriteFile(gitfile, []byte("gitdir: "+webRecord+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := f.read(t, f.folder, app.StatusAsk{Planned: true}, WithStatusPlanned())
	want := `ok [{"repo":"hello","branch":"feat/search","worktree":".worktrees/search"}]`
	if got := plannedRows(st.Planned); got != want {
		t.Errorf("planned = %s", got)
	}
	if len(st.Planned.Notes) != 1 || st.Planned.Notes[0].Repo != "hello" || st.Planned.Notes[0].Excluded != 1 {
		t.Errorf("notes = %+v", st.Planned.Notes)
	}
}
