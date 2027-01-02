package tui

import (
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// a on the response screen accepts a proposal only once it was shown whole, as on the other
// screens (threadtalk.go's readFirst): what the user did not see never goes in what is sent
// to GitHub, nor to the agent as accepted (#260).

var (
	// The proposal is longer than the screen: which end of it a showed.
	tRespReadEnd = i18n.New("長い案の終わりです。全部読んでから、もう一度 a で受け入れます",
		"the end of a long proposal: read it all, then a again to accept")
	tRespReadHead = i18n.New("長い案の初めです。全部読んでから、もう一度 a で受け入れます",
		"the start of a long proposal: read it all, then a again to accept")
)

// lineSpan is lines from..end-1 of a side, and the lines themselves as they were made.
type lineSpan struct {
	from, end int
	rows      []string
}

// placeProp notes where the proposal of kind is on its side: its lines rows end before end.
func (rv *responseView) placeProp(kind string, end int, rows []string) {
	if rv.propAt == nil {
		rv.propAt = map[string]lineSpan{}
	}
	rv.propAt[kind] = lineSpan{from: end - len(rows), end: end, rows: rows}
}

// readFirst is a on proposal p of th: with a part of it off the screen and not shown by an
// a before, it is only shown (its end first when the screen cannot hold it all, its
// beginning when the end is what was on the screen), and true is returned.
func (rv *responseView) readFirst(m *Model, th readmodel.Thread, p readmodel.DraftItem) bool {
	key := propKey(p)
	if p.Proposal != "waiting" || rv.read[key] {
		return false
	}
	kind, sec := kindReply, secReply
	off := &rv.off
	if isPlan(p) {
		kind, sec = kindPlan, secPlan
		if max(m.width, 20) >= respWide && !conversation(th) {
			off = &rv.roff
		}
	}
	// at lays the screen out as it is drawn, and gives the proposal's lines and the room.
	at := func() (lineSpan, int) {
		room := m.frameRoom(rv.footer(m, &th))
		rv.lines(m, max(m.width, 20), room)
		return rv.propAt[kind], room
	}
	s, room := at()
	if s.from >= *off && s.end <= *off+room && m.inSight(s.rows) {
		return false
	}
	endSeen := s.end > *off && s.end <= *off+room
	// The keys that scroll go to its side.
	rv.sec = sec
	s, room = at()
	status := tPropOpened
	switch {
	case s.end-s.from <= room:
		*off = scrollSpan(*off, s.from, s.end, room, 1<<30)
	case endSeen:
		*off, status = s.from, tRespReadHead
	default:
		*off, status = s.end-room, tRespReadEnd
	}
	if rv.read == nil {
		rv.read = map[string]bool{}
	}
	rv.read[key] = true
	m.setStatus(status.In(m.lang))
	return true
}
