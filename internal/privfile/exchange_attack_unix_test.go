// Written from asagao's internal/privfile/exchange_attack_unix_test.go, dir_attack_unix_test.go
// (the path forms of OpenDir) and readfile_changed_unix_test.go: the shared folder's
// attacks that dir_unix_test.go does not have.

//go:build unix

package privfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestOpenDirAsUsesCalledInErrors(t *testing.T) {
	_, err := OpenDirAs(filepath.Join(t.TempDir(), "none"), nil, exCalled, os.Getenv("HOME"))
	if err == nil || !strings.Contains(err.Error(), "交換のフォルダ") {
		t.Errorf("%v", err)
	}
	gw := outDir(t)
	_ = os.Chmod(gw, 0o770)
	if _, err := OpenDirAs(gw, nil, exCalled, os.Getenv("HOME")); err == nil || !strings.Contains(err.Error(), "交換のフォルダ") {
		t.Errorf("%v", err)
	}
}

func TestCreateRefusesTraversalNames(t *testing.T) {
	d, p := exchange(t)
	for _, n := range []string{"../escape.md", "sub/../../escape.md", "/abs/escape.md"} {
		_ = d.Create(n, []byte("x"))
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p), "escape.md")); err == nil {
		t.Error("escaped the folder")
	}
}

func TestReadFileRefusesLinksFifoDir(t *testing.T) {
	d, p := exchange(t)
	outside := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(outside, []byte("SECRET"), 0o600)
	_ = os.Symlink(outside, filepath.Join(p, "out.md"))
	_ = os.WriteFile(filepath.Join(p, "real.md"), []byte("inside"), 0o600)
	_ = os.Symlink("real.md", filepath.Join(p, "in.md"))
	_ = os.Symlink("../"+filepath.Base(p)+"/real.md", filepath.Join(p, "in2.md"))
	_ = syscall.Mkfifo(filepath.Join(p, "fifo.md"), 0o600)
	_ = os.Mkdir(filepath.Join(p, "dir.md"), 0o700)
	for _, n := range []string{"out.md", "in.md", "in2.md", "fifo.md", "dir.md"} {
		done := make(chan error, 1)
		go func() {
			b, _, err := d.ReadFile(n, 100)
			if len(b) > 0 {
				err = errors.New("read: " + string(b))
			}
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, ErrNotRegular) {
				t.Errorf("%s: %v", n, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: blocked", n)
		}
	}
	if b, fi, err := d.ReadFile("real.md", 100); err != nil || string(b) != "inside" || fi.Size() != 6 {
		t.Errorf("real: %q %v", b, err)
	}
	if _, _, err := d.ReadFile("none.md", 10); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}

func TestReadFileSwapRace(t *testing.T) {
	d, p := exchange(t)
	outside := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(outside, []byte("SECRET-SECRET"), 0o600)
	name := filepath.Join(p, "a.md")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.Remove(name)
			switch i % 3 {
			case 0:
				_ = os.WriteFile(name, []byte("hello!"), 0o600)
			case 1:
				_ = syscall.Mkfifo(name, 0o600)
			case 2:
				_ = os.Symlink(outside, name)
			}
		}
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 3000 {
			b, _, err := d.ReadFile("a.md", 100)
			if err == nil && string(b) != "hello!" && len(b) != 0 {
				t.Errorf("read %q", b)
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Error("ReadFile blocked")
	}
	close(stop)
	wg.Wait()
}

func TestRemoveSymlinkNotTarget(t *testing.T) {
	d, p := exchange(t)
	outside := filepath.Join(t.TempDir(), "keep")
	_ = os.WriteFile(outside, []byte("k"), 0o600)
	_ = os.Symlink(outside, filepath.Join(p, "l.md"))
	if err := d.Remove("l.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("target removed")
	}
	if _, err := os.Lstat(filepath.Join(p, "l.md")); err == nil {
		t.Error("link kept")
	}
	if err := d.Remove("../x"); err == nil {
		t.Error("traversal accepted")
	}
}

func TestLstatDoesNotFollow(t *testing.T) {
	d, p := exchange(t)
	_ = os.Symlink("/etc/hosts", filepath.Join(p, "l.md"))
	fi, err := d.Lstat("l.md")
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("%v %v", fi, err)
	}
}

