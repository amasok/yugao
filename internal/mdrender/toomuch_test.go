package mdrender

import (
	"strings"
	"testing"
	"time"
)

// fill repeats unit after head and before tail as often as fits in MaxBodyBytes.
func fill(head, unit, tail string) string {
	var b strings.Builder
	b.WriteString(head)
	for b.Len()+len(unit)+len(tail) <= MaxBodyBytes {
		b.WriteString(unit)
	}
	b.WriteString(tail)
	return b.String()
}

func nestedList(depth int, marker string) string {
	var b strings.Builder
	for i := range depth {
		b.WriteString(strings.Repeat("  ", i) + marker + " a\n")
	}
	return b.String()
}

func tableOf(cols int) (head, row string) {
	row = strings.Repeat("|a", cols) + "|\n"
	return row + strings.Repeat("|-", cols) + "|\n", row
}

// heavyBodies are bodies of at most 64 KiB that glamour drew slowly before #53: wide tables,
// many cells, long and deep lists, many paragraphs (in quotes), headings, rules, code.
func heavyBodies() map[string]string {
	wideHead, _ := tableOf(16000)
	head20, row20 := tableOf(20)
	head60, row60 := tableOf(60)
	return map[string]string{
		"wide table":           wideHead,
		"table 20 columns":     fill(head20, row20, ""),
		"table 60 columns":     fill(head60, row60, ""),
		"flat list":            fill("", "- a\n", ""),
		"list of long items":   fill("", "- "+strings.Repeat("word ", 12)+"\n", ""),
		"list 20 deep":         fill("", nestedList(20, "-"), ""),
		"ordered list 20 deep": fill("", nestedList(20, "1."), ""),
		"one deep item":        fill(nestedList(20, "-"), strings.Repeat("  ", 20)+"line\n", ""),
		"one item many lines":  fill("- a\n", "  continued line\n", ""),
		"list paragraphs":      fill("", "- a\n\n  b\n\n", ""),
		"paragraphs":           fill("", "hello world\n\n", ""),
		"lines":                fill("", "hello world\n", ""),
		"quoted paragraphs":    fill("", "> a\n\n", ""),
		"quotes 3 deep":        fill("", "> > > a\n\n", ""),
		"quotes 20 deep":       fill("", "> a\n>> a\n>>> a\n>>>> a\n>>>>> a\n>>>>>> a\n>>>>>>> a\n>>>>>>>> a\n>>>>>>>>> a\n>>>>>>>>>> a\n\n", ""),
		"headings":             fill("", "# a\n\n", ""),
		"rules":                fill("", "---\n\n", ""),
		"code":                 fill("```\n", "x\n", "```\n"),
		"open links":           fill("", "[a](", ""),
		"open images":          fill("", "![a](", ""),
		"long line in quotes":  fill(strings.Repeat("> ", 20), "ab ", ""),
		"long line in a list":  fill(nestedList(20, "-")+strings.Repeat("  ", 20), "ab ", ""),
		"empty items":          fill("", "-\n", ""),
	}
}

// Every body of at most 64 KiB is drawn, or turned away, in about a second at any width
// (#53). Before, many short paragraphs in a quote took 15 seconds at 500 cells.
func TestHeavyBodiesDrawQuickly(t *testing.T) {
	// About a second, with room for a busy machine: the CI runner, with the other packages'
	// tests in parallel, takes about 1.6 seconds for the slowest body (#127). The bug this
	// guards against took 15 seconds.
	budget := 4 * time.Second
	if raceEnabled {
		budget *= 10
	}
	for name, body := range heavyBodies() {
		if len(body) > MaxBodyBytes {
			t.Fatalf("%s: %d bytes", name, len(body))
		}
		for _, width := range []int{10, 40, 80, 500} {
			start := time.Now()
			res := draw(body, width, Dark)
			if d := time.Since(start); d > budget {
				t.Errorf("%s at width %d: %v (reason %d)", name, width, d, res.Reason)
			}
			if res.Reason != Rendered && res.Reason != TooMuch && res.Reason != TooDeep {
				t.Errorf("%s at width %d: reason %d", name, width, res.Reason)
			}
			if res.Raw() && res.Text != body {
				t.Errorf("%s at width %d: raw text is not the body", name, width)
			}
		}
	}
}

// A table is shown raw past MaxTableColumns columns or MaxTableCells cells.
func TestTableLimits(t *testing.T) {
	head, _ := tableOf(MaxTableColumns)
	if res := draw(head, 80, Dark); res.Reason != Rendered {
		t.Errorf("%d columns: reason %d", MaxTableColumns, res.Reason)
	}
	head, _ = tableOf(MaxTableColumns + 1)
	if res := draw(head, 80, Dark); res.Reason != TooMuch {
		t.Errorf("%d columns: reason %d, want TooMuch", MaxTableColumns+1, res.Reason)
	}
	// 10 columns: the header row and its body rows make the cells.
	head, row := tableOf(10)
	at := head + strings.Repeat(row, MaxTableCells/10-1)
	if res := draw(at, 20, Dark); res.Reason != Rendered {
		t.Errorf("%d cells: reason %d", MaxTableCells, res.Reason)
	}
	if res := draw(at+row, 20, Dark); res.Reason != TooMuch {
		t.Errorf("%d cells: reason %d, want TooMuch", MaxTableCells+10, res.Reason)
	}
}

// The cost grows with the width and the nesting: the same list is drawn at a narrow width
// and turned away at a wide one, and a deeper list is turned away sooner.
func TestDrawCostGrowsWithWidthAndNesting(t *testing.T) {
	body := strings.Repeat("- a\n", 1000)
	if res := draw(body, 80, Dark); res.Reason != Rendered {
		t.Errorf("1000 items at 80: reason %d", res.Reason)
	}
	if res := draw(body, 500, Dark); res.Reason != TooMuch {
		t.Errorf("1000 items at 500: reason %d, want TooMuch", res.Reason)
	}
	flat := strings.Repeat("- a\n", 200)
	deep := strings.Repeat(nestedList(20, "-"), 10) // 200 items, 20 deep
	if res := draw(flat, 200, Dark); res.Reason != Rendered {
		t.Errorf("200 flat items: reason %d", res.Reason)
	}
	if res := draw(deep, 200, Dark); res.Reason != TooMuch {
		t.Errorf("200 items 20 deep: reason %d, want TooMuch", res.Reason)
	}
}

// What is turned away comes back through Render raw and terminal-safe, and an ordinary
// body is still drawn.
func TestTooMuchIsRawAndSafe(t *testing.T) {
	r := New()
	body := "\x1b]52;c;aGk=\x07" + fill("", "> a\n\n", "")[20:]
	res := r.Render(t.Context(), body, 500, Dark)
	if res.Reason != TooMuch || !res.Raw() {
		t.Fatalf("reason %d, want TooMuch", res.Reason)
	}
	if strings.ContainsRune(res.Text, 0x1b) || strings.ContainsRune(res.Text, 0x07) {
		t.Error("raw text keeps an escape")
	}
	ok := r.Render(t.Context(), "# Title\n\n- a\n- b\n\n| a | b |\n|---|---|\n| 1 | 2 |\n", 200, Dark)
	if ok.Reason != Rendered {
		t.Errorf("ordinary body: reason %d", ok.Reason)
	}
}
