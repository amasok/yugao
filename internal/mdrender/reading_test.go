package mdrender

import (
	"context"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark-emoji/definition"
)

// The emoji's names, the HTML comments left out and the long URLs shortened (#313,
// openspec/changes/archive/2026-12-24-overview-reading design.md 5 to 8).

// oneLineOf is what is drawn of body in one line, its spaces folded.
func oneLineOf(t *testing.T, body string, width int, theme Theme) (string, int) {
	t.Helper()
	res := renderAs(t, body, width, theme)
	if res.Raw() {
		t.Fatalf("%q is raw: %v", body, res.Reason)
	}
	return strings.Join(strings.Fields(plain(res.Text)), " "), res.Hidden
}

func TestEmoji(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, body, want string }{
		{"two cells", ":car: :white_check_mark: :+1:", "🚗 ✅ 👍"},
		{"one cell and a selector", ":warning: :heart:", "⚠ ❤"},
		{"two cells and a selector", ":congratulations:", "㊗"},
		{"flags", ":jp: :england:", ":jp: :england:"},
		{"joined", ":man_technologist:", ":man_technologist:"},
		{"keycap", ":one: :hash:", ":one: :hash:"},
		{"only GitHub's", ":octocat:", ":octocat:"},
		{"not a name", ":nosuch: :: : :car", ":nosuch: :: : :car"},
		{"a line of a file", "main.go:100: undefined", "main.go:100: undefined"},
		{"a digit after", ":100:5 x:car:", ":100:5 x:car:"},
		{"next to Japanese", "完了:tada:です", "完了🎉です"},
		{"one after another", ":car::car:", "🚗🚗"},
		{"in marks", "**:car:** ~~:car:~~", "🚗 🚗"},
		{"heading", "## :car: x", "🚗 x"},
		{"table", "| a |\n|---|\n| :car: |", "a --- 🚗"},
		{"link's text", "[:car: x](https://a.example/)", "🚗 x ⟨https://a.example/⟩"},
		{"code", "`:car:`", ":car:"},
		{"code block", "```\n:car:\n```", ":car:"},
		{"URL", "https://a.example/:car: <https://b.example/:car:>", "https://a.example/:car: https://b.example/:car:"},
		{"link's URL", "[x](https://a.example/:car:)", "x ⟨https://a.example/:car:⟩"},
		{"HTML", "x <b title=\":car:\">", "x <b title=\":car:\">"},
		{"alt", "![a :car: b](https://a.example/i.png)", "[画像: a :car: b] ⟨https://a.example/i.png⟩"},
		{"escaped", `\:car:`, `\:car:`}, // (glamour keeps this backslash)
	} {
		for _, whole := range []bool{false, true} {
			got, _ := oneLineOf(t, tt.body, 80, Dark.WithWhole(whole))
			if tt.name == "table" {
				got = strings.NewReplacer("─", "-").Replace(got)
				if !strings.Contains(got, "🚗") {
					t.Errorf("%s: %q", tt.name, got)
				}
				continue
			}
			if got != tt.want {
				t.Errorf("%s (whole %v): %q, want %q", tt.name, whole, got, tt.want)
			}
		}
	}
	if got, _ := oneLineOf(t, "a :car: :warning:", 80, Dark.WithASCII(true)); got != "a :car: :warning:" {
		t.Errorf("ASCII: %q", got)
	}
}

// Every name of the table: what it is replaced by has one width, counted as one glyph or
// rune by rune, and no name is longer than what the parser looks for.
func TestEmojiWidths(t *testing.T) {
	t.Parallel()
	names := emojiNames(t)
	drawn := 0
	for _, name := range names {
		if len(name) > maxEmojiName {
			t.Errorf("%s is over maxEmojiName", name)
		}
		s, ok := emojiText(name)
		if !ok {
			continue
		}
		drawn++
		sum := 0
		for _, r := range s {
			sum += ansi.StringWidthWc(string(r))
		}
		if w := ansi.StringWidth(s); w != sum || w < 1 || w > 2 || utf8.RuneCountInString(s) != 1 {
			t.Errorf(":%s: %q is %d cells, %d rune by rune", name, s, w, sum)
		}
	}
	if len(names) < 1800 || drawn < 1300 {
		t.Errorf("%d names, %d drawn", len(names), drawn)
	}
}

