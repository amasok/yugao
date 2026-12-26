package tui

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/termsafe"
)

// lineInput is how an entry of one line takes what is typed or pasted (#339, #341): its
// first line, cut where the entry is full. The text is the screen's; the keys that mean
// something else there (space, enter, esc) are its too.
type lineInput struct {
	max   int                 // how many characters it takes
	clean func(string) string // what is made of that line, already through termsafe
}

// The entries.
var (
	filterInput    = lineInput{max: 100, clean: oneLine[string]} // of the lists
	placeEntry     = lineInput{max: maxPlaceRunes, clean: oneLine[string]}
	absPlaceEntry  = lineInput{max: maxAbsPlaceRunes, clean: oneLine[string]}
	ownerEntry     = lineInput{max: maxOwnerInput, clean: oneLine[string]}
	dashWordsInput = lineInput{max: maxDashInput, clean: oneLine[string]}
	dashPickInput  = lineInput{max: 40, clean: oneLine[string]}
	// artNameEntry is the name of an artifact proposed (200 bytes at most, checked on enter).
	artNameEntry = lineInput{max: 200, clean: oneLine[string]}
	// searchInput keeps a tab: a line of the diff may have one.
	searchInput = lineInput{max: searchMax, clean: func(s string) string { return s }}
)

// lineIn is the first line of s that is not empty, through termsafe (many terminals paste a
// line break as \r, which termsafe drops).
func lineIn(s string) string {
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

// add puts s, typed or pasted, at the end of text, as much of it as there is room for: no
// character as it is seen (a letter with its marks, an emoji of several) is cut in two, and
// what was there stays.
func (in lineInput) add(text *string, s string) {
	all := *text + in.clean(lineIn(s))
	end, n := 0, 0
	for end < len(all) {
		c, _ := ansi.FirstGraphemeCluster(all[end:], ansi.GraphemeWidth)
		if n += utf8.RuneCountInString(c); n > in.max || c == "" {
			break
		}
		end += len(c)
	}
	*text = all[:max(end, len(*text))]
}

// dropLast is s without its last character.
func dropLast(s string) string {
	rs := []rune(s)
	return string(rs[:max(len(rs)-1, 0)])
}

// pasted puts what was pasted in what is typed in on the screen: the textarea, else the entry
// of the screen on top. Nothing takes it under what is over the screen (overlay.go), and it is
// never a key.
func (m *Model) pasted(msg tea.PasteMsg) tea.Cmd {
	if m.input != nil && !m.input.preview && !m.stopped(stopsInput) {
		msg.Content = termsafe.String(msg.Content)
		return m.input.update(msg)
	}
	if m.stopped(stopsPaste) {
		return nil
	}
	if m.mo.slash && onTop[*diffView](m) {
		m.slashText(msg.Content)
		return nil
	}
	switch v := m.top().(type) {
	case *listView:
		if v.filtering {
			filterInput.add(&v.filter, msg.Content)
			v.refiltered(m)
		}
	case *askView:
		if v.field == askNote {
			msg.Content = termsafe.String(msg.Content)
			var cmd tea.Cmd
			v.ta, cmd = v.ta.Update(msg)
			return cmd
		}
	case *artifactsView:
		if v.naming {
			artNameEntry.add(&v.name, msg.Content)
		}
	case *refsView:
		// Only the spaces and line breaks around it are dropped: a character the field
		// cannot take refuses all of it (refs.go).
		v.paste(m.lang, msg.Content)
	}
	return nil
}

// pasted is Model.pasted of the view itself: the entry typed in, in the order key gives the
// keys (cross_keys.go), takes it and its list follows as it does a letter.
func (c *CrossModel) pasted(msg tea.PasteMsg) tea.Cmd {
	s := msg.Content
	switch g, p, d := c.ghReg, c.pick, c.dash; {
	case c.way.line != "", c.given.ask != nil, c.question() != nil, c.wk != nil, c.help:
		// (they take the keys)
	case c.place != nil:
		c.place.entry().add(&c.place.text, s)
	case g != nil && !g.away:
		switch {
		case g.busy:
		case !g.list:
			ownerEntry.add(&g.input, s)
		case g.filtering:
			filterInput.add(&g.filter, s)
			g.cursor = 0
		}
	case p != nil:
		if p.filtering && !p.saving {
			filterInput.add(&p.filter, s)
			p.cursor = 0
		}
	case c.filtering:
		filterInput.add(&c.filter, s)
		c.refilter()
	case c.peekTyping():
		return c.peekForward(msg)
	case c.page != pageDash || d == nil:
	case d.pick != nil:
		if col := d.pick.col; d.pick.searching {
			dashPickInput.add(&d.pick.search[col], s)
			d.pick.cur[col] = 0
		}
	case d.typing:
		dashWordsInput.add(&d.input, s)
		d.bad = nil
	}
	return nil
}
