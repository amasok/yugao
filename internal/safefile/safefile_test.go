package safefile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

// TestMain keeps the tests away from the user's own folders.
func TestMain(m *testing.M) { testguard.Main(m) }

func write(t *testing.T, path, body string, mode fs.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestReadAPlainFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	write(t, p, "hello", 0o600)
	b, fi, err := Read(p, Policy{Max: 5, Owner: OwnedByMe, NoGroupWrite: true, NoNUL: true})
	if err != nil || string(b) != "hello" || fi == nil || fi.Size() != 5 {
		t.Fatalf("Read = %q, %v, %v", b, fi, err)
	}
}

func TestReadRefuses(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain")
	write(t, plain, "hello", 0o600)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(plain, link); err != nil {
		t.Skip("no symlink:", err)
	}
	nulf := filepath.Join(dir, "nul")
	write(t, nulf, "a\x00b", 0o600)
	open := filepath.Join(dir, "open")
	write(t, open, "x", 0o666)
	mine := Policy{Max: 5}
	for _, tc := range []struct {
		name string
		path string
		p    Policy
		want error
	}{
		{"link", link, mine, ErrLink},
		{"folder", dir, mine, ErrNotRegular},
		{"too large", plain, Policy{Max: 4}, ErrTooLarge},
		{"nul", nulf, Policy{Max: 5, NoNUL: true}, ErrNUL},
		{"another user's", plain, Policy{Max: 5, Owner: func(fi fs.FileInfo) bool { return OwnedBy(fi, os.Getuid()+1) }}, ErrNotMine},
		{"missing", filepath.Join(dir, "none"), mine, fs.ErrNotExist},
	} {
		if _, _, err := Read(tc.path, tc.p); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	if runtime.GOOS != "windows" {
		if _, _, err := Read(open, Policy{Max: 5, NoGroupWrite: true}); !errors.Is(err, ErrWritable) {
			t.Errorf("writable: err = %v", err)
		}
	}
	// The caller's errors are given back instead.
	mineErr := errors.New("mine")
	if _, _, err := Read(link, Policy{Max: 5, Errors: Errors{Link: mineErr}}); err != mineErr {
		t.Errorf("Errors.Link: err = %v", err)
	}
}

func TestFollowLinkReadsTheTarget(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain")
	write(t, plain, "hello", 0o600)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(plain, link); err != nil {
		t.Skip("no symlink:", err)
	}
	b, _, err := Read(link, Policy{Max: 5, FollowLink: true})
	if err != nil || string(b) != "hello" {
		t.Fatalf("Read = %q, %v", b, err)
	}
}

// A file put in place of the one looked at is Swapped.
func TestReadSeenRefusesAnotherFile(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, a, "a", 0o600)
	write(t, b, "b", 0o600)
	fa, err := os.Lstat(a)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadSeen(b, fa, Policy{Max: 5}); !errors.Is(err, ErrSwapped) {
		t.Fatalf("err = %v, want ErrSwapped", err)
	}
	if got, _, err := ReadSeen(a, fa, Policy{Max: 5}); err != nil || string(got) != "a" {
		t.Fatalf("ReadSeen = %q, %v", got, err)
	}
}

func TestReadIn(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "f"), "hi", 0o600)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if b, _, err := ReadIn(root, "f", Policy{Max: 2}); err != nil || string(b) != "hi" {
		t.Fatalf("ReadIn = %q, %v", b, err)
	}
	if _, _, err := ReadIn(root, "f", Policy{Max: 1}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func TestWithin(t *testing.T) {
	sep := string(filepath.Separator)
	base := filepath.Join(sep+"a", "b")
	for _, tc := range []struct {
		p    string
		want bool
	}{
		{base, true},
		{filepath.Join(base, "c"), true},
		{filepath.Join(base, "..c"), true},
		{filepath.Join(sep+"a", "bc"), false},
		{sep + "a", false},
		{filepath.Join(base, "..", "x"), false},
	} {
		if got := Within(tc.p, base); got != tc.want {
			t.Errorf("Within(%q, %q) = %v, want %v", tc.p, base, got, tc.want)
		}
	}
}

func TestUnder(t *testing.T) {
	top := t.TempDir()
	in := filepath.Join(top, "x", "y")
	if err := os.MkdirAll(in, 0o700); err != nil {
		t.Fatal(err)
	}
	tfi, err := os.Stat(top)
	if err != nil {
		t.Fatal(err)
	}
	if !Under(in, tfi) || !Under(top, tfi) {
		t.Fatal("a folder in top is not under it")
	}
	ifi, err := os.Stat(in)
	if err != nil {
		t.Fatal(err)
	}
	if Under(top, ifi) {
		t.Fatal("top is under a folder in it")
	}
}
