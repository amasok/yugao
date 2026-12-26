package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// Places checked for a text changed since, or for another repository's entry, are not written.
func TestPlacesCheckedForAnotherEntryAreDropped(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		now  placeInput
		want bool // written
	}{
		{"the same", placeInput{key: "api", text: "wt"}, true},
		{"another text", placeInput{key: "api", text: "wt2"}, false},
		{"another repository", placeInput{key: "web", text: "wt"}, false},
		{"closed", placeInput{}, false},
	} {
		c := backModel(t)
		c.place = &placeInput{key: "api", text: "wt"}
		msg := late.Of(c.placeTicket(c.place), placeChecked{places: []string{"wt"}})
		c.place = &tc.now
		if tc.now.key == "" {
			c.place = nil
		}
		if _, cmd := c.Update(msg); (cmd != nil) != tc.want {
			t.Errorf("%s: a write %v, want %v", tc.name, cmd != nil, tc.want)
		}
	}
}

// When the view takes what was read behind it (late_msgs_test.go): asked for now, before it
// went into a repository or came back, and now while a repository's screen is on show.
func TestViewTakesOnlyItsReplies(t *testing.T) {
	t.Parallel()
	const word = "late word"
	err := errors.New(word)
	said := func(c *CrossModel) bool { return strings.Contains(c.status, word) }
	closed := 0
	for _, tc := range []struct {
		name string
		set  func(c *CrossModel) // before the message
		msg  func(at crossTicket) tea.Msg
		took func(c *CrossModel) bool
		// inside: taken with a repository's screen on show too.
		inside bool
		// after is what holds taken or not.
		after func(c *CrossModel) bool
	}{
		{name: "regMsg", set: func(c *CrossModel) { c.regBusy = 1 },
			msg:   func(at crossTicket) tea.Msg { return late.Of(at, regRead{err: err}) },
			took:  func(c *CrossModel) bool { return strings.Contains(c.reg.err, word) },
			after: func(c *CrossModel) bool { return c.regBusy == 0 }},
		{name: "peekMsg", set: func(c *CrossModel) { c.peeking["api"] = true },
			msg:   peekOf{name: "api", repo: readmodel.CrossRepo{Status: readmodel.CrossMissing}}.at,
			took:  func(c *CrossModel) bool { return c.repos["api"].Status == readmodel.CrossMissing },
			after: func(c *CrossModel) bool { return !c.peeking["api"] }},
		{name: "othersMsg", set: func(c *CrossModel) { c.othBusy = true },
			msg:   func(at crossTicket) tea.Msg { return late.Of(at, othersRead{err: err}) },
			took:  func(c *CrossModel) bool { return strings.Contains(c.othErr, word) },
			after: func(c *CrossModel) bool { return !c.othBusy }},
		{name: "crossSyncMsg", set: func(c *CrossModel) { c.syncBusy = true },
			msg:   func(at crossTicket) tea.Msg { return late.Of(at, ownSynced{err: err}) },
			took:  said,
			after: func(c *CrossModel) bool { return !c.syncBusy }},
		{name: "crossLinkMsg", set: func(c *CrossModel) { c.linkBusy = true },
			msg:   func(at crossTicket) tea.Msg { return late.Of(at, crossLinked{repo: "api", linked: 1}) },
			took:  func(c *CrossModel) bool { return c.status == tAutoLinkedN.N(c.lang, 1, 1) },
			after: func(c *CrossModel) bool { return !c.linkBusy }},
		{name: "plannedMsg", set: func(c *CrossModel) { c.planBusy, c.planned = true, &readmodel.StatusPlanned{} },
			msg: func(at crossTicket) tea.Msg { return late.Of(at, plannedRead{}) },
			// No folder has a place here: taken, what was shown is taken away.
			took:  func(c *CrossModel) bool { return c.planned == nil },
			after: func(c *CrossModel) bool { return !c.planBusy }},
		{name: "migPeekMsg", set: func(c *CrossModel) { c.peeking["api"] = true },
			msg: func(at crossTicket) tea.Msg {
				return migPeekMsg{name: "api", Reply: late.Of(at, readmodel.CrossRepo{Status: readmodel.CrossMissing, Reason: termsafe.TextOf(word)})}
			},
			took:  said,
			after: func(c *CrossModel) bool { return !c.peeking["api"] }},
		{name: "crossWriteMsg", set: func(c *CrossModel) { c.ghReg = &ghRegState{} },
			msg: func(at crossTicket) tea.Msg {
				return crossWriteMsg{closePick: true, Reply: late.Of(at, crossWritten{status: word})}
			},
			took:  said,
			after: func(c *CrossModel) bool { return c.ghReg == nil }},
		{name: "enteredMsg", set: func(c *CrossModel) { c.way.line, closed = "api", 0 },
			msg: func(at crossTicket) tea.Msg {
				return late.Of(at, enteredRepo{req: enterReq{name: "web"}, close: func() error { closed++; return nil }})
			},
			// Not taken, its store is closed at once.
			took:  func(*CrossModel) bool { return closed == 0 },
			after: func(c *CrossModel) bool { return c.way.line == "" }},
		{name: "regWrittenMsg", inside: true,
			msg:  func(at crossTicket) tea.Msg { return regWrittenMsg{Reply: late.Of(at, regWritten{status: word})} },
			took: said},
		{name: "pickMsg", inside: true, set: func(c *CrossModel) { c.pick = &regPickState{loading: true} },
			msg:  func(at crossTicket) tea.Msg { return late.Of(at, pickRead{cs: app.Candidates{}, err: err}) },
			took: func(c *CrossModel) bool { return !c.pick.loading }},
		{name: "ghOwnerMsg", inside: true, set: func(c *CrossModel) { c.ghReg = &ghRegState{} },
			msg:  func(at crossTicket) tea.Msg { return late.Of(at, ghOwner("acme")) },
			took: func(c *CrossModel) bool { return c.ghReg.input == "acme" }},
		{name: "regPlanMsg", inside: true, set: func(c *CrossModel) { c.ghReg = &ghRegState{busy: true} },
			msg:  func(at crossTicket) tea.Msg { return late.Of(at, regPlanned{plan: &getPlan{}}) },
			took: func(c *CrossModel) bool { return !c.ghReg.busy }},
		{name: "regLookMsg", inside: true, set: func(c *CrossModel) { c.ghReg = &ghRegState{busy: true} },
			msg:  func(at crossTicket) tea.Msg { return late.Of(at, regLooks{err: err}) },
			took: func(c *CrossModel) bool { return !c.ghReg.busy }},
		{name: "placeCheckedMsg", inside: true, set: func(c *CrossModel) { c.place = &placeInput{key: "api", text: "wt"} },
			msg: func(at crossTicket) tea.Msg {
				return late.Of(placeTicket{view: at, key: "api", text: "wt"}, placeChecked{err: err})
			},
			took: said},
	} {
		for _, when := range []struct {
			name   string
			inside bool
			age    crossTicket
			want   bool
		}{
			{"now", false, 0, true},
			{"before", false, 1, false},
			{"inside", true, 0, tc.inside},
		} {
			c := backModel(t)
			if when.inside {
				goIn(t, c, "", enterReq{})
			}
			if tc.set != nil {
				tc.set(c)
			}
			c.updateMsg(tc.msg(c.ticket() - when.age))
			if got := tc.took(c); got != when.want {
				t.Errorf("%s, %s: taken %v, want %v", tc.name, when.name, got, when.want)
			}
			if tc.after != nil && !tc.after(c) {
				t.Errorf("%s, %s: still going on", tc.name, when.name)
			}
		}
	}
}
