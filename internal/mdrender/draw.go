package mdrender

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"charm.land/glamour/v2/ansi"
	glamourstyles "charm.land/glamour/v2/styles"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	gtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// newParser is the Markdown parser of both the drawing and Blocks: CommonMark with GitHub's
// tables, strikethrough, task lists and bare links.
func newParser() parser.Parser {
	return goldmark.New(goldmark.WithExtensions(
		extension.Table,
		extension.Strikethrough,
		extension.TaskList,
		extension.Linkify,
	)).Parser()
}

var (
	stylesOnce sync.Once
	styles     [8]ansi.StyleConfig // by Theme.normal() without wholeTheme and blockTheme: Dark and Light, with each of the other marks or not
)

// styleFor is the fixed style of theme: glamour's own dark or light style with no margin,
// no code coloring and yugao's headings, its marks and rules in ASCII and its headings with
// their # when theme says so. Nothing is read from the environment or from files.
func styleFor(theme Theme) ansi.StyleConfig {
	stylesOnce.Do(func() {
		for i := range styles {
			t := Theme(i)
			s := fixStyle(glamourstyles.DarkStyleConfig, darkHeads)
			if t.Light() {
				s = fixStyle(glamourstyles.LightStyleConfig, lightHeads)
			}
			if t&asciiTheme != 0 {
				s = asciiMarks(s)
			}
			if t&plainTheme != 0 {
				s = plainHeadings(s)
			}
			styles[i] = s
		}
	})
	return styles[theme.normal()&^(wholeTheme|blockTheme)] // (what is drawn whole looks the same)
}

// headColors are the colors of the headings: the TUI's Accent and Muted (its palette, which
// this package cannot import; a test of the TUI holds the two the same).
type headColors struct{ accent, muted string }

var (
	darkHeads  = headColors{accent: "#A48FFF", muted: "#8D88A0"}
	lightHeads = headColors{accent: "#6A4FD6", muted: "#6E6880"}
)

// plainHeadings is s with headings for a screen with no colors: bold, each level by its #
// (#313).
func plainHeadings(s ansi.StyleConfig) ansi.StyleConfig {
	for i, h := range []*ansi.StyleBlock{&s.H1, &s.H2, &s.H3, &s.H4, &s.H5, &s.H6} {
		*h = heading(strings.Repeat("#", i+1)+" ", *s.Document.Color, true, false)
	}
	return s
}

// heading is the style of a level of heading.
func heading(prefix, color string, bold, underline bool) ansi.StyleBlock {
	return ansi.StyleBlock{StylePrimitive: ansi.StylePrimitive{Prefix: prefix, Color: &color, Bold: &bold, Underline: &underline}}
}

// asciiMarks is s with the marks and rules glamour draws (not the text) in ASCII: the
// list's bullet, the quote's bar, the table's lines, the rule (#208).
func asciiMarks(s ansi.StyleConfig) ansi.StyleConfig {
	str := func(v string) *string { return &v }
	s.Item.BlockPrefix = "* "
	s.BlockQuote.IndentToken = str("| ")
	s.HorizontalRule.Format = "\n--------\n"
	s.Table.CenterSeparator, s.Table.ColumnSeparator, s.Table.RowSeparator = str("+"), str("|"), str("-")
	s.Task.Ticked, s.Task.Unticked = "[x] ", "[ ] "
	return s
}

// fixStyle is glamour's style s as the screens draw it. The levels of heading under the
// first, which keeps glamour's ground, are told apart by color, weight and the line under
// them, not by # (#313, openspec/changes/archive/2026-12-24-overview-reading design.md 4).
func fixStyle(s ansi.StyleConfig, c headColors) ansi.StyleConfig {
	zero := uint(0)
	s.Document.Margin = &zero // the screens draw their own frame
	s.Document.BlockPrefix, s.Document.BlockSuffix = "", ""
	s.CodeBlock.Chroma = nil // no chroma: code is drawn as plain text
	s.CodeBlock.Theme = ""
	s.H2 = heading("", c.accent, true, true)
	s.H3 = heading("", c.accent, true, false)
	s.H4 = heading("", *s.Document.Color, true, false)
	s.H5 = heading("", c.muted, true, false)
	s.H6 = heading("", c.muted, false, false)
	return s
}

