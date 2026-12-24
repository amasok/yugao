package mdrender

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark/ast"
	gtext "github.com/yuin/goldmark/text"
)

// The HTML comments left out of the drawing, and counted (#313, openspec/changes/archive/2026-12-24-overview-reading
// design.md 6). Only what GitHub's page hides too is left out: where its reading and this
// one could differ, the text is shown. One exception: termsafe takes the glyphs that cannot be
// seen out of a body before it is parsed, so a comment whose marks have one inside, which
// GitHub shows as text, may be counted as a comment here. It is told as any other is.

const (
	commentOpen  = "<!--"
	commentClose = "-->"
)

// closedComments is how many comments s, a block of HTML, is made of; 0 when anything but
// closed comments and blanks is in it. A comment ends at the first "-->". One a browser ends
// sooner ("<!-->", "<!--->", or a "--!>" in it) is not counted as closed, as the page shows
// what comes after that end.
func closedComments(s string) int {
	n := 0
	for {
		s = strings.TrimLeft(s, " \t\r\n\f")
		if s == "" {
			return n
		}
		body, ok := strings.CutPrefix(s, commentOpen)
		if !ok || strings.HasPrefix(body, ">") || strings.HasPrefix(body, "->") {
			return 0
		}
		end := strings.Index(body, commentClose)
		if end < 0 || strings.Contains(body[:end], "--!>") {
			return 0
		}
		s = body[end+len(commentClose):]
		n++
	}
}

// inlineComment reports whether s, HTML inside a line of text, is one closed comment. GitHub
// shows one whose text ends in "-" there ("<!-- a --->"), and hides it in a block.
func inlineComment(s string) bool {
	return closedComments(s) == 1 && !strings.HasSuffix(s, "-"+commentClose)
}

// dropsComment reports whether src has a "<!--" or a "-->" in none of what is drawn of doc,
// its tree as parsed: in a link's title, after the language of a block of code, in a cell past
// a table's columns (a "|" in a comment ends its cell: only its end may be there), in a
// reference's definition. It would be neither shown nor counted, on the screens that show all
// of a text too. What is drawn is listed, not what is dropped: a place not thought of makes
// the body raw, and does not hide it.
func dropsComment(doc ast.Node, src []byte) bool {
	left := map[int]bool{} // where each begins
	each := func(start, stop int, f func(at int)) {
		for _, mark := range []string{commentOpen, commentClose} {
			end := min(stop+len(mark)-1, len(src)) // (one that begins in the segment)
			for from := start; from < end; {
				i := bytes.Index(src[from:end], []byte(mark))
				if i < 0 {
					break
				}
				f(from + i)
				from += i + 1
			}
		}
	}
	each(0, len(src), func(at int) { left[at] = true })
	if len(left) == 0 {
		return false
	}
	drawn := func(seg gtext.Segment) {
		each(seg.Start, seg.Stop, func(at int) { delete(left, at) })
	}
	all := func(segs *gtext.Segments) {
		for i := range segs.Len() {
			drawn(segs.At(i))
		}
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := n.(type) {
		case *ast.Text:
			drawn(v.Segment)
		case *ast.RawHTML:
			all(v.Segments)
		case *ast.CodeBlock:
			all(v.Lines())
		case *ast.FencedCodeBlock:
			all(v.Lines())
		case *ast.HTMLBlock:
			all(v.Lines())
			if v.HasClosure() {
				drawn(v.ClosureLine)
			}
		}
		return ast.WalkContinue, nil
	})
	return len(left) > 0
}
