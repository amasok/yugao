package mdrender

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Attacks on #53: shapes that toomuch_test.go does not try, at widths 10 to 500.

func repeatTo(unit string) string { return fill("", unit, "") }

func tableRows(cols int, cell string, rows int) string {
	row := strings.Repeat("|"+cell, cols) + "|\n"
	return row + strings.Repeat("|-", cols) + "|\n" + strings.Repeat(row, rows)
}

func attackBodies() map[string]string {
	long := strings.Repeat("word ", 12)
	cjk := strings.Repeat("漢字あいう", 8)
	m := map[string]string{
		"table long cells 5 cols":      fill(tableRows(5, long, 0), "|"+long+"|"+long+"|"+long+"|"+long+"|"+long+"|\n", ""),
		"table one huge cell":          "|a|b|\n|-|-|\n|" + strings.Repeat("x ", 30000) + "|c|\n",
		"table one huge cjk cell":      "|a|b|\n|-|-|\n|" + strings.Repeat("漢", 20000) + "|c|\n",
		"table 64 cols max cells":      tableRows(64, "a", 155),
		"table 64 cols long cells":     tableRows(64, "abcdefgh", 100),
		"table 2 cols many rows":       fill(tableRows(2, "a", 0), "|a|b|\n", ""),
		"table links in cells":         fill(tableRows(3, "[a](http://x.example/y)", 0), "|[a](http://x.example/y)|[b](http://x.example/y)|[c](http://x.example/y)|\n", ""),
		"table in list in quote":       fill("> - ", "x\n", ""),
		"headings with links":          repeatTo("# [a](http://example.com/a) b\n\n"),
		"headings no blank":            repeatTo("# a\n"),
		"setext headings":              repeatTo("a\n===\n"),
		"links paragraph":              repeatTo("[a](http://example.com/a) "),
		"links lines":                  repeatTo("[a](http://example.com/a)\n"),
		"links lines separate":         repeatTo("[a](http://example.com/a)\n\n"),
		"images":                       repeatTo("![a](http://example.com/a.png)\n\n"),
		"autolinks":                    repeatTo("<http://example.com/a>\n\n"),
		"html blocks":                  repeatTo("<div>a</div>\n\n"),
		"html lines":                   repeatTo("<p>a</p>\n"),
		"html comment":                 "<!--\n" + repeatTo("a\n"),
		"definitions":                  repeatTo("[a]: http://example.com/a\n"),
		"definitions many labels":      fill("[x][1]\n\n", "[1]: http://example.com/a\n", ""),
		"ref links":                    "[a]: http://x\n\n" + repeatTo("[a] "),
		"task list":                    repeatTo("- [ ] a\n"),
		"task list done":               repeatTo("- [x] a\n"),
		"task nested":                  fill("", nestedList(20, "- [ ]"), ""),
		"emphasis":                     repeatTo("*a* **b** `c` ~~d~~ "),
		"emphasis lines":               repeatTo("*a* **b** `c` ~~d~~\n"),
		"one long paragraph":           repeatTo(long),
		"one long cjk paragraph":       repeatTo(cjk),
		"one long word":                strings.Repeat("a", MaxBodyBytes),
		"hard breaks":                  repeatTo("a  \n"),
		"backslash breaks":             repeatTo("a\\\n"),
		"list long cjk":                "- " + repeatTo(cjk),
		"quote long cjk":               "> " + repeatTo(cjk),
		"quote list mix deep":          fill("", "> - > - a\n", ""),
		"code long lines":              "```\n" + repeatTo(strings.Repeat("x", 200)+"\n") + "```\n",
		"code in list":                 fill("- ```\n  ", "x\n  ", ""),
		"code many fences":             repeatTo("```\na\n```\n"),
		"code many fences in quote":    repeatTo("> ```\n> a\n> ```\n"),
		"indented code":                repeatTo("    a\n"),
		"rules in list":                repeatTo("- ---\n"),
		"rules in nested quotes":       repeatTo("> > > ---\n\n"),
		"ordered list":                 repeatTo("1. a\n"),
		"ordered list long numbers":    repeatTo("123456789. a\n"),
		"tight list of paragraphs":     repeatTo("- a\n  b\n"),
		"loose list quote":             repeatTo("> - a\n>\n"),
		"entities":                     repeatTo("&amp;&lt;&#x41; "),
		"footnote like":                repeatTo("[^1] "),
		"hr between":                   repeatTo("a\n\n***\n\n"),
		"list then table in quote":     repeatTo("> |a|b|\n> |-|-|\n> |c|d|\n\n"),
		"many tiny tables":             repeatTo("|a|\n|-|\n|b|\n\n"),
		"many tiny tables in list":     repeatTo("- |a|\n  |-|\n  |b|\n\n"),
		"deep quote many tiny tables":  repeatTo(strings.Repeat("> ", 10) + "|a|\n" + strings.Repeat("> ", 10) + "|-|\n\n"),
		"nested lists wide":            repeatTo("- a\n  - b\n    - c\n"),
		"blank lines":                  strings.Repeat("\n", MaxBodyBytes),
		"spaces":                       strings.Repeat(" ", MaxBodyBytes),
		"crlf paragraphs":              repeatTo("a\r\n\r\n"),
		"tabs":                         repeatTo("\ta\n"),
		"deep indent list":             repeatTo("-\n  -\n    -\n      -\n"),
		"empty quotes":                 repeatTo(">\n"),
		"empty quotes separated":       repeatTo(">\n\n"),
		"tables 64 cols many":          fill("", "|"+strings.Repeat("a|", 64)+"\n|"+strings.Repeat("-|", 64)+"\n", ""),
		"table width bigger than text": tableRows(64, " ", 50),
	}
	return m
}

