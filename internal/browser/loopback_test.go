package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// fakeStart is an Env whose PATH holds a fake open and xdg-open (with a display) that
// write the URL they are given to a file, and a function that reads the URLs opened: it
// waits (up to 5 seconds) until there are n, as the opener is started and not waited for.
func fakeStart(t *testing.T) (env.Env, func(n int) []string) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no opener on " + runtime.GOOS)
	}
	bin := t.TempDir()
	log := t.TempDir()
	for _, name := range []string{"open", "xdg-open"} {
		// One file for each run (its process id), whole once it ends with a newline.
		script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > " + log + "/o$$\n"
		testenv.WriteScript(t, filepath.Join(bin, name), script)
	}
	e := env.Map(map[string]string{"PATH": bin, "DISPLAY": ":0"})
	return e, func(n int) []string {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var got []string
			des, _ := os.ReadDir(log)
			for _, de := range des {
				b, _ := os.ReadFile(filepath.Join(log, de.Name()))
				if s, ok := strings.CutSuffix(string(b), "\n"); ok {
					got = append(got, s)
				}
			}
			if len(got) >= n || time.Now().After(deadline) {
				return got
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// OpenLoopback opens only yugao's page on localhost (design.md 1 章).
func TestOpenLoopback(t *testing.T) {
	t.Parallel()
	e, opened := fakeStart(t)
	want := []string{"http://localhost:43123/", "http://localhost:1/?t=abc_DEF-123"}
	for _, u := range want {
		if err := OpenLoopback(e, u); err != nil {
			t.Errorf("OpenLoopback(%q) = %v", u, err)
		}
	}
	got := opened(2)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("opened %q", got)
	}
}

func TestOpenLoopbackRefuses(t *testing.T) {
	t.Parallel()
	e, opened := fakeStart(t)
	for _, u := range []string{
		"https://localhost:43123/", "http://127.0.0.1:43123/", "http://[::1]:43123/", "http://localhost/",
		"http://localhost:0/", "http://localhost:65536/", "http://localhost:043123/", "http://localhost:x/",
		"http://localhost:43123/admin", "http://localhost:43123", "http://localhost:43123/#frag",
		"http://user@localhost:43123/", "http://localhost.evil.example:43123/", "http://evil.example/?localhost:1/",
		"http://LOCALHOST:43123/", "http://localhost:43123/%2e%2e/", "file:///etc/passwd", "javascript:alert(1)",
		"http:localhost:43123/", "", "-a Calculator",
	} {
		if err := OpenLoopback(e, u); err == nil {
			t.Errorf("OpenLoopback(%q) opened", u)
		}
	}
	if got := opened(0); len(got) != 0 {
		t.Errorf("opened %q", got)
	}
}

// Open still opens https only, and not the loopback http page.
func TestOpenStaysHTTPSOnly(t *testing.T) {
	t.Parallel()
	e, opened := fakeStart(t)
	if err := Open(e, "http://localhost:43123/"); err == nil || !strings.Contains(err.Error(), "https 以外") {
		t.Errorf("Open(loopback) = %v", err)
	}
	if err := Open(e, "https://github.com/amasok/yugao/pull/1"); err != nil {
		t.Errorf("Open(https) = %v", err)
	}
	if got := opened(1); !slices.Equal(got, []string{"https://github.com/amasok/yugao/pull/1"}) {
		t.Errorf("opened %q", got)
	}
}
