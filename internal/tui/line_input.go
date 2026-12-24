package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/termsafe"
)

// lineInput is how an entry of one line takes what is typed or pasted (#339). The text is
// the screen's; the keys that mean something else there (space, enter, esc) are its too.
type lineInput struct {
	max   int                 // how many characters it takes
	clean func(string) string // what is made of what came: termsafe at least
	cut   bool                // what passes max is cut; else what comes on less than max is taken whole
}

// The entries. The differences between them are as they came to be, not all of them meant
// (termsafe.Visible finds nothing left to show after termsafe.String: with or without it,
// the text is the same).
var (
	filterInput     = lineInput{max: 100, clean: cleanVisible}    // of the cross-repo view's lists
	listFilterInput = lineInput{max: 100, clean: termsafe.String} // of a repository's list
	placeEntry      = lineInput{max: maxPlaceRunes, clean: cleanVisible}
	absPlaceEntry   = lineInput{max: maxAbsPlaceRunes, clean: cleanVisible}
	ownerEntry      = lineInput{max: maxOwnerInput, clean: cleanVisible}
	dashWordsInput  = lineInput{max: maxDashInput, clean: cleanOneLine, cut: true}
	dashPickInput   = lineInput{max: 40, clean: cleanOneLine}
	searchInput     = lineInput{max: searchMax, clean: cleanFirstLine, cut: true}
)

func cleanVisible(s string) string { return termsafe.Visible(termsafe.String(s)) }

func cleanOneLine(s string) string { return oneLine(cleanVisible(s)) }

// cleanFirstLine keeps the first line that is not empty (many terminals paste a line break
// as \r, which termsafe drops).
func cleanFirstLine(s string) string {
	s = strings.ReplaceAll(s, "\r", "\n")
	s, _, _ = strings.Cut(strings.Trim(termsafe.String(s), "\n"), "\n")
	return s
}

// key edits text by a key: backspace, or what it types.
func (in lineInput) key(text *string, k tea.KeyPressMsg) {
	if k.String() == "backspace" {
		*text = dropLast(*text)
	} else if k.Text != "" {
		in.add(text, k.Text)
	}
}

// add puts s, typed or pasted, at the end of text.
func (in lineInput) add(text *string, s string) {
	if len([]rune(*text)) >= in.max {
		return
	}
	*text += in.clean(s)
	if rs := []rune(*text); in.cut && len(rs) > in.max {
		*text = string(rs[:in.max])
	}
}

// dropLast is s without its last character.
func dropLast(s string) string {
	rs := []rune(s)
	return string(rs[:max(len(rs)-1, 0)])
}
