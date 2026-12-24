package mdrender

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	gtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/amasok/yugao/internal/termsafe"
)

// Limits of the file preview (design.md 3.10 and 8).
const (
	MaxFileBytes = 1 << 20
	MaxBlocks    = 5000
)

// maxLineOpeners is how many lists and quotes one line of a file may open. The parser takes
// time growing with the square of that number, so a file with a deeper line is not split.
const maxLineOpeners = 100

// NewDoc's answers when it does not split a file: no preview is made.
var (
	ErrTooLarge = errors.New("mdrender: too large to preview") // over MaxFileBytes or MaxBlocks
	ErrTooDeep  = errors.New("mdrender: nested too deep to preview")
)

// Kind is the kind of a Block.
type Kind string

const (
	KindParagraph   Kind = "paragraph"
	KindHeading     Kind = "heading"
	KindCode        Kind = "code" // fenced or indented
	KindTable       Kind = "table"
	KindQuote       Kind = "quote"
	KindRule        Kind = "rule" // thematic break
	KindHTML        Kind = "html"
	KindListItem    Kind = "list_item"    // a top-level item, with what is nested in it
	KindFrontMatter Kind = "front_matter" // shown as code, not drawn
	KindDefinition  Kind = "definition"   // link reference definitions, shown as code
	KindOther       Kind = "other"
)

// Block is a unit of the preview: a top-level block of the document, or an item of a
// top-level list. StartLine and EndLine are lines of the file (from 1, both included) and
// include the markers: the fences of fenced code, the underline of a setext heading, the
// list marker, the > of a quote. Trailing blank lines are not included, and blocks do not
// overlap.
type Block struct {
	Kind      Kind
	StartLine int
	EndLine   int
}

// Blocks splits a Markdown file into its blocks (ADR 0107). It touches neither git nor the
// terminal. A CRLF file gives the same line numbers as git does (a line ends at \n). It
// returns nil for a file with a line that opens more than 100 lists and quotes (NewDoc's
// ErrTooDeep).
func Blocks(src []byte) []Block {
	d, err := parseDoc(src)
	if err != nil {
		return nil
	}
	return d.Blocks
}

// Doc is a Markdown file split into blocks, ready to be drawn block by block.
type Doc struct {
	Blocks  []Block
	lines   []string          // the file through termsafe, without the \n; lines[0] is line 1
	numbers []int             // for each block: its number when it is an item of an ordered list
	defs    map[string]string // link reference definitions: normalized label -> its lines
}

// maxLabelBytes is the longest link label CommonMark allows (999 characters, at most 4 bytes
// each).
const maxLabelBytes = 999 * 4

