//go:build unix

package config

import (
	"os"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// The editor's refusal is its own: the agent's and the web approval's refusals are said
// next to it, each with its own text, and a config that is only group-readable refuses none.
func TestEditorAttackRefusalsAreIndependent(t *testing.T) {
	path := writeConfig(t, "[ui]\neditor = \"vim\"\n[web_approval]\nenabled = true\n")
	if err := os.Chmod(path, 0o664); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(env.OS())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UI.Editor != "" || cfg.EditorRefused == "" || cfg.WebApproval.Enabled || cfg.WebApprovalRefused == "" {
		t.Errorf("%+v %q %q", cfg.UI, cfg.EditorRefused, cfg.WebApprovalRefused)
	}
	if cfg.EditorRefused == cfg.WebApprovalRefused {
		t.Errorf("one text for two refusals: %q", cfg.EditorRefused)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(env.OS())
	if err != nil || cfg.UI.Editor != "vim" || cfg.EditorRefused != "" || !cfg.WebApproval.Enabled {
		t.Errorf("0640: %+v %q %v", cfg.UI, cfg.EditorRefused, err)
	}
}

// A file that is refused (a wrong value elsewhere) does not hand back a refusal for the
// editor on top of the error, and a missing file has none.
func TestEditorAttackMissingFileNoRefusal(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err := Load(env.OS())
	if err != nil || cfg.EditorRefused != "" || cfg.UI.Editor != "" {
		t.Errorf("%+v %q %v", cfg.UI, cfg.EditorRefused, err)
	}
}
