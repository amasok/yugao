package main

import (
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// The editor is [ui] editor, then $VISUAL, then $EDITOR, then vi; blank ones are skipped
// and each is split on spaces (#47).
func TestEditorCommandOrder(t *testing.T) {
	cases := []struct {
		name, configured, visual, editor string
		want                             []string
	}{
		{"settings first", "nvim -u NONE", "code --wait", "nano", []string{"nvim", "-u", "NONE"}},
		{"blank settings: VISUAL", "  ", "code --wait", "nano", []string{"code", "--wait"}},
		{"blank VISUAL: EDITOR", "", " ", "nano -w", []string{"nano", "-w"}},
		{"none: vi", "", "", "", []string{"vi"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("VISUAL", c.visual)
			t.Setenv("EDITOR", c.editor)
			if got := editorCommand(c.configured, env.OS()); !slices.Equal(got, c.want) {
				t.Fatalf("editorCommand(%q) = %q, want %q", c.configured, got, c.want)
			}
			// The same through an Env given, the process's own set otherwise.
			t.Setenv("VISUAL", "process-visual")
			t.Setenv("EDITOR", "process-editor")
			e := env.Map(map[string]string{"VISUAL": c.visual, "EDITOR": c.editor})
			if got := editorCommand(c.configured, e); !slices.Equal(got, c.want) {
				t.Fatalf("Env: editorCommand(%q) = %q, want %q", c.configured, got, c.want)
			}
		})
	}
}
