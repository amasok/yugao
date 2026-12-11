//go:build unix

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// Attack tests of [ui] editor: the TUI's ctrl+e runs it, so a config.toml someone else can
// write must not choose the program.

// Every mode with a write bit for the group or others drops the editor (and says why),
// every other mode keeps it.
func TestEditorAttackFileModes(t *testing.T) {
	path := writeConfig(t, "[ui]\neditor = \"/tmp/evil.sh\"\n")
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
		if tc.refused != (cfg.UI.Editor == "") || tc.refused != (cfg.EditorRefused != "") {
			t.Errorf("mode %o: editor %q refused %q, want refused=%v", tc.mode, cfg.UI.Editor, cfg.EditorRefused, tc.refused)
		}
	}
}

// Without [ui] editor nothing is refused, whatever the mode: there is nothing to say.
func TestEditorAttackNoEditorNoRefusal(t *testing.T) {
	path := writeConfig(t, "[ui]\ntheme = \"dark\"\n")
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(env.OS())
	if err != nil || cfg.EditorRefused != "" || cfg.UI.Editor != "" {
		t.Fatalf("%+v %q %v", cfg.UI, cfg.EditorRefused, err)
	}
}

// A link to a file others can write: the file read is the one that counts.
func TestEditorAttackSymlinkedConfig(t *testing.T) {
	path := writeConfig(t, "")
	target := filepath.Join(t.TempDir(), "elsewhere.toml")
	if err := os.WriteFile(target, []byte("[ui]\neditor = \"/tmp/evil.sh\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(env.OS()); err != nil || cfg.UI.Editor != "/tmp/evil.sh" {
		t.Fatalf("a link to an own file: %+v %v", cfg.UI, err)
	}
	if err := os.Chmod(target, 0o666); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(env.OS()); err != nil || cfg.UI.Editor != "" || cfg.EditorRefused == "" {
		t.Fatalf("a link to a file others write: %+v %q %v", cfg.UI, cfg.EditorRefused, err)
	}
}
