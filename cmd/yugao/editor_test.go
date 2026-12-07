package main

import (
	"slices"
	"testing"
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
			if got := editorCommand(c.configured); !slices.Equal(got, c.want) {
				t.Fatalf("editorCommand(%q) = %q, want %q", c.configured, got, c.want)
			}
		})
	}
}
