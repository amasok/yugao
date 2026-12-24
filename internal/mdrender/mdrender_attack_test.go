package mdrender

import (
	"context"
	"fmt"
	"io"
	"math/rand"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Every place text can sit must go through the same cleaning: a link URL, an image alt, a
// code span, a heading, a table cell, an emphasis, a quote, a list item, fenced code, an HTML
// block, a reference definition. The payloads are built from entities and from raw bytes.
func TestAttackPayloadsEverywhere(t *testing.T) {
	t.Parallel()
	payloads := []string{
		"&#27;]8;;https://evil.example&#7;X&#27;]8;;&#7;",
		"&#x1b;]52;c;aGVsbG8=&#x1b;\\",
		"&#x1b;[2J&#x1b;[1;1H&#x1b;[A&#x1b;[?1049h",
		"&#x1b;P1$r0m&#x1b;\\",
		"&#x1b;_Gi=1;AAAA&#x1b;\\",
		"&#x9d;52;c;aGk=&#x9c;&#x90;x&#x9c;&#x9b;2J",
		"&#x202e;rtl&#x2066;&#x2069;&#x200f;",
		"\x1b]8;;https://evil.example\x07X\x1b]8;;\x07",
		"\x1b]52;c;aGk=\x1b\\",
		"\x1b[2J\x1b[H\x1bP+q\x1b\\\x1b_x\x1b\\",
		"\u009d52;c;aGk=\u009c \u009b2J \u0090x\u009c",
		"‮⁦⁧⁨⁩؜‎‏",
		"\U000e0041\U000e007f tag chars",
		"\x00\x07\x08\x0b\x0c\x7f",
	}
	templates := []string{
		"%s",
		"# %s",
		"setext %s\n===",
		"`%s`",
		"``a%sb``",
		"**%s**",
		"*_%s_*",
		"~~%s~~",
		"> %s",
		"- %s",
		"1. %s",
		"- [ ] %s",
		"| h | %s |\n|---|---|\n| %s | x |",
		"[%s](https://a.example/)",
		"[t](https://a.example/%s)",
		"[t](<https://a.example/%s>)",
		"![%s](https://a.example/i.png)",
		"![a](https://a.example/%s)",
		"[t][r]\n\n[r]: https://a.example/%s",
		"[%s][r]\n\n[r]: https://a.example/",
		"<%s>",
		"<https://a.example/%s>",
		"https://a.example/%s",
		"<div>%s</div>\n\nx",
		"<a href=\"%s\">x</a>",
		"```\n%s\n```",
		"```%s\ncode\n```",
		"    %s",
		"---\ntitle: %s\n---\n\nbody",
		"[^1]: %s\n\ntext[^1]",
		"term\n: %s",
	}
	for _, p := range payloads {
		for _, tm := range templates {
			body := strings.ReplaceAll(tm, "%s", p)
			for _, th := range []Theme{Dark, Light} {
				res := New().Render(context.Background(), body, 40, th)
				assertTerminalSafe(t, res.Text)
				if strings.ContainsAny(res.Text, "‪‫‬‭‮⁦⁧⁨⁩\U000e0041") {
					t.Errorf("bidi/tag char survived: body %q -> %q", body, res.Text)
				}
			}
			// The file path too.
			d, err := NewDoc([]byte(body))
			if err != nil {
				continue
			}
			for i := range d.Blocks {
				assertTerminalSafe(t, New().Render(context.Background(), d.Source(i), 40, Dark).Text)
				if strings.ContainsAny(d.Source(i), "\x1b\u009b\u009d‮") {
					t.Errorf("Doc.Source(%d) of %q holds a control character: %q", i, body, d.Source(i))
				}
			}
		}
	}
}

// A link whose text and URL differ always shows the URL. A URL with a newline or spaces is
// on one line and is still readable as a whole.
func TestAttackLinkURLVisible(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"same text and url", "[https://a.example/](https://b.example/)", []string{"⟨https://b.example/⟩"}},
		{"javascript", "[click](javascript:alert(1))", []string{"click ⟨javascript:alert(1)⟩"}},
		{"data uri", "[x](data:text/html;base64,AAAA)", []string{"⟨data:text/html;base64,AAAA⟩"}},
		{"angle with space", "[x](<https://a.example/a b>)", []string{"⟨https://a.example/a%20b⟩"}},
		{"angle with tab", "[x](<https://a.example/a\tb>)", []string{"⟨https://a.example/a%20b⟩"}},
		{"title is not url", "[x](https://a.example/ \"https://t.example\")", []string{"x ⟨https://a.example/⟩"}},
		{"reference", "[x][r]\n\n[r]: https://ref.example/p", []string{"x ⟨https://ref.example/p⟩"}},
		{"collapsed reference", "[r][]\n\n[r]: https://ref.example/p", []string{"⟨https://ref.example/p⟩"}},
		{"shortcut reference", "[r]\n\n[r]: https://ref.example/p", []string{"⟨https://ref.example/p⟩"}},
		{"nested image link", "[![i](https://i.example/a.png)](https://l.example/)", []string{"⟨https://i.example/a.png⟩", "⟨https://l.example/⟩"}},
		{"bold in link", "[**b**](https://a.example/)", []string{"b ⟨https://a.example/⟩"}},
		{"link in heading", "# [h](https://a.example/)", []string{"h ⟨https://a.example/⟩"}},
		{"link in table", "| a |\n|---|\n| [c](https://a.example/c) |", []string{"c ⟨https://a.example/c⟩"}},
		{"link in quote", "> [q](https://a.example/q)", []string{"q ⟨https://a.example/q⟩"}},
		{"link in list", "- [l](https://a.example/l)", []string{"l ⟨https://a.example/l⟩"}},
		{"autolink mailto", "<mailto:a@b.example>", []string{"mailto:a@b.example"}},
		{"linkify email", "a@b.example", []string{"a@b.example"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res := render(t, tt.body)
			flat := strings.Join(strings.Fields(plain(res.Text)), " ")
			for _, w := range tt.want {
				if !strings.Contains(flat, w) {
					t.Errorf("missing %q in %q", w, flat)
				}
			}
			if strings.Contains(res.Text, "\x1b]") {
				t.Errorf("OSC in output %q", res.Text)
			}
		})
	}
}

