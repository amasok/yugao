package mdrender

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
)

// Random nested Markdown with words that are in it once: what is drawn whole and not raw has
// every one of them (#315). The words are not put where a short name may be left out.
func TestDroppedTextAttackRandom(t *testing.T) {
	t.Parallel()
	const u = "https://a.example/"
	rnd := rand.New(rand.NewPCG(315, 1))
	n := 0
	tok := func() string { n++; return fmt.Sprintf("秘%d秘", n) }
	var inline func(d int) string
	inline = func(d int) string {
		if d > 2 {
			return tok()
		}
		s := func() string { return inline(d + 1) }
		fs := []func() string{
			tok, tok,
			func() string { return "**" + s() + "**" },
			func() string { return "~~" + s() + "~~" },
			func() string { return "`" + tok() + "\n" + tok() + "`" },
			func() string { return "[" + s() + "](" + u + tok() + ")" },
			func() string { return "[" + s() + "](" + u + ` "` + tok() + `")` },
			func() string { return "![" + s() + "](" + u + tok() + ")" },
			func() string { return "[" + s() + "][r1]" },
			func() string { return "[" + s() + "]" },
			func() string { return "<b " + tok() + "=\"" + tok() + "\">" },
			func() string { return "<!-- " + tok() + " -->" },
			func() string { return "<" + u + tok() + ">" },
			func() string { return "&amp;" + tok() + "&#65;&copy;" },
			func() string { return "\\[" + tok() + "\\](" + tok() + ")" },
			func() string { return ":car:" + tok() + " :+1: " },
			func() string { return "a[^" + tok() + "]" },
			func() string { return "\\\n" + tok() },
			func() string { return s() + " " + s() },
		}
		return fs[rnd.IntN(len(fs))]()
	}
	var block func(d int) string
	block = func(d int) string {
		if d > 2 {
			return inline(1)
		}
		b := func() string { return block(d + 1) }
		in := func(first, rest string) string { return first + strings.ReplaceAll(b(), "\n", "\n"+rest) }
		fs := []func() string{
			func() string { return inline(0) },
			func() string { return "# " + inline(0) + " #" + tok() },
			func() string { return in("> ", "> ") },
			func() string { return in("> ", "") },
			func() string { return in("- ", "  ") },
			func() string { return in("3. ", "   ") },
			func() string { return in("- [x] ", "  ") },
			func() string { return in("    ", "    ") },
			func() string { return "```\n" + b() + "\n```" },
			func() string { return "```" + tok() + " " + tok() + "\nx\n```" },
			func() string { return "<div>\n" + b() + "\n</div>" },
			func() string {
				return "| " + inline(1) + " |\n|---|\n| " + inline(1) + " |\n| " + inline(1) + " | " + inline(1) + " |"
			},
			func() string { return "[r1]: " + u + tok() },
			func() string { return "[" + tok() + "]: " + u + tok() + ` "` + tok() + `"` },
			func() string { return b() + "\n" + b() },
			func() string { return b() + "\n\n" + b() },
		}
		return fs[rnd.IntN(len(fs))]()
	}
	words := regexp.MustCompile(`秘\d+秘`)
	gaps := regexp.MustCompile(`[\s│|]+`)
	drawnBodies := 0
	for i := range 1500 {
		n = 0
		body := block(0)
		if i%2 == 0 {
			body += "\n\n" + block(0)
		}
		if i%3 == 0 {
			body += "\n\n[r1]: " + u
		}
		res := draw(body, 500, Dark.WithWhole(true))
		if res.Reason != Rendered {
			continue
		}
		drawnBodies++
		got := gaps.ReplaceAllString(plain(res.Text), "")
		for _, w := range words.FindAllString(body, -1) {
			if !strings.Contains(got, w) {
				t.Fatalf("%s is not drawn:\n%q\n%q", w, body, plain(res.Text))
			}
		}
	}
	if drawnBodies < 300 { // (the test would say nothing of bodies all raw)
		t.Errorf("%d bodies drawn", drawnBodies)
	}
}

