//go:build !windows

package store

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// openWithin opens the store and fails the test if it blocks (a FIFO would block a read):
// for the tests of special files, which are refused before SQLite opens anything, so
// that the wall clock it is held to does not depend on the machine's load.
func openWithin(t *testing.T, c string) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- openClose(osOpening(), c) }()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("OpenInRepo blocked")
		return nil
	}
}

// openClose opens the store with o (osOpening, or a test's user or hooks) as OpenInRepo
// does, closes it, and says how the opening ended. It is not held to a wall clock: a store
// it opens may be made and migrated, which takes seconds on a loaded machine (#149), and
// an opening that hangs is caught by go test's -timeout, with every goroutine's stack.
func openClose(o *opening, c string) error {
	s, err := o.openRepoStore(ctx, foundAt(c), false)
	if err == nil {
		s.Close()
	}
	return err
}

func yugaoDir(t *testing.T, c string) string {
	t.Helper()
	dir := filepath.Join(c, DirName)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The common directory itself is a link, a file, or missing.
func TestAttackCommonDirIsNotADirectory(t *testing.T) {
	t.Parallel()
	real := common(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := openClose(osOpening(), link); err == nil {
		t.Error("opened through a symbolic link as the common directory")
	}
	if _, err := os.Lstat(filepath.Join(real, DirName)); err == nil {
		t.Error("made yugao/ behind the link")
	}
	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, nil, 0o600)
	if err := openClose(osOpening(), file); err == nil {
		t.Error("opened a file as the common directory")
	}
	if err := openClose(osOpening(), filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("opened a missing common directory")
	}
}

// yugao/ is a regular file.
func TestAttackYugaoIsAFile(t *testing.T) {
	t.Parallel()
	c := common(t)
	if err := os.WriteFile(filepath.Join(c, DirName), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := openClose(osOpening(), c); err == nil {
		t.Error("opened with yugao a file")
	}
}

// A FIFO, a socket or a directory as yugao.db, -wal or -shm: refused, without blocking.
func TestAttackSpecialFilesAsStoreFiles(t *testing.T) {
	t.Parallel()
	for _, name := range []string{FileName, FileName + "-wal", FileName + "-shm"} {
		for _, kind := range []string{"fifo", "dir"} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				c := common(t)
				dir := yugaoDir(t, c)
				if name != FileName {
					os.WriteFile(filepath.Join(dir, FileName), nil, 0o600)
				}
				p := filepath.Join(dir, name)
				switch kind {
				case "fifo":
					if err := syscall.Mkfifo(p, 0o600); err != nil {
						t.Fatal(err)
					}
				case "dir":
					if err := os.Mkdir(p, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				if err := openWithin(t, c); err == nil {
					t.Error("opened")
				}
			})
		}
	}
}

// A dangling link as yugao.db is not written through (O_CREATE would make its target).
func TestAttackDanglingSymlinkDB(t *testing.T) {
	t.Parallel()
	c := common(t)
	dir := yugaoDir(t, c)
	target := filepath.Join(t.TempDir(), "victim")
	if err := os.Symlink(target, filepath.Join(dir, FileName)); err != nil {
		t.Fatal(err)
	}
	if err := openClose(osOpening(), c); err == nil {
		t.Error("opened")
	}
	if _, err := os.Lstat(target); err == nil {
		t.Error("made the link's target")
	}
}

// A link to a real store file of the user's (a swap to another repository's store) is refused too.
func TestAttackSymlinkToOtherStore(t *testing.T) {
	t.Parallel()
	other := common(t)
	s, err := OpenInRepo(ctx, foundAt(other))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	c := common(t)
	dir := yugaoDir(t, c)
	if err := os.Symlink(Path(other), filepath.Join(dir, FileName)); err != nil {
		t.Fatal(err)
	}
	if err := openClose(osOpening(), c); err == nil {
		t.Error("opened another repository's store through a link")
	}
}

// yugao.db, -wal or -shm with another name elsewhere (a hard link, #63) is refused, and
// the file is left as it was.
func TestAttackHardLinkedStoreFiles(t *testing.T) {
	t.Parallel()
	for _, name := range []string{FileName, FileName + "-wal", FileName + "-shm"} {
		t.Run(name, func(t *testing.T) {
			c := common(t)
			if err := openClose(osOpening(), c); err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(c, DirName, name)
			if name != FileName {
				// Closing the store removed them: an empty one is what SQLite leaves too.
				if err := os.WriteFile(p, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Link(p, filepath.Join(t.TempDir(), "elsewhere")); err != nil {
				t.Fatal(err)
			}
			before, _ := os.ReadFile(p)
			if err := openClose(osOpening(), c); err == nil || !strings.Contains(err.Error(), "ハードリンク") {
				t.Errorf("err = %v, want one of a hard link", err)
			}
			if after, _ := os.ReadFile(p); string(after) != string(before) {
				t.Error("the linked file changed")
			}
		})
	}
}

// A hard link to yugao.db made between the checks and the open is found by the check after
// opening.
func TestAttackHardLinkMadeWhileOpening(t *testing.T) {
	t.Parallel()
	c := common(t)
	if err := openClose(osOpening(), c); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	o := osOpening()
	o.open = func() { os.Link(Path(c), elsewhere) }
	if err := openClose(o, c); err == nil {
		t.Error("opened with a hard link made while opening")
	}
}

// Who may write the common directory: only the owner may.
func TestAttackCommonDirModes(t *testing.T) {
	t.Parallel()
	for mode, ok := range map[os.FileMode]bool{
		0o700: true, 0o750: true, 0o755: true, 0o705: true,
		0o770: false, 0o775: false, 0o720: false, 0o702: false, 0o707: false, 0o777: false, 0o757: false,
	} {
		c := common(t)
		if err := os.Chmod(c, mode); err != nil {
			t.Fatal(err)
		}
		err := openClose(osOpening(), c)
		if ok && err != nil {
			t.Errorf("mode %o refused: %v", mode, err)
		}
		if !ok && err == nil {
			t.Errorf("mode %o accepted", mode)
		}
		os.Chmod(c, 0o700)
	}
}

// A yugao/ that others can enter, or only read, is refused; so is one the owner cannot use.
func TestAttackYugaoDirModes(t *testing.T) {
	t.Parallel()
	for mode, ok := range map[os.FileMode]bool{0o700: true, 0o710: false, 0o701: false, 0o750: false, 0o755: false, 0o777: false} {
		c := common(t)
		dir := yugaoDir(t, c)
		os.Chmod(dir, mode)
		err := openClose(osOpening(), c)
		if ok && err != nil {
			t.Errorf("mode %o refused: %v", mode, err)
		}
		if !ok && err == nil {
			t.Errorf("mode %o accepted", mode)
		}
		os.Chmod(dir, 0o700)
	}
}

// Another owner for yugao/ alone, or for the database file alone.
func TestAttackOtherOwnerOfEachPart(t *testing.T) {
	t.Parallel()
	c := common(t)
	if err := openClose(osOpening(), c); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(c)
	mine := int(st.Sys().(*syscall.Stat_t).Uid)
	o := osOpening()
	// The common directory is the first thing checked: anything but its owner is refused,
	// and nothing in it is touched.
	before, _ := os.ReadFile(Path(c))
	o.uid = mine + 1
	if err := openClose(o, c); err == nil {
		t.Error("opened another user's store")
	}
	after, _ := os.ReadFile(Path(c))
	if string(before) != string(after) {
		t.Error("the other user's store was changed")
	}
	o.uid = mine
	if err := openClose(o, c); err != nil {
		t.Errorf("the owner is refused: %v", err)
	}
}

// Many processes start at the same moment on a repository with no store yet. They wait
// for the one that migrates as long as the test runs (heldBusy), whatever the load.
func TestAttackConcurrentFirstOpen(t *testing.T) {
	c := common(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- openClose(heldBusy(t), c)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("open: %v", err)
		}
	}
}

// What the store made is 0700 / 0600 even under a loose umask.
func TestAttackLooseUmask(t *testing.T) {
	old := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(old) })
	c := common(t)
	if err := openClose(osOpening(), c); err != nil {
		t.Fatal(err)
	}
	di, _ := os.Stat(filepath.Join(c, DirName))
	fi, _ := os.Stat(Path(c))
	if di.Mode().Perm() != 0o700 || fi.Mode().Perm() != 0o600 {
		t.Errorf("modes = %o, %o", di.Mode().Perm(), fi.Mode().Perm())
	}
	for _, s := range []string{"-wal", "-shm"} {
		if wi, err := os.Stat(Path(c) + s); err == nil && wi.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is %o", s, wi.Mode().Perm())
		}
	}
}