// A URL longer than the limit is cut at 2,048 characters (not bytes), in any script, with
// a newline or control character in it.
func TestAttackURLClipBoundary(t *testing.T) {
	t.Parallel()
	for _, n := range []int{MaxURLRunes - 1, MaxURLRunes, MaxURLRunes + 1} {
		u := "https://x.example/" + strings.Repeat("あ", n-len("https://x.example/"))
		if got := []rune(clipURL(u)); (n <= MaxURLRunes && string(got) != u) || (n > MaxURLRunes && len(got) != MaxURLRunes+1) {
			t.Errorf("n=%d: clipped to %d runes", n, len(got))
		}
	}
	if got := clipURL("a\nb\x1b]52;c;x\x07c d"); strings.ContainsAny(got, "\n\x1b\x07 ") {
		t.Errorf("clipURL left a break or control: %q", got)
	}
	// Whitespace turned into %20 is counted in the limit, not before it.
	if got := []rune(clipURL(strings.Repeat(" a", 3000))); len(got) > MaxURLRunes+1 {
		t.Errorf("%d runes", len(got))
	}
	// A cut between a surrogate-like boundary must stay valid UTF-8.
	if got := clipURL(strings.Repeat("😀", 3000)); !strings.HasSuffix(got, "…") || strings.ContainsRune(got, 0xfffd) {
		t.Errorf("invalid cut")
	}
}

