package mdrender

import "strings"

// The HTML comments left out of the drawing, and counted (#313, openspec/changes/overview-reading
// design.md 6). Only what GitHub's page hides too is left out: where its reading and this
// one could differ, the text is shown.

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
