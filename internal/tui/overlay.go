package tui

// What can be over the screen on show, or typed in it, and what each kind stops (#339). A
// new kind is a row of overlays: the places that ask do not change. More than one can be
// there at once (a late question over a screen typed in): each stops its own.

// overlay is a kind of what can be over a screen.
type overlay int

const (
	overInput        overlay = iota // the textarea
	overQuestion                    // a y/N the user's key brought up
	overLateQuestion                // a y/N that came by itself (late_ask.go)
	overWebKeys                     // W's keys
	overKeyList                     // ?
	overPick                        // N's choice of a pull request
	overOthers                      // O's choice of another's pull request
	overLine                        // the line after : (the diff)
	overSearch                      // the word after / (the diff)
	overViewAsk                     // the cross-repo view's question over this screen
	overTyped                       // the screen on top takes the keys itself (grabView)
	overTypedUnder                  // a screen anywhere on the stack does
	overApproval                    // a confirmation screen anywhere on the stack

	overlayKinds
)

// stops is what an overlay stops, one bit for each question the places ask.
type stops uint

const (
	stopsScreen  stops = 1 << iota // the screen's keys, all of them: it is a dialog (key, atTop, atOverview)
	stopsLetters                   // a late question: a letter would answer it (lettersTaken)
	stopsLate                      // a late screen (covered)
	stopsOutside                   // a place given from outside (asking)
	stopsQuit                      // closing from outside: it would lose what is there (unsaved)
	stopsHelp                      // ? (helpReachable)
	stopsSeen                      // marking the thread under the cursor seen (seeCard)
	stopsRead                      // marking the conversation on show read (readConv)
	stopsPaste                     // a paste into what the screen has typed in (pasted)
	stopsInput                     // a paste into the textarea: what takes its keys (pasted)

	// stopsUnder is what is stopped of the screen under all that is over it, the textarea aside.
	stopsUnder = stopsScreen | stopsLate | stopsOutside | stopsHelp | stopsSeen | stopsRead | stopsPaste
)

// overlays tells of each kind when it is there and what it stops.
var overlays = [overlayKinds]struct {
	on    func(*Model) bool
	stops stops
}{
	overInput: {func(m *Model) bool { return m.input != nil },
		stopsUnder&^stopsRead | stopsLetters | stopsQuit}, // (the conversation is in sight over it)
	overQuestion: {func(m *Model) bool { return m.confirm != nil && !m.confirm.late },
		stopsUnder | stopsLetters | stopsQuit | stopsInput},
	overLateQuestion: {func(m *Model) bool { return m.confirm != nil && m.confirm.late },
		stopsUnder | stopsQuit | stopsInput},
	overWebKeys: {func(m *Model) bool { return m.wk != nil },
		stopsUnder | stopsLetters | stopsQuit | stopsInput},
	overKeyList: {func(m *Model) bool { return m.help },
		stopsUnder | stopsLetters}, // (closed from outside, nothing is lost)
	overPick: {func(m *Model) bool { return m.gh.pick != nil },
		stopsUnder | stopsLetters | stopsQuit},
	overOthers: {func(m *Model) bool { return m.others != nil },
		stopsUnder | stopsLetters | stopsQuit},
	overLine: {func(m *Model) bool { return m.mo.colon },
		stopsLetters | stopsLate | stopsOutside | stopsQuit | stopsHelp},
	overSearch: {func(m *Model) bool { return m.mo.slash },
		stopsLetters | stopsLate | stopsOutside | stopsQuit | stopsHelp},
	overViewAsk: {func(m *Model) bool { return m.outAsk }, // (the view takes the keys itself)
		stopsLetters | stopsLate | stopsSeen | stopsRead | stopsPaste | stopsInput},
	overTyped: {func(m *Model) bool { return len(m.stack) > 0 && takesKeys(m.top()) },
		stopsLetters | stopsLate | stopsHelp},
	overTypedUnder: {func(m *Model) bool {
		for _, v := range m.stack {
			if takesKeys(v) {
				return true
			}
		}
		return false
	}, stopsOutside | stopsQuit},
	overApproval: {func(m *Model) bool { return m.approvalOpen(false) },
		stopsOutside | stopsQuit},
}

// takesKeys reports whether v takes the keys itself now.
func takesKeys(v view) bool {
	g, ok := v.(grabView)
	return ok && g.grabbing()
}

// stopped reports whether something there now stops s.
func (m *Model) stopped(s stops) bool {
	for _, o := range overlays {
		if o.stops&s != 0 && o.on(m) {
			return true
		}
	}
	return false
}
