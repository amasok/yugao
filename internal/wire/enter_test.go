package wire

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Where `yugao` starts (openspec/changes/archive/2026-12-05-cross-repo-view design.md 2 章, 11 章 の「起動」)
// and the way into a registered repository (8.4).

func mkRepo(t *testing.T, dir string) {
	t.Helper()
	// git の利用者の名前とメールなどを決める (CI には git の設定がない)。
	gitfixture.Env(t)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := gitfixture.At(t, dir)
	r.Git("init", "-q", "-b", "main")
	r.Write("README", "x\n")
	r.Commit("init")
}

func TestLocate(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	// In a repository: its screen.
	if p, err := Locate(ctx, r.Dir, WithEnv(tenv(t))); err != nil || p.Cross {
		t.Errorf("Locate(repo) = %+v, %v", p, err)
	}
	// Outside any: the view.
	out, _ := filepath.EvalSymlinks(t.TempDir())
	if p, err := Locate(ctx, out, WithEnv(tenv(t))); err != nil || !p.Cross || p.Folder != out || p.Upper != "" {
		t.Errorf("Locate(outside) = %+v, %v", p, err)
	}
	// Under a repository, a folder with repositories right under it: the view, and the
	// repository above gets no store.
	org := filepath.Join(r.Dir, "org")
	mkRepo(t, filepath.Join(org, "api"))
	if p, err := Locate(ctx, org, WithEnv(tenv(t))); err != nil || !p.Cross || p.Folder != org || p.Upper != "repo" {
		t.Errorf("Locate(org under a repo) = %+v, %v", p, err)
	}
	// Under a repository, a folder without: the repository above, as before.
	plain := filepath.Join(r.Dir, "plain")
	if err := os.Mkdir(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	if p, err := Locate(ctx, plain, WithEnv(tenv(t))); err != nil || p.Cross {
		t.Errorf("Locate(plain under a repo) = %+v, %v", p, err)
	}
	if _, err := os.Lstat(filepath.Join(r.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the repository above got .git/yugao: %v", err)
	}
	// A bare repository: the error, no view.
	bare := filepath.Join(filepath.Dir(r.Dir), "bare.git")
	r.Git("clone", "-q", "--bare", r.Dir, bare)
	if p, err := Locate(ctx, bare, WithEnv(tenv(t))); !errors.Is(err, gitrepo.ErrBare) || p.Cross {
		t.Errorf("Locate(bare) = %+v, %v", p, err)
	}
	// No git: the error, no view.
	setVar(t, "PATH", "")
	if p, err := Locate(ctx, out, WithEnv(tenv(t))); err == nil || p.Cross {
		t.Errorf("Locate(no git) = %+v, %v", p, err)
	}
}

// What the way in says when it fails (design.md 8.5 の「失敗したとき」).
func TestEnterErrorWords(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	cs, err := OpenCross(ctx, filepath.Dir(r.Dir), WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		migrating bool
		err       error
		want      string
	}{
		{true, &store.MigrateError{Reached: 4, Step: 6, Backup: "yugao-v4-x.db", Err: errors.New("boom")},
			"api を移せませんでした: 移行 6 で失敗しました (boom)。版 4 のままで、何も移していません。移す前の写しは backups/yugao-v4-x.db です"},
		{true, store.ErrBusy, "api はほかの yugao が使っています。しばらくしてからもう一度"},
		{true, store.ErrVersionChanged, "api の版が変わりました。何も変えていません"},
		{true, fmt.Errorf("%w: %w", store.ErrBackup, errors.New("disk full")), "api を移せませんでした: 写しを作れません (disk full)。何も変えていません"},
		{false, store.ErrNoData, "api を開けませんでした: データがありません (作りません)"},
		{false, ErrOtherCommonDir, "api を開けませんでした: " + ErrOtherCommonDir.Error()},
	} {
		if got := cs.EnterError("api", tc.migrating, tc.err); got != tc.want {
			t.Errorf("EnterError(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

// The way in opens only the store of the .git the view read, without making or migrating
// it (design.md 8.4).
func TestOpenWithCommonDirAndWithoutMigrate(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	child := filepath.Join(r.Dir, "org", "api")
	mkRepo(t, child)
	common, err := filepath.EvalSymlinks(filepath.Join(child, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	// No store: not made.
	if _, err := Open(ctx, child, WithEnv(tenv(t)), WithCommonDir(foundCommon(common)), WithoutMigrate()); !errors.Is(err, store.ErrNoData) {
		t.Errorf("Open(no store) = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(common, "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".git/yugao made: %v", err)
	}
	// Another common directory than the one read: refused before any store is opened.
	other, err := filepath.EvalSymlinks(filepath.Join(r.Dir, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, child, WithEnv(tenv(t)), WithCommonDir(foundCommon(other))); !errors.Is(err, ErrOtherCommonDir) {
		t.Errorf("Open(other common) = %v", err)
	}
	// .git made a link to another repository's .git after it was checked (Repo gives it
	// unresolved): git resolves the link, and the other repository's store is not opened.
	if err := os.Rename(filepath.Join(child, ".git"), filepath.Join(child, "git.real")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(child, ".git")); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, child, WithEnv(tenv(t)), WithCommonDir(foundCommon(filepath.Join(child, ".git"))), WithoutMigrate()); !errors.Is(err, ErrOtherCommonDir) {
		t.Errorf("Open(.git made a link) = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(other, "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the other repository got .git/yugao: %v", err)
	}
	os.Remove(filepath.Join(child, ".git"))
	if err := os.Rename(filepath.Join(child, "git.real"), filepath.Join(child, ".git")); err != nil {
		t.Fatal(err)
	}
	// .git taken away after it was read: git finds the repository above, which is refused
	// and gets no store.
	if err := os.RemoveAll(filepath.Join(child, ".git")); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, child, WithEnv(tenv(t)), WithCommonDir(foundCommon(common))); !errors.Is(err, ErrOtherCommonDir) {
		t.Errorf("Open(.git taken away) = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(r.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the repository above got .git/yugao: %v", err)
	}
}