// Comments left out, by where and how they are written: how many, and what is drawn without
// and with them (design.md 6.1).
func TestHiddenComments(t *testing.T) {
	t.Parallel()
	const s = "<!-- s -->"
	for _, tt := range []struct {
		name, body string
		hidden     int
		want       string // drawn without them ("" with hidden 0: all of it)
	}{
		{"block", "a\n\n" + s + "\n\nb", 1, "a b"},
		{"block of lines", "a\n\n<!--\nx\n\ny\n-->\n\nb", 1, "a b"},
		{"two in a block", s + " " + s + "\n\nb", 2, "b"},
		{"two blocks", s + "\n" + s + "\nb", 2, "b"},
		{"in a line", "a " + s + " b", 1, "a b"},
		{"two in a line", "a " + s + s + " b", 2, "a b"},
		{"over lines", "a <!-- x\ny --> b", 1, "a b"},
		{"at a line's end", "a " + s + "\nb", 1, "a b"},
		{"dashes inside", "a <!-- x -- y --> b", 1, "a b"},
		{"block ending in a dash", "<!-- a --->\n\nb", 1, "b"},
		{"heading", "## a " + s, 1, "a"},
		{"list", "- a " + s + "\n- b\n\n  " + s, 2, "• a • b"},
		{"only one in an item", "- " + s + "\n- b", 1, "• • b"},
		{"quote", "> a\n>\n> " + s, 1, "│ a"},
		{"alt", "![x " + s + " z](https://a.example/i)", 1, "[画像: x z] ⟨https://a.example/i⟩"},
		{"alt in alt", "![x ![y " + s + "](u) z](https://a.example/i)", 1, "[画像: x y z] ⟨https://a.example/i⟩"},
		{"link's text", "[x " + s + "](https://a.example/)", 1, "x ⟨https://a.example/⟩"},
		{"alone", s, 1, ""},
		{"yugao's mark", "a\n\n<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->", 1, "a"},

		{"not closed", "a\n\n<!-- s\n\nb", 0, ""},
		{"not closed in a line", "a <!-- s b", 0, ""},
		{"empty 1", "<!--> s -->", 0, ""},
		{"empty 2", "<!---> s -->", 0, ""},
		{"empty in a line", "a <!--> s -->", 0, ""},
		{"closed by --!>", "<!-- x --!> s -->", 0, ""},
		{"closed by --!> in a line", "a <!-- x --!> s -->", 0, ""},
		{"dash in a line", "a <!-- s ---> c", 0, ""},
		{"text after", s + " b", 0, ""},
		{"a second not closed", s + " <!-- b", 0, ""},
		{"details", "<details>\n" + s + "\n</details>", 0, ""},
		{"code", "`" + s + "`", 0, ""},
		{"code block", "```\n" + s + "\n```", 0, ""},
		{"indented", "    " + s, 0, ""},
		{"entities", "a &lt;!-- s --&gt;", 0, ""},
	} {
		got, hidden := oneLineOf(t, tt.body, 80, Dark)
		all, none := oneLineOf(t, tt.body, 80, Dark.WithWhole(true))
		if hidden != tt.hidden || none != 0 {
			t.Errorf("%s: %d hidden, want %d (%d drawn whole)", tt.name, hidden, tt.hidden, none)
		}
		switch {
		case tt.hidden > 0:
			if got != tt.want {
				t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
			}
			if strings.Count(all, "<!--") != tt.hidden || strings.Count(all, "-->") != tt.hidden {
				t.Errorf("%s: drawn whole %q", tt.name, all)
			}
		case got != all || !strings.Contains(got, "<!--") || !strings.Contains(got, "s"):
			t.Errorf("%s: %q, whole %q", tt.name, got, all)
		}
	}
	// In a table's cell.
	if got, hidden := oneLineOf(t, "| a |\n|---|\n| b "+s+" |", 80, Dark); hidden != 1 || strings.Contains(got, "s") {
		t.Errorf("table: %d %q", hidden, got)
	}
	// A body shown raw hides nothing.
	if res := render(t, strings.Repeat("> ", MaxNesting+1)+s); !res.Raw() || res.Hidden != 0 || !strings.Contains(res.Text, s) {
		t.Errorf("raw: %d %q", res.Hidden, res.Text)
	}
}

