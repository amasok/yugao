package mdrender

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/glamour/v2/ansi"
	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	gtext "github.com/yuin/goldmark/text"
)

// The tables drawn without all of their text. The library that draws a table puts a header's
// cell on one line, cut with "…", and leaves out what is past the width with no mark: only
// what was drawn tells it. So the drawing is made with marks around each table and before
// each of its rules, and the text between them is compared with the tree's.
//
// The marks are escape sequences no terminal knows: none is in a body (termsafe takes out the
// ESC, one written as an entity too), they take no cell, and sgrOnly takes them out of the
// drawing.
const (
	tableOpen  = "\x1b[1z"
	tableClose = "\x1b[2z"
	ruleMark   = "\x1b[3z" // the next glyph is a table's rule or a quote's bar, not text
)

// marked is s with ruleMark before the rules and the bars.
func marked(s ansi.StyleConfig) ansi.StyleConfig {
	rule := func(p *string, fallback string) *string {
		if p != nil {
			fallback = *p
		}
		fallback = ruleMark + fallback
		return &fallback
	}
	// (the fallbacks are the rules the library draws when the style has none)
	s.Table.CenterSeparator = rule(s.Table.CenterSeparator, "┼")
	s.Table.ColumnSeparator = rule(s.Table.ColumnSeparator, "│")
	s.Table.RowSeparator = rule(s.Table.RowSeparator, "─")
	if s.BlockQuote.IndentToken != nil {
		s.BlockQuote.IndentToken = rule(s.BlockQuote.IndentToken, "")
	}
	return s
}

// markTables puts the marks around tables in their tree: each in a block of text of its own,
// which the library writes as it is, with no line break. src is the source the tree is drawn
// with; it returns that with the marks after it.
func markTables(tables []checkedTable, src []byte) []byte {
	mark := func(s string) ast.Node {
		start := len(src)
		src = append(src, s...)
		b := ast.NewTextBlock()
		b.AppendChild(b, ast.NewTextSegment(gtext.NewSegment(start, len(src))))
		return b
	}
	for _, t := range tables {
		parent := t.node.Parent()
		parent.InsertBefore(parent, t.node, mark(tableOpen))
		parent.InsertAfter(parent, t.node, mark(tableClose))
	}
	return src
}

// checkedTable is a table of a body, and whether it is to be drawn with all of its text.
type checkedTable struct {
	node  *east.Table
	check bool
}

// tablesOf is the tables of doc, its tree as parsed, in their order. With whole every one is
// checked, otherwise those with a comment, a link, an image or a URL: a cut one hides where it
// goes to, or what it is.
func tablesOf(doc ast.Node, src []byte, whole bool) []checkedTable {
	var out []checkedTable
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := n.(*east.Table); ok && entering {
			out = append(out, checkedTable{node: t, check: whole || pointsAway(t, src)})
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return out
}

// pointsAway reports whether a comment, a link, an image or a URL is in n.
func pointsAway(n ast.Node, src []byte) bool {
	found := false
	_ = ast.Walk(n, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		switch v := n.(type) {
		case *ast.Link, *ast.Image, *ast.AutoLink, *ast.RawHTML:
			found = true
		case *ast.Text:
			s := html.UnescapeString(string(v.Segment.Value(src)))
			found = found || strings.Contains(s, commentOpen) || strings.Contains(s, commentClose) || strings.Contains(s, "://")
		}
		if found {
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	return found
}

// cutsTable reports whether a checked table of tables is not whole in drawn, a drawing made
// with the marks of the tree in src. The order is not compared, as the cells of a row are
// drawn side by side: a glyph left out, or a "…" put in, changes how many there are.
func cutsTable(drawn string, tables []checkedTable, src []byte) bool {
	for _, t := range tables {
		_, after, opened := strings.Cut(drawn, tableOpen)
		table, rest, closed := strings.Cut(after, tableClose)
		if !opened || !closed || t.check && !sameGlyphs(table, t.node, src) {
			return true
		}
		drawn = rest
	}
	return false
}

// sameGlyphs reports whether drawn, a table between its marks, has the glyphs of the text of
// table and no other. Blanks do not count, nor do backslashes, some of which the library takes
// for escapes.
func sameGlyphs(drawn string, table ast.Node, src []byte) bool {
	counts := map[rune]int{}
	counted := func(r rune) bool { return !unicode.IsSpace(r) && r != '\\' }
	_ = ast.Walk(table, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if v, ok := n.(*ast.Text); ok && entering {
			for _, r := range html.UnescapeString(string(v.Segment.Value(src))) {
				if counted(r) {
					counts[r]++
				}
			}
		}
		return ast.WalkContinue, nil
	})
	rule := false
	for i := 0; i < len(drawn); {
		if drawn[i] == 0x1b {
			n, _ := escape(drawn[i:])
			rule = rule || drawn[i:i+n] == ruleMark
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(drawn[i:])
		i += size
		switch {
		case !counted(r):
		case rule:
			rule = false
		default:
			counts[r]--
		}
	}
	for _, n := range counts {
		if n != 0 {
			return false
		}
	}
	return true
}
