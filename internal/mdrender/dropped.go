package mdrender

import (
	"bytes"
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	gtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/amasok/yugao/internal/termsafe"
)

// maxNameBytes is the longest name not drawn that a body may have and still be drawn whole:
// the language of a block of code, the label of a reference ("[text][label]"). A longer one,
// or one with other than letters, digits and + - _ . # in it, may say something.
const maxNameBytes = 20

// dropsText reports whether the drawing of doc, its tree as parsed, leaves out text of src with
// nothing told, or draws it as other text: a link's title, what is after the language of a
// block of code, a cell past a table's columns, a reference's definition, a link in an image's
// alt, the end of a URL too long, an entity that is not drawn as GitHub does (#315). It is for
// the screens that show all of a text. Of a block of a file (Doc.Source) the first own bytes
// are its text, and the definitions after them were added to it; own is 0 for any other text.
//
// Those are looked for one by one, and then every letter of src has to be in what is drawn or
// in what Markdown takes for itself: a place not thought of makes the body raw, and does not
// hide what is there.
func dropsText(doc ast.Node, src []byte, own int) bool {
	if own <= 0 {
		own = len(src)
	}
	c := dropCheck{src: src, own: own, drawn: make([]bool, len(src)), left: map[rune]int{}, used: map[string]bool{}}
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
	own   int          // the definitions from here on are not the body's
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
		_, code := v.Parent().(*ast.CodeSpan)
		c.lost = c.lost || misreads(string(v.Segment.Value(c.src)), code)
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
			info := bytes.TrimSpace(v.Info.Segment.Value(c.src))
			c.name(info)
			// (of a block with nothing seen in it, nothing tells that there is one)
			if len(info) > 0 && strings.TrimFunc(segmentsText(v.Lines(), c.src), blankRune) == "" {
				c.lost = true
			}
		}
	case *ast.Link:
		c.link(v, v.Destination, v.Title, v.Reference)
	case *ast.Image:
		c.link(v, v.Destination, v.Title, v.Reference)
	case *ast.AutoLink:
		c.known(v.Label(c.src))
		c.lost = c.lost || cutsURL(string(v.Label(c.src)))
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
		if l := v.Lines(); l.Len() > 0 && l.At(0).Start >= c.own {
			c.drawsAll(v.Lines()) // (it has a block of its own)
			return
		}
		c.defs = append(c.defs, v)
	}
}

// blankRune reports whether r, which termsafe leaves in a text, is not seen: a space, a joiner
// or the braille pattern with no dots.
func blankRune(r rune) bool {
	return unicode.IsSpace(r) || r == 0x200c || r == 0x200d || r == 0x2800
}

// entity is a reference to a character as CommonMark has it: with its ";".
var entity = regexp.MustCompile(`^&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|([A-Za-z][A-Za-z0-9]*));`)

// misreads reports whether s, text of the body, is not drawn as what it says. The drawing
// reads entities as HTML does ("&region" is "®ion"), also after a "\" and in code, and leaves
// out the character of an entity that is not safe for the terminal.
func misreads(s string, code bool) bool {
	if !strings.Contains(s, "&") {
		return false
	}
	read := html.UnescapeString(s)
	if read == s {
		return false
	}
	if code || termsafe.String(read) != read {
		return true
	}
	escaped := false // by a "\"
	for i := 0; i < len(s); i++ {
		if s[i] != '&' {
			escaped = s[i] == '\\' && !escaped
			continue
		}
		one := s[i:]
		if j := strings.IndexByte(one[1:], '&'); j >= 0 {
			one = one[:1+j]
		}
		if html.UnescapeString(one) != one && (escaped || !isEntity(one)) {
			return true
		}
		escaped = false
	}
	return false
}

// isEntity reports whether s starts with an entity of CommonMark.
func isEntity(s string) bool {
	m := entity.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	if m[1] == "" {
		return true
	}
	_, ok := util.LookUpHTML5EntityByName(m[1])
	return ok
}

// cutsURL reports whether clipURL leaves out any of u but the kind of its blanks.
func cutsURL(u string) bool { return clipURL(u) != strings.Join(strings.Fields(u), "%20") }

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

// link is n, a link or an image. Its URL is drawn after it, but for one in an image's alt. The
// title of one by a reference is its definition's (dropsDefinition).
func (c *dropCheck) link(n ast.Node, url, title []byte, ref *ast.ReferenceLink) {
	if ref == nil && len(bytes.TrimSpace(title)) > 0 || c.alt > 0 && len(url) > 0 {
		c.lost = true
		return
	}
	label := ""
	if ref != nil {
		label = util.ToLinkReference(ref.Value)
		if ref.Type == ast.ReferenceLinkFull { // (the others' label is their text)
			if util.ToLinkReference([]byte(plainText(n, c.src, true))) == label {
				c.known(ref.Value) // (so is this one's)
			} else {
				c.name(ref.Value)
			}
		}
	}
	if ref == nil || !c.used[label] { // (once for all the links of a definition)
		c.lost = c.lost || misreads(string(url), false) || cutsURL(html.UnescapeString(string(url)))
	}
	if ref == nil {
		c.known(url)
		return
	}
	c.used[label] = true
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
// a second one of the same label with another URL, one with a title. The label and the URL of
// the others are drawn with the links (link looks at whether all of the URL is).
func (c *dropCheck) dropsDefinition() bool {
	first := map[string][]byte{} // the URL of a label's links: its first definition's
	for _, d := range c.defs {
		label := util.ToLinkReference(d.Label)
		if _, ok := first[label]; !ok {
			first[label] = d.Destination
		}
		if !c.used[label] || !bytes.Equal(first[label], d.Destination) || len(bytes.TrimSpace(d.Title)) > 0 {
			return true
		}
		c.known(d.Label)
		c.known(d.Destination)
	}
	return false
}
