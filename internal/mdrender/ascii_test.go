package mdrender

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A theme WithASCII draws glamour's marks and rules in ASCII (#208); the text keeps its
// glyphs, and the two are cached apart.
func TestThemeWithASCII(t *testing.T) {
	t.Parallel()
	r := cpuRenderer(t, defaultWait, nil)
	body := "- one ●\n\n| a | b |\n|---|---|\n| x … | y |\n\n> q\n\n---\n\n- [x] done"
	for _, base := range []Theme{Dark, Light} {
		if base.WithASCII(true).WithASCII(false) != base || base.WithASCII(true) == base {
			t.Errorf("WithASCII of %d", base)
		}
		plain := ansi.Strip(r.Render(context.Background(), body, 60, base).Text)
		ascii := ansi.Strip(r.Render(context.Background(), body, 60, base.WithASCII(true)).Text)
		for _, g := range []string{"•", "┼", "│", "─"} {
			if !strings.Contains(plain, g) {
				t.Errorf("theme %d: %q not drawn:\n%s", base, g, plain)
			}
			if strings.Contains(ascii, g) {
				t.Errorf("theme %d with ASCII: %q drawn:\n%s", base, g, ascii)
			}
		}
		for _, s := range []string{"* one ●", "x …", "-+-", "| q", "--------", "[x] done"} {
			if !strings.Contains(ascii, s) {
				t.Errorf("theme %d with ASCII: %q not drawn:\n%s", base, s, ascii)
			}
		}
	}
	// A theme other than the two is Dark's, ASCII or not.
	const other Theme = 1<<21 | 1 // (a bit past those of the marks)
	if (other|asciiTheme).normal() != Dark|asciiTheme || other.normal() != Dark || Light.WithASCII(true).normal() != Light|asciiTheme {
		t.Errorf("normal: %d %d", (other | asciiTheme).normal(), other.normal())
	}
}
