//go:build unix

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/settings"
)

// [agent] notify and terminal (#433, openspec/changes/archive/2026-12-26-agent-nudge design.md 1 章).

func TestNotifyValues(t *testing.T) {
	path := filepath.Join(realDir(t), "config.toml")
	if cfg, err := LoadFile(path); err != nil || cfg.Agent.Notify != settings.NotifyWait {
		t.Errorf("no file: %+v, %v", cfg.Agent, err)
	}
	for body, want := range map[string]settings.AgentConfig{
		"":                              {Notify: "wait"},
		"[agent]\nnotify = \"\"\n":      {Notify: "wait"},
		"[agent]\nnotify = \"wait\"\n":  {Notify: "wait"},
		"[agent]\nterminal = \"rex\"\n": {Notify: "wait", Terminal: "rex"},
		"[agent]\nnotify = \"paste\"\n": {Notify: "paste"},
		"[agent]\nnotify = \"submit\"\nterminal = \"herdr\"\n": {Notify: "submit", Terminal: "herdr"},
	} {
		writeAt(t, path, body)
		cfg, err := LoadFile(path)
		if err != nil || cfg.Agent.Notify != want.Notify || cfg.Agent.Terminal != want.Terminal || cfg.NotifyRefused != "" {
			t.Errorf("%q: %+v, refused %q, %v", body, cfg.Agent, cfg.NotifyRefused, err)
		}
		if want.Notify != "wait" && len(cfg.ReadChain) == 0 {
			t.Errorf("%q: no way to the file for wire to check", body)
		}
	}
	for body, name := range map[string]string{
		"[agent]\nnotify = \"always\"\n":                        "agent.notify",
		"[agent]\nnotify = \"Paste\"\n":                         "agent.notify",
		"[agent]\nterminal = \"tmux\"\n":                        "agent.terminal", // (told even with wait)
		"[agent]\nnotify = \"submit\"\nterminal = \"tmux\"\n":   "agent.terminal",
		"[agent]\nnotify = \"paste\"\n[ui]\ntheme = \"pink\"\n": "ui.theme",
	} {
		writeAt(t, path, body)
		cfg, err := LoadFile(path)
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%q: %v", body, err)
		}
		if cfg.Agent.NotifyMode() != settings.NotifyWait || cfg.Agent.Terminal != "" {
			t.Errorf("%q: kept %+v from settings with a mistake", body, cfg.Agent)
		}
	}
}

func TestAttackNotifyWritableByOthers(t *testing.T) {
	path := filepath.Join(realDir(t), "config.toml")
	writeAt(t, path, "[agent]\nnotify = \"submit\"\n[review]\nsend = \"pending\"\n")
	for _, mode := range []os.FileMode{0o620, 0o602} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadFile(path)
		if err != nil || cfg.Agent.Notify != settings.NotifyWait || cfg.NotifyRefused == "" || !cfg.Review.Pending() {
			t.Errorf("%o: %+v, refused %q, %v", mode, cfg.Agent, cfg.NotifyRefused, err)
		}
	}
	// A file other than the one that was read is refused too.
	other := filepath.Join(filepath.Dir(path), "other.toml")
	writeAt(t, other, "")
	fi, err := os.Stat(other)
	if err != nil {
		t.Fatal(err)
	}
	c := settings.Default()
	c.Agent.Notify = settings.NotifyPaste
	checkNotify(&c, path, fi)
	if c.Agent.Notify != settings.NotifyWait || c.NotifyRefused == "" {
		t.Errorf("another file's: %+v, refused %q", c.Agent, c.NotifyRefused)
	}
}
