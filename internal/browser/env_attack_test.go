//go:build unix

package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/await"
)

func openerName() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}

// openersEnd waits until every opener started (one that should not have been) has ended:
// what it does is done. Open waits for each in a goroutine of its own. For the tests that
// run alone (not t.Parallel).
func openersEnd(t *testing.T) {
	t.Helper()
	await.Until(t, "the end of the openers", func() bool { return !await.Running("created by github.com/amasok/yugao/internal/browser.") })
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
	openersEnd(t)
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
	openersEnd(t)
	if _, err := os.Stat(out); err == nil {
		t.Fatal("a refused URL started the opener")
	}

	if err := Open(e, "https://example.com/a"); err != nil {
		t.Fatal(err)
	}
	var b []byte
	await.Until(t, "the opener", func() (ok bool) {
		var err error
		b, err = os.ReadFile(out)
		return err == nil
	})
	if got, want := string(b), "https://example.com/a|env|unset\n"; got != want {
		t.Fatalf("the opener saw %q, want %q", got, want)
	}
}
