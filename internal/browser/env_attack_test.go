//go:build unix

package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
)

func openerName() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}

// An opener in the current folder (through "." or a relative or empty element of the Env's
// PATH) is not run.
func TestAttackOpenRefusesTheCurrentFolder(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no opener")
	}
	cwd := t.TempDir()
	ran := filepath.Join(t.TempDir(), "ran")
	script := "#!/bin/sh\ntouch " + ran + "\n"
	if err := os.WriteFile(filepath.Join(cwd, openerName()), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	for _, p := range []string{".", string(os.PathListSeparator) + "/nonexistent", "./", ""} {
		e := env.Map(map[string]string{"PATH": p, "DISPLAY": ":0"})
		if err := Open(e, "https://example.com/"); err == nil {
			t.Errorf("PATH %q: Open succeeded", p)
		}
		if err := OpenLoopback(e, "http://localhost:1234/?t=a"); err == nil {
			t.Errorf("PATH %q: OpenLoopback succeeded", p)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("the opener of the current folder ran")
	}
}

// The opener is given the Env's variables, not the process's; the refused URLs start nothing
// even though the Env has an opener.
func TestAttackOpenerEnvironmentAndRefusals(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no opener")
	}
	bin, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	script := "#!/bin/sh\nprintf '%s|%s|%s\\n' \"$1\" \"$MINE\" \"${PROCONLY-unset}\" > " + out + ".tmp && mv " + out + ".tmp " + out + "\n"
	if err := os.WriteFile(filepath.Join(bin, openerName()), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROCONLY", "p")
	t.Setenv("MINE", "process")
	e := env.Map(map[string]string{"PATH": bin + string(os.PathListSeparator) + "/bin", "DISPLAY": ":0", "MINE": "env"})

	for _, u := range []string{"http://example.com/", "file:///etc/passwd", "https://", "-x"} {
		if err := Open(e, u); err == nil {
			t.Errorf("Open(%q) accepted", u)
		}
	}
	for _, u := range []string{"http://localhost:80@evil.example/", "http://localhost:1234/x", "http://localhost:01234/", "http://localhost:1234/#f", "https://localhost:1234/"} {
		if err := OpenLoopback(e, u); err == nil {
			t.Errorf("OpenLoopback(%q) accepted", u)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(out); err == nil {
		t.Fatal("a refused URL started the opener")
	}

	if err := Open(e, "https://example.com/a"); err != nil {
		t.Fatal(err)
	}
	var b []byte
	for range 200 {
		var err error
		if b, err = os.ReadFile(out); err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if got, want := string(b), "https://example.com/a|env|unset\n"; got != want {
		t.Fatalf("the opener saw %q, want %q", got, want)
	}
}
