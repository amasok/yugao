package wire

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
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
		testenv.WriteScript(t, filepath.Join(bin, "ghq"), script)
	}
	return bin
}

// TestGlobalRegistrySameRowsAcrossLaunchDirsAndNoGHQ verifies Stage 3 requirements:
// repositories across two ghq roots, outside ghq, non-GitHub path-only, bare, and
// missing entries yield the exact same rows whether launched from home, /tmp (outside),
// a ghq root, or an org folder, and even with no ghq on PATH or GHQ_ROOT.
func TestGlobalRegistrySameRowsAcrossLaunchDirsAndNoGHQ(t *testing.T) {
	t.Parallel()
	cfg := t.TempDir()
	setVar(t, "XDG_CONFIG_HOME", cfg)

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
	setVar(t, "HOME", home)

	api := filepath.Join(orgDir, "api")
	mkRepo(t, api)
	s, err := Open(ctx, api, WithEnv(tenv(t)))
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

	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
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
		p, err := Locate(ctx, launchDir, WithEnv(tenv(t)))
		if err != nil || !p.Cross || p.Upper != "" {
			t.Fatalf("Locate(%s) = %+v, %v", launchDir, p, err)
		}
		cs, err := OpenCross(ctx, p.Folder, WithEnv(tenv(t)))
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
	setVar(t, "PATH", gitOnlyPATH(t, marker))
	setVar(t, "GHQ_ROOT", "")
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
	t.Parallel()
	cfg := t.TempDir()
	setVar(t, "XDG_CONFIG_HOME", cfg)

	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "dotfiles")
	mkRepo(t, home)
	setVar(t, "HOME", home)

	src := filepath.Join(home, "src")
	mkRepo(t, filepath.Join(src, "r1"))
	mkRepo(t, filepath.Join(src, "r2"))

	// An unrelated repository in repos.toml is still what OpenCross shows.
	other := filepath.Join(base, "other")
	mkRepo(t, other)
	if err := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME")).Add(workspace.Entry{GitHub: "acme/other", Path: other}, false); err != nil {
		t.Fatal(err)
	}

	// At dotfiles root itself: repository screen.
	if p, err := Locate(ctx, home, WithEnv(tenv(t))); err != nil || p.Cross {
		t.Fatalf("Locate(dotfiles root) = %+v, %v", p, err)
	}

	// Under dotfiles home in a folder with direct repositories: global cross-repo view,
	// with Upper set and no store created in dotfiles/.git.
	p, err := Locate(ctx, src, WithEnv(tenv(t)))
	if err != nil || !p.Cross || p.Folder != src || p.Upper != "dotfiles" {
		t.Fatalf("Locate(src under dotfiles) = %+v, %v", p, err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dotfiles/.git/yugao created: %v", err)
	}
	cs, err := OpenCross(ctx, p.Folder, WithEnv(tenv(t)))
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
	t.Parallel()
	cfg := t.TempDir()
	setVar(t, "XDG_CONFIG_HOME", cfg)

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

	foA, err := workspace.New(xdg.ConfigDir(tenv(t)), dirA)
	if err != nil {
		t.Fatal(err)
	}
	if err := foA.Add([]workspace.Repo{{Name: "api", GitHub: "acme/api"}, {Name: "web", GitHub: "acme/web"}}); err != nil {
		t.Fatal(err)
	}
	if err := foA.SetWorktrees(".worktrees"); err != nil {
		t.Fatal(err)
	}
	foB, err := workspace.New(xdg.ConfigDir(tenv(t)), dirB)
	if err != nil {
		t.Fatal(err)
	}
	if err := foB.Add([]workspace.Repo{{Name: "docs", GitHub: "acme/docs"}}); err != nil {
		t.Fatal(err)
	}

	foldersPath := filepath.Join(xdg.ConfigDir(tenv(t)), workspace.FoldersFile)
	beforeFolders, err := os.ReadFile(foldersPath)
	if err != nil {
		t.Fatal(err)
	}
	reposPath := filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile)
	if _, err := os.Lstat(reposPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("repos.toml exists beforehand: %v", err)
	}

	home := filepath.Join(base, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	cs, err := OpenCross(ctx, home, WithEnv(tenv(t)))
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

func TestGlobalRegistry1000EntriesPerformance(t *testing.T) {
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	launch := filepath.Join(base, "launch")
	if err := os.MkdirAll(launch, 0o755); err != nil {
		t.Fatal(err)
	}
	realRepo := filepath.Join(base, "real", "api")
	mkRepo(t, realRepo)
	gitfixture.At(t, realRepo).Git("worktree", "add", "-q", "-b", "feat/plan", filepath.Join(".worktrees", "plan"), "main")
	s, err := Open(ctx, realRepo, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()

	var b strings.Builder
	b.WriteString("version = 1\n[planned]\nworktrees = \".worktrees\"\n")
	fmt.Fprintf(&b, "[[repo]]\ngithub = \"acme/api\"\npath = %q\n", realRepo)
	var keys []string
	keys = append(keys, realRepo)
	for i := 1; i < workspace.MaxRegistry; i++ {
		p := filepath.Join(base, "missing", fmt.Sprintf("r%04d", i))
		keys = append(keys, p)
		fmt.Fprintf(&b, "[[repo]]\npath = %q\n", p)
	}
	cfgDir := xdg.ConfigDir(tenv(t))
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, workspace.ReposFile), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	cs, err := OpenCross(ctx, launch, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}

	// The bound is in the CPU time of the process (and of the git it runs), not on the
	// clock (#149): go test ./... runs packages side by side on every core, and the wall
	// time of this work then grew past the bound with nothing slower in it. The work is
	// on the processor (the stores and folders read are local), and on one core its CPU
	// time is its wall time, so the bound still says the reading of 1000 entries ends well
	// inside crossPeekWait. The test is not parallel: every goroutine of the process counts.
	start, cpu0 := time.Now(), processCPU()
	rows, _, err := cs.Cross.Rows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != workspace.MaxRegistry {
		t.Fatalf("len(rows) = %d, want %d", len(rows), workspace.MaxRegistry)
	}
	if rows[0].Status != readmodel.CrossOK {
		t.Fatalf("rows[0] = %+v", rows[0])
	}
	planned, err := cs.Cross.Planned(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(planned.Rows) != 1 || planned.Rows[0].Branch != "feat/plan" {
		t.Fatalf("planned = %+v", planned)
	}
	for _, k := range keys {
		_ = cs.Stamp(k)
	}
	cpu, wall := processCPU()-cpu0, time.Since(start)
	t.Logf("1000-entry Rows+Planned+Stamp: %v of CPU time, %v on the clock", cpu, wall)
	if cpu > 4*time.Second {
		t.Fatalf("1000-entry Rows+Planned+Stamp took %v of CPU time (%v on the clock), expected well under crossPeekWait (5s)", cpu, wall)
	}
}

func TestRegCacheInvalidationAndExternalEdits(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	launch := filepath.Join(base, "launch")
	if err := os.MkdirAll(launch, 0o755); err != nil {
		t.Fatal(err)
	}
	repo1 := filepath.Join(base, "repo1")
	repo2 := filepath.Join(base, "repo2")
	mkRepo(t, repo1)
	mkRepo(t, repo2)
	s1, err := Open(ctx, repo1, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	s1.Close()

	cs, err := OpenCross(ctx, launch, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Same-process Register, SetWorktrees, Unregister invalidate cache immediately.
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{
		{Key: repo1, Name: "repo1", GitHub: "acme/repo1", Path: repo1},
	}); err != nil {
		t.Fatal(err)
	}
	if s := cs.Stamp(repo1); s == "" {
		t.Fatalf("Stamp(repo1) empty after Register")
	}
	if _, _, err := cs.Repo(repo1); err != nil {
		t.Fatalf("Repo(repo1) = %v", err)
	}
	if err := cs.Cross.SetWorktrees(ctx, user, ".worktrees"); err != nil {
		t.Fatal(err)
	}
	if reg, err := cs.Cross.Registration(ctx); err != nil || reg.Worktrees != ".worktrees" {
		t.Fatalf("Registration after SetWorktrees = %+v, %v", reg, err)
	}
	if err := cs.Cross.Unregister(ctx, user, repo1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cs.Repo(repo1); err == nil {
		t.Fatalf("Repo(repo1) succeeded after Unregister")
	}
	if s := cs.Stamp(repo1); s != "" {
		t.Fatalf("Stamp(repo1) = %q after Unregister, want empty", s)
	}

	// 2. External repos.toml replacement is detected by Lstat stamp.
	reposPath := filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile)
	body := fmt.Sprintf("version = 1\n[[repo]]\ngithub = \"acme/repo2\"\npath = %q\n", repo2)
	if err := os.WriteFile(reposPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	rows, _, err := cs.Cross.Rows(ctx)
	if err != nil || len(rows) != 1 || rows[0].Key != repo2 || rows[0].Status != readmodel.CrossNoData {
		t.Fatalf("after external repos.toml write: rows = %+v, %v", rows, err)
	}
	if _, _, err := cs.Repo(repo2); err != nil {
		t.Fatalf("Repo(repo2) after external write = %v", err)
	}

	// 3. Swapping repo2/.git without touching repos.toml is still detected because FindRepo
	// is never cached.
	other := filepath.Join(base, "other")
	mkRepo(t, other)
	if err := os.RemoveAll(filepath.Join(repo2, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, ".git"), filepath.Join(repo2, ".git")); err != nil {
		t.Fatal(err)
	}
	rows, _, err = cs.Cross.Rows(ctx)
	if err != nil || len(rows) != 1 || rows[0].Status != readmodel.CrossUnreadable {
		t.Fatalf("after .git symlink swap: rows = %+v, %v", rows, err)
	}
	if _, _, err := cs.Repo(repo2); err == nil {
		t.Fatalf("Repo(repo2) succeeded after .git symlink swap")
	}
}
