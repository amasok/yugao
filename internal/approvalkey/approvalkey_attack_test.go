package approvalkey

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

// Many first uses at once make one key, and every one signs with it.
func TestAttackConcurrentFirstUse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "yugao", FileName)
	sigs := make([]string, 8)
	errs := make([]error, 8)
	var wg sync.WaitGroup
	for i := range sigs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sigs[i], errs[i] = NewOutsideRepo(path).Sign([]byte("m"))
		}()
	}
	wg.Wait()
	for i := range sigs {
		if errs[i] != nil || sigs[i] != sigs[0] {
			t.Errorf("%d: %q %v (first %q)", i, sigs[i], errs[i], sigs[0])
		}
	}
	// The losers' temporary files are gone: only the key is left.
	left, _ := os.ReadDir(filepath.Dir(path))
	if len(left) != 1 || left[0].Name() != FileName {
		t.Errorf("left in the key's folder: %v", left)
	}
}

// While a key is being written, another process does not see it half-written: to it there
// is no key yet (Issue #33).
func TestAttackHalfWrittenKeyIsNotSeen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "yugao", FileName)
	var seen error
	k := NewOutsideRepo(path)
	k.write = func(f *os.File, key []byte) error {
		if _, err := f.Write(key[:Size/2]); err != nil {
			return err
		}
		_, seen = NewOutsideRepo(path).Verify([]byte("m"), "00")
		_, err := f.Write(key[Size/2:])
		return err
	}
	if _, err := k.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(seen, ErrNoKey) {
		t.Errorf("a key half written was seen as %v, want ErrNoKey", seen)
	}
}

// A key that fails to be written leaves nothing behind, and the next use makes one.
func TestAttackFailedWriteLeavesNoKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "yugao", FileName)
	k := NewOutsideRepo(path)
	k.write = func(f *os.File, key []byte) error {
		f.Write(key[:1])
		return errors.New("disk full")
	}
	if _, err := k.Sign([]byte("m")); err == nil {
		t.Fatal("signed with a key that was not written")
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 0 {
		t.Errorf("left in the key's folder: %v", left)
	}
	if _, err := NewOutsideRepo(path).Sign([]byte("m")); err != nil {
		t.Errorf("the next use made no key: %v", err)
	}
}

func TestAttackPlaces(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links and modes")
	}
	t.Run("folder is a link", func(t *testing.T) {
		base := t.TempDir()
		real := filepath.Join(base, "real")
		os.MkdirAll(real, 0o700)
		link := filepath.Join(base, "yugao")
		os.Symlink(real, link)
		if _, err := NewOutsideRepo(filepath.Join(link, FileName)).Sign([]byte("m")); err == nil {
			t.Error("signed with a key in a linked folder")
		}
		if left, _ := os.ReadDir(real); len(left) != 0 {
			t.Errorf("a key was written through the link: %v", left)
		}
	})
	t.Run("folder others can write", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "yugao")
		os.MkdirAll(dir, 0o700)
		os.Chmod(dir, 0o777)
		if _, err := NewOutsideRepo(filepath.Join(dir, FileName)).Sign([]byte("m")); err == nil {
			t.Error("signed with a key in a folder others can write")
		}
	})
	t.Run("the key is a folder or a pipe", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "yugao")
		os.MkdirAll(filepath.Join(dir, FileName), 0o700)
		if _, err := NewOutsideRepo(filepath.Join(dir, FileName)).Sign([]byte("m")); err == nil {
			t.Error("signed with a folder")
		}
	})
	t.Run("a dangling link is not replaced by a new key", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "yugao")
		os.MkdirAll(dir, 0o700)
		victim := filepath.Join(t.TempDir(), "victim")
		os.Symlink(victim, filepath.Join(dir, FileName))
		if _, err := NewOutsideRepo(filepath.Join(dir, FileName)).Sign([]byte("m")); err == nil {
			t.Error("signed through a dangling link")
		}
		if _, err := os.Stat(victim); err == nil {
			t.Error("a key was written where the link points")
		}
	})
	t.Run("too long a key", func(t *testing.T) {
		k := NewOutsideRepo(filepath.Join(t.TempDir(), "yugao", FileName))
		k.Sign([]byte("m"))
		os.WriteFile(k.Path(), make([]byte, Size+1), 0o600)
		if _, err := k.Sign([]byte("m")); err == nil {
			t.Error("a key of the wrong size signed")
		}
	})
	t.Run("inside the repository by a relative path or a link", func(t *testing.T) {
		repo := t.TempDir()
		os.MkdirAll(filepath.Join(repo, "a"), 0o700)
		rel := filepath.Join(repo, "a", "..", "cfg", FileName)
		if _, err := New(rel, Inside{Common: repo}).Sign([]byte("m")); err == nil {
			t.Error("signed with a key reached by ..")
		}
		os.MkdirAll(filepath.Join(repo, "real"), 0o700)
		link := filepath.Join(t.TempDir(), "cfg")
		os.Symlink(filepath.Join(repo, "real"), link)
		if _, err := New(filepath.Join(link, FileName), Inside{Common: repo}).Sign([]byte("m")); err == nil {
			t.Error("signed with a key reached through a link")
		}
		// The repository reached through a link, the key by its real path.
		alias := filepath.Join(t.TempDir(), "alias")
		os.Symlink(repo, alias)
		os.MkdirAll(filepath.Join(repo, "cfg1"), 0o700)
		if _, err := New(filepath.Join(repo, "cfg1", FileName), Inside{Common: alias}).Sign([]byte("m")); err == nil {
			t.Error("signed with a key in the repository named through a link")
		}
		// The same, with the key's folder not made yet: its real path cannot be found, so
		// the (unresolved) path is compared with the repository's real one.
		t.Run("folder not made yet", func(t *testing.T) {
			if _, err := New(filepath.Join(repo, "cfg2", "deeper", FileName), Inside{Common: alias}).Sign([]byte("m")); err == nil {
				t.Error("signed with a key whose folder, not made yet, is in the repository named through a link")
			}
		})
	})
}