func TestSweepOnlyMatchingOldFiles(t *testing.T) {
	d, p := exchange(t)
	re := regexp.MustCompile(`^ask-[0-9a-f]{32}\.(question|answer)\.md$`)
	id := strings.Repeat("a", 32)
	id2 := strings.Repeat("e", 32) // different letters: the file system may fold case
	old := time.Now().Add(-2 * time.Hour)
	mk := func(name string, mt time.Time) {
		f := filepath.Join(p, name)
		_ = os.WriteFile(f, []byte("x"), 0o600)
		_ = os.Chtimes(f, mt, mt)
	}
	mk("ask-"+id+".question.md", old)                                                  // swept
	mk("ask-"+id+".answer.md", old)                                                    // swept
	mk("ask-"+strings.Repeat("b", 32)+".answer.md", time.Now())                        // young, counted
	mk("ask-"+strings.ToUpper(id2)+".answer.md", old)                                  // upper hex: kept
	mk("ask-"+id[:31]+".answer.md", old)                                               // short: kept
	mk("ask-"+id+"0.answer.md", old)                                                   // long: kept
	mk("ask-"+id+".answer.md.tmp", old)                                                // kept
	mk(".ask-"+id+".answer.md", old)                                                   // kept
	mk("notes.md", old)                                                                // kept
	_ = os.Mkdir(filepath.Join(p, "ask-"+strings.Repeat("c", 32)+".answer.md"), 0o700) // dir: kept, not counted
	outside := filepath.Join(t.TempDir(), "keep")
	_ = os.WriteFile(outside, []byte("k"), 0o600)
	_ = os.Symlink(outside, filepath.Join(p, "ask-"+strings.Repeat("d", 32)+".question.md")) // link, fresh by lstat time
	left, err := d.Sweep(re.MatchString, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if left != 2 {
		t.Errorf("left %d, want 2 (young file and young link)", left)
	}
	kept := []string{"ask-" + strings.Repeat("b", 32) + ".answer.md", "ask-" + strings.ToUpper(id2) + ".answer.md",
		"ask-" + id[:31] + ".answer.md", "ask-" + id + "0.answer.md", "ask-" + id + ".answer.md.tmp", ".ask-" + id + ".answer.md", "notes.md",
		"ask-" + strings.Repeat("c", 32) + ".answer.md"}
	for _, n := range kept {
		if _, err := os.Lstat(filepath.Join(p, n)); err != nil {
			t.Errorf("%s removed", n)
		}
	}
	for _, n := range []string{"ask-" + id + ".question.md", "ask-" + id + ".answer.md"} {
		if _, err := os.Lstat(filepath.Join(p, n)); err == nil {
			t.Errorf("%s not swept", n)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("target removed")
	}
}

func TestSweepOldSymlinkRemovedNotTarget(t *testing.T) {
	d, p := exchange(t)
	outside := filepath.Join(t.TempDir(), "keep")
	_ = os.WriteFile(outside, []byte("k"), 0o600)
	l := filepath.Join(p, "x.md")
	_ = os.Symlink(outside, l)
	// the link's own time is what counts: a far-future cut-off sweeps it
	left, err := d.Sweep(func(s string) bool { return s == "x.md" }, time.Now().Add(time.Hour))
	if err != nil || left != 0 {
		t.Errorf("%d %v", left, err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("target removed")
	}
}

// The folder given in other spellings of the same place is refused all the same.
func TestOpenDirAsPathForms(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	own := filepath.Join(t.TempDir(), "data")
	_ = os.MkdirAll(filepath.Join(own, "deep"), 0o700)
	ownLink := filepath.Join(t.TempDir(), "ownlink")
	_ = os.Symlink(own, ownLink)
	homeLink := filepath.Join(t.TempDir(), "homelink")
	_ = os.Symlink(home, homeLink)
	for name, p := range map[string]string{
		"home slash":      home + "/",
		"home dotdot":     filepath.Join(home, "sub", "..") + "/.",
		"home via link/":  homeLink + "/",
		"home link dots":  homeLink + "/./",
		"own via link":    ownLink,
		"in own via link": filepath.Join(ownLink, "deep"),
		"in own dotdot":   filepath.Join(own, "deep", "..", "deep") + "/",
	} {
		if _, err := OpenDirAs(p, []string{own}, exCalled, os.Getenv("HOME")); err == nil {
			t.Errorf("%s (%s): accepted", name, p)
		}
	}
	// own given as a link, folder given as the real path
	if _, err := OpenDirAs(filepath.Join(own, "deep"), []string{ownLink}, exCalled, os.Getenv("HOME")); err == nil {
		t.Error("own given by link: accepted")
	}
	// a fine folder with a trailing slash and dots
	ok := outDir(t)
	if _, err := OpenDirAs(ok+"/", nil, exCalled, os.Getenv("HOME")); err != nil {
		t.Errorf("trailing slash: %v", err)
	}
	if _, err := OpenDirAs(filepath.Join(ok, "..", filepath.Base(ok)), nil, exCalled, os.Getenv("HOME")); err != nil {
		t.Errorf("dotdot: %v", err)
	}
}

// A case-differing spelling of the home folder (case-insensitive file systems, macOS).
func TestOpenDirAsCaseSpelling(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	swapped := filepath.Join(filepath.Dir(home), strings.ToUpper(filepath.Base(home)))
	if _, err := os.Stat(swapped); err != nil || swapped == home {
		t.Skip("the file system is case-sensitive")
	}
	if _, err := OpenDirAs(swapped, nil, exCalled, os.Getenv("HOME")); err == nil {
		t.Error("the home folder by another spelling: accepted")
	}
}

// A file still written to, or replaced, between the look and the open is "changed" (to be
// read again later), not "not a regular file"; a FIFO put there is still not regular.
func TestReadFileChangedBetweenLookAndOpen(t *testing.T) {
	d, p := exchange(t)
	name := filepath.Join(p, "a.md")
	t.Cleanup(func() { betweenLookAndOpen = nil })

	_ = os.WriteFile(name, []byte("half"), 0o600)
	betweenLookAndOpen = func() {
		f, _ := os.OpenFile(name, os.O_APPEND|os.O_WRONLY, 0)
		_, _ = f.WriteString(" more")
		f.Close()
	}
	if _, _, err := d.ReadFile("a.md", 100); !errors.Is(err, ErrChanged) {
		t.Errorf("grown: %v", err)
	}

	betweenLookAndOpen = func() {
		tmp := filepath.Join(p, ".tmp")
		_ = os.WriteFile(tmp, []byte("half more"), 0o600)
		_ = os.Rename(tmp, name)
	}
	if _, _, err := d.ReadFile("a.md", 100); !errors.Is(err, ErrChanged) {
		t.Errorf("replaced: %v", err)
	}

	betweenLookAndOpen = func() {
		_ = os.Remove(name)
		_ = syscall.Mkfifo(name, 0o600)
	}
	if _, _, err := d.ReadFile("a.md", 100); !errors.Is(err, ErrNotRegular) {
		t.Errorf("fifo: %v", err)
	}
}
