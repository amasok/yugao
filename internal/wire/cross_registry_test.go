package wire

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// gitOnlyPATH creates a temporary directory containing only a symlink to git (no ghq),
// and optionally a poison ghq script that records any invocation.
func gitOnlyPATH(t *testing.T, ghqMarker string) string {
	t.Helper()
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(gitBin, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	if ghqMarker != "" {
		script := "#!/bin/sh\necho called > \"" + ghqMarker + "\"\nexit 1\n"
		if err := os.WriteFile(filepath.Join(bin, "ghq"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

// TestGlobalRegistrySameRowsAcrossLaunchDirsAndNoGHQ verifies Stage 3 requirements:
// repositories across two ghq roots, outside ghq, non-GitHub path-only, bare, and
// missing entries yield the exact same rows whether launched from home, /tmp (outside),
// a ghq root, or an org folder, and even with no ghq on PATH or GHQ_ROOT.
func TestGlobalRegistrySameRowsAcrossLaunchDirsAndNoGHQ(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)

	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	outside := filepath.Join(base, "tmp-like")
	ghq1 := filepath.Join(base, "ghq1")
	ghq2 := filepath.Join(base, "ghq2")
	orgDir := filepath.Join(ghq1, "github.com", "acme")
	for _, d := range []string{home, outside, orgDir, filepath.Join(ghq2, "github.com", "other")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)

	api := filepath.Join(orgDir, "api")
	mkRepo(t, api)
	s, err := Open(ctx, api)
	if err != nil {
		t.Fatal(err)
	}
	gitfixture.At(t, api).Feature("feat/x", "a.go", "package a\n")
	if _, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Title: "Add a"}); err != nil {
		t.Fatal(err)
	}
	s.Close()

	web := filepath.Join(ghq2, "github.com", "other", "web")
	mkRepo(t, web)

	extra := filepath.Join(outside, "work", "extra")
	mkRepo(t, extra)

	notes := filepath.Join(outside, "local", "notes")
	mkRepo(t, notes)

	bare := gitfixture.NewBare(t, gitfixture.FormDotGit)

	reg := workspace.NewRegistry(xdg.ConfigDir())
	for _, e := range []workspace.Entry{
		{GitHub: "acme/api", Path: api},
		{GitHub: "other/web", Path: web},
		{GitHub: "acme/extra", Path: extra},
		{Path: notes},
		{GitHub: "acme/infra", Path: bare.Dir},
		{GitHub: "acme/missing"},
	} {
		if err := reg.Add(e, false); err != nil {
			t.Fatal(err)
		}
	}

	type rowSnap struct {
		key       string
		name      string
		status    string
		bare      bool
		worktrees int
		changes   int
	}
	snapOf := func(launchDir string) []rowSnap {
		p, err := Locate(ctx, launchDir)
		if err != nil || !p.Cross || p.Upper != "" {
			t.Fatalf("Locate(%s) = %+v, %v", launchDir, p, err)
		}
		cs, err := OpenCross(ctx, p.Folder)
		if err != nil {
			t.Fatal(err)
		}
		rows, _, err := cs.Cross.Rows(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]rowSnap, len(rows))
		for i, r := range rows {
			out[i] = rowSnap{
				key:       r.Key,
				name:      r.Name,
				status:    r.Status,
				bare:      r.Bare,
				worktrees: r.Worktrees,
				changes:   len(r.Rows),
			}
		}
		return out
	}

	want := snapOf(home)
	if len(want) != 6 {
		t.Fatalf("len(rows) = %d, want 6", len(want))
	}
	if want[0].status != readmodel.CrossOK || want[0].changes != 1 {
		t.Errorf("api row = %+v", want[0])
	}
	if want[1].status != readmodel.CrossNoData || want[2].status != readmodel.CrossNoData {
		t.Errorf("web/extra = %+v, %+v", want[1], want[2])
	}
	if want[3].name != "notes" || want[3].status != readmodel.CrossNoData {
		t.Errorf("notes row = %+v", want[3])
	}
	if !want[4].bare || want[4].worktrees != 2 || want[4].status != readmodel.CrossNoData {
		t.Errorf("bare row = %+v", want[4])
	}
	if want[5].status != readmodel.CrossMissing || want[5].name != "missing" {
		t.Errorf("missing row = %+v", want[5])
	}

	for _, dir := range []string{outside, ghq1, orgDir} {
		got := snapOf(dir)
		if len(got) != len(want) {
			t.Fatalf("dir %s: len = %d, want %d", dir, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("dir %s row[%d] = %+v, want %+v", dir, i, got[i], want[i])
			}
		}
	}

	// Without ghq on PATH (or with a poison ghq) and without GHQ_ROOT, the exact same rows
	// are produced and ghq is never invoked.
	marker := filepath.Join(base, "ghq-called")
	t.Setenv("PATH", gitOnlyPATH(t, marker))
	t.Setenv("GHQ_ROOT", "")
	gotNoGHQ := snapOf(home)
	for i := range want {
		if gotNoGHQ[i] != want[i] {
			t.Errorf("no-ghq row[%d] = %+v, want %+v", i, gotNoGHQ[i], want[i])
		}
	}
	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ghq was executed during cross read: %v", err)
	}
}

