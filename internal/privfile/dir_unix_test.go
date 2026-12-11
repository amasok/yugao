// Written from asagao's internal/privfile/dir_unix_test.go and exchange_attack_unix_test.go
// (what the shared folder uses).

//go:build unix

package privfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

var (
	exName   = i18n.New("交換のフォルダ", "the exchange folder")
	exAdvice = i18n.New("専用のフォルダを作ってください", "make a folder only for it")
	exCalled = Called{Name: exName, Advice: exAdvice}
)

// outDir is a fresh folder for OpenDirAs: 0700, under the test's temporary folder.
func outDir(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

func exchange(t *testing.T) (*Dir, string) {
	t.Helper()
	p := outDir(t)
	d, err := OpenDirAs(p, nil, exCalled, os.Getenv("HOME"))
	if err != nil {
		t.Fatal(err)
	}
	return d, p
}

func TestOpenDirAsRefuses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	own := filepath.Join(t.TempDir(), "yugao-config")
	_ = os.MkdirAll(filepath.Join(own, "sub"), 0o700)
	hidden := filepath.Join(t.TempDir(), ".claude")
	_ = os.Mkdir(hidden, 0o700)
	inHidden := filepath.Join(t.TempDir(), ".config", "gcloud") // a tool's keys
	_ = os.MkdirAll(inHidden, 0o700)
	library := filepath.Join(home, "Library", "Application Support", "x")
	_ = os.MkdirAll(library, 0o700)
	gw, ow := outDir(t), outDir(t)
	_ = os.Chmod(gw, 0o770)
	_ = os.Chmod(ow, 0o707)
	repo := outDir(t)
	_ = os.Mkdir(filepath.Join(repo, ".git"), 0o700)
	file := filepath.Join(t.TempDir(), "f.md")
	_ = os.WriteFile(file, nil, 0o600)
	for name, p := range map[string]string{
		"root": "/", "home": home, "above home": filepath.Dir(home), "own": own, "in own": filepath.Join(own, "sub"),
		"hidden": hidden, "in a hidden folder": inHidden, "Library": library, "g+w": gw, "o+w": ow, ".git": repo, "a file": file, "missing": filepath.Join(home, "none"),
	} {
		_, err := OpenDirAs(p, []string{own}, exCalled, os.Getenv("HOME"))
		if err == nil {
			t.Errorf("%s (%s): accepted", name, p)
		} else if !strings.Contains(err.Error(), "交換のフォルダ") {
			t.Errorf("%s: the folder is not called as told: %v", name, err)
		}
	}
	// a link to the home folder is the home folder
	link := filepath.Join(t.TempDir(), "link")
	_ = os.Symlink(home, link)
	if _, err := OpenDirAs(link, nil, exCalled, os.Getenv("HOME")); err == nil {
		t.Error("a link to home: accepted")
	}
	d, err := OpenDirAs(outDir(t), []string{own}, exCalled, os.Getenv("HOME"))
	if err != nil {
		t.Fatalf("a fresh folder: %v", err)
	}
	if !filepath.IsAbs(d.Path()) {
		t.Errorf("path %q", d.Path())
	}
}

func TestOpenDirAsRemovesTemps(t *testing.T) {
	d := outDir(t)
	tmp := filepath.Join(d, TempPrefix+"left")
	_ = os.WriteFile(tmp, []byte("x"), 0o600)
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(tmp, old, old)
	young := filepath.Join(d, TempPrefix+"writing") // another yugao's write going on
	_ = os.WriteFile(young, []byte("x"), 0o600)
	keep := filepath.Join(d, "keep.md")
	_ = os.WriteFile(keep, []byte("x"), 0o600)
	_ = os.Chtimes(keep, old, old)
	asagaos := filepath.Join(d, ".asagao-tmp-left") // not yugao's
	_ = os.WriteFile(asagaos, []byte("x"), 0o600)
	_ = os.Chtimes(asagaos, old, old)
	if _, err := OpenDirAs(d, nil, exCalled, os.Getenv("HOME")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(tmp); err == nil {
		t.Error("the stale temporary file is left")
	}
	for _, p := range []string{young, keep, asagaos} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s was removed", filepath.Base(p))
		}
	}
}

func TestCreateMode0600AndNoOverwrite(t *testing.T) {
	d, p := exchange(t)
	if err := d.Create("a.md", []byte("one")); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(filepath.Join(p, "a.md"))
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if err := d.Create("a.md", []byte("two")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("err %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(p, "a.md")); string(b) != "one" {
		t.Errorf("overwritten: %q", b)
	}
	// a symlink in the name is not written through
	outside := filepath.Join(t.TempDir(), "victim")
	_ = os.Symlink(outside, filepath.Join(p, "l.md"))
	if err := d.Create("l.md", []byte("x")); err == nil {
		t.Error("created over a symlink")
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("wrote through the symlink")
	}
	if m, _ := filepath.Glob(filepath.Join(p, TempPrefix+"*")); len(m) > 0 {
		t.Errorf("temporary files left: %v", m)
	}
}

func TestErrMovedWhenFolderReplaced(t *testing.T) {
	d, p := exchange(t)
	if err := os.Rename(p, p+"-moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(p, "x.md"), []byte("fake"), 0o600)
	if err := d.Create("q.md", []byte("x")); !errors.Is(err, ErrMoved) {
		t.Errorf("Create %v", err)
	}
	if _, _, err := d.ReadFile("x.md", 100); !errors.Is(err, ErrMoved) {
		t.Errorf("ReadFile %v", err)
	}
	if _, err := d.Lstat("x.md"); !errors.Is(err, ErrMoved) {
		t.Errorf("Lstat %v", err)
	}
	if err := d.Remove("x.md"); !errors.Is(err, ErrMoved) {
		t.Errorf("Remove %v", err)
	}
	if _, err := d.Sweep(func(string) bool { return true }, time.Now().Add(time.Hour)); !errors.Is(err, ErrMoved) {
		t.Errorf("Sweep %v", err)
	}
	if _, err := os.Stat(filepath.Join(p, "x.md")); err != nil {
		t.Error("removed from the new folder")
	}
	if _, err := os.Stat(filepath.Join(p, "q.md")); err == nil {
		t.Error("written into the new folder")
	}
}

func TestReadFileMaxPlusOne(t *testing.T) {
	d, p := exchange(t)
	_ = os.WriteFile(filepath.Join(p, "b.md"), []byte(strings.Repeat("a", 50)), 0o600)
	b, _, err := d.ReadFile("b.md", 10)
	if err != nil || len(b) != 11 {
		t.Errorf("%d %v", len(b), err)
	}
	b, _, _ = d.ReadFile("b.md", 50)
	if len(b) != 50 {
		t.Errorf("exact: %d", len(b))
	}
}