// A comment where the drawing leaves the text out is neither hidden nor told: the body is raw,
// on every screen.
func TestDroppedComments(t *testing.T) {
	t.Parallel()
	const s = "<!-- s -->"
	for name, body := range map[string]string{
		"link's title":        `[x](https://a.example/ "` + s + `")`,
		"image's title":       `![x](https://a.example/ "` + s + `")`,
		"reference's title":   "[x]\n\n[x]: https://a.example/ \"" + s + `"`,
		"definition not used": "a\n\n[x]: https://a.example/ \"" + s + `"`,
		"after the language":  "```go " + s + "\nx\n```",
		"a cell too many":     "| a |\n|---|\n| b | " + s + " |",
		"cut by a cell":       "| a |\n|---|\n| b <!-- x | s --> |",
		"with one told":       s + "\n\n[x](https://a.example/ \"" + s + `")`,
	} {
		for _, th := range []Theme{Dark, Dark.WithWhole(true)} {
			if res := renderAs(t, body, 80, th); res.Reason != Dropped || res.Hidden != 0 || res.Text != body {
				t.Errorf("%s (%d): reason %v, %d hidden, %q", name, th, res.Reason, res.Hidden, res.Text)
			}
		}
	}
	// An arrow in what is drawn is no comment dropped.
	for _, body := range []string{"```mermaid\nA --> B\n```", "a --> b `c --> d`", "| a |\n|---|\n| b --> c |", "| a | b |\n|---|---|\n| x <!-- y | z --> |"} {
		if res := renderAs(t, body, 80, Dark); res.Raw() || !strings.Contains(plain(res.Text), "-->") {
			t.Errorf("%q: reason %v, %q", body, res.Reason, res.Text)
		}
	}
	// Without one, they are drawn as they were.
	if got, _ := oneLineOf(t, `[x](https://a.example/ "s")`, 80, Dark); got != "x ⟨https://a.example/⟩" {
		t.Errorf("a title: %q", got)
	}
}

// What an image's alt holds is shown when it is not hidden: HTML and URLs were dropped with
// nothing told.
func TestHiddenCommentsAlt(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"![x <b> z](https://a.example/i)":                "[画像: x <b> z] ⟨https://a.example/i⟩",
		"![x <!-- s ---> z](https://a.example/i)":        "[画像: x <!-- s ---> z] ⟨https://a.example/i⟩",
		"![x <https://b.example/> z](https://a.example)": "[画像: x https://b.example/ z] ⟨https://a.example⟩",
	} {
		if got, hidden := oneLineOf(t, body, 80, Dark); got != want || hidden != 0 {
			t.Errorf("%s: %d %q", body, hidden, got)
		}
	}
	if got, _ := oneLineOf(t, "![x <!-- s --> z](https://a.example/i)", 80, Dark.WithWhole(true)); got != "[画像: x <!-- s --> z] ⟨https://a.example/i⟩" {
		t.Errorf("whole: %q", got)
	}
}

