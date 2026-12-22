package mdrender

import (
	"context"
	"strings"
	"testing"
)

// lineOf is the line of s (with its sequences) whose text has want.
func lineOf(t *testing.T, s, want string) string {
	t.Helper()
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(sgrRe.ReplaceAllString(l, ""), want) {
			return l
		}
	}
	t.Fatalf("no line %q in %q", want, s)
	return ""
}

// The lines added and removed in a ```diff block are colored, each its own way and not as the
// line kept; another block's are not, and the text stays as it is written
// (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3.3).
func TestDiffBlockColors(t *testing.T) {
	t.Parallel()
	const lines = "+ added &amp; \\* **x**\n- removed\n  kept\n"
	for _, theme := range []Theme{Dark, Light, Dark.WithASCII(true)} {
		draw := func(body string) string {
			res := cpuRenderer(t, defaultWait, nil).Render(context.Background(), body, 80, theme)
			if res.Raw() {
				t.Fatalf("%q is raw: %v", body, res.Reason)
			}
			assertTerminalSafe(t, res.Text)
			return res.Text
		}
		got := draw("before\n\n```diff\n" + lines + "```\n")
		code := draw("before\n\n```go\n" + lines + "```\n")
		if plain(got) != plain(code) {
			t.Errorf("the text changed:\n%q\n%q", plain(got), plain(code))
		}
		color := func(s, text string) string {
			before, _, _ := strings.Cut(lineOf(t, s, text), text[:1])
			return before[strings.LastIndex(before, "\x1b")+0:]
		}
		add, del := color(got, "+ added"), color(got, "- removed")
		if add == del || add == color(code, "+ added") || del == color(code, "- removed") {
			t.Errorf("theme %v: added %q, removed %q, in another block %q", theme, add, del, color(code, "+ added"))
		}
		if k := lineOf(t, got, "  kept"); strings.Contains(k, strings.TrimSpace(del)) || k != lineOf(t, code, "  kept") {
			t.Errorf("theme %v: the line kept is %q, in another block %q", theme, k, lineOf(t, code, "  kept"))
		}
	}
	// In a list and a quote too, and with an escape written as text.
	res := render(t, "- item\n\n  ```diff\n  +a\n  ```\n\n> ```DIFF title\n> -b \x1b[31mred\n> ```\n")
	mustContain(t, plain(res.Text), "+a", "-b")
}