// draw draws text (already through termsafe) with glamour. It is the slow part, run by the
// one drawing goroutine.
func draw(text string, width int, theme Theme) Result {
	if opensDeeper(text, MaxNesting) { // before parsing: opening many on one line is slow to parse
		return Result{Text: text, Reason: TooDeep}
	}
	if strings.Count(text, "](") > maxLinkOpeners { // before parsing: the parser takes their square
		return Result{Text: text, Reason: TooMuch}
	}
	src := []byte(strings.TrimPrefix(text, "\xef\xbb\xbf")) // a byte order mark would hide a heading
	p := newParser()
	// (only here: Blocks does not look inside the lines)
	p.AddOptions(parser.WithInlineParsers(util.Prioritized(emojiParser{}, 999)))
	doc := p.Parse(gtext.NewReader(src))
	if tooDeep(doc) {
		return Result{Text: text, Reason: TooDeep}
	}
	if tooMuch(doc, clampWidth(width)) {
		return Result{Text: text, Reason: TooMuch}
	}
	if dropsComment(doc, src) || theme&wholeTheme != 0 && dropsText(doc, src, theme&blockTheme != 0) {
		return Result{Text: text, Reason: Dropped}
	}
	tables := tablesOf(doc, src, theme&wholeTheme != 0) // (before makeSafe takes the links out)
	hidden, ext := makeSafe(doc, src, theme, clampWidth(width))
	ext = colorDiffs(doc, src, ext, theme)
	style := styleFor(theme)
	if len(tables) > 0 {
		style, ext = marked(style), markTables(tables, ext)
	}
	r := renderer.NewRenderer(renderer.WithNodeRenderers(
		util.Prioritized(ansi.NewRenderer(ansi.Options{WordWrap: width, Styles: style}), 1000),
	))
	var buf bytes.Buffer
	if err := r.Render(&buf, ext, doc); err != nil {
		return Result{Text: text, Reason: Failed}
	}
	drawn := buf.String()
	if cutsTable(drawn, tables, ext) {
		return Result{Text: text, Reason: Dropped}
	}
	return Result{Text: plainPadding(strings.Trim(sgrOnly(drawn), "\n"), theme), Reason: Rendered, Hidden: hidden}
}

// lineEnd is what is after the last glyph of a line: spaces and sequences.
var lineEnd = regexp.MustCompile("(?:\x1b\\[[0-9;:]*m| )*$")

// plainPadding is text, drawn with theme, without the line under the cells glamour pads a
// folded heading of the second level with: it draws them in the heading's own style, and the
// line would go on to the width.
func plainPadding(text string, theme Theme) string {
	pad := strings.TrimSuffix(sgrOf(styleFor(theme).H2.Color), "m") + ";4;1m \x1b[m"
	if !strings.Contains(text, pad) {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.Contains(l, pad) {
			end := lineEnd.FindStringIndex(l)[0]
			lines[i] = l[:end] + strings.ReplaceAll(l[end:], pad, " ")
		}
	}
	return strings.Join(lines, "\n")
}

// tooDeep reports whether lists and quotes nest deeper than MaxNesting, or the tree is deeper
// than maxTreeDepth. It stops looking at that depth, so it does not recurse far itself.
func tooDeep(doc ast.Node) bool {
	var visit func(n ast.Node, depth, nesting int) bool
	visit = func(n ast.Node, depth, nesting int) bool {
		if k := n.Kind(); k == ast.KindList || k == ast.KindBlockquote {
			nesting++
		}
		if nesting > MaxNesting || depth > maxTreeDepth {
			return true
		}
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if visit(c, depth+1, nesting) {
				return true
			}
		}
		return false
	}
	return visit(doc, 0, 0)
}

// tooMuch reports whether drawing doc at width would take too long (#53): a table with more
// than MaxTableColumns columns or MaxTableCells cells, or more than maxDrawCost of output.
//
// glamour pads every line it writes to the width, and every block (paragraph, list item,
// quote, code line, table row) writes its lines and a margin, each once more for every list
// or quote it is in. So the output, and the time, grows with the number of block lines times
// their nesting times the width: 16,000 one-word paragraphs in a quote (64 KiB) write 200 MB
// at 500 cells and take 15 seconds. The cost counted is that product, where the lines of a
// block are its source lines or, when more, the lines its text wraps into in the width left
// after the indents of its nesting (one long line in 20 quotes wraps into thousands). A
// block costs at least as much as at costMinWidth cells, as glamour does work for every
// line and block that does not shrink with the width.
//
// doc is no deeper than maxTreeDepth (tooDeep), so the recursion stays shallow.
func tooMuch(doc ast.Node, width int) bool {
	costWidth := max(width, costMinWidth)
	cost, cells := 0, 0
	var visit func(n ast.Node, nesting int) bool
	visit = func(n ast.Node, nesting int) bool {
		switch n.Kind() {
		case east.KindTable:
			if t, ok := n.(*east.Table); ok && len(t.Alignments) > MaxTableColumns {
				return true
			}
		case east.KindTableCell:
			if cells++; cells > MaxTableCells {
				return true
			}
			return false // its row is counted; what is in a cell is drawn on the row's line
		case ast.KindList, ast.KindBlockquote:
			nesting++
		}
		if n.Type() == ast.TypeBlock {
			lines := 0
			if l := n.Lines(); l != nil {
				size := 0
				for i := range l.Len() {
					s := l.At(i)
					size += s.Stop - s.Start
				}
				// glamour indents each list and quote by about 2 cells.
				lines = max(l.Len(), size/max(1, width-2*nesting))
			}
			lines += 2 // the block's margin
			if cost += lines * (nesting + 1) * costWidth; cost > maxDrawCost {
				return true
			}
		}
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if visit(c, nesting) {
				return true
			}
		}
		return false
	}
	return visit(doc, 0)
}

