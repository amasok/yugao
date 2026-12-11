package config

import (
	"os"
	"runtime"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/settings"
)

// [web_approval] enabled is off by default and read when set (design-web.md 6 章).
func TestWebApprovalEnabled(t *testing.T) {
	if settings.Default().WebApproval.Enabled {
		t.Error("on by default")
	}
	writeConfig(t, "[web_approval]\nenabled = true\n")
	cfg, err := Load(env.OS())
	if err != nil || !cfg.WebApproval.Enabled || cfg.WebApprovalRefused != "" {
		t.Errorf("cfg = %+v, %v", cfg.WebApproval, err)
	}
	writeConfig(t, "[ui]\ntheme = \"dark\"\n")
	if cfg, _ := Load(env.OS()); cfg.WebApproval.Enabled {
		t.Error("on without [web_approval]")
	}
}

// A config.toml others can write does not turn web approval on.
func TestWebApprovalRefusedFromWritableFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes are not checked")
	}
	path := writeConfig(t, "[web_approval]\nenabled = true\n")
	for _, mode := range []os.FileMode{0o620, 0o602, 0o666} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(env.OS())
		if err != nil || cfg.WebApproval.Enabled || cfg.WebApprovalRefused == "" {
			t.Errorf("mode %o: %+v %q, %v", mode, cfg.WebApproval, cfg.WebApprovalRefused, err)
		}
	}
}

// Settings that are refused do not turn it on either.
func TestWebApprovalOffWhenSettingsRefused(t *testing.T) {
	writeConfig(t, "[web_approval]\nenabled = true\n[ui]\ntheme = \"pink\"\n")
	cfg, err := Load(env.OS())
	if err == nil || cfg.WebApproval.Enabled {
		t.Errorf("cfg = %+v, %v", cfg.WebApproval, err)
	}
}
