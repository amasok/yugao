package mdrender

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"charm.land/glamour/v2/ansi"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	gtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// rowsTable is a table of a header and rows.
func rowsTable(rows ...[]string) string {
	var b strings.Builder
	for i, r := range rows {
		b.WriteString("| " + strings.Join(r, " | ") + " |\n")
		if i == 0 {
			b.WriteString(strings.Repeat("|---", len(r)) + "|\n")
		}
	}
	return b.String()
}

// numbered is n cells, each its own text.
func numbered(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s%d", prefix, i+1)
	}
	return out
}

// glyphsOf is s without its blanks and the rules of a table and a quote.
func glyphsOf(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(" \u00a0\n│─┼", r) {
			return -1
		}
		return r
	}, s)
}

// At every width a table is drawn with all of its text or its body is raw, on the screens that
// show all of a text; elsewhere the same holds of a table with a comment, a link or a URL.
func TestTableCut(t *testing.T) {
	t.Parallel()
	const s, url = "<!-- s -->", "https://docs.example.com/guide"
	long := strings.Repeat("title ", 20)
	for _, tt := range []struct {
		name, body string
		wants      []string // drawn whole, each is all there
		reading    bool     // checked where comments are hidden too
		raw, drawn int      // a width it is raw at, one it is drawn at (0: none)
	}{
		{"a header and a comment", rowsTable([]string{long + s, "b"}, []string{"c", "d"}), []string{s}, true, 80, 200},
		{"a header's link", rowsTable([]string{"[" + long + "](" + url + ")", "b"}, []string{"c", "d"}), []string{"⟨" + url + "⟩"}, true, 80, 200},
		{"a header's image", rowsTable([]string{"![" + long + "](" + url + ")", "b"}, []string{"c", "d"}), []string{"⟨" + url + "⟩"}, true, 80, 200},
		{"a header's bare URL", rowsTable([]string{long + url, "b"}, []string{"c", "d"}), []string{url}, true, 80, 200},
		{"a header's URL as code", rowsTable([]string{long + "`" + url + "`", "b"}, []string{"c", "d"}), []string{url}, true, 80, 200},
		{"a header's URL with emphasis inside", rowsTable([]string{long + "https:*//docs.example.com/gui*de", "b"}, []string{"c", "d"}), []string{url}, true, 80, 200},
		{"a header's URL with a strike inside", rowsTable([]string{long + "https:~~//docs.example.com/gui~~de", "b"}, []string{"c", "d"}), []string{url}, true, 80, 200},
		{"a header's URL with a mark in its slashes", rowsTable([]string{long + "https:/*/docs.example.com/gui*de", "b"}, []string{"c", "d"}), []string{url}, true, 80, 200},
		{"a header of words", rowsTable([]string{long + "END", "b"}, []string{"c", "d"}), []string{"END"}, false, 80, 200},
		{"30 columns", rowsTable(numbered("h", 30), numbered("c", 30)), []string{"h30", "c30"}, false, 60, 200},
		{"30 columns and a link", rowsTable(numbered("h", 30), append(numbered("c", 29), "[x]("+url+")")), nil, true, 60, 300},
		{"narrow cells of wide glyphs", rowsTable(strings.Split(strings.Repeat("a", 20), ""), strings.Split(strings.Repeat("漢", 20), "")), nil, false, 30, 200},
		{"in a quote and a list", "> - x\n>\n>   " + strings.ReplaceAll(rowsTable([]string{long + s, "b"}, []string{"c", "d"}), "\n", "\n>   "), []string{s}, true, 80, 200},
		{"a second table", rowsTable([]string{"a"}, []string{"b"}) + "\nx\n\n" + rowsTable([]string{long + s, "b"}, []string{"c", "d"}), []string{s}, true, 80, 200},
		{"rows that fold", rowsTable([]string{"a", "b"}, []string{long + s, long + "END"}), []string{"END"}, false, 0, 40},
	} {
		for width := 10; width <= 300; width += 1 + width/20 {
			for _, base := range []Theme{Dark, Dark.WithASCII(true)} {
				res := renderAs(t, tt.body, width, base.WithWhole(true))
				if res.Raw() && (res.Reason != Dropped || res.Text != tt.body) {
					t.Fatalf("%s at %d: reason %v, %q", tt.name, width, res.Reason, res.Text)
				}
				if !res.Raw() && base == Dark {
					got := glyphsOf(plain(res.Text))
					if strings.Contains(got, "…") {
						t.Errorf("%s at %d: cut\n%s", tt.name, width, plain(res.Text))
					}
					for _, want := range tt.wants {
						if want = glyphsOf(want); width >= 200 && !strings.Contains(got, want) {
							t.Errorf("%s at %d: no %q\n%s", tt.name, width, want, plain(res.Text))
						}
					}
				}
				read := renderAs(t, tt.body, width, base)
				if !tt.reading && read.Raw() && tt.name != "rows that fold" {
					t.Errorf("%s at %d: raw where it is read", tt.name, width)
				}
				if tt.reading && !read.Raw() && strings.Contains(plain(read.Text), "…") && !strings.Contains(plain(read.Text), "docs.example.com/") {
					t.Errorf("%s at %d: cut where it is read\n%s", tt.name, width, plain(read.Text))
				}
			}
		}
		if tt.raw > 0 && !renderAs(t, tt.body, tt.raw, Dark.WithWhole(true)).Raw() {
			t.Errorf("%s at %d: drawn", tt.name, tt.raw)
		}
		if tt.raw > 0 && renderAs(t, tt.body, tt.raw, Dark).Raw() != tt.reading {
			t.Errorf("%s at %d: where it is read, raw is not %v", tt.name, tt.raw, tt.reading)
		}
		if res := renderAs(t, tt.body, tt.drawn, Dark.WithWhole(true)); res.Raw() {
			t.Errorf("%s at %d: raw", tt.name, tt.drawn)
		}
	}
}

