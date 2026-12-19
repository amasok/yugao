package mdrender

import (
	"sort"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	gtext "github.com/yuin/goldmark/text"
)

// defWindow is how many lines of a paragraph chunkedDefs first gives goldmark's parser of
// link reference definitions at a time, and defMaxWindow how many at most.
const (
	defWindow    = 64
	defMaxWindow = 1024
)

// chunkedDefs takes the link reference definitions off the start of a paragraph as goldmark's
// LinkReferenceParagraphTransformer does, in a time growing with the number of lines (#150).
// goldmark's takes time growing with the square of the number of definitions that follow
// each other (after each one it copies the lines left, and it finds a line by reading them
// from the first), so it is given a window of the lines at a time:
//   - a window that does not reach the end of the paragraph keeps the definitions it took
//     but the last, which may go on past the window (a title on the next lines); the next
//     window starts at the first line of that last one;
//   - a window with fewer than two definitions that does not reach the end of the
//     paragraph is read again twice as large, as its one definition or the line it stopped
//     at may go on past it, up to max lines: a window of max lines keeps what it took and
//     is the last, the rest of the paragraph staying text.
//
// Each kept definition ends before the next definition starts, inside the window, and
// goldmark reads a paragraph from the first line to the last, so it reads the same
// definitions. The lines no kept definition took (lines goldmark skipped, the lines after
// the last definition) stay the paragraph's, also in a paragraph of one window: goldmark
// itself gives the paragraph wrong lines once it skipped one (it counts the lines it took
// off as if they were all those before), lines that are a definition's too.
//
// A window grows doubling up to max lines and restarts at size, so the work grows with the
// number of lines. goldmark's time also grows with the square of the lines of one
// definition (a title of many lines), which max bounds: a definition longer than max lines
// (1024; a label has at most 999 characters) is text, and so is the rest of its paragraph.
// One more difference is left: a title that a window cuts and whose lines hold a line
// reading as a definition is read as goldmark reads it on the window (a definition without
// that title, then that line), not on the paragraph. The lines are shown either way.
// Definitions read again stay in pc (the first one of a label wins there too); the block
// parser draws no inlines, and parseDoc reads the definitions from the nodes.
type chunkedDefs struct{ size, max int }

func (t chunkedDefs) Transform(node *ast.Paragraph, reader gtext.Reader, pc parser.Context) {
	inner := parser.LinkReferenceParagraphTransformer
	lines := node.Lines()
	parent := node.Parent()
	all := append([]gtext.Segment(nil), lines.Sliced(0, lines.Len())...)
	// lineOf is the index in all of the line holding offset off.
	lineOf := func(off int) int {
		return sort.Search(len(all), func(k int) bool { return all[k].Start > off }) - 1
	}
	taken := make([]bool, len(all))
	keep := func(ref ast.Node) {
		for k := 0; k < ref.Lines().Len(); k++ {
			if j := lineOf(ref.Lines().At(k).Start); j >= 0 {
				taken[j] = true
			}
		}
	}
	size := t.size
	for i := 0; i < len(all); {
		end := min(i+size, len(all))
		segs := gtext.NewSegments()
		segs.AppendAll(all[i:end])
		window := ast.NewParagraph()
		window.SetLines(segs)
		window.SetBlankPreviousLines(i == 0 && node.HasBlankPreviousLines())
		parent.InsertBefore(parent, node, window)
		before := window.PreviousSibling()
		inner.Transform(window, reader, pc)
		if window.Parent() != nil {
			parent.RemoveChild(parent, window)
		}
		var refs []ast.Node
		for c := node.PreviousSibling(); c != nil && c != before; c = c.PreviousSibling() {
			refs = append(refs, c)
		}
		// refs is last first.
		if end == len(all) || (len(refs) < 2 && end-i >= t.max) {
			for _, r := range refs {
				keep(r)
			}
			break
		}
		if len(refs) < 2 {
			for _, r := range refs {
				parent.RemoveChild(parent, r)
			}
			size = min(2*size, t.max)
			continue
		}
		last := refs[0]
		parent.RemoveChild(parent, last)
		for _, r := range refs[1:] {
			keep(r)
		}
		i = lineOf(last.Lines().At(0).Start)
		size = t.size
	}
	rest := gtext.NewSegments()
	for k, s := range all {
		if !taken[k] {
			rest.Append(s)
		}
	}
	if rest.Len() == 0 {
		parent.RemoveChild(parent, node)
		return
	}
	node.SetLines(rest)
}
