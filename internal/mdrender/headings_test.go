package mdrender

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

// The headings of drawn Markdown (#313, openspec/changes/archive/2026-12-24-overview-reading design.md 4).

const sixHeads = "# one\n\n## two\n\n### three\n\n#### four\n\n##### five\n\n###### six\n\nbody"

func drawHeads(t *testing.T, body string, width int, theme Theme) string {
	t.Helper()
	res := cpuRenderer(t, defaultWait, nil).Render(context.Background(), body, width, theme)
	if res.Raw() {
		t.Fatalf("raw: %v", res.Reason)
	}
	assertTerminalSafe(t, res.Text)
	return res.Text
}

// Each level by its sequence, with no # where there are colors.
func TestHeadingsColors(t *testing.T) {
	t.Parallel()
	for _, tab := range []struct {
		theme               Theme
		accent, muted, body string
	}{
		{Dark, "38;2;164;143;255", "38;2;141;136;160", "38;5;252"},
		{Light, "38;2;106;79;214", "38;2;110;104;128", "38;5;234"},
	} {
		for _, ascii := range []bool{false, true} {
			got := drawHeads(t, sixHeads, 40, tab.theme.WithASCII(ascii))
			mustContain(t, got,
				"\x1b[38;5;228;48;5;63;1mone\x1b[m",
				"\x1b["+tab.accent+";4;1mtwo\x1b[m",
				"\x1b["+tab.accent+";1mthree\x1b[m",
				"\x1b["+tab.body+";1mfour\x1b[m",
				"\x1b["+tab.muted+";1mfive\x1b[m",
				"\x1b["+tab.muted+"msix\x1b[m",
				"\x1b["+tab.body+"mbody\x1b[m")
			if strings.Contains(got, "#") {
				t.Errorf("theme %d, ascii %v: a # is drawn:\n%s", tab.theme, ascii, plain(got))
			}
			if want := " one\n\ntwo\n\nthree\n\nfour\n\nfive\n\nsix\n\nbody"; plain(got) != want {
				t.Errorf("theme %d, ascii %v: the lines are\n%s", tab.theme, ascii, plain(got))
			}
		}
	}
}

// With no colors every level, the first too, has its # and is bold.
func TestHeadingsNoColor(t *testing.T) {
	t.Parallel()
	bold := regexp.MustCompile("\x1b\\[[0-9;]*;1m")
	for _, base := range []Theme{Dark, Light, Dark.WithASCII(true)} {
		got := drawHeads(t, sixHeads, 40, base.WithNoColor(true))
		if plain(got) != sixHeads {
			t.Errorf("theme %d: the lines are\n%s", base, plain(got))
		}
		for _, l := range strings.Split(got, "\n") {
			if strings.HasPrefix(plain(l), "#") && (!bold.MatchString(l) || strings.Contains(l, "48;5;63")) {
				t.Errorf("theme %d: %q", base, l)
			}
		}
	}
	// The marks of an ASCII theme stay.
	mustContain(t, plain(drawHeads(t, "- a", 40, Dark.WithASCII(true).WithNoColor(true))), "* a")
}

// A heading in a list or a quote stays on the line of its bullet or bar, and a # of the text
// is the text's.
func TestHeadingsInBlocks(t *testing.T) {
	t.Parallel()
	const body = "- ## in a list\n- b\n\n> ### in a quote\n> text\n\n\\# not a heading\n\n## C\\#"
	mustContain(t, plain(drawHeads(t, body, 40, Dark)), "• in a list\n", "│ in a quote\n", "\n# not a heading\n", "\nC#")
	mustContain(t, plain(drawHeads(t, body, 40, Dark.WithNoColor(true))), "• ## in a list\n", "│ ### in a quote\n", "\n# not a heading\n", "\n## C#")
}

// The line under a heading that is folded ends with its text, not at the width.
func TestHeadingsFoldedLine(t *testing.T) {
	t.Parallel()
	under := regexp.MustCompile("\x1b\\[(?:[0-9;]*;)?4;1m +\x1b\\[m(?:\x1b\\[[0-9;]*m| )*$")
	for _, theme := range []Theme{Dark, Light} {
		for _, body := range []string{"## a long heading that is folded", "> ## a long heading that is folded", "- ## a long heading that is folded"} {
			got := drawHeads(t, body, 20, theme)
			lines := strings.Split(got, "\n")
			if len(lines) < 2 {
				t.Fatalf("not folded: %q", got)
			}
			for _, l := range lines {
				if under.MatchString(l) {
					t.Errorf("theme %d: the padding is underlined: %q", theme, l)
				}
			}
			if l := lineOf(t, got, "a long"); !strings.Contains(l, ";4;1ma long") {
				t.Errorf("theme %d: no line under %q", theme, l)
			}
		}
	}
}

// NO_COLOR leaves the diff's colors those of the background, and is cached apart.
func TestHeadingsNoColorTheme(t *testing.T) {
	t.Parallel()
	const body = "## h\n\n```diff\n+ added\n- removed\n```"
	r := cpuRenderer(t, defaultWait, nil)
	draw := func(theme Theme) string { return r.Render(context.Background(), body, 40, theme).Text }
	for _, base := range []Theme{Dark, Light} {
		for _, ascii := range []bool{false, true} {
			theme := base.WithASCII(ascii)
			colored, plainOne := draw(theme), draw(theme.WithNoColor(true))
			if colored == plainOne || draw(theme) != colored {
				t.Errorf("theme %d: the two are not cached apart", theme)
			}
			for _, l := range []string{"+ added", "- removed"} {
				if lineOf(t, colored, l) != lineOf(t, plainOne, l) {
					t.Errorf("theme %d: %q is %q, with no colors %q", theme, l, lineOf(t, colored, l), lineOf(t, plainOne, l))
				}
			}
			if theme.WithNoColor(true).Light() != (base == Light) || theme.WithNoColor(true).WithNoColor(false) != theme {
				t.Errorf("theme %d: Light or WithNoColor", theme)
			}
		}
	}
	if draw(Dark) == draw(Light) {
		t.Error("dark is light")
	}
}