func TestLocateDotfilesHomeAndGlobalCross(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)

	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "dotfiles")
	mkRepo(t, home)
	t.Setenv("HOME", home)

	src := filepath.Join(home, "src")
	mkRepo(t, filepath.Join(src, "r1"))
	mkRepo(t, filepath.Join(src, "r2"))

	// An unrelated repository in repos.toml is still what OpenCross shows.
	other := filepath.Join(base, "other")
	mkRepo(t, other)
	if err := workspace.NewRegistry(xdg.ConfigDir()).Add(workspace.Entry{GitHub: "acme/other", Path: other}, false); err != nil {
		t.Fatal(err)
	}

	// At dotfiles root itself: repository screen.
	if p, err := Locate(ctx, home); err != nil || p.Cross {
		t.Fatalf("Locate(dotfiles root) = %+v, %v", p, err)
	}

	// Under dotfiles home in a folder with direct repositories: global cross-repo view,
	// with Upper set and no store created in dotfiles/.git.
	p, err := Locate(ctx, src)
	if err != nil || !p.Cross || p.Folder != src || p.Upper != "dotfiles" {
		t.Fatalf("Locate(src under dotfiles) = %+v, %v", p, err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dotfiles/.git/yugao created: %v", err)
	}
	cs, err := OpenCross(ctx, p.Folder)
	if err != nil {
		t.Fatal(err)
	}
	rows, _, err := cs.Cross.Rows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Key != other {
		t.Errorf("rows = %+v, want [%s]", rows, other)
	}
}

func TestFoldersTOMLOnlyReadsSameRowsWithoutMigrating(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)

	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dirA := filepath.Join(base, "orgA")
	dirB := filepath.Join(base, "orgB")
	mkRepo(t, filepath.Join(dirA, "api"))
	mkRepo(t, filepath.Join(dirA, "web"))
	mkRepo(t, filepath.Join(dirB, "docs"))
	gitfixture.At(t, filepath.Join(dirA, "api")).Git("worktree", "add", "-q", "-b", "feat/plan", filepath.Join(".worktrees", "plan"), "main")

	foA, err := workspace.New(xdg.ConfigDir(), dirA)
	if err != nil {
		t.Fatal(err)
	}
	if err := foA.Add([]workspace.Repo{{Name: "api", GitHub: "acme/api"}, {Name: "web", GitHub: "acme/web"}}); err != nil {
		t.Fatal(err)
	}
	if err := foA.SetWorktrees(".worktrees"); err != nil {
		t.Fatal(err)
	}
	foB, err := workspace.New(xdg.ConfigDir(), dirB)
	if err != nil {
		t.Fatal(err)
	}
	if err := foB.Add([]workspace.Repo{{Name: "docs", GitHub: "acme/docs"}}); err != nil {
		t.Fatal(err)
	}

	foldersPath := filepath.Join(xdg.ConfigDir(), workspace.FoldersFile)
	beforeFolders, err := os.ReadFile(foldersPath)
	if err != nil {
		t.Fatal(err)
	}
	reposPath := filepath.Join(xdg.ConfigDir(), workspace.ReposFile)
	if _, err := os.Lstat(reposPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("repos.toml exists beforehand: %v", err)
	}

	home := filepath.Join(base, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	cs, err := OpenCross(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	rows, reg, err := cs.Cross.Rows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reg.FromFolders || reg.Unmovable.Any() {
		t.Fatalf("reg = %+v", reg)
	}
	if len(rows) != 3 {
		t.Fatalf("len(rows) = %d, want 3", len(rows))
	}
	if rows[0].Name != "api" || rows[1].Name != "web" || rows[2].Name != "docs" {
		t.Errorf("rows = %+v", rows)
	}

	planned, err := cs.Cross.Planned(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(planned.Rows) != 1 || planned.Rows[0].Branch != "feat/plan" {
		t.Errorf("planned = %+v", planned)
	}

	if _, err := os.Lstat(reposPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("repos.toml was created by reading: %v", err)
	}
	afterFolders, err := os.ReadFile(foldersPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeFolders, afterFolders) {
		t.Errorf("folders.toml changed")
	}
}
