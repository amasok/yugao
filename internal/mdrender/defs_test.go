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

// shape is what the block parser made of src, written out to compare two parsers: every
// block (those in quotes and lists too) with its depth, kind and lines, and each definition
// with its label, destination and title. noPara is the same without the lines of the
// blocks other than definitions, and dup reports a line of such a block (a paragraph, the
// heading or table made from one) inside a definition: goldmark's transformer gives a
// paragraph wrong lines when it skipped a line (a title it could not close: it counts what
// it took off as if it were all the lines before), and chunkedDefs leaves the paragraph the
// lines no definition took.
func shape(p parser.Parser, src string) (full, noPara string, dup bool) {
	b := []byte(src)
	doc := p.Parse(gtext.NewReader(b))
	var out, outNoPara strings.Builder
	var defSegs []gtext.Segment
	var others []int
	depth := 0
	_ = ast.Walk(doc, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if c.Type() != ast.TypeBlock || c == doc {
			return ast.WalkContinue, nil
		}
		if !entering {
			depth--
			return ast.WalkContinue, nil
		}
		var line strings.Builder
		fmt.Fprintf(&line, "%s%s blank=%v", strings.Repeat(" ", depth), c.Kind(), c.HasBlankPreviousLines())
		d, def := c.(*ast.LinkReferenceDefinition)
		for i := 0; i < c.Lines().Len(); i++ {
			s := c.Lines().At(i)
			fmt.Fprintf(&line, " [%d,%d)", s.Start, s.Stop)
			if def {
				defSegs = append(defSegs, s)
			} else {
				others = append(others, s.Start)
			}
		}
		if def {
			fmt.Fprintf(&line, " label=%q dest=%q title=%q", d.Label, d.Destination, d.Title)
			outNoPara.WriteString(line.String() + "\n")
		}
		out.WriteString(line.String() + "\n")
		depth++
		return ast.WalkContinue, nil
	})
	for _, o := range others {
		for _, s := range defSegs {
			dup = dup || (o >= s.Start && o < s.Stop)
		}
	}
	return out.String(), outNoPara.String(), dup
}

// sameAsGoldmark fails t when chunkedDefs of size (0: newBlockParser) makes of src other
// blocks and definitions than goldmark's transformer. Where goldmark gives a block lines
// inside a definition (dup), only the definitions are compared, and chunkedDefs must give
// no such line.
func sameAsGoldmark(t *testing.T, size int, src string) bool {
	t.Helper()
	want, wantNoPara, wantDup := shape(newBlockParserDefs(parser.LinkReferenceParagraphTransformer), src)
	p := newBlockParser()
	if size > 0 {
		p = newBlockParserDefs(chunkedDefs{size: size, max: 1 << 30})
	}
	got, gotNoPara, gotDup := shape(p, src)
	if gotDup || (wantDup && gotNoPara != wantNoPara) || (!wantDup && got != want) {
		t.Errorf("window %d, src:\n%s\ngot (a line twice: %v):\n%s\nwant (a line twice: %v):\n%s", size, src, gotDup, got, wantDup, want)
		return false
	}
	return true
}

// The windows of chunkedDefs make the same blocks and definitions as goldmark's own
// transformer, wherever a window ends: in a definition whose title is on the next lines
// (closed or not, one goldmark skips), whose label goes on to the next line, whose
// destination is on the next line, at a line that is not a definition, in text after the
// definitions, and in quotes and lists.
func TestChunkedDefsAsGoldmark(t *testing.T) {
	t.Parallel()
	pieces := []func(i int) string{
		func(i int) string { return fmt.Sprintf("[d%d]: /u%d", i, i) },
		func(i int) string { return fmt.Sprintf("[d%d]: /u%d \"t%d\"", i, i, i) },
		func(i int) string { return fmt.Sprintf("[d%d]: /u%d\n\"t%d\"", i, i, i) },
		func(i int) string { return fmt.Sprintf("[d%d]: /u%d\n(t\nu)", i, i) },
		func(i int) string { return fmt.Sprintf("[d%d]: /u%d '\nt\nt'", i, i) },
		func(i int) string { return fmt.Sprintf("[d%d]: /u%d\n(", i, i) },
		func(i int) string { return fmt.Sprintf("[a%d\nb]: /u%d", i, i) },
		func(i int) string { return fmt.Sprintf("[d%d]:\n/u%d", i, i) },
		func(i int) string { return fmt.Sprintf("[d%d]: /u%d\n\"not closed", i, i) },
		func(i int) string { return fmt.Sprintf("> [q%d]: /u%d\n> [r%d]: /v%d", i, i, i, i) },
		func(i int) string { return fmt.Sprintf("- [l%d]: /u%d\n  [m%d]: /v%d", i, i, i, i) },
		func(int) string { return "[x]:" },
		func(i int) string { return fmt.Sprintf("text %d", i) },
		func(int) string { return "" },
		func(int) string { return "| a | b |\n|---|---|" },
		func(int) string { return "===" },
	}
	r := rand.New(rand.NewPCG(150, 1))
	for round := 0; round < 3000; round++ {
		var lines []string
		n := 1 + r.IntN(40)
		for i := 0; i < n; i++ {
			// Mostly definitions, so that runs of them pass the ends of the windows.
			k := r.IntN(len(pieces) + 8)
			if k >= len(pieces) {
				k = r.IntN(2)
			}
			lines = append(lines, pieces[k](i))
		}
		src := strings.Join(lines, "\n") + "\n"
		for size := 2; size <= 8; size++ {
			if !sameAsGoldmark(t, size, src) {
				return
			}
		}
	}
}

// The inputs of the review of #150 that the first windows read differently: a title on the
// next lines that one window cuts (the definitions after it were text), and titles that
// goldmark skips (the lines skipped were lost and definitions taken twice).
func TestChunkedDefsCutTitles(t *testing.T) {
	t.Parallel()
	var a strings.Builder
	a.WriteString("see [last][d99]\n\n")
	for i := 0; i < 62; i++ {
		fmt.Fprintf(&a, "[d%d]: /u%d\n", i, i)
	}
	a.WriteString("[x]: /x\n(two\nlines)\n")
	for i := 62; i < 100; i++ {
		fmt.Fprintf(&a, "[d%d]: /u%d\n", i, i)
	}
	d, err := NewDoc([]byte(a.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.defs) != 101 || !strings.Contains(d.Source(0), "[d99]: /u99") {
		t.Errorf("%d definitions, Source(0) = %q", len(d.defs), d.Source(0))
	}
	for _, src := range []string{a.String(), strings.Repeat("[dN]: /u\n(\n", 100)} {
		sameAsGoldmark(t, 0, src)
	}
}