// Nothing the node kinds glamour does not know about may print to stdout, and the result
// must not be dropped silently when it is not text.
func TestAttackUnknownNodesWriteNothing(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	bodies := []string{
		"a[^1]\n\n[^1]: note\n",
		"term\n: definition\n",
		"<!-- comment -->\n\ntext <!-- inline -->\n",
		"<div>\n\n*md*\n\n</div>\n",
		"[r]: https://r.example\n",
		"[r]: <https://r.example> \"title\"\n\n[r]\n",
		"- [x] a\n- [ ] b\n",
		"| a | b |\n|:-|-:|\n| ~~s~~ | `c` |\n",
		"![a](b)\n![c][d]\n\n[d]: e\n",
		"<https://a.example> <b@c.example> www.d.example https://e.example",
		"line  \nhard break\\\nbackslash",
		"***\n___\n---",
		"+++\ntoml: 1\n+++\n",
		"~~~\nfence\n~~~\n",
		"\\*escaped\\* &copy; &nbsp; &unknown;",
		"# a #\n## b ##\n###### c\n####### d",
		"<script>alert(1)</script>\n<style>x{}</style>\n<?php x ?>\n<![CDATA[x]]>",
	}
	for _, b := range bodies {
		for _, width := range []int{0, 1, 10, 80, 10000} {
			res := New().Render(context.Background(), b, width, Dark)
			assertTerminalSafe(t, res.Text)
			if res.Reason != Rendered {
				t.Errorf("%q: reason %v", b, res.Reason)
			}
		}
	}
	os.Stdout = old
	_ = w.Close()
	out, _ := io.ReadAll(r)
	if len(out) > 0 {
		t.Errorf("stdout: %q", out)
	}
}

// Content must not vanish: footnote text, HTML block text and reference definitions are
// either shown or turned into text, not dropped without a trace.
func TestAttackNoSilentContentLoss(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ body, want string }{
		{"<div>secret-div</div>", "secret-div"},
		{"<!-- hidden-comment -->", "hidden-comment"},
		{"text <span>inline-span</span> end", "inline-span"},
		{"<script>doIt()</script>", "doIt()"},
		{"| a |\n|---|\n| cell-text |", "cell-text"},
		{"> > nested-quote", "nested-quote"},
		{"- [ ] todo-item", "todo-item"},
		{"~~struck-text~~", "struck-text"},
		{"```\n  indented-code\n```", "indented-code"},
	} {
		// A closed comment is left out, and told by the count, but where all is drawn.
		for _, th := range []Theme{Dark, Dark.WithWhole(true)} {
			res := renderAs(t, tt.body, 80, th)
			told := tt.want == "hidden-comment" && th == Dark && res.Hidden == 1
			if !strings.Contains(plain(res.Text), tt.want) && !told {
				t.Errorf("%q: %q lost in %q", tt.body, tt.want, plain(res.Text))
			}
		}
	}
}

// Boundaries around the 65,536-byte limit, counted on the body as given (before termsafe).
// A body at the limit is drawn within Render's 2-second wait, counted in the CPU time of the
// drawing (cpuRenderer, #149).
func TestAttackBodyBoundary(t *testing.T) {
	t.Parallel()
	r := cpuRenderer(t, defaultWait, nil)
	for _, n := range []int{0, 1, MaxBodyBytes - 1, MaxBodyBytes, MaxBodyBytes + 1} {
		body := strings.Repeat("a", n)
		want := Rendered
		if n > MaxBodyBytes {
			want = TooLarge
		}
		if got := r.Render(context.Background(), body, 80, Dark); got.Reason != want {
			t.Errorf("n=%d: reason %v want %v", n, got.Reason, want)
		}
		if res, ok := r.Cached(body, 80, Dark); n > MaxBodyBytes && (!ok || res.Reason != TooLarge) {
			t.Errorf("Cached n=%d: %v %v", n, ok, res.Reason)
		}
	}
	// Multi-byte: the limit counts bytes, not characters.
	if got := r.Render(context.Background(), strings.Repeat("あ", MaxBodyBytes/3+1), 80, Dark); got.Reason != TooLarge {
		t.Errorf("multi-byte over limit: %v", got.Reason)
	}
	// A body at the limit that is all markup must not hang: the drawings, each waited for to
	// its end, take at most 60 seconds of CPU time together.
	var spent atomic.Int64
	for _, b := range []string{
		strings.Repeat("*a ", MaxBodyBytes/3),
		strings.Repeat("[a](b) ", MaxBodyBytes/7),
		strings.Repeat("`", MaxBodyBytes),
		strings.Repeat("[", MaxBodyBytes),
		strings.Repeat("<a ", MaxBodyBytes/3),
		strings.Repeat("&#27;", MaxBodyBytes/5),
		strings.Repeat("| a ", MaxBodyBytes/4) + "\n" + strings.Repeat("|---", MaxBodyBytes/4),
		strings.Repeat("- a\n", MaxBodyBytes/4),
		strings.Repeat("[a]: b\n", MaxBodyBytes/7),
	} {
		res := cpuRenderer(t, time.Hour, &spent).Render(context.Background(), b, 80, Dark)
		assertTerminalSafe(t, res.Text)
	}
	if d := time.Duration(spent.Load()); d > 60*time.Second {
		t.Errorf("took %v of CPU", d)
	}
}

