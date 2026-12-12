package tui

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// Attacks on the start of a planned branch from the cross-repo view (openspec/changes/
// cross-planned design.md 4.2): a branch longer than the row shows, a review started
// elsewhere, a store put in place, a worktree swapped, after the confirmation.

func openRO(t *testing.T, db string) *sql.DB {
	t.Helper()
	d, err := sql.Open("sqlite", "file:"+db+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func plannedWithPlace(t *testing.T) (*crossFolder, CrossOptions) {
	t.Helper()
	cf, opt := plannedFolder(t)
	if err := cf.cs.Cross.SetWorktrees(context.Background(), me, ".worktrees"); err != nil {
		t.Fatal(err)
	}
	// folders.toml is shared by the package's tests: put back as it was.
	t.Cleanup(func() { _ = cf.cs.Cross.SetWorktrees(context.Background(), me, "") })
	return cf, opt
}

// A branch of 200 characters: shown cut, started whole (the change's head is the whole
// name, user:tui).
func TestCrossPlannedAttackLongBranch(t *testing.T) {
	t.Parallel()
	cf, opt := plannedWithPlace(t)
	long := "feat/" + strings.Repeat("y", 195)
	gitfixture.At(t, cf.f.repo.Dir).Git("worktree", "add", "-q", "-b", long, filepath.Join(".worktrees", "long"), "main")
	g := gitfixture.At(t, filepath.Join(cf.f.repo.Dir, ".worktrees", "long"))
	g.Write("long.txt", "long\n")
	g.Commit("long")

	r := startCross(t, opt)
	r.waitFor(".worktrees/long")
	r.cursorTo(".worktrees/long", "end", "k")
	r.key("enter")
	r.waitFor("y で始めて repo の画面に入る")
	if strings.Contains(r.screen(), long) {
		t.Errorf("the whole branch is on the screen")
	}
	r.key("y")
	r.waitFor("d 差分") // the status line cuts the long name and its message
	if by := createdBy(t, cf.dbPath(), long); by != "user:tui" {
		t.Errorf("created_by of the whole branch = %s", by)
	}
	r.key("esc")
	r.waitFor("yugao ─ レビュー")
	r.key("esc")
	r.waitFor("yugao ─ 横断")
}

// Another process starts the branch's review after the confirmation: opened as it was
// started already, no second change.
func TestCrossPlannedAttackExistsMeanwhile(t *testing.T) {
	t.Parallel()
	cf, opt := plannedWithPlace(t)
	r := startCross(t, opt)
	r.waitFor(".worktrees/add-cache")
	r.cursorTo(".worktrees/add-cache", "end", "k")
	r.key("enter")
	r.waitFor("repo の add-cache のレビューを始めますか")
	s, err := wire.Open(context.Background(), cf.f.repo.Dir, wire.WithEnv(cf.f.env))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.StartReview(context.Background(), me, app.StartInput{Head: "add-cache", Title: "elsewhere"}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	r.key("y")
	r.waitFor("既に始めています")
	r.waitFor("d 差分")
	d := openRO(t, cf.dbPath())
	defer d.Close()
	var n int
	if err := d.QueryRow("SELECT count(*) FROM changes WHERE head_branch = 'add-cache' AND role = 'mine'").Scan(&n); err != nil || n != 1 {
		t.Errorf("changes = %d, %v", n, err)
	}
	r.key("esc")
	r.waitFor("yugao ─ レビュー")
	r.key("esc")
	r.waitFor("yugao ─ 横断")
}

// A yugao/ put in place in the repository shown to have none, after the confirmation:
// not made over, not migrated, the view reads again.
func TestCrossPlannedAttackStorePutMeanwhile(t *testing.T) {
	t.Parallel()
	cf, opt := plannedWithPlace(t)
	r := startCross(t, opt)
	r.waitFor(".worktrees/search")
	r.cursorTo(".worktrees/search", "end")
	r.key("enter")
	r.waitFor("web に yugao のデータを作ります")
	// A yugao/ alone holds no store (#99): a yugao.db is put in it.
	dir := filepath.Join(cf.folder, "web", ".git", "yugao")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "yugao.db")
	if err := os.WriteFile(db, []byte("put"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.key("y")
	r.waitFor("web にデータができました")
	r.waitFor("yugao ─ 横断")
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Errorf("yugao/ = %v", ents)
	}
	if b, err := os.ReadFile(db); err != nil || string(b) != "put" {
		t.Errorf("yugao.db = %q, %v", b, err)
	}
}

// The worktree's folder swapped for a link to another's after the confirmation: nothing
// started.
func TestCrossPlannedAttackWorktreeSwapped(t *testing.T) {
	t.Parallel()
	cf, opt := plannedWithPlace(t)
	r := startCross(t, opt)
	r.waitFor(".worktrees/add-cache")
	r.cursorTo(".worktrees/add-cache", "end", "k")
	r.key("enter")
	r.waitFor("repo の add-cache のレビューを始めますか")
	wt := filepath.Join(cf.f.repo.Dir, ".worktrees", "add-cache")
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(cf.folder, "web", ".worktrees", "search"), wt); err != nil {
		t.Fatal(err)
	}
	r.key("y")
	r.waitFor("ブランチが変わりました")
	r.waitFor("yugao ─ 横断")
	if by := createdBy(t, cf.dbPath(), "add-cache"); !strings.HasPrefix(by, "none") {
		t.Errorf("a change was made: %s", by)
	}
}
