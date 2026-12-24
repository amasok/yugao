package mdrender

import (
	"bytes"
	"html"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	gtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// maxNameBytes is the longest name not drawn that a body may have and still be drawn whole:
// the language of a block of code, the label of a reference ("[text][label]"). A longer one,
// or one with other than letters, digits and + - _ . # in it, may say something.
const maxNameBytes = 20

// dropsText reports whether the drawing of doc, its tree as parsed, leaves out text of src with
// nothing told: a link's title, what is after the language of a block of code, a cell past a
// table's columns, a reference's definition, a link in an image's alt (#315). It is for the
// screens that show all of a text.
//
// Those are looked for one by one, and then every letter of src has to be in what is drawn or
// in what Markdown takes for itself: a place not thought of makes the body raw, and does not
// hide what is there.
func dropsText(doc ast.Node, src []byte) bool {
	c := dropCheck{src: src, drawn: make([]bool, len(src)), left: map[rune]int{}, used: map[string]bool{}}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if _, ok := n.(*ast.Image); ok {
			if entering {
				defer func() { c.alt++ }() // (the image itself is not in its alt)
			} else {
				c.alt--
			}
		}
		if entering {
			c.visit(n)
		}
		if c.lost {
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	if c.lost || c.dropsDefinition() {
		return true
	}
	for i := 0; i < len(src); {
		r, size := utf8.DecodeRune(src[i:])
		if !c.drawn[i] {
			c.count(r, 1)
		}
		i += size
	}
	for _, n := range c.left {
		if n > 0 {
			return true
		}
	}
	return false
}

// dropCheck is what dropsText knows of a body.
type dropCheck struct {
	src   []byte
	drawn []bool       // by byte of src
	left  map[rune]int // letters not drawn, less those that are accounted for
	alt   int          // how many images' alts the node visited is in
	defs  []*ast.LinkReferenceDefinition
	used  map[string]bool // the references' labels that a link drawn has
	lost  bool
}

// count adds n of r. Blanks and ASCII punctuation, which Markdown is written with, do not
// count; the case does not either (a box ticked with "X").
func (c *dropCheck) count(r rune, n int) {
	if unicode.IsSpace(r) || r < utf8.RuneSelf && !isAlnum(byte(r)) {
		return
	}
	c.left[unicode.ToLower(r)] += n
}

// known takes s, which is in src outside the drawn segments, for accounted for: it is drawn
// from the node, or is one of Markdown's own.
func (c *dropCheck) known(s []byte) {
	for _, r := range string(s) {
		c.count(r, -1)
	}
}

func (c *dropCheck) draws(seg gtext.Segment) {
	for i := max(seg.Start, 0); i < min(seg.Stop, len(c.src)); i++ {
		c.drawn[i] = true
	}
}

func (c *dropCheck) drawsAll(segs *gtext.Segments) {
	for i := range segs.Len() {
		c.draws(segs.At(i))
	}
}

func (c *dropCheck) visit(n ast.Node) {
	switch v := n.(type) {
	case *ast.Text:
		c.draws(v.Segment)
	case *ast.RawHTML:
		c.drawsAll(v.Segments)
	case *ast.CodeBlock:
		c.drawsAll(v.Lines())
	case *ast.HTMLBlock:
		c.drawsAll(v.Lines())
		if v.HasClosure() {
			c.draws(v.ClosureLine)
		}
	case *ast.FencedCodeBlock:
		c.drawsAll(v.Lines())
		if v.Info != nil {
			c.name(bytes.TrimSpace(v.Info.Segment.Value(c.src)))
		}
	case *ast.Link:
		c.link(v.Destination, v.Title, v.Reference)
	case *ast.Image:
		c.link(v.Destination, v.Title, v.Reference)
	case *ast.AutoLink:
		c.known(v.Label(c.src))
	case *emojiNode:
		c.known([]byte(v.raw()))
	case *ast.ListItem:
		if l, ok := v.Parent().(*ast.List); ok && l.IsOrdered() { // (drawn with a number of its own)
			start := max(v.Pos(), 0)
			end := start
			for end < len(c.src) && c.src[end] >= '0' && c.src[end] <= '9' {
				end++
			}
			c.known(c.src[start:end])
		}
	case *east.TaskCheckBox:
		if v.IsChecked {
			c.known([]byte("x"))
		}
	case *east.TableRow:
		c.lost = c.lost || c.moreCells(v)
	case *ast.LinkReferenceDefinition:
		c.defs = append(c.defs, v)
	}
}

// name is a name that is not drawn.
func (c *dropCheck) name(s []byte) {
	for _, b := range s {
		if !isNameByte(b) && b != '.' && b != '#' {
			c.lost = true
		}
	}
	c.lost = c.lost || len(s) > maxNameBytes
	c.known(s)
}

// link is a link or an image. Its URL is drawn after it, but for one in an image's alt.
func (c *dropCheck) link(url, title []byte, ref *ast.ReferenceLink) {
	if len(bytes.TrimSpace(title)) > 0 || c.alt > 0 && len(url) > 0 {
		c.lost = true
		return
	}
	if ref == nil {
		c.known(url)
		return
	}
	if ref.Type == ast.ReferenceLinkFull { // (the others' label is their text)
		c.name(ref.Value)
	}
	c.used[util.ToLinkReference(ref.Value)] = true
}

// moreCells reports whether the line of row goes on after its last column.
func (c *dropCheck) moreCells(row *east.TableRow) bool {
	last := row.LastChild()
	if last == nil || last.Lines().Len() == 0 { // (a cell the line does not have)
		return false
	}
	rest := c.src[last.Lines().At(0).Stop:]
	if i := bytes.IndexByte(rest, '\n'); i >= 0 {
		rest = rest[:i]
	}
	return len(bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(rest), []byte("|")))) > 0
}

// dropsDefinition reports whether a definition says what is not drawn: one no link drawn has,
// a second one of the same label with another URL, one with a title, one whose URL is cut. The
// label and the URL of the others are drawn with the links.
func (c *dropCheck) dropsDefinition() bool {
	first := map[string][]byte{} // the URL of a label's links: its first definition's
	for _, d := range c.defs {
		label := util.ToLinkReference(d.Label)
		if _, ok := first[label]; !ok {
			first[label] = d.Destination
		}
		if !c.used[label] || !bytes.Equal(first[label], d.Destination) || len(bytes.TrimSpace(d.Title)) > 0 ||
			utf8.RuneCountInString(html.UnescapeString(string(d.Destination))) > MaxURLRunes {
			return true
		}
		c.known(d.Label)
		c.known(d.Destination)
	}
	return false
}