// The edges of the names and of the URLs that are not counted.
func TestDroppedTextAttackLimits(t *testing.T) {
	t.Parallel()
	const u = "https://a.example/"
	name := strings.Repeat("a", 20) // the limit decided in #315
	long := u + strings.Repeat("a", MaxURLRunes-len(u))
	// Over the limit in bytes, not in letters.
	wide := u + strings.Repeat("あ", MaxURLRunes-len(u))
	for _, c := range []struct {
		name, body string
		want       Reason
	}{
		// With no letters, the comparison of the letters says nothing of these.
		{"a cell of marks past the table", "| a |\n|---|\n| b | ??? |", Dropped},
		{"a definition's title of marks", "[x]\n\n[x]: " + u + ` "???"`, Dropped},
		// No link has this title: it is the second definition's.
		{"a second definition's title of marks", "[x]\n\n[x]: " + u + "\n[x]: " + u + ` "???"`, Dropped},
		{"a second definition's URL, other in marks only", "[x]\n\n[x]: " + u + "\n[x]: " + u + "???", Dropped},
		{"language at the limit", "```" + name + "\nx\n```", Rendered},
		{"language over it", "```" + name + "a\nx\n```", Dropped},
		{"language of every mark", "```a+b-c_d.e#f\nx\n```", Rendered},
		{"language with a colon", "```ts:a\nx\n```", Dropped},
		{"label at the limit", "[x][" + name + "]\n\n[" + name + "]: " + u, Rendered},
		{"label over it", "[x][" + name + "a]\n\n[" + name + "a]: " + u, Dropped},
		{"definition's URL at the limit", "[x]\n\n[x]: " + long, Rendered},
		{"definition's URL over it", "[x]\n\n[x]: " + long + "a", Dropped},
		{"definition's URL of wide letters", "[x]\n\n[x]: " + wide, Rendered},
	} {
		if res := renderAs(t, c.body, 120, Dark.WithWhole(true)); res.Reason != c.want {
			t.Errorf("%s: reason %v, want %v", c.name, res.Reason, c.want)
		}
	}
}

// A PR's body as GitHub gives it, with CR LF, is drawn: only what says something not drawn
// makes it raw.
func TestDroppedTextAttackPullRequestBodies(t *testing.T) {
	t.Parallel()
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	for name, body := range map[string]string{
		"written by hand": "## 概要\n\n- #123 を直す (@user)\n\nCloses #1\n\n- [x] `go test ./...`\n- [ ] 手で確認\n\n" +
			"🤖 Generated with [Claude Code](https://claude.com/claude-code)",
		"screenshots": "<img width=\"800\" alt=\"shot\" src=\"https://a.example/1\" />\n\n" +
			"| before | after |\n|---|---|\n| ![a](https://a.example/1.png) | ![b](https://a.example/2.png) |",
		"a bot's summary": "<!-- generated -->\n\n## Summary\n\n* **New**\n  * a\n\n<details>\n<summary>Notes</summary>\n\n```diff\n+a\n-b\n```\n\n</details>",
		"a changelog":     "**Full Changelog**: https://a.example/compare/v1...v2\n\n* fix: x by @u in https://a.example/pull/1",
		"quoted alert":    "> [!NOTE]\n> text\n\n```suggestion\nx\n```",
	} {
		if res := renderAs(t, crlf(body), 100, Dark.WithWhole(true)); res.Raw() {
			t.Errorf("%s: raw, %v", name, res.Reason)
		}
	}
	for name, body := range map[string]string{
		"a comment by a definition": "Bumps a.\n\n[//]: # (dependabot-automerge-start)",
		"a row under a table":       "| a |\n|---|\n09. | secret |\n    |---|",
	} {
		if res := renderAs(t, crlf(body), 100, Dark.WithWhole(true)); res.Reason != Dropped {
			t.Errorf("%s: reason %v", name, res.Reason)
		}
	}
}
