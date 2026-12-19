package mdrender

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// Blocks gives each kind of block the lines of the file it comes from, markers included and
// trailing blank lines left out (design.md 3.10, ADR 0107).
func TestBlocksTable(t *testing.T) {
	t.Parallel()
	type B = Block
	tests := []struct {
		name string
		src  string
		want []B
	}{
		{"empty", "", nil},
		{"blank lines only", "\n  \n\t\n", nil},
		{"paragraphs", "a\nb\n\n\nc\n", []B{{KindParagraph, 1, 2}, {KindParagraph, 5, 5}}},
		{"no final newline", "a\n\nb", []B{{KindParagraph, 1, 1}, {KindParagraph, 3, 3}}},
		{"atx heading", "# t\ntext\n", []B{{KindHeading, 1, 1}, {KindParagraph, 2, 2}}},
		{"setext heading with its underline", "Title\nline two\n=====\n\nbody\n", []B{{KindHeading, 1, 3}, {KindParagraph, 5, 5}}},
		{"setext h2", "T\n---\n", []B{{KindHeading, 1, 2}}},
		{"fenced code with its fences", "p\n\n```go\nx\n\ny\n```\n\nq\n", []B{{KindParagraph, 1, 1}, {KindCode, 3, 7}, {KindParagraph, 9, 9}}},
		{"empty fenced code", "```\n```\n", []B{{KindCode, 1, 2}}},
		{"tilde fence and longer close", "~~~\n```\n~~~~\nafter\n", []B{{KindCode, 1, 3}, {KindParagraph, 4, 4}}},
		{"unclosed fence leaves out trailing blanks", "```\ncode\n\n\n", []B{{KindCode, 1, 2}}},
		{"indented code", "p\n\n    code\n    more\n\nq\n", []B{{KindParagraph, 1, 1}, {KindCode, 3, 4}, {KindParagraph, 6, 6}}},
		{"top-level list item by item", "- a\n- b\n  more\n- c\n", []B{{KindListItem, 1, 1}, {KindListItem, 2, 3}, {KindListItem, 4, 4}}},
		{"nested items belong to the outer item", "- a\n  - a1\n  - a2\n- b\n  - b1\n  - b2\n", []B{{KindListItem, 1, 3}, {KindListItem, 4, 6}}},
		{"loose list: blank line between items", "1. a\n\n2. b\n\n   para of b\n\nafter\n", []B{{KindListItem, 1, 1}, {KindListItem, 3, 5}, {KindParagraph, 7, 7}}},
		{"two lists by marker", "- a\n+ b\n", []B{{KindListItem, 1, 1}, {KindListItem, 2, 2}}},
		{"table", "intro\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\nafter\n", []B{{KindParagraph, 1, 1}, {KindTable, 3, 5}, {KindParagraph, 7, 7}}},
		{"table right under a paragraph line", "intro\nmore\n| a |\n|---|\n| 1 |\n", []B{{KindParagraph, 1, 2}, {KindTable, 3, 5}}},
		{"table right after a heading", "# h\n| a |\n|---|\n| 1 |\n", []B{{KindHeading, 1, 1}, {KindTable, 2, 4}}},
		{"quote with its > lines", "> a\n>\n> b\n\nc\n", []B{{KindQuote, 1, 3}, {KindParagraph, 5, 5}}},
		{"quote with lazy line", "> a\nlazy\n", []B{{KindQuote, 1, 2}}},
		{"quote with a list inside", "> - a\n> - b\n", []B{{KindQuote, 1, 2}}},
		{"thematic break", "a\n\n***\n\nb\n", []B{{KindParagraph, 1, 1}, {KindRule, 3, 3}, {KindParagraph, 5, 5}}},
		{"thematic break between paragraphs", "a\n\n- - -\nb\n", []B{{KindParagraph, 1, 1}, {KindRule, 3, 3}, {KindParagraph, 4, 4}}},
		{"html block", "<details>\n<summary>s</summary>\n</details>\n\ntext\n", []B{{KindHTML, 1, 3}, {KindParagraph, 5, 5}}},
		{"front matter", "---\ntitle: x\nlist:\n  - a\n---\n# h\n", []B{{KindFrontMatter, 1, 5}, {KindHeading, 6, 6}}},
		{"front matter closed by ...", "---\na: 1\n...\n\npara\n", []B{{KindFrontMatter, 1, 3}, {KindParagraph, 5, 5}}},
		{"front matter closed on the last line", "---\ntitle: x\n---", []B{{KindFrontMatter, 1, 3}}},
		{"empty front matter on the last line", "---\n---", []B{{KindFrontMatter, 1, 2}}},
		{"front matter closed by ... on the last line", "---\na\n...", []B{{KindFrontMatter, 1, 3}}},
		{"byte order mark before a heading", "\xef\xbb\xbf# h\n", []B{{KindHeading, 1, 1}}},
		// A table cut from a paragraph closes the paragraph (goldmark 1.8.8, as GFM: the
		// lines before the header row stay a paragraph), so the --- after the table is a
		// rule, not the underline of a setext heading.
		{"table cut from a paragraph", "=====\n    ```\n|---|---|\n---\n", []B{{KindParagraph, 1, 1}, {KindTable, 2, 3}, {KindRule, 4, 4}}},
		{"unclosed --- is a rule", "---\npara\n", []B{{KindRule, 1, 1}, {KindParagraph, 2, 2}}},
		{"--- not on line 1 is not front matter", "a\n\n---\nb: 1\n---\n", []B{{KindParagraph, 1, 1}, {KindRule, 3, 3}, {KindHeading, 4, 5}}},
		{"definitions together", "see [a][r1]\n\n[r1]: https://x.example\n[r2]: https://y.example\n\nend\n", []B{{KindParagraph, 1, 1}, {KindDefinition, 3, 4}, {KindParagraph, 6, 6}}},
		{"CRLF", "# h\r\n\r\n- a\r\n  - b\r\n- c\r\n\r\n```\r\nx\r\n```\r\n", []B{{KindHeading, 1, 1}, {KindListItem, 3, 4}, {KindListItem, 5, 5}, {KindCode, 7, 9}}},
		{"lone CR does not end a line", "a\rb\n\nc\n", []B{{KindParagraph, 1, 1}, {KindParagraph, 3, 3}}},
		// termsafe empties the line, as it does before drawing: the blocks match what is drawn.
		{"a line of control characters is blank", "a\n\x01\x1b\nb\n", []B{{KindParagraph, 1, 1}, {KindParagraph, 3, 3}}},
		{"invalid UTF-8 keeps the lines", "a\xff\n\nb\n", []B{{KindParagraph, 1, 1}, {KindParagraph, 3, 3}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Blocks([]byte(tt.src))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Blocks(%q)\n got %v\nwant %v", tt.src, got, tt.want)
			}
		})
	}
}

