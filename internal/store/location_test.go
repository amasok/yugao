//go:build !windows

package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// common is a stand-in for a repository's common directory.
func common(t testing.TB) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func openInRepo(t *testing.T, c string) (*Store, error) {
	t.Helper()
	s, err := OpenInRepo(context.Background(), foundAt(c))
	if err == nil {
		t.Cleanup(func() { s.Close() })
	}
	return s, err
}

func wantRefused(t *testing.T, c, part string) {
	t.Helper()
	if _, err := openInRepo(t, c); err == nil || !strings.Contains(err.Error(), part) {
		t.Errorf("OpenInRepo = %v, want an error with %q", err, part)
	}
}

func TestOpenInRepoMakesPrivateStore(t *testing.T) {
	t.Parallel()
	c := common(t)
	s, err := openInRepo(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if s.Path() != Path(c) {
		t.Errorf("Path = %q", s.Path())
	}
	if fi, _ := os.Stat(filepath.Join(c, DirName)); fi.Mode().Perm() != 0o700 {
		t.Errorf("yugao/ mode = %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(Path(c)); fi.Mode().Perm() != 0o600 {
		t.Errorf("yugao.db mode = %v", fi.Mode().Perm())
	}
	if userVersion(t, s) != len(migrations) {
		t.Errorf("user_version = %d", userVersion(t, s))
	}
	s.Close()
	// Opened again, the same store.
	if _, err := openInRepo(t, c); err != nil {
		t.Fatal(err)
	}
}

// spec: store の置き場所がシンボリックリンク
func TestOpenInRepoRefusesSymlinkedDir(t *testing.T) {
	t.Parallel()
	c := common(t)
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(c, DirName)); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, c, "シンボリックリンクなので開きません")
	if entries, _ := os.ReadDir(target); len(entries) != 0 {
		t.Errorf("wrote into the link's target: %v", entries)
	}
}

func TestOpenInRepoRefusesSymlinkedFiles(t *testing.T) {
	t.Parallel()
	for _, name := range []string{FileName, FileName + "-wal", FileName + "-shm"} {
		t.Run(name, func(t *testing.T) {
			c := common(t)
			dir := filepath.Join(c, DirName)
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if name != FileName {
				if err := os.WriteFile(filepath.Join(dir, FileName), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			target := filepath.Join(t.TempDir(), "elsewhere")
			if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			wantRefused(t, c, "シンボリックリンクなので開きません")
			if _, err := os.Lstat(target); err == nil {
				t.Error("made the link's target")
			}
		})
	}
}

// spec: 権限が広い
func TestOpenInRepoRefusesWideDir(t *testing.T) {
	t.Parallel()
	c := common(t)
	if err := os.Mkdir(filepath.Join(c, DirName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(c, DirName), 0o755); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, c, "権限が広すぎます (0700 にしてください)")
}

func TestOpenInRepoRefusesGroupWritableCommonDir(t *testing.T) {
	t.Parallel()
	c := common(t)
	if err := os.Chmod(c, 0o775); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, c, "グループかほかの人が書けるので開きません")
	if _, err := os.Lstat(filepath.Join(c, DirName)); err == nil {
		t.Error("made yugao/ in a shared common directory")
	}
}

func TestOpenInRepoRefusesOtherOwner(t *testing.T) {
	t.Parallel()
	c := common(t)
	if _, err := openInRepo(t, c); err != nil { // made by "me"
		t.Fatal(err)
	}
	o := osOpening()
	o.uid++
	if _, err := o.openRepoStore(context.Background(), foundAt(c), false); err == nil || !strings.Contains(err.Error(), "持ち主が今の利用者ではない") {
		t.Errorf("OpenInRepo = %v, want an error of the owner", err)
	}
}

func TestOpenInRepoRefusesNonRegularDB(t *testing.T) {
	t.Parallel()
	c := common(t)
	dir := filepath.Join(c, DirName)
	if err := os.MkdirAll(filepath.Join(dir, FileName), 0o700); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, c, "普通のファイルではない")
}

// A store file made wider than 0600 (by hand) is made 0600 again.
func TestOpenInRepoNarrowsWideFile(t *testing.T) {
	t.Parallel()
	c := common(t)
	dir := filepath.Join(c, DirName)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, FileName), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := openInRepo(t, c); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(Path(c)); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
}
