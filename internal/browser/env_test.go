package browser

import (
	"errors"
	"os/exec"
	"runtime"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
)

// The opener is found in the Env's PATH, not the process's (openspec/changes/archive/2026-12-14-test-env
// tasks.md 1.10): with an empty PATH nothing is opened, though the process has an opener.
func TestStartReadsTheEnvPATH(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no opener on " + runtime.GOOS)
	}
	other, opened := fakeStart(t)
	t.Setenv("PATH", env.Get(other, "PATH"))
	t.Setenv("DISPLAY", ":0")
	err := Open(env.Map(map[string]string{"PATH": t.TempDir(), "DISPLAY": ":0"}), "https://example.com/")
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("err = %v, want exec.ErrNotFound", err)
	}
	if got := opened(0); len(got) != 0 {
		t.Fatalf("the process's opener ran: %q", got)
	}
}

// On Linux the display is read from the Env: without DISPLAY and WAYLAND_DISPLAY in it,
// nothing is opened, though the process has a display.
func TestStartReadsTheEnvDisplay(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the display is checked on Linux")
	}
	e, opened := fakeStart(t)
	t.Setenv("DISPLAY", ":0")
	noDisplay := env.Map(map[string]string{"PATH": env.Get(e, "PATH")})
	if err := Open(noDisplay, "https://example.com/"); i18n.Message(i18n.En, err) != i18n.Message(i18n.En, i18n.Errorf(tNoDisplay)) {
		t.Fatalf("err = %v, want no display", err)
	}
	wayland := env.Map(map[string]string{"PATH": env.Get(e, "PATH"), "WAYLAND_DISPLAY": "wayland-0"})
	if err := Open(wayland, "https://example.com/w"); err != nil {
		t.Fatal(err)
	}
	if got := opened(1); len(got) != 1 || got[0] != "https://example.com/w" {
		t.Fatalf("opened %q", got)
	}
}
