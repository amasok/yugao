package mdrender

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	gtext "github.com/yuin/goldmark/text"
)

// shape is what the block parser made of src, written out to compare two parsers: each
// top-level block with its kind and lines, and each definition with its label, destination
// and destination.
func shape(p parser.Parser, src string) string {
	b := []byte(src)
	doc := p.Parse(gtext.NewReader(b))
	var out strings.Builder
	for c := doc.FirstChild(); c != nil; c = c.NextSibling() {
		fmt.Fprintf(&out, "%s blank=%v", c.Kind(), c.HasBlankPreviousLines())
		if c.Type() == ast.TypeBlock {
			for i := 0; i < c.Lines().Len(); i++ {
				s := c.Lines().At(i)
				fmt.Fprintf(&out, " [%d,%d)", s.Start, s.Stop)
			}
		}
		if d, ok := c.(*ast.LinkReferenceDefinition); ok {
			// Not the title: goldmark can read a title from lines it then leaves in the
			// paragraph (a quote not closed on its line), which a window may cut. parseDoc
			// reads only the label and the lines of a definition.
			fmt.Fprintf(&out, " label=%q dest=%q", d.Label, d.Destination)
		}
		out.WriteString("\n")
	}
	return out.String()
}

// The windows of chunkedDefs make the same blocks and definitions as goldmark's own
// transformer, wherever a window ends: in a definition whose title is on the next line,
// whose label goes on to the next line, whose destination is on the next line, at a line
// that is not a definition, and in text after the definitions.
func TestChunkedDefsAsGoldmark(t *testing.T) {
	pieces := []func(i int) string{
		func(i int) string { return fmt.Sprintf("[d%d]: /u%d", i, i) },
		func(i int) string { return fmt.Sprintf("[d%d]: /u%d \"t%d\"", i, i, i) },
		func(i int) string { return fmt.Sprintf("[d%d]: /u%d\n\"t%d\"", i, i, i) },
		func(i int) string { return fmt.Sprintf("[a%d\nb]: /u%d", i, i) },
		func(i int) string { return fmt.Sprintf("[d%d]:\n/u%d", i, i) },
		func(i int) string { return fmt.Sprintf("[d%d]: /u%d\n\"not closed", i, i) },
		func(int) string { return "[x]:" },
		func(i int) string { return fmt.Sprintf("text %d", i) },
		func(int) string { return "" },
		func(int) string { return "| a | b |\n|---|---|" },
		func(int) string { return "===" },
	}
	plain := newBlockParserDefs(parser.LinkReferenceParagraphTransformer)
	r := rand.New(rand.NewPCG(150, 1))
	for round := 0; round < 2000; round++ {
		var lines []string
		n := 1 + r.IntN(30)
		for i := 0; i < n; i++ {
			// Mostly definitions, so that runs of them pass the ends of the windows.
			k := r.IntN(len(pieces) + 6)
			if k >= len(pieces) {
				k = r.IntN(2)
			}
			lines = append(lines, pieces[k](i))
		}
		src := strings.Join(lines, "\n") + "\n"
		want := shape(plain, src)
		for size := 3; size <= 6; size++ {
			if got := shape(newBlockParserDefs(chunkedDefs{size: size}), src); got != want {
				t.Fatalf("window %d, src:\n%s\ngot:\n%s\nwant:\n%s", size, src, got, want)
			}
		}
	}
}
