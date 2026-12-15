package tui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

func mkRepoTUI(t *testing.T, dir string) {
	t.Helper()
	gitfixture.Env(t)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := gitfixture.At(t, dir)
	r.Git("init", "-q", "-b", "main")
	r.Write("README", "x\n")
	r.Commit("init")
}

func gitOnlyPATHTUI(t *testing.T) string {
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
	return bin
}

// TestCrossRegistryViewSameAcrossLaunchDirsAndNoGHQ checks Stage 3 TUI requirements:
// same rows across home, /tmp-like outside dir, ghq root, and org folder, with no ghq on
// PATH, colliding names disambiguated, missing & bare rows and their stage-3 enter
// guidance, and r filtering by registration key.
func TestCrossRegistryViewSameAcrossLaunchDirsAndNoGHQ(t *testing.T) {
	t.Parallel() // (the test's own environment: testenv.Vars, wire.WithEnv)
	vars := testenv.Vars(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	outside := filepath.Join(base, "tmp-outside")
	ghq1 := filepath.Join(base, "ghq1")
	ghq2 := filepath.Join(base, "ghq2")
	orgDir := filepath.Join(ghq1, "github.com", "acme")
	for _, d := range []string{home, outside, orgDir, filepath.Join(ghq2, "github.com", "other")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	vars["HOME"] = home
	// No ghq on PATH (git only) and no GHQ_ROOT.
	vars["PATH"] = gitOnlyPATHTUI(t)
	delete(vars, "GHQ_ROOT")
	e := env.Map(vars)

	// 1. acme/api under ghq root 1 (with an open change).
	api1 := filepath.Join(orgDir, "api")
	mkRepoTUI(t, api1)
	s, err := wire.Open(context.Background(), api1, wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	gitfixture.At(t, api1).Feature("feat/one", "a.go", "package a\n")
	if _, err := s.Review.StartReview(context.Background(), agent, app.StartInput{Head: "feat/one", Title: "One"}); err != nil {
		t.Fatal(err)
	}
	s.Close()

	// 2. other/api under ghq root 2 (colliding name, different GitHub owner).
	api2 := filepath.Join(ghq2, "github.com", "other", "api")
	mkRepoTUI(t, api2)

	// 3. acme/api outside ghq under home/work/api (colliding github, disambiguated with ~/...).
	api3 := filepath.Join(home, "work", "api")
	mkRepoTUI(t, api3)

	// 4. Non-GitHub path-only repository outside ghq.
	notes := filepath.Join(outside, "local", "notes")
	mkRepoTUI(t, notes)

	// 5. Bare Form 1 repository.
	bare := gitfixture.NewBare(t, gitfixture.FormDotGit)

	reg := workspace.NewRegistry(xdg.ConfigDir(e), home)
	for _, en := range []workspace.Entry{
		{GitHub: "acme/api", Path: api1},
		{GitHub: "other/api", Path: api2},
		{GitHub: "acme/api", Path: api3},
		{Path: notes},
		{GitHub: "acme/infra", Path: bare.Dir},
		{GitHub: "acme/ghost"},
	} {
		if err := reg.Add(en, false); err != nil {
			t.Fatal(err)
		}
	}

	openView := func(launchDir string) *CrossModel {
		place, err := wire.Locate(context.Background(), launchDir, wire.WithEnv(e))
		if err != nil || !place.Cross || place.Upper != "" {
			t.Fatalf("Locate(%s) = %+v, %v", launchDir, place, err)
		}
		cs, err := wire.OpenCross(context.Background(), place.Folder, wire.WithEnv(e))
		if err != nil {
			t.Fatal(err)
		}
		c := newCrossAll(context.Background(), CrossOptions{
			Cross:      cs.Cross,
			Folder:     cs.Folder,
			Home:       home,
			Upper:      place.Upper,
			ConfigFile: "~/repos.toml",
			Version:    wire.StoreVersion(),
			Stamp:      cs.Stamp,
			Poll:       -1,
			Auto:       -1,
		})

		c.width, c.height = 140, 40
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		return c
	}

	cHome := openView(home)
	wantScreen := crossScreen(cHome)
	for _, want := range []string{
		"yugao ─ 横断  登録 6 件 (~/repos.toml)",
		"acme/api (~/work/api)",
		"other/api",
		"notes",
		"bare・worktree 2",
		"手元にありません",
	} {
		if !strings.Contains(wantScreen, want) {
			t.Errorf("missing %q in:\n%s", want, wantScreen)
		}
	}
	if strings.Contains(wantScreen, "tmp-outside") || strings.Contains(wantScreen, "ghq1") {
		t.Errorf("header/body contains launch folder name:\n%s", wantScreen)
	}

	for _, dir := range []string{outside, ghq1, orgDir} {
		cOther := openView(dir)
		if got := crossScreen(cOther); got != wantScreen {
			t.Errorf("screen from %s differs:\n%s\n--- want ---\n%s", dir, got, wantScreen)
		}
	}

	// enter on missing row gives guidance only and creates no store.
	moveTo(t, cHome, "s\x00acme/ghost")
	crossPress(cHome, "enter")
	if !strings.Contains(crossScreen(cHome), "ghq get で取ってくる機能は次の版で入ります") {
		t.Errorf("missing enter guidance:\n%s", crossScreen(cHome))
	}

	// enter on bare row gives guidance only and creates no store.
	moveTo(t, cHome, "s\x00"+bare.Dir)
	crossPress(cHome, "enter")
	if !strings.Contains(crossScreen(cHome), "worktree を選べません。worktree の中で yugao を開いてください") {
		t.Errorf("bare enter guidance:\n%s", crossScreen(cHome))
	}
	if _, err := os.Lstat(filepath.Join(bare.Common, "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("bare store was created: %v", err)
	}

	// r on other/api filters only that registration key (not acme/api clones).
	moveTo(t, cHome, "s\x00"+api2)
	crossPress(cHome, "r")
	filtered := crossScreen(cHome)
	if !strings.Contains(filtered, "絞り込み: リポジトリ other/api (other/api)") {
		t.Errorf("filter line:\n%s", filtered)
	}
	if strings.Contains(filtered, "feat/one") || strings.Contains(filtered, "acme/api") || !strings.Contains(filtered, "other/api") {
		t.Errorf("r filter did not isolate other/api:\n%s", filtered)
	}
}

func TestCrossRegistryDotfilesHomeNotice(t *testing.T) {
	t.Parallel() // (the test's own environment: testenv.Vars, wire.WithEnv)
	vars := testenv.Vars(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "dotfiles")
	mkRepoTUI(t, home)
	vars["HOME"] = home
	e := env.Map(vars)

	src := filepath.Join(home, "src")
	mkRepoTUI(t, filepath.Join(src, "r1"))
	mkRepoTUI(t, filepath.Join(src, "r2"))

	other := filepath.Join(base, "other")
	mkRepoTUI(t, other)
	if err := workspace.NewRegistry(xdg.ConfigDir(e), home).Add(workspace.Entry{GitHub: "acme/other", Path: other}, false); err != nil {
		t.Fatal(err)
	}

	place, err := wire.Locate(context.Background(), src, wire.WithEnv(e))
	if err != nil || !place.Cross || place.Upper != "dotfiles" {
		t.Fatalf("Locate = %+v, %v", place, err)
	}
	cs, err := wire.OpenCross(context.Background(), place.Folder, wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	c := newCrossAll(context.Background(), CrossOptions{
		Cross:      cs.Cross,
		Folder:     cs.Folder,
		Home:       home,
		Upper:      place.Upper,
		ConfigFile: "~/repos.toml",
		Version:    wire.StoreVersion(),
		Poll:       -1,
		Auto:       -1,
	})

	c.width, c.height = 140, 40
	t.Cleanup(c.Close)
	pump(c, c.loadReg(), 5*time.Second)

	s := crossScreen(c)
	if !strings.Contains(s, "上のフォルダ (dotfiles) もリポジトリですが、直下にリポジトリがあるので横断の画面を開きました") {
		t.Errorf("missing dotfiles upper notice:\n%s", s)
	}
	if !strings.Contains(s, "other") {
		t.Errorf("missing global registered repo:\n%s", s)
	}
	if _, err := os.Lstat(filepath.Join(home, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dotfiles/.git/yugao created: %v", err)
	}
}

func TestCrossRegistryFoldersTOMLOnlyView(t *testing.T) {
	t.Parallel() // (the test's own environment: testenv.New, wire.WithEnv)
	e := testenv.New(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dirA := filepath.Join(base, "orgA")
	dirB := filepath.Join(base, "orgB")
	mkRepoTUI(t, filepath.Join(dirA, "api"))
	mkRepoTUI(t, filepath.Join(dirA, "web"))
	mkRepoTUI(t, filepath.Join(dirB, "docs"))

	foA, err := workspace.New(xdg.ConfigDir(e), dirA)
	if err != nil {
		t.Fatal(err)
	}
	if err := foA.Add([]workspace.Repo{{Name: "api", GitHub: "acme/api"}, {Name: "web", GitHub: "acme/web"}}); err != nil {
		t.Fatal(err)
	}
	foB, err := workspace.New(xdg.ConfigDir(e), dirB)
	if err != nil {
		t.Fatal(err)
	}
	if err := foB.Add([]workspace.Repo{{Name: "docs", GitHub: "acme/docs"}}); err != nil {
		t.Fatal(err)
	}

	foldersPath := filepath.Join(xdg.ConfigDir(e), workspace.FoldersFile)
	beforeFolders, err := os.ReadFile(foldersPath)
	if err != nil {
		t.Fatal(err)
	}
	reposPath := filepath.Join(xdg.ConfigDir(e), workspace.ReposFile)

	home := filepath.Join(base, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	cs, err := wire.OpenCross(context.Background(), home, wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	c := newCrossAll(context.Background(), CrossOptions{
		Cross:      cs.Cross,
		Folder:     cs.Folder,
		Home:       home,
		ConfigFile: "~/repos.toml",
		Version:    wire.StoreVersion(),
		Poll:       -1,
		Auto:       -1,
	})

	c.width, c.height = 140, 40
	t.Cleanup(c.Close)
	pump(c, c.loadReg(), 5*time.Second)

	s := crossScreen(c)
	for _, want := range []string{
		"folders.toml の登録 3 件を使っています (まだ repos.toml はありません)",
		"api",
		"web",
		"docs",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	if _, err := os.Lstat(reposPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("repos.toml was created: %v", err)
	}
	afterFolders, err := os.ReadFile(foldersPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeFolders, afterFolders) {
		t.Errorf("folders.toml changed")
	}
}

func TestCrossRegistryEnglish(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	c := newCrossAll(context.Background(), CrossOptions{
		Lang:       i18n.En,
		ConfigFile: "~/.config/yugao/repos.toml",
		Now:        func() time.Time { return now },
		Poll:       -1,
		Auto:       -1,
	})

	c.width, c.height = 120, 30
	t.Cleanup(c.Close)
	c.regOK = true
	c.reg = app.Registration{
		FromFolders: true,
		Repos: []app.RegisteredRepo{
			{Key: "acme/ghost", Name: "ghost", GitHub: "acme/ghost", Form: app.FormMissing},
			{Key: "/work/infra", Name: "infra", GitHub: "acme/infra", Path: "/work/infra", Form: app.FormBare},
		},
	}
	c.repos["acme/ghost"] = readmodel.CrossRepo{
		Key: "acme/ghost", Name: "ghost", GitHub: "acme/ghost",
		Status: readmodel.CrossMissing, Reason: termsafe.Text(tCrossMissing.In(i18n.En)), ReadAt: now, Worktrees: -1,
	}
	c.repos["/work/infra"] = readmodel.CrossRepo{
		Key: "/work/infra", Name: "infra", GitHub: "acme/infra",
		Status: readmodel.CrossNoData, Reason: "no data", Bare: true, Worktrees: 2, ReadAt: now,
	}
	c.clamp()
	s := crossScreen(c)
	for _, want := range []string{
		"yugao ─ Cross  2 repos (~/.config/yugao/repos.toml)",
		"Using 2 registrations from folders.toml (no repos.toml yet)",
		"not found locally",
		"bare · 2 worktrees",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	moveTo(t, c, "s\x00acme/ghost")
	crossPress(c, "enter")
	if !strings.Contains(crossScreen(c), "fetching with ghq get comes in the next version") {
		t.Errorf("missing English missing enter:\n%s", crossScreen(c))
	}
	moveTo(t, c, "s\x00/work/infra")
	crossPress(c, "enter")
	if !strings.Contains(crossScreen(c), "cannot choose a worktree; open yugao inside a worktree") {
		t.Errorf("missing English bare enter:\n%s", crossScreen(c))
	}
}

func TestCrossRegistrySingleLineSanitizationAndLabelCache(t *testing.T) {
	t.Parallel() // (the view's own state: no environment, no wire)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	c := newCrossAll(context.Background(), CrossOptions{
		Home:       "/home/me",
		Upper:      "up\nper\tdir",
		ConfigFile: "/home/me/.config/\nyugao\t/repos.toml",
		Now:        func() time.Time { return now },
		Poll:       -1,
		Auto:       -1,
	})

	c.width, c.height = 140, 24
	t.Cleanup(c.Close)

	k1 := "/home/me/a\n/dup\t1"
	k2 := "/home/me/b\n/dup\t2"
	c.regOK = true
	c.reg = app.Registration{
		FromFolders: true,
		Unmovable:   app.Unmovable{Unusable: "bad\nline\tentry"},
		Repos: []app.RegisteredRepo{
			{Key: k1, Name: "dup\n1\t", Path: k1, Form: app.FormNormal},
			{Key: k2, Name: "dup\n1\t", Path: k2, Form: app.FormBare},
		},
	}
	c.repos[k1] = readmodel.CrossRepo{Key: k1, Name: "dup\n1\t", Status: readmodel.CrossNoData, ReadAt: now, Worktrees: -1}
	c.repos[k2] = readmodel.CrossRepo{Key: k2, Name: "dup\n1\t", Status: readmodel.CrossNoData, Bare: true, Worktrees: -1, WorktreeNote: "wt\nnote\there", ReadAt: now}
	c.clamp()

	s := crossScreen(c)
	lines := strings.Split(s, "\n")
	if len(lines) != 24 {
		t.Fatalf("got %d lines, want 24:\n%s", len(lines), s)
	}
	if strings.Contains(s, "\t") {
		t.Errorf("screen contains raw tab:\n%s", s)
	}
	for _, want := range []string{"up⟨U+000A⟩per⟨U+0009⟩dir", "bad line entry", "wt note here", "~/a⟨U+000A⟩/dup⟨U+0009⟩1"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing sanitized %q in:\n%s", want, s)
		}
	}

	// Changing c.reg.Repos directly invalidates the cached repoLabels automatically.
	c.reg.Repos = []app.RegisteredRepo{
		{Key: k1, Name: "unique", Path: k1, Form: app.FormNormal},
	}
	if got := c.repoLabel(k1, ""); got != "unique" {
		t.Errorf("repoLabel after direct c.reg mutation = %q, want %q", got, "unique")
	}
}
