package wire

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Attacks on the start of a planned branch (openspec/changes/cross-planned design.md 4.2,
// 8 章の 4): a branch longer than the row shows, arguments that are not a shown row, a
// worktree swapped after the confirmation, stores of other versions, a review started
// elsewhere meanwhile.

func notMade(t *testing.T, f *plannedFixture) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(f.folder, "web", ".git", "yugao")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("web/.git/yugao was made: %v", err)
	}
}

// A branch over MaxPlannedBranch characters: the row's Branch is cut, its Head is whole,
// and the review is started (and the shown row checked) with the whole one only.
func TestPlannedStartAttackLongBranch(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	long := "feat/" + strings.Repeat("x", 195)
	f.repo.Git("worktree", "add", "-q", "-b", long, filepath.Join(".worktrees", "long"), "main")
	g := gitfixture.At(t, filepath.Join(f.repo.Dir, ".worktrees", "long"))
	g.Write("long.txt", "long\n")
	g.Commit("long")

	p, err := cs.Cross.Planned(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var row *readmodel.PlannedRow
	for i := range p.Rows {
		if p.Rows[i].Worktree == ".worktrees/long" {
			row = &p.Rows[i]
		}
	}
	if row == nil {
		t.Fatalf("no row for the long branch: %+v", p)
	}
	if n := len([]rune(row.Branch)); n > readmodel.MaxPlannedBranch {
		t.Errorf("shown branch has %d characters", n)
	}
	if row.Head != long {
		t.Fatalf("head = %q", row.Head)
	}
	if b, _ := json.Marshal(row); strings.Contains(string(b), "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx") {
		t.Errorf("the whole branch is in the JSON: %s", b)
	}
	// The cut branch is not a worktree's branch.
	if _, err := cs.OpenPlanned(ctx, f.repo.Dir, row.Worktree, row.Branch, false); !errors.Is(err, app.ErrBranchChanged) {
		t.Errorf("cut branch: err = %v", err)
	}
	s, err := cs.OpenPlanned(ctx, f.repo.Dir, row.Worktree, row.Head, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := s.Review.StartReview(ctx, actor.UserTUI, app.StartInput{Head: row.Head, Title: row.Head})
	if err != nil {
		t.Fatal(err)
	}
	if c.HeadBranch != long {
		t.Errorf("head branch = %q", c.HeadBranch)
	}
}

// Arguments that are not a row of the section: refused, no store made.
func TestPlannedStartAttackNotARow(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	web := filepath.Join(f.folder, "web")
	for _, c := range []struct{ name, dir, branch string }{
		{web, "", "feat/search"},
		{web, ".", "feat/search"},
		{web, "../web/.worktrees/search", "feat/search"},
		{web, ".worktrees/../.worktrees/search", "feat/search"},
		{web, filepath.Join(f.folder, "web", ".worktrees", "search"), "feat/search"},
		{web, ".worktrees/search/", "feat/search"},
		{web, ".worktrees/search", ""},
		{web, ".worktrees/search", "main"},
		{web, ".worktrees/search", "feat/search\n"},
		{web, ".worktrees/search", "refs/heads/feat/search"},
		{f.repo.Dir, ".worktrees/search", "feat/search"},
		{"", ".worktrees/search", "feat/search"},
		{"../web", ".worktrees/search", "feat/search"},
		{"nope", ".worktrees/search", "feat/search"},
		{"sibling", ".worktrees/search", "feat/search"},
	} {
		if s, err := cs.OpenPlanned(ctx, c.name, c.dir, c.branch, true); err == nil {
			s.Close()
			t.Errorf("%+v: started", c)
		}
	}
	notMade(t, f)
}

// Without create, a repository with no store at all is ErrNoData: nothing made.
func TestPlannedStartAttackNoDataWithoutCreate(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	web := filepath.Join(f.folder, "web")
	_, err := cs.OpenPlanned(ctx, web, ".worktrees/search", "feat/search", false)
	if !errors.Is(err, store.ErrNoData) {
		t.Fatalf("err = %v", err)
	}
	if msg := cs.PlannedError(web, err); msg != "hello のデータがありません。読み直します" {
		t.Errorf("message = %q", msg)
	}
	notMade(t, f)
}

// A store of a newer yugao: neither opened nor changed, and not told to be moved.
func TestPlannedStartAttackNewerStore(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	db := filepath.Join(f.repo.Dir, ".git", "yugao", "yugao.db")
	d, err := sql.Open("sqlite", "file:"+db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("PRAGMA user_version = " + strconv.Itoa(StoreVersion()+1)); err != nil {
		t.Fatal(err)
	}
	d.Close()
	want := userVersion(t, db)
	if want != StoreVersion()+1 {
		t.Fatalf("version = %d", want)
	}
	for _, create := range []bool{false, true} {
		_, err := cs.OpenPlanned(ctx, f.repo.Dir, ".worktrees/add-cache", "add-cache", create)
		if err == nil {
			t.Fatalf("create=%v: opened", create)
		}
		if msg := cs.PlannedError(f.repo.Dir, err); strings.Contains(msg, "先に enter で移して") {
			t.Errorf("create=%v: a newer store is told to be moved: %q", create, msg)
		}
	}
	if got := userVersion(t, db); got != want {
		t.Errorf("user_version %d -> %d", want, got)
	}
}

// The worktree's folder replaced after the confirmation by a link to another worktree, or
// its HEAD detached: not started.
func TestPlannedStartAttackWorktreeSwapped(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	wt := filepath.Join(f.repo.Dir, ".worktrees", "add-cache")
	other := filepath.Join(f.repo.Dir, ".worktrees", "x")
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, wt); err != nil {
		t.Fatal(err)
	}
	if s, err := cs.OpenPlanned(ctx, f.repo.Dir, ".worktrees/add-cache", "add-cache", false); err == nil {
		s.Close()
		t.Fatal("started through a link")
	}
	if s, err := cs.OpenPlanned(ctx, f.repo.Dir, ".worktrees/add-cache", "feat/x", false); err == nil {
		s.Close()
		t.Fatal("started feat/x through a link")
	}
}

func TestPlannedStartAttackDetachedHead(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	g := gitfixture.At(t, filepath.Join(f.repo.Dir, ".worktrees", "add-cache"))
	g.Git("checkout", "-q", "--detach")
	_, err := cs.OpenPlanned(ctx, f.repo.Dir, ".worktrees/add-cache", "add-cache", false)
	if !errors.Is(err, app.ErrBranchChanged) {
		t.Fatalf("err = %v", err)
	}
}

// The branch gets a change from another process after the row was read: the store opens,
// and starting says so with the change's id (ExistsError), not a second change.
func TestPlannedStartAttackExistsMeanwhile(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	other, err := Open(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	first, err := other.Review.StartReview(ctx, actor.AgentCLI, app.StartInput{Head: "add-cache", Title: "elsewhere"})
	other.Close()
	if err != nil {
		t.Fatal(err)
	}
	s, err := cs.OpenPlanned(ctx, f.repo.Dir, ".worktrees/add-cache", "add-cache", false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.Review.StartReview(ctx, actor.UserTUI, app.StartInput{Head: "add-cache", Title: "add-cache"})
	var ex *app.ExistsError
	if !errors.As(err, &ex) || ex.ID != first.ID {
		t.Fatalf("err = %v, want ExistsError %s", err, first.ID)
	}
}

// A yugao/ put in place (as a link to a store somewhere else) after the confirmation said
// there was none: ErrNotNew, and what it leads to is not opened, migrated or written.
func TestPlannedStartAttackStoreLinkedMeanwhile(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "marker"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(f.folder, "web", ".git", "yugao")); err != nil {
		t.Fatal(err)
	}
	_, err := cs.OpenPlanned(ctx, filepath.Join(f.folder, "web"), ".worktrees/search", "feat/search", true)
	if err == nil {
		t.Fatal("started")
	}
	ents, _ := os.ReadDir(target)
	if len(ents) != 1 || ents[0].Name() != "marker" {
		t.Errorf("target = %v", ents)
	}
}

// Without --planned the status is what it was: with the place set and the reader opened,
// the JSON is the same as without the reader (but for read_at), and the MCP server's
// planned is the status command's, byte for byte.
func TestStatusPlannedAttackNotAskedSameBytes(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	plain, err := OpenStatus(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	a, err := plain.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b := f.read(t, f.repo.Dir, app.StatusAsk{}, WithStatusPlanned())
	a.ReadAt = b.ReadAt
	for i := range a.Repos {
		a.Repos[i].ReadAt = b.Repos[i].ReadAt
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Errorf("not asked:\n%s\n%s", ja, jb)
	}
	if strings.Contains(string(jb), "planned") {
		t.Errorf("planned in the output: %s", jb)
	}

	cli := f.read(t, f.repo.Dir, app.StatusAsk{Planned: true}, WithStatusPlanned())
	mcp, err := f.openMCP(t).Status.ReadWith(ctx, app.StatusAsk{Planned: true})
	if err != nil {
		t.Fatal(err)
	}
	jc, _ := json.Marshal(cli.Planned)
	jm, _ := json.Marshal(mcp.Planned)
	if string(jc) != string(jm) || len(jc) < 10 {
		t.Errorf("cli = %s\nmcp = %s", jc, jm)
	}
}