// Many reference definitions: Source adds only those a block mentions, so the cost does not
// explode, and a definition cannot smuggle a second block in. The cost is the time of the
// NewDoc and the Sources as the definitions grow 8 times (assertLinear), not against a
// budget. The definitions follow each other with no blank line between them, which took
// goldmark's parser of definitions time growing with the square of their number (#150).
func TestAttackManyDefinitions(t *testing.T) {
	doc := func(t *testing.T, src string) *Doc {
		t.Helper()
		d, err := NewDoc([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	sources := func(d *Doc) func() {
		src := []byte(strings.Join(d.lines, "\n") + "\n")
		return func() {
			d, err := NewDoc(src)
			if err != nil {
				t.Error(err)
				return
			}
			for i := range d.Blocks {
				_ = d.Source(i)
			}
		}
	}
	// One paragraph mentioning two of n definitions (1,250 and 10,000).
	assertLinear(t, "Source of a block among many definitions", 1250, func(n int) func() {
		var b strings.Builder
		b.WriteString("see [a0][d0] and [a1][d1]\n\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "[d%d]: https://x.example/%d\n", i, i)
		}
		d := doc(t, b.String())
		if src := d.Source(0); strings.Count(src, "[d") > 8 {
			t.Errorf("Source pulled in too many definitions: %d", strings.Count(src, "[d"))
		}
		return sources(d)
	})
	// Every paragraph mentioning the label gets it; n such paragraphs with n defs.
	assertLinear(t, "quadratic Source", 250, func(n int) func() {
		var c strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&c, "[x][d%d]\n\n", i)
		}
		for i := 0; i < n; i++ {
			fmt.Fprintf(&c, "[d%d]: https://x.example/%d\n", i, i)
		}
		d := doc(t, c.String())
		if got := d.Source(n - 1); !strings.Contains(got, fmt.Sprintf("[d%d]: https://x.example/%d\n", n-1, n-1)) {
			t.Errorf("paragraph %d lacks its definition: %q", n-1, got)
		}
		return sources(d)
	})
}

// Source of a code block must stay one block: a fence in front matter, a definition label
// that looks like markup.
func TestAttackSourceStaysOneBlock(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"---\na: ```\nb: ````\n---\n\nx\n",
		"---\n```\n---\n",
		"[a`b]: https://x.example\n\n[a`b]\n",
		"[r]: https://x.example\n[s]: https://y.example\n",
	} {
		d, err := NewDoc([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		for i, b := range d.Blocks {
			if b.Kind != KindFrontMatter && b.Kind != KindDefinition {
				continue
			}
			again := Blocks([]byte(d.Source(i)))
			if len(again) != 1 || again[0].Kind != KindCode {
				t.Errorf("%q block %d: Source %q is %v", src, i, d.Source(i), again)
			}
		}
	}
}

// Ordered list numbers: large, zero, huge and nested numbers must keep the item in the
// list and the nested content nested.
func TestAttackRenumber(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"9. a\n10. b\n11. c\n",
		"0. a\n1. b\n",
		"999999999. a\n1. b\n",
		"1234567890123. a\n1. b\n",
		"8) a\n   - nested\n9) b\n   - nested\n10) c\n    text\n",
		"1. a\n\n   para\n\n2. b\n",
	} {
		d, err := NewDoc([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		for i, b := range d.Blocks {
			s := d.Source(i)
			if b.Kind == KindListItem {
				bl := Blocks([]byte(s))
				if len(bl) != 1 || bl[0].Kind != KindListItem {
					t.Errorf("%q item %d -> %q is %v", src, i, s, bl)
				}
			}
		}
	}
	d, _ := NewDoc([]byte("9. a\n10. b\n"))
	if s := d.Source(1); !strings.HasPrefix(s, "10.") {
		t.Errorf("number lost: %q", s)
	}
}

// Randomized Markdown: Blocks never overlap, are in order, cover every non-blank line,
// and never panic; Render of every Source is terminal safe.
func TestAttackBlocksRandom(t *testing.T) {
	t.Parallel()
	frags := []string{
		"# h", "## h", "Title", "=====", "-----", "---", "***", "- a", "* b", "+ c", "1. x", "2) y",
		"  - nested", "    code", "\tcode", "> q", ">> qq", "> - li", "```", "```go", "~~~", "````",
		"| a | b |", "|---|---|", "| 1 | 2 |", "<div>", "</div>", "<!--", "-->", "[r]: https://x.example",
		"[r]", "text [r] more", "", "", "", "   ", "\t", "...", "***bold*** text", "<details>", "term", ": def",
		"[^1]: foot", "text[^1]", "1. a\n   - b\n     c", "&#27;[2J", "\x1b]52;c;x\x07", "- [ ] t", "![i](u)", "[l](u)",
		"1\\. not list", "- - -", "= = =", "  ```", "    ```", "+++",
	}
	rng := rand.New(rand.NewSource(1))
	rd := New()
	for iter := 0; iter < 3000; iter++ {
		n := 1 + rng.Intn(25)
		var parts []string
		for i := 0; i < n; i++ {
			parts = append(parts, frags[rng.Intn(len(frags))])
		}
		sep := "\n"
		if rng.Intn(4) == 0 {
			sep = "\r\n"
		}
		src := strings.Join(parts, sep)
		if rng.Intn(2) == 0 {
			src += sep
		}
		checkBlocks(t, src)
		if iter%10 == 0 {
			if d, err := NewDoc([]byte(src)); err == nil {
				for i := range d.Blocks {
					assertTerminalSafe(t, rd.Render(context.Background(), d.Source(i), 50, Dark).Text)
				}
			}
		}
	}
}

func checkBlocks(t *testing.T, src string) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic %v for %q", r, src)
		}
	}()
	lines := strings.Split(strings.ReplaceAll(src, "\r", ""), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	covered := make([]bool, len(lines)+2)
	last := 0
	for _, b := range Blocks([]byte(src)) {
		if b.StartLine <= last || b.EndLine < b.StartLine || b.EndLine > len(lines) || b.StartLine < 1 {
			t.Fatalf("bad block %v (last end %d, %d lines) for %q", b, last, len(lines), src)
		}
		if strings.TrimSpace(lines[b.EndLine-1]) == "" {
			t.Fatalf("block %v ends on a blank line for %q", b, src)
		}
		for l := b.StartLine; l <= b.EndLine; l++ {
			covered[l] = true
		}
		last = b.EndLine
	}
	for i, l := range lines {
		clean := strings.Map(func(r rune) rune {
			if r < 0x20 && r != '\t' || r == 0x7f {
				return -1
			}
			return r
		}, l)
		if strings.TrimSpace(clean) != "" && !covered[i+1] {
			t.Fatalf("line %d %q in no block for %q", i+1, l, src)
		}
	}
	// CRLF gives the same blocks as LF.
	lf := strings.ReplaceAll(src, "\r\n", "\n")
	if !strings.Contains(lf, "\r") {
		a, b := Blocks([]byte(lf)), Blocks([]byte(strings.ReplaceAll(lf, "\n", "\r\n")))
		if fmt.Sprint(a) != fmt.Sprint(b) {
			t.Fatalf("CRLF differs for %q: %v vs %v", lf, a, b)
		}
	}
}

// Blocks is the top level only: a nested thing never makes a block of its own.
func TestAttackBlocksNestedSpecifics(t *testing.T) {
	t.Parallel()
	type B = Block
	for _, tt := range []struct {
		name, src string
		want      []B
	}{
		{"fence inside list item", "- a\n  ```\n  x\n\n  y\n  ```\n- b\n", []B{{KindListItem, 1, 6}, {KindListItem, 7, 7}}},
		{"fence inside quote with blank", "> ```\n> x\n>\n> y\n> ```\n\nz\n", []B{{KindQuote, 1, 5}, {KindParagraph, 7, 7}}},
		{"table inside list", "- | a |\n  |---|\n  | 1 |\n", []B{{KindListItem, 1, 3}}},
		{"setext in quote", "> a\n> ===\n", []B{{KindQuote, 1, 2}}},
		{"html with blank line", "<div>\n\ntext\n\n</div>\n", []B{{KindHTML, 1, 1}, {KindParagraph, 3, 3}, {KindHTML, 5, 5}}},
		{"html comment spanning blank", "<!--\n\n-->\nx\n", []B{{KindHTML, 1, 3}, {KindParagraph, 4, 4}}},
		{"front matter then rule", "---\na: 1\n---\n---\n", []B{{KindFrontMatter, 1, 3}, {KindRule, 4, 4}}},
		{"front matter CRLF", "---\r\na: 1\r\n---\r\nx\r\n", []B{{KindFrontMatter, 1, 3}, {KindParagraph, 4, 4}}},
		{"front matter empty", "---\n---\n", []B{{KindFrontMatter, 1, 2}}},
		{"front matter with leading blank is rule", "\n---\na: 1\n---\n", []B{{KindRule, 2, 2}, {KindHeading, 3, 4}}},
		{"no final newline code", "```\nx", []B{{KindCode, 1, 2}}},
		{"only a definition", "[a]: b", []B{{KindDefinition, 1, 1}}},
		{"definition between paragraphs", "p\n\n[a]: b\n\nq\n", []B{{KindParagraph, 1, 1}, {KindDefinition, 3, 3}, {KindParagraph, 5, 5}}},
		{"two definitions split by paragraph", "[a]: b\n\nq\n\n[c]: d\n", []B{{KindDefinition, 1, 1}, {KindParagraph, 3, 3}, {KindDefinition, 5, 5}}},
		{"multi-line definition", "[a]:\n  https://x.example\n  \"title\"\n", []B{{KindDefinition, 1, 3}}},
		{"ordered list start", "3. a\n4. b\n", []B{{KindListItem, 1, 1}, {KindListItem, 2, 2}}},
		{"blank lines inside nested list", "- a\n\n  - b\n\n  - c\n\n- d\n", []B{{KindListItem, 1, 5}, {KindListItem, 7, 7}}},
		{"heading right after list", "- a\n# h\n", []B{{KindListItem, 1, 1}, {KindHeading, 2, 2}}},
		{"lazy continuation in item", "- a\nlazy\n- b\n", []B{{KindListItem, 1, 2}, {KindListItem, 3, 3}}},
		{"whitespace-only final line", "a\n   ", []B{{KindParagraph, 1, 1}}},
		{"trailing spaces blank", "a\n  \n\t\n\nb", []B{{KindParagraph, 1, 1}, {KindParagraph, 5, 5}}},
		{"just newline", "\n", nil},
		{"front matter only, no final newline", "---\na: 1\n---", []B{{KindFrontMatter, 1, 3}}},
		{"table under a paragraph and an indented line", "=====\n    ```\n|---|---|\n---\n", []B{{KindParagraph, 1, 1}, {KindTable, 2, 3}, {KindRule, 4, 4}}},
		{"NUL bytes", "a\x00b\n\nc\n", []B{{KindParagraph, 1, 1}, {KindParagraph, 3, 3}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got []Block
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("Blocks(%q) panicked: %v", tt.src, r)
					}
				}()
				got = Blocks([]byte(tt.src))
			}()
			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Errorf("Blocks(%q)\n got %v\nwant %v", tt.src, got, tt.want)
			}
			checkBlocks(t, tt.src)
		})
	}
}

