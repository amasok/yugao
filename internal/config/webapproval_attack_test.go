package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// Spellings of "true" that are not the TOML boolean never turn it on, and a config that
// does not parse gives the defaults.
func TestAttackWebApprovalNotBoolean(t *testing.T) {
	for name, body := range map[string]string{
		"string":        "[web_approval]\nenabled = \"true\"\n",
		"integer":       "[web_approval]\nenabled = 1\n",
		"array":         "[web_approval]\nenabled = [true]\n",
		"capital":       "[web_approval]\nenabled = True\n",
		"inline":        "web_approval = { enabled = \"yes\" }\n",
		"unterminated":  "[web_approval]\nenabled = true\n[ui\n",
		"wrong table":   "[web-approval]\nenabled = true\n",
		"under agent":   "[agent]\nenabled = true\n",
		"top level key": "enabled = true\n",
	} {
		writeConfig(t, body)
		cfg, _ := Load(env.OS())
		if cfg.WebApproval.Enabled {
			t.Errorf("%s: enabled", name)
		}
	}
}

// A duplicate table is a TOML error, and the half that was read is not used.
func TestAttackWebApprovalDuplicateTable(t *testing.T) {
	writeConfig(t, "[web_approval]\nenabled = true\n[web_approval]\nenabled = false\n")
	cfg, err := Load(env.OS())
	if err == nil || cfg.WebApproval.Enabled {
		t.Errorf("cfg = %+v, %v", cfg.WebApproval, err)
	}
	writeConfig(t, "[web_approval]\nenabled = false\nenabled = true\n")
	cfg, err = Load(env.OS())
	if err == nil || cfg.WebApproval.Enabled {
		t.Errorf("duplicate key: cfg = %+v, %v", cfg.WebApproval, err)
	}
}

// Settings that fail on any other part (the theme, the reviewers, [agent]) do not leave
// web approval on, and a refused file reports why.
func TestAttackWebApprovalOffWithAnyRefusal(t *testing.T) {
	for name, extra := range map[string]string{
		"reviewers": "[review]\nreviewers = [\"not a name!\"]\n",
		"send":      "[review]\nsend = \"wild\"\n",
		"agent":     "[agent]\ncommand = [\"\"]\n",
	} {
		writeConfig(t, "[web_approval]\nenabled = true\n"+extra)
		cfg, err := Load(env.OS())
		if err == nil {
			continue // that setting is valid in this build; nothing to check
		}
		if cfg.WebApproval.Enabled {
			t.Errorf("%s: enabled with %v", name, err)
		}
	}
}

// Enabled from another user's file, from a group- or world-writable file, and through a
// link to such a file does not count; the agent's command is unaffected by this flag.
func TestAttackWebApprovalFileOwnershipAndLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes")
	}
	path := writeConfig(t, "[web_approval]\nenabled = true\n")
	for _, mode := range []os.FileMode{0o660, 0o666, 0o662, 0o626, 0o2660} {
		os.Chmod(path, mode)
		cfg, _ := Load(env.OS())
		if cfg.WebApproval.Enabled || cfg.WebApprovalRefused == "" {
			t.Errorf("mode %o: %+v %q", mode, cfg.WebApproval, cfg.WebApprovalRefused)
		}
	}
	// Readable by others but not writable is fine.
	for _, mode := range []os.FileMode{0o600, 0o640, 0o644, 0o400} {
		os.Chmod(path, mode)
		cfg, err := Load(env.OS())
		if err != nil || !cfg.WebApproval.Enabled || cfg.WebApprovalRefused != "" {
			t.Errorf("mode %o: %+v %q %v", mode, cfg.WebApproval, cfg.WebApprovalRefused, err)
		}
	}
	// config.toml is a link to a file others can write: the target's mode counts.
	os.Chmod(path, 0o600)
	target := filepath.Join(t.TempDir(), "evil.toml")
	os.WriteFile(target, []byte("[web_approval]\nenabled = true\n"), 0o666)
	os.Chmod(target, 0o666)
	os.Remove(path)
	os.Symlink(target, path)
	cfg, _ := Load(env.OS())
	if cfg.WebApproval.Enabled {
		t.Error("enabled through a link to a world-writable file")
	}
}

// LoadFile (not Load) behaves the same, and an absent file is off.
func TestAttackWebApprovalLoadFile(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil || cfg.WebApproval.Enabled {
		t.Errorf("absent: %+v %v", cfg.WebApproval, err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	p := filepath.Join(t.TempDir(), "c.toml")
	os.WriteFile(p, []byte("[web_approval]\nenabled = true\n"), 0o600)
	os.Chmod(p, 0o666)
	cfg, _ = LoadFile(p)
	if cfg.WebApproval.Enabled {
		t.Error("enabled from a world-writable file by LoadFile")
	}
}
