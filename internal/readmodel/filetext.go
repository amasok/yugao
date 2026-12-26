package readmodel

import "github.com/amasok/yugao/internal/termsafe"

// FileText is the whole of one file of a diff, on the diff's base and on its head
// (app.Query.FileText): what the TUI tells the colours of the diff's lines from. No entry
// point shows it.
type FileText struct {
	BaseOID, HeadOID string
	Base, Head       SideText
}

// SideText is a file on one side: Lines[n-1] is its line n, through termsafe as the diff's
// lines (after a last line break, an empty one more). Not Read: there is none to give.
type SideText struct {
	Read  bool
	Lines []termsafe.Text
}
