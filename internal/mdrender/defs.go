package mdrender

import (
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	gtext "github.com/yuin/goldmark/text"
)

// defWindow is how many lines of a paragraph chunkedDefs gives goldmark's parser of link
// reference definitions at a time.
const defWindow = 64

// chunkedDefs takes the link reference definitions off the start of a paragraph as goldmark's
// LinkReferenceParagraphTransformer does, in a time growing with the number of lines (#150).
// goldmark's takes time growing with the square of the number of definitions that follow
// each other (after each one it copies the lines left, and it finds a line by reading them
// from the first), so it is given at most size lines at a time:
//   - when it takes every line it was given, the last definition may go on past them (a
//     title on the next line), so that definition is taken off again and read anew at the
//     start of the next window, unless it is the only one (then the window moves past it);
//   - when it stops at a line that is not the start of a definition, that line is read
//     again at the start of a window, unless it was already the first line of one: it might
//     have been a definition cut by the end of the window.
//
// The work is then at most about size times the number of lines. A definition longer than
// size lines that a window cuts can be read differently from goldmark (a label or a title
// of more than 64 lines): it is then shown as text or as another block, and nothing is
// lost. The title goldmark reads from lines it then leaves in the paragraph (a quote not
// closed on its line) can differ too, while the blocks and the lines of the definitions are
// the same; parseDoc does not read titles. Definitions taken off again stay in pc (the first one of a label wins there too); the
// block parser draws no inlines, and parseDoc reads the definitions from the nodes.
type chunkedDefs struct{ size int }

func (t chunkedDefs) Transform(node *ast.Paragraph, reader gtext.Reader, pc parser.Context) {
	inner := parser.LinkReferenceParagraphTransformer
	lines := node.Lines()
	if lines.Len() <= t.size {
		inner.Transform(node, reader, pc)
		return
	}
	parent := node.Parent()
	all := append([]gtext.Segment(nil), lines.Sliced(0, lines.Len())...)
	for i := 0; i < len(all); {
		end := min(i+t.size, len(all))
		segs := gtext.NewSegments()
		segs.AppendAll(all[i:end])
		window := ast.NewParagraph()
		window.SetLines(segs)
		window.SetBlankPreviousLines(i == 0 && node.HasBlankPreviousLines())
		parent.InsertBefore(parent, node, window)
		before := window.PreviousSibling()
		inner.Transform(window, reader, pc)

		taken := window.Parent() == nil
		last := node.PreviousSibling()
		if !taken {
			last = window.PreviousSibling()
		}
		n := 0
		for c := last; c != nil && c != before; c = c.PreviousSibling() {
			n++
		}
		if taken {
			if end == len(all) {
				parent.RemoveChild(parent, node)
				return
			}
			if n > 1 {
				parent.RemoveChild(parent, last)
				i = end - last.Lines().Len()
			} else {
				i = end
			}
			continue
		}
		left := window.Lines().Len()
		parent.RemoveChild(parent, window)
		if n > 0 && end < len(all) {
			i = end - left // read the line it stopped at again, from the start of a window
			continue
		}
		rest := gtext.NewSegments()
		rest.AppendAll(all[end-left:])
		node.SetLines(rest)
		return
	}
}