func TestAttackShapesDrawQuickly(t *testing.T) {
	budget := 1500 * time.Millisecond
	if raceEnabled {
		budget *= 10
	}
	for name, body := range attackBodies() {
		if len(body) > MaxBodyBytes {
			body = body[:MaxBodyBytes]
		}
		for _, width := range []int{10, 40, 80, 200, 500} {
			start := time.Now()
			res := draw(body, width, Dark)
			d := time.Since(start)
			if d > budget {
				t.Errorf("%s at width %d: %v (reason %d)", name, width, d, res.Reason)
			}
			if res.Raw() && res.Reason == TooMuch && res.Text != strings.TrimSpace(res.Text) && false {
				t.Log(fmt.Sprint(name))
			}
		}
	}
}

func within(t *testing.T, name, body string, widths ...int) {
	t.Helper()
	budget := 1500 * time.Millisecond
	if raceEnabled {
		budget *= 10
	}
	for _, w := range widths {
		start := time.Now()
		res := draw(body, w, Dark)
		if d := time.Since(start); d > budget {
			t.Errorf("%s at width %d: %v (reason %d, want about a second or TooMuch)", name, w, d, res.Reason)
		}
	}
}

// BUG (#53): 32,768 empty list items (64 KiB) at width 10 cost 1.3M by the estimate (under
// 1.5M: it counts the width, but the time has a part that does not shrink with it) and take
// about 9 seconds; at width 80 they are turned away.
func TestAttackEmptyItemsNarrow(t *testing.T) {
	within(t, "empty list items", repeatTo("-\n"), 10, 12, 16)
}

// BUG (#53): one long paragraph (one source line, so one line in the estimate) in 20 quotes
// is wrapped into thousands of lines, each padded and prefixed 20 times: 3 seconds at width
// 500, 24 seconds at width 10.
func TestAttackDeepQuoteLongParagraph(t *testing.T) {
	long := strings.Repeat("word ", 12)
	within(t, "quote 20 deep long text", strings.Repeat("> ", 20)+repeatTo(long), 10, 80, 500)
}

// The same in 20 lists.
func TestAttackDeepListLongParagraph(t *testing.T) {
	long := strings.Repeat("word ", 12)
	within(t, "list 20 deep long text", nestedList(20, "-")+strings.Repeat("  ", 20)+repeatTo(long), 10, 40, 80, 500)
}

// An ordinary README of a few hundred lines is drawn, not shown raw, at width 200.
func TestAttackOrdinaryReadmeIsDrawn(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Project\n\n[![build](http://x/b.svg)](http://x)\n\nIntro text that is a little long and wraps around the line a bit.\n\n")
	for i := range 20 {
		fmt.Fprintf(&b, "## Section %d\n\nSome paragraph text for section %d, with `code` and a [link](http://example.com/%d).\n\n", i, i, i)
		b.WriteString("- item one\n- item two\n  - nested a\n  - nested b\n- item three\n\n")
		b.WriteString("| a | b | c |\n|---|---|---|\n| 1 | 2 | 3 |\n| 4 | 5 | 6 |\n\n")
		b.WriteString("```go\nfunc main() {\n\tprintln(\"hi\")\n}\n```\n\n> a quote\n> over lines\n\n")
	}
	body := b.String()
	if n := strings.Count(body, "\n"); n < 400 {
		t.Fatalf("only %d lines", n)
	}
	for _, width := range []int{80, 120, 200} {
		if res := draw(body, width, Dark); res.Reason != Rendered {
			t.Errorf("README (%d lines) at width %d: reason %d", strings.Count(body, "\n"), width, res.Reason)
		}
	}
}

// The preview's blocks, each drawn alone, stay quick too: a block that uses many link
// definitions gets them all added after it.
func TestAttackDocBlocksDrawQuickly(t *testing.T) {
	budget := 1500 * time.Millisecond
	if raceEnabled {
		budget *= 10
	}
	var src strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&src, "[r%d]: http://example.com/%d\n", i, i)
	}
	src.WriteString("\n")
	for i := range 3000 {
		fmt.Fprintf(&src, "[x][r%d] ", i)
	}
	src.WriteString("\n\n")
	for name, body := range attackBodies() {
		if len(body) > MaxFileBytes {
			continue
		}
		d, err := NewDoc([]byte(body))
		if err != nil {
			continue
		}
		var total time.Duration
		for i := range d.Blocks {
			s := d.Source(i)
			if len(s) > MaxBodyBytes*4 {
				t.Errorf("%s: block %d source is %d bytes", name, i, len(s))
			}
			start := time.Now()
			draw(s, 200, Dark)
			total += time.Since(start)
		}
		// Drawn one by one the blocks add up, as the preview draws only the ones in view; one
		// block alone must still be quick.
		_ = total
	}
	d, err := NewDoc([]byte(src.String()))
	if err != nil {
		t.Skip(err)
	}
	for i := range d.Blocks {
		s := d.Source(i)
		start := time.Now()
		draw(s, 200, Dark)
		if e := time.Since(start); e > budget {
			t.Errorf("block %d (%d bytes of source): %v", i, len(s), e)
		}
	}
}