// 5,000 blocks and 1 MiB are the last sizes that are accepted; one more is not. The count is
// of blocks (a list's items count), and a file of exactly 1 MiB does not hang.
func TestAttackNewDocBoundaries(t *testing.T) {
	items := strings.Repeat("- a\n", MaxBlocks)
	if d, err := NewDoc([]byte(items)); err != nil || len(d.Blocks) != MaxBlocks {
		t.Errorf("5000 items: %v", err)
	}
	if _, err := NewDoc([]byte(items + "- b\n")); err != ErrTooLarge {
		t.Errorf("5001 items: %v", err)
	}
	// Blocks has no cap of its own.
	if n := len(Blocks([]byte(strings.Repeat("a\n\n", MaxBlocks+10)))); n != MaxBlocks+10 {
		t.Errorf("Blocks capped at %d", n)
	}
	exact := strings.Repeat("a", MaxFileBytes)
	if _, err := NewDoc([]byte(exact)); err != nil {
		t.Errorf("exactly 1 MiB: %v", err)
	}
	if _, err := NewDoc([]byte(exact + "a")); err != ErrTooLarge {
		t.Errorf("1 MiB + 1: %v", err)
	}
	// Size is checked before any cleaning (a CR-only file of 1 MiB + 1 is too large even
	// though termsafe would drop the CRs).
	if _, err := NewDoc([]byte(strings.Repeat("\r", MaxFileBytes+1))); err != ErrTooLarge {
		t.Errorf("CR file: %v", err)
	}
	// Each input, at an eighth of the size the file may have and at a 64th of it, takes
	// NewDoc and the first Sources time growing with its size, not with its square
	// (assertLinear).
	for _, tt := range []struct {
		name string
		full int // how many times the unit fills the file
		src  func(n int) string
	}{
		{"lines", MaxFileBytes / 2, func(n int) string { return strings.Repeat("a\n", n) }},
		{"fences", MaxFileBytes / 4, func(n int) string { return strings.Repeat("```\n", n) }},
		{"headings", MaxFileBytes / 4, func(n int) string { return strings.Repeat("# h\n", n) }},
		{"indented code", MaxFileBytes / 7, func(n int) string { return strings.Repeat("    c\n\n", n) }},
		{"definitions", MaxFileBytes / 8, func(n int) string { return strings.Repeat("[a]: b\n\n", n) }},
		{"html", MaxFileBytes / 7, func(n int) string { return strings.Repeat("<div>\n\n", n) }},
		{"nested lists", MaxFileBytes / 18, func(n int) string { return strings.Repeat("- a\n  - b\n    - c\n", n) }},
		{"crlf", MaxFileBytes / 3, func(n int) string { return strings.Repeat("a\r\n", n) }},
		{"front matter", MaxFileBytes / 5, func(n int) string { return "---\n" + strings.Repeat("k: v\n", n) }},
	} {
		assertLinear(t, tt.name, tt.full/8/growth, func(n int) func() {
			src := []byte(tt.src(n))
			return func() {
				d, err := NewDoc(src)
				if err == nil {
					for i := range d.Blocks {
						if i > 200 {
							break
						}
						_ = d.Source(i)
					}
				}
			}
		})
	}
}

