//go:build linux || darwin

package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/tui"
	"github.com/amasok/yugao/internal/tuiopen"
	"github.com/amasok/yugao/internal/wire"
)

// The TUI leaves a work tree that a merge's cleanup removes (tui_move.go, #258).

type moveFixture struct {
	r    *tuiRun
	at   tuiPlace
	desk *treeDesk
}

// movable is a TUI opened in dir, up to its first view.
func movable(t *testing.T, dir string) *moveFixture {
	t.Helper()
	ctx, e := context.Background(), testenv.New(t)
	t.Chdir(dir)
	desk := newTreeDesk(e)
	r := &tuiRun{theme: screenOptions{env: e, lang: i18n.Ja, desk: desk},
		settings: []wire.Option{wire.WithEnv(e), wire.WithCleanup(wire.CleanupSetup{OpenAt: desk.openAt})}}
	t.Cleanup(r.close)
	place, err := wire.LocateTUI(ctx, dir, wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	at, err := r.open(ctx, dir, place)
	if err != nil {
		t.Fatal(err)
	}
	o, _ := treeOptions(at.s, r.theme)
	at.here = &tui.HereRepo{Key: at.cs.HereKey(), Options: o, Registered: at.cs.HereRegistered}
	return &moveFixture{r: r, at: at, desk: desk}
}

func cwd(t *testing.T) string {
	t.Helper()
	d, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if d, err = filepath.EvalSymlinks(d); err != nil {
		t.Fatal(err)
	}
	return d
}

func worktreeOf(t *testing.T) (r *gitfixture.Repo, tree string) {
	t.Helper()
	r = gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	dir, err := filepath.EvalSymlinks(r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	r.Dir = dir
	tree = filepath.Join(dir, ".worktrees", "feat")
	r.Git("worktree", "add", "-q", "-b", "feat/x", tree)
	return r, tree
}

func TestTUIMovesToTheMainWorktree(t *testing.T) {
	r, tree := worktreeOf(t)
	f := movable(t, tree)
	ctx := context.Background()
	if !f.desk.openAt(ctx, tree) || f.desk.openAt(ctx, r.Dir) {
		t.Fatal("the work tree open is not marked")
	}
	next, mv := f.r.move(ctx, f.at)
	if mv.Failed != nil || mv.Cleanup == nil || next.s == nil || next.s.Top() != r.Dir || next.place.Folder != r.Dir {
		t.Fatalf("moved to %+v, %+v", next.place, mv)
	}
	if cwd(t) != r.Dir || f.desk.openAt(ctx, tree) {
		t.Errorf("working in %s, the mark left: %v", cwd(t), f.desk.openAt(ctx, tree))
	}
	// Opened again there, it is marked, and a store of the old one is still open.
	if _, closing := treeOptions(next.s, f.r.theme); !f.desk.openAt(ctx, r.Dir) {
		t.Error("the main work tree is not marked")
	} else if closing(); f.desk.openAt(ctx, r.Dir) {
		t.Error("closed, and still marked")
	}
}

// [github] artifacts = false reaches the dashboard behind a repository's screen: no
// artifact waits on it (#387).
func TestTUIDashboardWithoutArtifacts(t *testing.T) {
	r, _ := worktreeOf(t)
	r.Feature("feat/y", "a.go", "2\n")
	f := movable(t, r.Dir)
	ctx := context.Background()
	cliJSON(t, "", &struct{}{}, "review", "start", "--title", "T")
	db, err := sql.Open("sqlite", "file:"+filepath.Join(r.Dir, ".git", "yugao", "yugao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`UPDATE changes SET state = 'published', pr_number = 1, pr_node_id = 'PR_1'`,
		`INSERT INTO artifact_drafts (change_id, name, body, proposed_by, created_at, updated_at)
  SELECT id, 'report', '# R', 'agent:cli', '2026-12-25T01:00:00Z', '2026-12-25T01:00:00Z' FROM changes`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, off := range []bool{false, true} {
		f.r.noArtifacts = off
		at, err := f.r.open(ctx, r.Dir, f.at.place)
		if err != nil || at.cs == nil {
			t.Fatal(at.cs, err)
		}
		rows := at.cs.Cross.Peek(ctx, at.cs.HereKey()).Rows
		if len(rows) != 1 || rows[0].Artifacts.NeedYou() == off {
			t.Errorf("artifacts off %v: rows %+v", off, rows)
		}
	}
}

func TestTUIMovesToTheBareDashboard(t *testing.T) {
	b := gitfixture.NewBare(t, gitfixture.FormDotBare)
	f := movable(t, b.Feature.Dir)
	next, mv := f.r.move(context.Background(), f.at)
	if mv.Failed != nil || next.s != nil || next.cs == nil || !next.place.Cross || next.place.Bare == "" {
		t.Fatalf("moved to %+v, %+v", next.place, mv)
	}
	if cwd(t) != b.Dir {
		t.Errorf("working in %s", cwd(t))
	}
}

// The main work tree cannot be opened: the TUI stays, marked.
func TestTUIStaysWhenItCannotMove(t *testing.T) {
	_, tree := worktreeOf(t)
	f := movable(t, tree)
	ctx, stop := context.WithCancel(context.Background())
	stop() // (git does not run any more)
	next, mv := f.r.move(ctx, f.at)
	if mv.Failed == nil || next.s != f.at.s {
		t.Fatalf("moved to %+v, %+v", next.place, mv)
	}
	if !f.desk.openAt(context.Background(), tree) || cwd(t) != tree {
		t.Errorf("the mark is off, or working in %s", cwd(t))
	}
}

// Another TUI's work tree is known by its socket, and its folder follows it.
func TestTreeDeskSeesOtherTUIs(t *testing.T) {
	if !tuiopen.Supported {
		t.Skip("no sockets here")
	}
	_, tree := worktreeOf(t)
	e, ctx := tuiOpenEnv(t), context.Background()
	other, desk := tui.NewRemote(), newTreeDesk(e)
	srv, err := tuiopen.Serve(ctx, desk.dir, tuiopen.Self{PID: os.Getpid(), Accepts: true, Home: desk.home, Folder: tree, Started: time.Now()}, remoteDesk{other})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if desk.openAt(ctx, tree) {
		t.Error("open before it is")
	}
	closed := other.OpenTree(tree)
	if !desk.openAt(ctx, tree) {
		t.Error("another TUI's is not seen")
	}
	closed()
	if desk.openAt(ctx, tree) {
		t.Error("closed, and still seen")
	}
}
