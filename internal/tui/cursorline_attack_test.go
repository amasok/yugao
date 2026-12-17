package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// selLine, the cursor's line of every list (#37 L5, #206), over lines of every shape: no
// escape of the line's own is left as text, the width is the asked one, and the first cell
// is the bar.
func TestAttackCursorLineShapes(t *testing.T) {
	t.Parallel()
	for name, line := range map[string]string{
		"plain":      "  M calc.go",
		"dim":        stDim.Render("  M calc.go"),
		"two styles": stDim.Render("  ") + stCursor.Render("M calc.go"),
		"sgr first":  "\x1b[1;31m  M calc.go\x1b[0m",
		"empty":      "",
		"wide first": "漢字のファイル",
		"long":       stDim.Render("  M " + strings.Repeat("あ", 80)),
	} {
		got := selLine(line, 20, true)
		plain := ansi.Strip(got)
		if strings.Contains(plain, "[") && strings.Contains(plain, "m ") && strings.Contains(plain, "\x1b") {
			t.Errorf("%s: %q", name, plain)
		}
		if strings.Contains(plain, "[1;31m") || strings.Contains(plain, "[2m") || strings.Contains(plain, "[0m") {
			t.Errorf("%s: an escape's rest is text: %q", name, plain)
		}
		if w := ansi.StringWidth(got); w != 20 {
			t.Errorf("%s: width %d", name, w)
		}
		if !strings.HasPrefix(plain, "▌") {
			t.Errorf("%s: %q", name, plain)
		}
	}
}