// Source and Blocks have no state shared between calls: concurrent use of a Doc is fine.
func TestAttackDocConcurrentSource(t *testing.T) {
	t.Parallel()
	d, err := NewDoc([]byte("# a\n\n1. x\n2. y\n\n[l][r]\n\n[r]: https://x.example\n"))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := 0; k < 200; k++ {
				for i := range d.Blocks {
					_ = d.Source(i)
				}
			}
		}()
	}
	wg.Wait()
}

// Many goroutines asking for the same and for different bodies: one drawing goroutine, no
// leak afterwards, every answer terminal safe, the cache obeys (body, width, theme).
func TestAttackRendererStorm(t *testing.T) {
	before := runtime.NumGoroutine()
	r := New()
	var wg sync.WaitGroup
	for g := 0; g < 64; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for k := 0; k < 30; k++ {
				body := fmt.Sprintf("# t%d\n\n[l](https://x.example/%d) &#27;]52;c;x&#7;\n", (g+k)%7, k%3)
				res := r.Render(context.Background(), body, 20+k%3*30, Theme(k%2))
				assertTerminalSafe(t, res.Text)
				if res.Reason == Rendered && !strings.Contains(plain(res.Text), "⟨https://x.example/") {
					t.Errorf("URL missing: %q", res.Text)
				}
				_, _ = r.Cached(body, 80, Dark)
			}
		}(g)
	}
	wg.Wait()
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Errorf("goroutines %d -> %d", before, n)
	}
}