// drawnKinds are the nodes glamour draws that may stay in the tree as they are. glamour
// prints a warning to stdout (the TUI's screen) for a kind it does not know, so any other
// node is turned into text or removed by makeSafe.
var drawnKinds = map[ast.NodeKind]bool{
	ast.KindDocument:        true,
	ast.KindParagraph:       true,
	ast.KindHeading:         true,
	ast.KindThematicBreak:   true,
	ast.KindCodeBlock:       true,
	ast.KindFencedCodeBlock: true,
	ast.KindBlockquote:      true,
	ast.KindList:            true,
	ast.KindListItem:        true,
	ast.KindTextBlock:       true,
	ast.KindText:            true,
	ast.KindCodeSpan:        true,
	ast.KindEmphasis:        true,
	east.KindTable:          true,
	east.KindTableHeader:    true,
	east.KindTableRow:       true,
	east.KindTableCell:      true,
	east.KindTaskCheckBox:   true,
	east.KindStrikethrough:  true,
}

// extSource is the source with text added after it, for the text nodes makeSafe makes.
type extSource struct{ buf []byte }

// text returns a text node that glamour draws as s. glamour unescapes HTML entities in text,
// so & is written as &amp;.
func (e *extSource) text(s string) *ast.Text {
	start := len(e.buf)
	e.buf = append(e.buf, strings.ReplaceAll(s, "&", "&amp;")...)
	return ast.NewTextSegment(gtext.NewSegment(start, len(e.buf)))
}

// makeSafe rewrites the tree so that glamour shows every link's URL, fetches and links
// nothing, shows raw HTML as text, and cannot be made to write a control character through
// an HTML entity (&#27; is ESC). Unless theme is WithWhole it takes out the closed comments,
// and hidden is how many, and shortens the long URLs for a drawing width cells wide. It
// returns the source to draw the tree with.
func makeSafe(doc ast.Node, src []byte, theme Theme, width int) (hidden int, source []byte) {
	ext := &extSource{buf: src[:len(src):len(src)]}
	whole, ascii := theme&wholeTheme != 0, theme&asciiTheme != 0
	dots := "…"
	if ascii {
		dots = "..."
	}
	urlOf := func(u string) string {
		if u = clipURL(u); whole {
			return u
		}
		return shortURL(u, min(maxURLCells, width-2), dots) // (2: the brackets around it)
	}
	var nodes []ast.Node
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			nodes = append(nodes, n)
		}
		return ast.WalkContinue, nil
	})
	for _, n := range nodes {
		parent := n.Parent()
		switch v := n.(type) {
		case *ast.Text:
			// glamour unescapes entities in text and code spans: unescape here, clean, and
			// escape & again so that glamour gets back exactly the clean text.
			if seg := v.Segment.Value(src); bytes.IndexByte(seg, '&') >= 0 {
				t := ext.text(termsafe.String(html.UnescapeString(string(seg))))
				v.Segment = t.Segment
			}
		case *ast.Link:
			if parent == nil {
				continue
			}
			label := "⟨" + urlOf(html.UnescapeString(string(v.Destination))) + "⟩"
			if v.HasChildren() {
				label = " " + label
			}
			for c := v.FirstChild(); c != nil; {
				next := c.NextSibling()
				parent.InsertBefore(parent, v, c)
				c = next
			}
			parent.ReplaceChild(parent, v, ext.text(label))
		case *ast.Image:
			if parent == nil {
				continue
			}
			alt := strings.Join(strings.Fields(plainText(v, src, whole)), " ")
			parent.ReplaceChild(parent, v, ext.text(tImage.F(i18n.Default(), alt, urlOf(html.UnescapeString(string(v.Destination))))))
		case *ast.AutoLink:
			if parent == nil {
				continue
			}
			parent.ReplaceChild(parent, v, ext.text(urlOf(string(v.Label(src)))))
		case *emojiNode:
			if parent == nil {
				continue
			}
			text := v.text
			if ascii {
				text = v.raw()
			}
			parent.ReplaceChild(parent, v, ext.text(text))
		case *ast.RawHTML:
			if parent == nil {
				continue
			}
			s := segmentsText(v.Segments, src)
			if !whole && inlineComment(s) {
				hidden++ // (one in an image's alt too: its nodes are visited after the image)
				parent.RemoveChild(parent, v)
				continue
			}
			parent.ReplaceChild(parent, v, ext.text(s))
		case *ast.HTMLBlock:
			if parent == nil {
				continue
			}
			if !whole {
				s := segmentsText(v.Lines(), src)
				if v.HasClosure() {
					s += string(v.ClosureLine.Value(src))
				}
				if n := closedComments(s); n > 0 {
					hidden += n
					parent.RemoveChild(parent, v)
					continue
				}
			}
			code := ast.NewCodeBlock()
			lines := v.Lines()
			for i := 0; i < lines.Len(); i++ {
				code.Lines().Append(lines.At(i))
			}
			if v.HasClosure() {
				code.Lines().Append(v.ClosureLine)
			}
			parent.ReplaceChild(parent, v, code)
		default:
			if !drawnKinds[n.Kind()] && parent != nil {
				parent.RemoveChild(parent, n)
			}
		}
	}
	return hidden, ext.buf
}