func TestShortURL(t *testing.T) {
	t.Parallel()
	const doc = "https://docs.example.com/guide/pricing/2026/rounding-rules/index.html?lang=ja#step-3"
	pad := strings.Repeat("a", 100)
	for _, tt := range []struct {
		name, url string
		limit     int
		want      string // "": as it is
	}{
		{"wide", doc, 60, "https://docs.example.com/guide/pricing/2026/rou…ng=ja#step-3"},
		{"narrow", doc, 41, "https://docs.example.com/guide/pric…tep-3"},
		{"fits", doc, len(doc), ""},
		{"one over", doc, len(doc) - 1, "https://docs.example.com/guide/pricing/2026/rounding-rules/inde…html?lang=ja#step-3"},
		{"no room", doc, 31, "https://docs.example.com/…"},
		{"least room", doc, 32, "https://docs.example.com/guid…-3"},
		{"port", "https://h.example:8443/" + pad, 40, "https://h.example:8443/" + strings.Repeat("a", 10) + "…" + strings.Repeat("a", 6)},
		{"http and query", "http://h.example?" + pad, 20, "http://h.example?…"},
		{"fragment", "http://h.example#" + pad, 10, "http://h.example#…"},
		{"another host in the query", "https://h.example/go?url=https://evil.example/" + pad, 30, "https://h.example/go?url=…aaaa"},
		{"long subdomain", "https://github.com.login." + pad + ".evil.example/" + pad, 60, "https://github.com.login." + pad + ".evil.example/…"},
		{"punycode", "https://xn--gthub-n4a.com/" + pad, 30, "https://xn--gthub-n4a.com/…"},
		{"not shorter", "https://" + pad + ".example/a", 60, ""},
		{"only a host", "https://" + pad + ".example", 60, ""},
		{"wide glyphs", "https://h.example/" + strings.Repeat("あ", 30), 38, "https://h.example/" + strings.Repeat("あ", 6) + "…" + strings.Repeat("あ", 3)},

		{"user", "https://github.com@evil.example/" + pad, 60, ""},
		{"user and password", "https://github.com:443@evil.example/" + pad, 60, ""},
		{"escaped user", "https://github.com%40evil.example/" + pad, 60, ""},
		{"backslash", `https://github.com\@evil.example/` + pad, 60, ""},
		{"backslash after", `https://github.com/\evil.example/` + pad, 60, ""},
		{"another script", "https://gіthub.com/" + pad, 60, ""},
		{"escape in the host", "https://%65vil.example/" + pad, 60, ""},
		{"IPv6", "https://[::1]/" + pad, 60, ""},
		{"no host", "https:///evil.example/" + pad, 60, ""},
		{"long port", "https://h.example:844300/" + pad, 60, ""},
		{"mailto", "mailto:a@b.example?" + pad, 60, ""},
		{"data", "data:text/html," + pad, 60, ""},
		{"javascript", "javascript:" + pad, 60, ""},
		{"no scheme", "//h.example/" + pad, 60, ""},
		{"relative", "docs/" + pad, 60, ""},
	} {
		want := tt.want
		if want == "" {
			want = tt.url
		}
		if got := shortURL(tt.url, tt.limit, "…"); got != want {
			t.Errorf("%s: %q, want %q", tt.name, got, want)
		}
	}
	if got := shortURL(doc, 60, "..."); got != "https://docs.example.com/guide/pricing/2026/r...ng=ja#step-3" {
		t.Errorf("ASCII: %q", got)
	}

	// Drawn: links, images and bare URLs, by the width and the theme.
	for body, want := range map[string]string{
		"[x](" + doc + ")":  "x ⟨https://docs.example.com/guide/pricing/2026/rou…ng=ja#step-3⟩",
		"![x](" + doc + ")": "[画像: x] ⟨https://docs.example.com/guide/pricing/2026/rou…ng=ja#step-3⟩",
		"<" + doc + ">":     "https://docs.example.com/guide/pricing/2026/rou…ng=ja#step-3",
		doc:                 "https://docs.example.com/guide/pricing/2026/rou…ng=ja#step-3",
		"[https://github.com/a](https://evil.example/" + pad + ")": "https://github.com/a ⟨https://evil.example/" +
			strings.Repeat("a", 25) + "…" + strings.Repeat("a", 13) + "⟩",
	} {
		if got, _ := oneLineOf(t, body, 120, Dark); got != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
		if got, _ := oneLineOf(t, body, 200, Dark.WithWhole(true)); strings.Contains(got, "…") {
			t.Errorf("%s: whole %q", body, got)
		}
	}
	if got, _ := oneLineOf(t, "<"+doc+">", 43, Dark); got != "https://docs.example.com/guide/pric…tep-3" {
		t.Errorf("width 43: %q", got)
	}
	if got, _ := oneLineOf(t, "<"+doc+">", 80, Dark.WithASCII(true)); !strings.Contains(got, "/r...ng") {
		t.Errorf("ASCII theme: %q", got)
	}
}

