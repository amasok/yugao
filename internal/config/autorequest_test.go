package config

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/settings"
)

// [agent] auto_request is off by default, "reply" turns it on, and any other value is
// refused (#257, openspec/changes/archive/2026-12-23-pr-followup design-respond.md 2.1).
func TestAutoRequestValues(t *testing.T) {
	if settings.Default().Agent.AutoRequestMode() != settings.AutoRequestOff {
		t.Error("on by default")
	}
	for body, want := range map[string]string{
		"":                                       settings.AutoRequestOff,
		"[agent]\ntimeout = \"5m\"\n":            settings.AutoRequestOff,
		"[agent]\nauto_request = \"off\"\n":      settings.AutoRequestOff,
		"[agent]\nauto_request = \"\"\n":         settings.AutoRequestOff,
		"[agent]\nauto_request = \"reply\"\n":    settings.AutoRequestReply,
		"[agent]\nauto_request = \"Reply\"\n":    "error",
		"[agent]\nauto_request = \"fix\"\n":      "error",
		"[agent]\nauto_request = \"\\u001b[\"\n": "error",
		"[agent]\nauto_request = true\n":         "error",
	} {
		writeConfig(t, body)
		cfg, err := Load(env.OS())
		if want == "error" {
			if err == nil || strings.Contains(err.Error(), "\x1b") {
				t.Errorf("%q: %v", body, err)
			}
			want = settings.AutoRequestOff // nothing is asked from settings that were refused
		} else if err != nil {
			t.Errorf("%q: %v", body, err)
		}
		if got := cfg.Agent.AutoRequestMode(); got != want {
			t.Errorf("%q = %q, want %q", body, got, want)
		}
	}
	// Another key's mistake turns it off too.
	writeConfig(t, "[agent]\nauto_request = \"reply\"\n[ui]\ntheme = \"pink\"\n")
	if cfg, err := Load(env.OS()); err == nil || cfg.Agent.AutoRequestMode() != settings.AutoRequestOff {
		t.Errorf("refused settings: %q, %v", cfg.Agent.AutoRequest, err)
	}
}

// A config.toml others can write does not turn it on.
func TestAutoRequestRefusedFromWritableFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes are not checked")
	}
	path := writeConfig(t, "[agent]\nauto_request = \"reply\"\n")
	for _, mode := range []os.FileMode{0o620, 0o602} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(env.OS())
		if err != nil || cfg.Agent.AutoRequestMode() != settings.AutoRequestOff || cfg.AutoRequestRefused == "" {
			t.Errorf("mode %o: %q %q, %v", mode, cfg.Agent.AutoRequest, cfg.AutoRequestRefused, err)
		}
	}
}
