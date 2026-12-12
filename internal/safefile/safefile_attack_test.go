//go:build !windows

package safefile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// swapAfterLstat reads path through the same loop as Read, but runs swap between the
// Lstat and the open (the window an attacker has).
func swapAfterLstat(path string, p Policy, swap func(try int)) ([]byte, error) {
	try := 0
	b, _, err := p.read(
		func() (fs.FileInfo, error) {
			fi, err := os.Lstat(path)
			swap(try)
			try++
			return fi, err
		},
		func() (*os.File, error) { return os.OpenFile(path, os.O_RDONLY|openFlags, 0) },
	)
	return b, err
}

func replaceWith(t *testing.T, path string, mk func(tmp string)) {
	t.Helper()
	tmp := path + ".new"
	mk(tmp)
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

func TestAttackSwapAfterLstat(t *testing.T) {
	for _, tc := range []struct {
		name string
		mk   func(t *testing.T, dir, path string) func(string)
		want error
	}{
		{"another file", func(t *testing.T, dir, path string) func(string) {
			return func(tmp string) { write(t, tmp, "evil", 0o600) }
		}, ErrSwapped},
		{"symlink", func(t *testing.T, dir, path string) func(string) {
			return func(tmp string) {
				other := filepath.Join(dir, "other")
				write(t, other, "evil", 0o600)
				if err := os.Symlink(other, tmp); err != nil {
					t.Fatal(err)
				}
			}
		}, ErrSwapped},
		{"fifo", func(t *testing.T, dir, path string) func(string) {
			return func(tmp string) {
				if err := syscall.Mkfifo(tmp, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}, ErrSwapped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "f")
			write(t, path, "good", 0o600)
			done := make(chan error, 1)
			go func() {
				b, err := swapAfterLstat(path, Policy{Max: 10}, func(int) {
					replaceWith(t, path, tc.mk(t, dir, path))
				})
				if err == nil {
					t.Errorf("read %q after a swap", b)
				}
				done <- err
			}()
			select {
			case err := <-done:
				if !errors.Is(err, tc.want) {
					t.Fatalf("err = %v, want %v", err, tc.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the read waited")
			}
		})
	}
}

// Retry: a writer that replaces the file by rename is read once it settles, but a
// file that keeps changing is refused after Retry more tries.
func TestAttackRetry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	write(t, path, "v0", 0o600)
	swaps := 0
	b, err := swapAfterLstat(path, Policy{Max: 10, Retry: 3}, func(try int) {
		if try < 2 {
			swaps++
			replaceWith(t, path, func(tmp string) { write(t, tmp, "v1", 0o600) })
		}
	})
	if err != nil || string(b) != "v1" {
		t.Fatalf("settled: %q, %v", b, err)
	}
	tries := 0
	_, err = swapAfterLstat(path, Policy{Max: 10, Retry: 3}, func(int) {
		tries++
		replaceWith(t, path, func(tmp string) { write(t, tmp, "v2", 0o600) })
	})
	if !errors.Is(err, ErrSwapped) || tries != 4 {
		t.Fatalf("always changing: err = %v after %d looks, want ErrSwapped after 4", err, tries)
	}
	tries = 0
	_, err = swapAfterLstat(path, Policy{Max: 10}, func(int) {
		tries++
		replaceWith(t, path, func(tmp string) { write(t, tmp, "v3", 0o600) })
	})
	if !errors.Is(err, ErrSwapped) || tries != 1 {
		t.Fatalf("no retry: err = %v after %d looks", err, tries)
	}
	// A link is not retried into a read: it is Swapped when it is met at the open and
	// refused as a link when it is met at the look.
	if err := os.Symlink(path, filepath.Join(dir, "l")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Read(filepath.Join(dir, "l"), Policy{Max: 10, Retry: 3}); !errors.Is(err, ErrLink) {
		t.Fatalf("link: %v", err)
	}
}

func TestAttackSizeBoundary(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		n    int
		want error
	}{{0, nil}, {9, nil}, {10, nil}, {11, ErrTooLarge}, {1 << 20, ErrTooLarge}} {
		path := filepath.Join(dir, "f")
		write(t, path, strings.Repeat("a", tc.n), 0o600)
		b, _, err := Read(path, Policy{Max: 10})
		if tc.want == nil && (err != nil || len(b) != tc.n) {
			t.Errorf("%d bytes: %d, %v", tc.n, len(b), err)
		}
		if tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("%d bytes: err = %v", tc.n, err)
		}
		// ReadSeen and ReadIn agree.
		fi, _ := os.Lstat(path)
		if _, _, err := ReadSeen(path, fi, Policy{Max: 10}); (err == nil) != (tc.want == nil) {
			t.Errorf("ReadSeen %d bytes: %v", tc.n, err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := ReadIn(root, "f", Policy{Max: 10}); (err == nil) != (tc.want == nil) {
			t.Errorf("ReadIn %d bytes: %v", tc.n, err)
		}
		root.Close()
	}
}

// A file that grows after it was looked at (size in Lstat within the limit) is still cut.
func TestAttackGrowsAfterLstat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	write(t, path, "ab", 0o600)
	_, err := swapAfterLstat(path, Policy{Max: 4}, func(int) {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(strings.Repeat("x", 100))
		f.Close()
	})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

// Growing by exactly one byte past the limit after the look is TooLarge too.
func TestAttackGrowsByOneByte(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	write(t, path, "abcd", 0o600)
	_, err := swapAfterLstat(path, Policy{Max: 4}, func(int) {
		f, _ := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
		f.WriteString("e")
		f.Close()
	})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestAttackNULBoundary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	for _, body := range []string{"\x00", "abc\x00", "\x00abc", "ab\x00c"} {
		write(t, path, body, 0o600)
		if _, _, err := Read(path, Policy{Max: 10, NoNUL: true}); !errors.Is(err, ErrNUL) {
			t.Errorf("%q: %v", body, err)
		}
		if _, _, err := Read(path, Policy{Max: 10}); err != nil {
			t.Errorf("%q without NoNUL: %v", body, err)
		}
	}
	// A NUL past the limit is TooLarge, not read.
	write(t, path, strings.Repeat("a", 10)+"\x00", 0o600)
	if _, _, err := Read(path, Policy{Max: 10, NoNUL: true}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("NUL past the limit: %v", err)
	}
}

func TestAttackOwnerAndWritable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	write(t, path, "x", 0o600)
	other := func(fi fs.FileInfo) bool { return OwnedBy(fi, os.Getuid()+1) }
	if _, _, err := Read(path, Policy{Max: 5, Owner: other}); !errors.Is(err, ErrNotMine) {
		t.Errorf("Read: %v", err)
	}
	fi, _ := os.Lstat(path)
	if _, _, err := ReadSeen(path, fi, Policy{Max: 5, Owner: other}); !errors.Is(err, ErrNotMine) {
		t.Errorf("ReadSeen: %v", err)
	}
	root, _ := os.OpenRoot(dir)
	defer root.Close()
	if _, _, err := ReadIn(root, "f", Policy{Max: 5, Owner: other}); !errors.Is(err, ErrNotMine) {
		t.Errorf("ReadIn: %v", err)
	}
	for _, m := range []fs.FileMode{0o620, 0o602, 0o660, 0o666} {
		write(t, path, "x", m)
		if _, _, err := Read(path, Policy{Max: 5, NoGroupWrite: true}); !errors.Is(err, ErrWritable) {
			t.Errorf("%v: %v", m, err)
		}
	}
	for _, m := range []fs.FileMode{0o600, 0o640, 0o644, 0o604} {
		write(t, path, "x", m)
		if _, _, err := Read(path, Policy{Max: 5, NoGroupWrite: true}); err != nil {
			t.Errorf("%v: %v", m, err)
		}
	}
}

// ReadSeen must refuse a file whose attributes changed since it was seen: the check is
// on the opened file, not only on what the caller saw.
func TestAttackReadSeenChecksTheOpenedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	write(t, path, "ab", 0o600)
	seen, _ := os.Lstat(path)
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadSeen(path, seen, Policy{Max: 5, NoGroupWrite: true}); !errors.Is(err, ErrWritable) {
		t.Errorf("mode changed: %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	f.WriteString("cdefgh")
	f.Close()
	if _, _, err := ReadSeen(path, seen, Policy{Max: 5}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("grown: %v", err)
	}
	// A seen link / folder is refused without opening.
	l := filepath.Join(dir, "l")
	os.Symlink(path, l)
	ls, _ := os.Lstat(l)
	if _, _, err := ReadSeen(l, ls, Policy{Max: 5}); !errors.Is(err, ErrLink) {
		t.Errorf("seen link: %v", err)
	}
	ds, _ := os.Lstat(dir)
	if _, _, err := ReadSeen(dir, ds, Policy{Max: 5}); !errors.Is(err, ErrNotRegular) {
		t.Errorf("seen folder: %v", err)
	}
}

func TestAttackMaxUnsetPanics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	write(t, path, "", 0o600)
	defer func() {
		if recover() == nil {
			t.Fatal("a Policy without Max did not stop")
		}
	}()
	Read(path, Policy{})
}

// ReadIn does not leave the root through a link or "..".
func TestAttackReadInStaysInRoot(t *testing.T) {
	top := t.TempDir()
	root := filepath.Join(top, "root")
	os.Mkdir(root, 0o700)
	write(t, filepath.Join(top, "secret"), "s", 0o600)
	os.Symlink(filepath.Join(top, "secret"), filepath.Join(root, "l"))
	r, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, name := range []string{"l", "../secret"} {
		if b, _, err := ReadIn(r, name, Policy{Max: 5}); err == nil {
			t.Errorf("%s: read %q", name, b)
		}
	}
	// A FIFO in the root is refused at once.
	if err := syscall.Mkfifo(filepath.Join(root, "p"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, _, err := ReadIn(r, "p", Policy{Max: 5}); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, ErrNotRegular) {
			t.Errorf("fifo: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReadIn waited on a FIFO")
	}
}

// FollowLink: a link at the path is followed once; a link in the target is not.
func TestAttackFollowLink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	write(t, real, "ok", 0o600)
	l1 := filepath.Join(dir, "l1")
	os.Symlink(real, l1)
	// A dangling link is a system error, not a read.
	if _, _, err := Read(filepath.Join(dir, "none"), Policy{Max: 5, FollowLink: true}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	// A link to a FIFO is refused at once.
	fifo := filepath.Join(dir, "fifo")
	syscall.Mkfifo(fifo, 0o600)
	lf := filepath.Join(dir, "lf")
	os.Symlink(fifo, lf)
	done := make(chan error, 1)
	go func() { _, _, err := Read(lf, Policy{Max: 5, FollowLink: true}); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, ErrNotRegular) {
			t.Errorf("link to FIFO: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waited on the FIFO a link leads to")
	}
	// A link to a folder is refused.
	if _, _, err := Read(dir, Policy{Max: 5, FollowLink: true}); !errors.Is(err, ErrNotRegular) {
		t.Errorf("folder: %v", err)
	}
	// Without FollowLink the same link is refused.
	if _, _, err := Read(l1, Policy{Max: 5}); !errors.Is(err, ErrLink) {
		t.Errorf("no FollowLink: %v", err)
	}
	// A link that is put at the resolved path after it was resolved is not followed.
	b, err := swapAfterLstat(real, Policy{Max: 5}, func(int) {
		replaceWith(t, real, func(tmp string) { os.Symlink(filepath.Join(dir, "other"), tmp) })
	})
	if err == nil {
		t.Errorf("read %q through a link put after the resolve", b)
	}
}

func TestAttackWithin(t *testing.T) {
	sep := string(filepath.Separator)
	base := filepath.Join(sep+"a", "b")
	for _, tc := range []struct {
		p, dir string
		want   bool
	}{
		{base + sep, base, true},
		{filepath.Join(base, "c", "..", "d"), base, true},
		{filepath.Join(base, "c", "..", ".."), base, false},
		{filepath.Join(base, "..c", "d"), base, true},
		{filepath.Join(base, "..."), base, true},
		{base + "x", base, false},
		{sep, base, false},
		{base, sep, true},
		{filepath.Join(sep+"a", "B", "c"), base, within_ci()},
		{filepath.Join(sep+"a", "B"), base, within_ci()},
	} {
		if got := Within(tc.p, tc.dir); got != tc.want {
			t.Errorf("Within(%q, %q) = %v, want %v", tc.p, tc.dir, got, tc.want)
		}
	}
}

// within_ci is whether names are compared without case on this system (macOS).
func within_ci() bool { return foldPaths }

func TestAttackUnder(t *testing.T) {
	top := t.TempDir()
	real := filepath.Join(top, "real", "sub")
	os.MkdirAll(real, 0o700)
	outside := t.TempDir()
	// A link inside top to a folder outside is not under top.
	os.Symlink(outside, filepath.Join(top, "esc"))
	tfi, _ := os.Stat(top)
	if Under(filepath.Join(top, "esc"), tfi) {
		t.Error("a link out of top is under it")
	}
	// A link from outside to a folder inside top is.
	l := filepath.Join(outside, "in")
	os.Symlink(real, l)
	if !Under(l, tfi) {
		t.Error("a link to a folder in top is not under it")
	}
	// A missing path is not under.
	if Under(filepath.Join(top, "none"), tfi) {
		t.Error("a missing path is under")
	}
	// A sibling with the top's name as a prefix is not under.
	sib := top + "x"
	os.Mkdir(sib, 0o700)
	defer os.Remove(sib)
	if Under(sib, tfi) {
		t.Error("a sibling is under")
	}
}
