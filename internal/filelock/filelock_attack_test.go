//go:build !windows

package filelock

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// A helper process: HELPER=hold takes the lock, prints "locked" and holds it until its
// standard input ends; HELPER=count adds one to the counter file 25 times, each under the
// lock, reading it over and over between the read and the write (another holder at once
// would write meanwhile).
func TestHelperProcess(t *testing.T) {
	switch os.Getenv("FILELOCK_HELPER") {
	case "hold":
		if _, err := Lock(os.Getenv("FILELOCK_PATH"), 5*time.Second, "busy"); err != nil {
			os.Exit(3)
		}
		os.Stdout.WriteString("locked\n")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	case "count":
		path, counter := os.Getenv("FILELOCK_PATH"), os.Getenv("FILELOCK_COUNTER")
		for range 25 {
			u, err := Lock(path, 30*time.Second, "busy")
			if err != nil {
				os.Exit(4)
			}
			b, _ := os.ReadFile(counter)
			n, _ := strconv.Atoi(string(b))
			for range 50 {
				if again, _ := os.ReadFile(counter); string(again) != string(b) {
					os.Exit(5) // written by another holder
				}
			}
			os.WriteFile(counter, []byte(strconv.Itoa(n+1)), 0o600)
			u()
		}
		os.Exit(0)
	}
}

func helper(t *testing.T, mode string, env ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), append([]string{"FILELOCK_HELPER=" + mode}, env...)...)
	return cmd
}

// Separate processes never overlap (no lost update on a counter), whatever the file's age.
func TestAttackLockAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	path, counter := filepath.Join(dir, "x.lock"), filepath.Join(dir, "n")
	os.WriteFile(counter, []byte("0"), 0o600)
	var cmds []*exec.Cmd
	for range 4 {
		c := helper(t, "count", "FILELOCK_PATH="+path, "FILELOCK_COUNTER="+counter)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		if err := c.Wait(); err != nil {
			t.Fatalf("helper: %v", err)
		}
	}
	b, _ := os.ReadFile(counter)
	if string(b) != "100" {
		t.Errorf("counter = %s, want 100: two processes held the lock at once", b)
	}
}

// A holder killed with SIGKILL leaves its file; the next lock is had at once, though the
// file is brand new (not old), and a live holder's old file is not taken.
func TestAttackLockDeadHolderFreeAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	c := helper(t, "hold", "FILELOCK_PATH="+path)
	out, _ := c.StdoutPipe()
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 7)
	if _, err := out.Read(buf); err != nil || string(buf) != "locked\n" {
		t.Fatalf("helper did not lock: %q %v", buf, err)
	}
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(path, old, old)
	if u, err := Lock(path, 150*time.Millisecond, "busy"); err == nil {
		u()
		t.Fatal("took the lock of a live process")
	}
	c.Process.Signal(syscall.SIGKILL)
	c.Wait()
	start := time.Now()
	u, err := Lock(path, time.Second, "busy")
	if err != nil {
		t.Fatalf("lock of a dead holder: %v", err)
	}
	u()
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("took %v", d)
	}
}

// A FIFO, a directory and a link to a directory in the lock's place are refused and the
// call does not block.
func TestAttackLockRefusesOddFiles(t *testing.T) {
	dir := t.TempDir()
	for name, mk := range map[string]func(p string){
		"fifo": func(p string) { syscall.Mkfifo(p, 0o600) },
		"dir":  func(p string) { os.Mkdir(p, 0o700) },
		"link": func(p string) { os.Symlink(dir, p) },
	} {
		p := filepath.Join(dir, name+".lock")
		mk(p)
		done := make(chan error, 1)
		go func() {
			u, err := Lock(p, 200*time.Millisecond, "busy")
			if u != nil {
				u()
			}
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: locked", name)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: blocked", name)
		}
	}
}

// Waiting stops at the time given, and zero waits means one try.
func TestAttackLockWaitBound(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	u, err := Lock(path, time.Second, "busy")
	if err != nil {
		t.Fatal(err)
	}
	defer u()
	start := time.Now()
	if u2, err := Lock(path, 0, "later"); err == nil || err.Error() != "later" {
		if u2 != nil {
			u2()
		}
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Errorf("a zero wait took %v", time.Since(start))
	}
}
