//go:build unix

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/settings"
)

// Attack tests of who may have written [agent] (writableByOthers), by auto_request.

// Every mode with a write bit for the group or others refuses the setting, every other
// mode keeps it.
func TestAgentAttackFileModes(t *testing.T) {
	path := writeConfig(t, "[agent]\nauto_request = \"reply\"\n")
	for _, tc := range []struct {
		mode    os.FileMode
		refused bool
	}{
		{0o600, false}, {0o400, false}, {0o700, false}, {0o640, false}, {0o644, false}, {0o444, false}, {0o755, false},
		{0o620, true}, {0o660, true}, {0o602, true}, {0o606, true}, {0o666, true}, {0o622, true}, {0o770, true}, {0o777, true}, {0o702, true},
	} {
		if err := os.Chmod(path, tc.mode); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(env.OS())
		if err != nil {
			t.Fatalf("%o: %v", tc.mode, err)
		}
		if tc.refused != (cfg.Agent.AutoRequestMode() == settings.AutoRequestOff) || tc.refused != (cfg.AutoRequestRefused != "") {
			t.Errorf("mode %o: auto_request %q refused %q, want refused=%v", tc.mode, cfg.Agent.AutoRequest, cfg.AutoRequestRefused, tc.refused)
		}
	}
}

// config.toml that is a link: the file read is the one that counts, so a link to a file
// others can write does not turn the setting on.
func TestAgentAttackSymlinkedConfig(t *testing.T) {
	path := writeConfig(t, "")
	target := filepath.Join(t.TempDir(), "elsewhere.toml")
	if err := os.WriteFile(target, []byte("[agent]\nauto_request = \"reply\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(env.OS()); err != nil || cfg.Agent.AutoRequestMode() != settings.AutoRequestReply {
		t.Fatalf("a link to an own file: %+v %v", cfg.Agent, err)
	}
	if err := os.Chmod(target, 0o666); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(env.OS()); err != nil || cfg.Agent.AutoRequestMode() != settings.AutoRequestOff || cfg.AutoRequestRefused == "" {
		t.Fatalf("a link to a file others write: %+v %q %v", cfg.Agent, cfg.AutoRequestRefused, err)
	}
}