// segmentsText is the text of segs in src.
func segmentsText(segs *gtext.Segments, src []byte) string {
	var b strings.Builder
	for i := range segs.Len() {
		seg := segs.At(i)
		b.Write(seg.Value(src))
	}
	return b.String()
}

// colorDiffs colors the lines added and removed in the ```diff blocks of doc
// (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3.3), with the colors of glamour's own diff
// style: code is not colored otherwise (fixStyle), as chroma would work on every block. Only
// sequences made here are put in: src has been through termsafe. It returns ext, the source
// makeSafe returned, with the colored lines after it.
func colorDiffs(doc ast.Node, src, ext []byte, theme Theme) []byte {
	full := glamourstyles.DarkStyleConfig
	if theme.Light() {
		full = glamourstyles.LightStyleConfig
	}
	if full.CodeBlock.Chroma == nil {
		return ext
	}
	added, removed := sgrOf(full.CodeBlock.Chroma.GenericInserted.Color), sgrOf(full.CodeBlock.Chroma.GenericDeleted.Color)
	back := sgrOf(styleFor(theme).CodeBlock.Color) // the code's own color, for the lines after
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		v, ok := n.(*ast.FencedCodeBlock)
		if !ok || !entering || !strings.EqualFold(string(v.Language(src)), "diff") {
			return ast.WalkContinue, nil
		}
		lines := v.Lines()
		for i := range lines.Len() {
			seg := lines.At(i)
			text := string(seg.Value(src))
			color := ""
			switch {
			case strings.HasPrefix(text, "+"):
				color = added
			case strings.HasPrefix(text, "-"):
				color = removed
			}
			if color == "" {
				continue
			}
			body := strings.TrimRight(text, "\r\n")
			start := len(ext)
			ext = append(ext, color+body+back+text[len(body):]...)
			lines.Set(i, gtext.NewSegment(start, len(ext)))
		}
		return ast.WalkSkipChildren, nil
	})
	return ext
}

// sgrOf is the sequence that sets the foreground to c, a color of a style (the default
// foreground for none).
func sgrOf(c *string) string {
	if c != nil {
		if hex, ok := strings.CutPrefix(*c, "#"); ok {
			if n, err := strconv.ParseUint(hex, 16, 24); err == nil && len(hex) == 6 {
				return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", n>>16, n>>8&0xff, n&0xff)
			}
		} else if n, err := strconv.ParseUint(*c, 10, 8); err == nil {
			return fmt.Sprintf("\x1b[38;5;%dm", n)
		}
	}
	return "\x1b[39m"
}

// plainText is the text of n's children, unescaped and through termsafe. Raw HTML and URLs
// are in it as they are written, but for the comments makeSafe takes out and counts (not
// whole).
func plainText(n ast.Node, src []byte, whole bool) string {
	var b strings.Builder
	var visit func(ast.Node)
	visit = func(n ast.Node) {
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			switch v := c.(type) {
			case *ast.Text:
				b.WriteString(html.UnescapeString(string(v.Segment.Value(src))))
				if v.SoftLineBreak() || v.HardLineBreak() {
					b.WriteByte(' ')
				}
			case *ast.String:
				b.Write(v.Value)
			case *emojiNode:
				b.WriteString(v.raw())
			case *ast.AutoLink:
				b.Write(v.Label(src))
			case *ast.RawHTML:
				if s := segmentsText(v.Segments, src); whole || !inlineComment(s) {
					b.WriteString(s)
				}
			default:
				visit(c)
			}
		}
	}
	visit(n)
	return termsafe.String(b.String())
}