// What the library changes in a cell without dropping it does not make a body raw.
func TestTableDrawnAsItWas(t *testing.T) {
	t.Parallel()
	for _, cell := range []string{
		`a \* b \\ c \| d`, `C:\\dir\\-x`, "`a \\\\ b`", "&lt;b&gt; &amp;amp; &copy;", "**b** *i* ~~s **t** u~~", "`<x> &lt;`",
		":car: :warning:", "e\u0301 👨\u200d👩\u200d👧 漢字", "x … y", "│ ─ ┼ | -", "", "<b>x</b><br>", "a\u00a0b\u3000c", "&#31;x&#28;y&#29;",
		"[x *y*](https://a.example/?a=1&b=2)", "![a](u) www.example.com", "[ ] x", "AT&T &nosuch;",
	} {
		for _, body := range []string{rowsTable([]string{cell, "b"}, []string{"c", cell}), "> " + strings.ReplaceAll(strings.TrimSpace(rowsTable([]string{cell}, []string{cell})), "\n", "\n> ")} {
			for _, th := range []Theme{Dark, Light, Dark.WithASCII(true), Dark.WithNoColor(true)} {
				if res := renderAs(t, body, 200, th.WithWhole(true)); res.Raw() {
					t.Errorf("%q (%d): raw, %v", cell, th, res.Reason)
				}
			}
		}
	}
}

// The marks put in the drawing leave no trace: it is what it is without them.
func TestTableMarks(t *testing.T) {
	t.Parallel()
	words := []string{"a", "漢字", "`code x`", "**b**", "long-word,with.breaks", "[x](https://a.example/y)", "END", ""}
	rnd := rand.New(rand.NewSource(1))
	drawn := 0
	for i := range 400 {
		rows := make([][]string, 1+rnd.Intn(4))
		cols := 1 + rnd.Intn(8)
		for r := range rows {
			for range cols {
				cell := ""
				for range rnd.Intn(5) {
					cell += words[rnd.Intn(len(words))] + " "
				}
				rows[r] = append(rows[r], cell)
			}
		}
		body := strings.TrimSpace(rowsTable(rows...))
		body = []string{"", "x\n\n", "# x\n", body + "\n\n"}[rnd.Intn(4)] + body + []string{"", "\n\ny", "\n\n# y", "\n\n- y"}[rnd.Intn(4)]
		if i%3 == 1 {
			body = "> " + strings.ReplaceAll(body, "\n", "\n> ")
		} else if i%3 == 2 {
			body = "- " + strings.ReplaceAll(body, "\n", "\n  ")
		}
		width, theme := 10+rnd.Intn(150), Theme(rnd.Intn(8))|wholeTheme
		res := renderAs(t, body, width, theme)
		if res.Raw() {
			continue
		}
		drawn++
		if want := unmarked(t, body, width, theme); plain(res.Text) != plain(want) {
			t.Fatalf("%q at %d (%d):\n%q\nwithout marks:\n%q", body, width, theme, res.Text, want)
		}
	}
	if drawn < 100 {
		t.Errorf("only %d drawn", drawn)
	}
}

// unmarked is body drawn without the marks.
func unmarked(t *testing.T, body string, width int, theme Theme) string {
	t.Helper()
	src := []byte(body)
	p := newParser()
	doc := p.Parse(gtext.NewReader(src))
	_, ext := makeSafe(doc, src, theme, width)
	return plainPadding(strings.Trim(sgrOnly(rendered(t, doc, ext, width, styleFor(theme))), "\n"), theme)
}

func rendered(t *testing.T, doc ast.Node, src []byte, width int, style ansi.StyleConfig) string {
	t.Helper()
	r := renderer.NewRenderer(renderer.WithNodeRenderers(
		util.Prioritized(ansi.NewRenderer(ansi.Options{WordWrap: width, Styles: style}), 1000)))
	var buf bytes.Buffer
	if err := r.Render(&buf, src, doc); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}