// The blocks never overlap and cover every non-blank line of the file.
func TestBlocksCoverAndDoNotOverlap(t *testing.T) {
	t.Parallel()
	src := "---\na: b\n---\n# T\n\npara [x][r]\nmore\n\n- a\n  - b\n\n  c\n- d\n\n1. x\n2. y\n\n> q\n\n| a |\n|---|\n\n```\nc\n```\n\n[r]: https://r.example\n\n<div>\n</div>\n\n***\n"
	lines := strings.Split(strings.TrimSuffix(src, "\n"), "\n")
	covered := make([]bool, len(lines)+1)
	last := 0
	for _, b := range Blocks([]byte(src)) {
		if b.StartLine <= last || b.EndLine < b.StartLine {
			t.Fatalf("block %v overlaps or is empty (last end %d)", b, last)
		}
		for l := b.StartLine; l <= b.EndLine; l++ {
			covered[l] = true
		}
		last = b.EndLine
	}
	for i, l := range lines {
		if strings.TrimSpace(l) != "" && !covered[i+1] {
			t.Errorf("line %d %q is in no block", i+1, l)
		}
	}
}

func TestNewDocLimits(t *testing.T) {
	t.Parallel()
	if _, err := NewDoc(make([]byte, MaxFileBytes+1)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("over 1 MiB: %v", err)
	}
	many := strings.Repeat("a\n\n", MaxBlocks+1)
	if _, err := NewDoc([]byte(many)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("over %d blocks: %v", MaxBlocks, err)
	}
	ok := strings.Repeat("a\n\n", MaxBlocks)
	if d, err := NewDoc([]byte(ok)); err != nil || len(d.Blocks) != MaxBlocks {
		t.Errorf("%d blocks: %v", MaxBlocks, err)
	}
}