// normalizeLabel matches labels as CommonMark does: case and runs of blanks do not count.
func normalizeLabel(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// NewDoc splits src into blocks. It returns ErrTooLarge when src is over MaxFileBytes or has
// more than MaxBlocks blocks, and ErrTooDeep when a line opens more than 100 lists and quotes.
func NewDoc(src []byte) (*Doc, error) {
	if len(src) > MaxFileBytes {
		return nil, ErrTooLarge
	}
	d, err := parseDoc(src)
	if err != nil {
		return nil, err
	}
	if len(d.Blocks) > MaxBlocks {
		return nil, ErrTooLarge
	}
	return d, nil
}

// Source is the Markdown to draw for block i on its own (give it to Renderer.Render):
//   - the link reference definitions the block uses are added after it, without their titles,
//     so that [a][ref] still resolves;
//   - an item of an ordered list keeps its number (it does not start again at 1);
//   - front matter and definitions come as a code block, not drawn.
func (d *Doc) Source(i int) string {
	b := d.Blocks[i]
	lines := d.lines[b.StartLine-1 : b.EndLine]
	switch b.Kind {
	case KindFrontMatter, KindDefinition:
		return fence(lines)
	case KindListItem:
		if n := d.numbers[i]; n > 0 {
			lines = renumber(lines, n)
		}
	}
	s := strings.Join(lines, "\n") + "\n"
	switch b.Kind {
	case KindParagraph, KindHeading, KindListItem, KindQuote, KindTable:
		s += d.defsFor(s)
	}
	return s
}

// Raw is the lines of block i as the file has them (through termsafe, without the \n): what
// the preview shows when it shows the raw Markdown.
func (d *Doc) Raw(i int) []string {
	b := d.Blocks[i]
	return d.lines[b.StartLine-1 : b.EndLine]
}

// Lines is how many lines the file has.
func (d *Doc) Lines() int { return len(d.lines) }

// defsFor is the definitions whose label s mentions as [label], after a blank line. It reads
// s once (each [ up to the next bracket), so its time does not grow with the number of
// definitions. A block too large to draw gets none: it is shown raw anyway. What is added
// stops where the block and its definitions would pass MaxBodyBytes, so that no block's
// source grows past what is drawn (a file of many long definitions that every block
// mentions would otherwise make each block's source as large as all of them).
func (d *Doc) defsFor(s string) string {
	if len(d.defs) == 0 || len(s) > MaxBodyBytes {
		return ""
	}
	room := MaxBodyBytes - len(s) - 1 // the blank line before them
	var b strings.Builder
	seen := map[string]bool{}
	for i := strings.IndexByte(s, '['); i >= 0; {
		rest := s[i+1:]
		j := strings.IndexAny(rest, "[]")
		if j < 0 {
			break
		}
		if rest[j] == ']' && j <= maxLabelBytes {
			label := normalizeLabel(rest[:j])
			if text, ok := d.defs[label]; ok && !seen[label] {
				seen[label] = true
				if b.Len()+len(text) > room {
					break
				}
				b.WriteString(text)
			}
		}
		i += 1 + j
		if rest[j] == ']' {
			k := strings.IndexByte(s[i:], '[')
			if k < 0 {
				break
			}
			i += k
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n" + b.String()
}

// fence wraps lines in a fenced code block longer than any run of backticks in them.
func fence(lines []string) string {
	longest := 0
	for _, l := range lines {
		run := 0
		for _, c := range l {
			if c == '`' {
				run++
				longest = max(longest, run)
			} else {
				run = 0
			}
		}
	}
	f := strings.Repeat("`", max(3, longest+1))
	return f + "\n" + strings.Join(lines, "\n") + "\n" + f + "\n"
}

// renumber gives the first line's ordered list marker the number n. When n is shorter than
// the number written, it is padded with zeros; when it is longer, the following lines move
// right by the difference, so what is nested in the item stays nested.
func renumber(lines []string, n int) []string {
	first := lines[0]
	indent := len(first) - len(strings.TrimLeft(first, " \t"))
	digits := 0
	for indent+digits < len(first) && first[indent+digits] >= '0' && first[indent+digits] <= '9' {
		digits++
	}
	num := strconv.Itoa(n)
	if digits == 0 || len(num) > 9 {
		return lines
	}
	if len(num) < digits {
		num = strings.Repeat("0", digits-len(num)) + num
	}
	out := make([]string, len(lines))
	out[0] = first[:indent] + num + first[indent+digits:]
	pad := strings.Repeat(" ", len(num)-digits)
	for i, l := range lines[1:] {
		if pad != "" && strings.TrimSpace(l) != "" {
			l = pad + l
		}
		out[i+1] = l
	}
	return out
}

type blockStart struct {
	line   int
	kind   Kind
	number int
}

func parseDoc(src []byte) (*Doc, error) {
	clean := termsafe.String(string(src)) // drops \r too: a CRLF file has the lines of git
	clean = strings.TrimPrefix(clean, "\xef\xbb\xbf")
	if opensDeeper(clean, maxLineOpeners) {
		return nil, ErrTooDeep
	}
	lineStarts := []int{0}
	for i := 0; i < len(clean); i++ {
		if clean[i] == '\n' {
			lineStarts = append(lineStarts, i+1)
		}
	}
	lines := strings.Split(clean, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	d := &Doc{lines: lines, defs: map[string]string{}}
	lineOf := func(off int) int { return sort.SearchInts(lineStarts, off+1) }

	parseSrc := []byte(clean)
	var starts []blockStart
	if end := frontMatterEnd(lines); end > 0 {
		// Blank the front matter (keeping the line breaks) so it is not parsed. It may end on
		// the last line, with no line break after it.
		stop := len(parseSrc)
		if end < len(lineStarts) {
			stop = lineStarts[end]
		}
		for i := 0; i < stop; i++ {
			if parseSrc[i] != '\n' {
				parseSrc[i] = ' '
			}
		}
		starts = append(starts, blockStart{line: 1, kind: KindFrontMatter})
	}

	doc := newBlockParser().Parse(gtext.NewReader(parseSrc))
	add := func(n ast.Node, kind Kind, number int) {
		off := firstOffset(n)
		if kind == KindTable && n.FirstChild() != nil {
			// A table knows only where the paragraph it was made from starts, which may be
			// lines of text before it; its header row knows where the table starts.
			off = firstOffset(n.FirstChild())
		}
		if off >= 0 {
			starts = append(starts, blockStart{line: lineOf(off), kind: kind, number: number})
		}
	}
	for c := doc.FirstChild(); c != nil; c = c.NextSibling() {
		switch v := c.(type) {
		case *ast.List:
			i := 0
			for it := v.FirstChild(); it != nil; it = it.NextSibling() {
				number := 0
				if v.IsOrdered() {
					number = v.Start + i
				}
				add(it, KindListItem, number)
				i++
			}
		case *ast.LinkReferenceDefinition:
			add(c, KindDefinition, 0)
		default:
			add(c, kindOf(c), 0)
		}
	}
	// goldmark has not always kept the blocks in the order of the file (before 1.8.8, a
	// table made from a paragraph that then became a setext heading came before the
	// heading), so order the starts by line. Two starts on one line make one block, and
	// definitions that follow each other make one block.
	sort.SliceStable(starts, func(i, j int) bool { return starts[i].line < starts[j].line })
	kept := starts[:0]
	for _, s := range starts {
		if n := len(kept); n > 0 && (s.line == kept[n-1].line || (s.kind == KindDefinition && kept[n-1].kind == KindDefinition)) {
			continue
		}
		kept = append(kept, s)
	}
	starts = kept

	blank := func(line int) bool { return strings.Trim(lines[line-1], " \t") == "" }
	for i, s := range starts {
		end := len(lines)
		if i+1 < len(starts) {
			end = starts[i+1].line - 1
		}
		for end > s.line && blank(end) {
			end--
		}
		d.Blocks = append(d.Blocks, Block{Kind: s.kind, StartLine: s.line, EndLine: end})
		d.numbers = append(d.numbers, s.number)
	}

	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if def, ok := n.(*ast.LinkReferenceDefinition); ok && entering {
			var b strings.Builder
			for i := 0; i < def.Lines().Len(); i++ {
				seg := def.Lines().At(i)
				b.Write(seg.Value(parseSrc))
			}
			label := normalizeLabel(string(def.Label))
			if _, dup := d.defs[label]; !dup { // the first definition of a label wins
				d.defs[label] = withoutTitle(def, strings.TrimRight(b.String(), "\n")) + "\n"
			}
		}
		return ast.WalkContinue, nil
	})
	return d, nil
}

// withoutTitle is def, whose lines are text, with no title: the file has it in a block of its
// own, and in the source of another block it would be text not drawn (dropsText).
func withoutTitle(def *ast.LinkReferenceDefinition, text string) string {
	if len(def.Title) == 0 {
		return text
	}
	url := string(def.Destination)
	if in := "<" + url + ">"; strings.Contains(text, in) {
		url = in
	}
	return "[" + string(def.Label) + "]: " + url
}

// newBlockParser parses only the blocks (what Blocks needs), with GitHub's tables. Leaving
// the inlines out keeps it fast: some inline input ("[a](" again and again) takes time
// growing with the square of its length. Link reference definitions are taken off the
// paragraphs by chunkedDefs, in place of goldmark's (its default paragraph transformer), whose
// time grows with the square of their number (#150).
func newBlockParser() parser.Parser {
	return newBlockParserDefs(chunkedDefs{size: defWindow, max: defMaxWindow})
}

func newBlockParserDefs(defs parser.ParagraphTransformer) parser.Parser {
	return parser.NewParser(
		parser.WithBlockParsers(parser.DefaultBlockParsers()...),
		parser.WithParagraphTransformers(util.Prioritized(defs, 100)),
		parser.WithParagraphTransformers(util.Prioritized(extension.NewTableParagraphTransformer(), 200)),
	)
}

// opensDeeper reports whether a line of s opens more than limit lists and quotes at its
// start ("> > - 1. ..."). The parser takes time growing with the square of that number. A
// thematic break ("- - - -") opens nothing.
func opensDeeper(s string, limit int) bool {
	for line := range strings.SplitSeq(s, "\n") {
		if thematicBreak(line) {
			continue
		}
		n, i := 0, 0
	scan:
		for {
			for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
				i++
			}
			if i >= len(line) {
				break
			}
			switch c := line[i]; {
			case c == '>':
				i++
			case c == '-' || c == '+' || c == '*':
				if i+1 < len(line) && line[i+1] != ' ' && line[i+1] != '\t' {
					break scan
				}
				i++
			case c >= '0' && c <= '9':
				j := i
				for j < len(line) && j-i < 9 && line[j] >= '0' && line[j] <= '9' {
					j++
				}
				if j >= len(line) || (line[j] != '.' && line[j] != ')') ||
					(j+1 < len(line) && line[j+1] != ' ' && line[j+1] != '\t') {
					break scan
				}
				i = j + 1
			default:
				break scan
			}
			if n++; n > limit {
				return true
			}
		}
	}
	return false
}

// thematicBreak reports whether line is only three or more of one of - * _ and blanks.
func thematicBreak(line string) bool {
	var mark byte
	count := 0
	for i := 0; i < len(line); i++ {
		switch c := line[i]; c {
		case ' ', '\t':
		case '-', '*', '_':
			if mark != 0 && c != mark {
				return false
			}
			mark = c
			count++
		default:
			return false
		}
	}
	return count >= 3
}

// frontMatterEnd is the last line of the front matter (--- on line 1, up to the next --- or
// ...), or 0 when there is none.
func frontMatterEnd(lines []string) int {
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return 0
	}
	for i := 1; i < len(lines); i++ {
		if l := strings.TrimRight(lines[i], " \t"); l == "---" || l == "..." {
			return i + 1
		}
	}
	return 0
}

// firstOffset is where n starts in the source (-1 if nothing in it has a position). A block
// knows where it was opened (its marker); a table does not, so its cells are looked at.
func firstOffset(n ast.Node) int {
	if p := n.Pos(); p >= 0 {
		return p
	}
	best := -1
	if n.Type() == ast.TypeBlock {
		if l := n.Lines(); l.Len() > 0 {
			best = l.At(0).Start
		}
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if o := firstOffset(c); o >= 0 && (best < 0 || o < best) {
			best = o
		}
	}
	return best
}

func kindOf(n ast.Node) Kind {
	switch n.Kind() {
	case ast.KindParagraph:
		return KindParagraph
	case ast.KindHeading:
		return KindHeading
	case ast.KindFencedCodeBlock, ast.KindCodeBlock:
		return KindCode
	case east.KindTable:
		return KindTable
	case ast.KindBlockquote:
		return KindQuote
	case ast.KindThematicBreak:
		return KindRule
	case ast.KindHTMLBlock:
		return KindHTML
	}
	return KindOther
}