// Whatever the URL and the limit, the host stays whole at its start, the dots are not next to
// it, and what is over the limit is only the host.
func TestShortURLRandom(t *testing.T) {
	t.Parallel()
	parts := []string{"a", "evil.example", "/", "?", "#", "@", ":", "443", "%2f", "é", "e\u0301", "あ", "👨‍👩‍👧", "-", ".", `\`, "…", "xn--a"}
	rnd := rand.New(rand.NewSource(1))
	cut := 0
	for range 50_000 {
		var b strings.Builder
		b.WriteString("https://h")
		for range 1 + rnd.Intn(40) {
			b.WriteString(parts[rnd.Intn(len(parts))])
		}
		u := clipURL(b.String())
		limit := 8 + rnd.Intn(60)
		got := shortURL(u, limit, "…")
		if got == u {
			continue
		}
		cut++
		host := u[:len("https://")+strings.IndexAny(u[len("https://"):], "/?#")]
		if !strings.HasPrefix(got, host) || len(got) == len(host) || !strings.ContainsRune("/?#", rune(got[len(host)])) ||
			strings.ContainsAny(host, `@\%`) || !utf8.ValidString(got) {
			t.Fatalf("%q in %d: %q", u, limit, got)
		}
		if w := ansi.StringWidth(got); w >= ansi.StringWidth(u) || w > max(limit, len(host)+2) {
			t.Fatalf("%q in %d: %q is %d cells", u, limit, got, w)
		}
		before, after, _ := strings.Cut(got[len(host):], "…")
		if !strings.HasPrefix(u[len(host):], before) || after != "" && !strings.HasSuffix(got, u[len(u)-1:]) {
			t.Fatalf("%q in %d: %q is not of it", u, limit, got)
		}
	}
	if cut < 1000 {
		t.Errorf("only %d were cut", cut)
	}
}

// One Renderer keeps the two drawings of a body apart, whichever came first.
func TestWholeCache(t *testing.T) {
	t.Parallel()
	body := "a <!-- s --> https://docs.example.com/" + strings.Repeat("b", 100)
	for _, first := range []bool{false, true} {
		r := cpuRenderer(t, defaultWait, nil)
		for _, whole := range []bool{first, !first, first} {
			th := Dark.WithWhole(whole)
			res := r.Render(context.Background(), body, 60, th)
			again, ok := r.Cached(body, 60, th)
			if !ok || again != res {
				t.Errorf("whole %v: cached %v %+v", whole, ok, again)
			}
			if strings.Contains(plain(res.Text), "<!-- s -->") != whole || strings.Contains(res.Text, "…") == whole || (res.Hidden == 0) != whole {
				t.Errorf("first %v, whole %v: %d %q", first, whole, res.Hidden, plain(res.Text))
			}
		}
	}
	if Dark.WithWhole(true).WithWhole(false) != Dark || !Light.WithWhole(true).Light() || Light.WithWhole(true).normal() != Light|wholeTheme {
		t.Error("WithWhole")
	}
}

// Bodies of 64 KiB of what is looked for are drawn (or turned away) in time.
func TestReadingLimits(t *testing.T) {
	t.Parallel()
	for name, unit := range map[string]string{
		"emoji": ":car: ", "colons": ":", "names not closed": ":a", "comments in lines": "a <!--b-->", "comments in a block": "<!--b-->",
		"comment blocks": "<!--b-->\n\n", "not closed": "a <!--", "not closed in a block": "<!--", "--!>": "<!-- --!>",
		"URLs": "<https://h.example/" + strings.Repeat("a", 60) + "> ", "alts": "![<!--b-->](u) ",
	} {
		for _, whole := range []bool{false, true} {
			res := renderAs(t, strings.Repeat(unit, MaxBodyBytes/len(unit)), 80, Dark.WithWhole(whole))
			if name == "comment blocks" && !whole && res.Hidden == 0 && !res.Raw() {
				t.Errorf("%s: none hidden", name)
			}
		}
	}
	long := "https://h.example/" + strings.Repeat("あ", MaxURLRunes)
	renderAs(t, strings.Repeat("<"+long+">\n", MaxBodyBytes/(len(long)+3)), 80, Dark)
}

// emojiNames are the short names of GitHub's table, which the library only looks up: read
// from its map.
func emojiNames(t *testing.T) []string {
	t.Helper()
	m := reflect.ValueOf(definition.Github()).Elem().FieldByName("m")
	if m.Kind() != reflect.Map {
		t.Fatal("the library keeps its names another way")
	}
	var out []string
	for _, k := range m.MapKeys() {
		out = append(out, k.String())
	}
	return out
}