// A file whose line opens more than 100 lists and quotes is not split (the parser would take
// minutes on a 1 MiB line); input that is slow to parse as inlines stays fast.
func TestBlocksAttackDeepAndSlowInput(t *testing.T) {
	deep := strings.Repeat("- ", maxLineOpeners+1) + "x\n"
	if b := Blocks([]byte(deep)); b != nil {
		t.Errorf("Blocks = %v", b)
	}
	if _, err := NewDoc([]byte(deep)); !errors.Is(err, ErrTooDeep) {
		t.Errorf("NewDoc: %v", err)
	}
	if b := Blocks([]byte(strings.Repeat("> ", maxLineOpeners) + "x\n")); len(b) != 1 {
		t.Errorf("100 quotes: %v", b)
	}
	if b := Blocks([]byte(strings.Repeat("- ", 200) + "\n")); len(b) != 1 || b[0].Kind != KindRule {
		t.Errorf("a long thematic break: %v", b)
	}
	// Each input, at a quarter of the size the file may have and at a 32nd of it, takes
	// NewDoc time growing with its size, not with its square (assertLinear).
	for _, tt := range []struct {
		name string
		full int // how many times the unit fills the file
		src  func(n int) string
	}{
		{"quotes", MaxFileBytes - 1, func(n int) string { return strings.Repeat(">", n) + "\n" }},
		{"ordered lists", MaxFileBytes / 3, func(n int) string { return strings.Repeat("1. ", n) }},
		{"open links", MaxFileBytes / 4, func(n int) string { return strings.Repeat("[a](", n) }},
		{"lazy lines in 100 quotes", 200000, func(n int) string {
			return strings.Repeat("> ", 100) + "x\n" + strings.Repeat("lazy\n", n)
		}},
		{"tables", 50000, func(n int) string { return strings.Repeat("| a | b |\n|---|---|\n", n) }},
		{"emphasis", MaxFileBytes / 6, func(n int) string { return strings.Repeat("*a _b ", n) }},
	} {
		assertLinear(t, tt.name, tt.full/4/growth, func(n int) func() {
			src := []byte(tt.src(n))
			return func() { _, _ = NewDoc(src) }
		})
	}
}

func TestOpensDeeper(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		line  string
		limit int
		want  bool
	}{
		{"> > x", 2, false},
		{"> > > x", 2, true},
		{">>>x", 2, true},
		{"- * + x", 2, true},
		{"1. 2) 3. x", 2, true},
		{"1.2. x", 1, false},
		{"-x -y -z", 1, false},
		{"- - -", 1, false}, // a thematic break
		{"  >\t- 1. x", 2, true},
		{"1234567890. x", 0, false}, // ten digits are not a marker
		{"> -", 1, true},
	} {
		if got := opensDeeper(tt.line, tt.limit); got != tt.want {
			t.Errorf("opensDeeper(%q, %d) = %v", tt.line, tt.limit, got)
		}
	}
}