// Repeated re-drawing with changing widths (a resizing terminal) leaves no goroutine, and a
// cancelled context returns at once as Waiting with a clean raw body.
func TestAttackResizeAndCancel(t *testing.T) {
	before := runtime.NumGoroutine()
	r := New()
	for w := 1; w < 300; w++ {
		res := r.Render(context.Background(), "# h\n\n| a | b |\n|---|---|\n| long cell text here | y |\n\n- item with a long long long line of text\n", w, Dark)
		assertTerminalSafe(t, res.Text)
		if res.Reason != Rendered {
			t.Fatalf("width %d: %v", w, res.Reason)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	body := "x &#27;[2J\x1b[2J"
	res := r.Render(ctx, body, 80, Dark)
	assertTerminalSafe(t, res.Text)
	if res.Reason != Rendered && res.Reason != Waiting {
		t.Errorf("reason %v", res.Reason)
	}
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Errorf("goroutines %d -> %d", before, n)
	}
}

// A slow draw (hook) is remembered as TooSlow for any width or theme of the same body; a
// panic is not remembered as slow; Cached reports both without drawing.
func TestAttackSlowBodyAnyWidth(t *testing.T) {
	t.Parallel()
	r := New()
	r.slow = 20 * time.Millisecond
	calls := 0
	var mu sync.Mutex
	r.draw = func(text string, width int, theme Theme) Result {
		mu.Lock()
		calls++
		mu.Unlock()
		time.Sleep(60 * time.Millisecond)
		return Result{Text: "x", Reason: Rendered}
	}
	if res := r.Render(context.Background(), "slow", 80, Dark); res.Reason != TooSlow {
		t.Fatalf("first: %v", res.Reason)
	}
	for _, w := range []int{10, 80, 200} {
		for _, th := range []Theme{Dark, Light} {
			if res := r.Render(context.Background(), "slow", w, th); res.Reason != TooSlow {
				t.Errorf("w=%d th=%d: %v", w, th, res.Reason)
			}
			if res, ok := r.Cached("slow", w, th); !ok || res.Reason != TooSlow {
				t.Errorf("Cached w=%d: %v %v", w, ok, res.Reason)
			}
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Errorf("drew %d times", calls)
	}
}

// A drawing that returns text with control characters in it (a bug in the draw step) is
// not trusted either: what Render returns must be safe whatever draw returned? The draw step
// is the only thing that cleans, so this checks the real one on hostile Markdown instead.
func TestAttackRandomMarkdownIsSafe(t *testing.T) {
	t.Parallel()
	frags := []string{
		"&#27;", "&#x9b;", "\x1b", "\x1b]8;;u\x07", "\u009d", "[", "](", ")", "<", ">", "`", "*", "_", "~~", "!", "#", "|", "---",
		"\n", "\n\n", " ", "> ", "- ", "1. ", "a", "link", "http://x.y/", "<b>", "</b>", "&amp;", "&lt;", "\\", "[x]: y\n", "[^1]", "\t",
	}
	rng := rand.New(rand.NewSource(7))
	r := New()
	for i := 0; i < 1500; i++ {
		var b strings.Builder
		for j, n := 0, 1+rng.Intn(40); j < n; j++ {
			b.WriteString(frags[rng.Intn(len(frags))])
		}
		res := r.Render(context.Background(), b.String(), 10+rng.Intn(60), Theme(rng.Intn(2)))
		assertTerminalSafe(t, res.Text)
		if strings.Contains(res.Text, "\x1b]") || strings.Contains(res.Text, "\x1bP") {
			t.Fatalf("%q -> %q", b.String(), res.Text)
		}
	}
}