// A block drawn on its own keeps its reference links and its list number.
func TestDocSource(t *testing.T) {
	t.Parallel()
	src := "Read [the spec][Spec] and [other].\n\n" +
		"1. one\n1. two\n1. three\n\n" +
		"5) five\n6) six\n\n" +
		"- [x][spec]\n\n" +
		"```\n[spec]\n```\n\n" +
		"[spec]: https://spec.example/a \"t\"\n" +
		"[unused]: https://unused.example\n"
	d, err := NewDoc([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Read [the spec][Spec] and [other].\n\n[spec]: https://spec.example/a \"t\"\n",
		"1. one\n",
		"2. two\n",
		"3. three\n",
		"5) five\n",
		"6) six\n",
		"- [x][spec]\n\n[spec]: https://spec.example/a \"t\"\n",
		"```\n[spec]\n```\n",
		"```\n[spec]: https://spec.example/a \"t\"\n[unused]: https://unused.example\n```\n",
	}
	if len(d.Blocks) != len(want) {
		t.Fatalf("blocks %v", d.Blocks)
	}
	for i, w := range want {
		if got := d.Source(i); got != w {
			t.Errorf("Source(%d) = %q, want %q", i, got, w)
		}
	}
}

// Labels match as CommonMark matches them (case and blanks), the first definition wins, and
// a definition is added once however often the block mentions it.
func TestDocSourceLabels(t *testing.T) {
	t.Parallel()
	d, err := NewDoc([]byte("[A  b][Foo   BAR] [foo bar] [x][foo\nbar]\n\n[foo bar]: https://first.example\n[FOO BAR]: https://second.example\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := d.Source(0)
	if strings.Count(got, "https://first.example") != 1 || strings.Contains(got, "second") {
		t.Errorf("Source = %q", got)
	}
}

// Finding the definitions a block uses does not take the number of definitions times the
// length of the block: with 8 times the definitions and a paragraph of brackets 8 times as
// long, Source takes about 8 times as long, not 64 (assertLinear; 1,250 then 10,000
// definitions).
func TestDocSourceAttackManyDefinitionsLongBlock(t *testing.T) {
	assertLinear(t, "Source", 1250, func(n int) func() {
		var b strings.Builder
		for i := range n {
			b.WriteString("[a" + strconv.Itoa(i) + "]: u\n")
		}
		last := "[a" + strconv.Itoa(n-1) + "]"
		b.WriteString("\n" + strings.Repeat("[x ", n/2) + last + "\n")
		d, err := NewDoc([]byte(b.String()))
		if err != nil {
			t.Fatal(err)
		}
		block := len(d.Blocks) - 1
		if got := d.Source(block); !strings.Contains(got, last+": u") {
			t.Errorf("definition not added: %q", got[len(got)-40:])
		}
		return func() { _ = d.Source(block) }
	})
}

// The definitions added to a block stop at MaxBodyBytes: 676 long definitions that each of
// 150 paragraphs mentions would otherwise make every block's source about 420 KB (60 MB in
// all, cleaned on every layout of the preview).
func TestDocSourceAttackDefinitionsBounded(t *testing.T) {
	t.Parallel()
	var b, para strings.Builder
	url := strings.Repeat("u", 600)
	for x := 'a'; x <= 'z'; x++ {
		for y := 'a'; y <= 'z'; y++ {
			label := string([]rune{x, y})
			b.WriteString("[" + label + "]: https://e.example/" + url + "\n")
			para.WriteString("[" + label + "] ")
		}
	}
	for range 150 {
		b.WriteString("\n" + para.String() + "\n")
	}
	d, err := NewDoc([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	total, refs := 0, 0
	for i, blk := range d.Blocks {
		s := d.Source(i)
		total += len(s)
		if blk.Kind == KindParagraph {
			refs++
			if len(s) > MaxBodyBytes {
				t.Fatalf("block %d's source is %d bytes", i, len(s))
			}
			if !strings.Contains(s, "[aa]: https://e.example/") {
				t.Fatalf("block %d has not even the first definition", i)
			}
		}
	}
	if refs != 150 || total > 150*MaxBodyBytes+1<<20 {
		t.Errorf("%d paragraphs, %d bytes of sources", refs, total)
	}
}

func TestRenumber(t *testing.T) {
	t.Parallel()
	tests := []struct {
		lines []string
		n     int
		want  []string
	}{
		{[]string{"1. a"}, 7, []string{"7. a"}},
		{[]string{"9. a", "   - nested", "", "   para"}, 10, []string{"10. a", "    - nested", "", "    para"}},
		{[]string{"100. a", "     b"}, 2, []string{"002. a", "     b"}},
		{[]string{"  3) a"}, 4, []string{"  4) a"}},
		{[]string{"999999999. a"}, 1000000000, []string{"999999999. a"}},
	}
	for _, tt := range tests {
		if got := renumber(tt.lines, tt.n); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("renumber(%q, %d) = %q, want %q", tt.lines, tt.n, got, tt.want)
		}
	}
}

// fence makes a fence longer than any run of backticks in the lines.
func TestFence(t *testing.T) {
	t.Parallel()
	got := fence([]string{"a", "````", "b"})
	if got != "`````\na\n````\nb\n`````\n" {
		t.Errorf("fence = %q", got)
	}
}
