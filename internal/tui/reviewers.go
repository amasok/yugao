package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The reviewers' section of the two confirmation screens (openspec/changes/archive/2026-12-05-request-reviewers
// design.md 9 章): the rows the screen read, picked or not with space, and + to type a name
// that is looked up on GitHub (reading only) and added as a row. Only the screen's choice:
// the store's proposals stay as they are.

// maxTypedName is the most bytes the + line takes: the longest "<org>/<slug>" and a '@'.
const maxTypedName = 1 + 39 + 1 + 100

// nameInput is the + line: a name typed on a confirmation screen.
type nameInput struct {
	text string
	err  string // why the name was not added (shown under the line)
	busy bool   // being looked up
}

// revLookupMsg is what looking a typed name up on GitHub gave, for the line it was typed on:
// a screen read again meanwhile keeps the line.
type revLookupMsg struct {
	id   string // the change whose screen the line is on
	send bool   // the screen to respond (else the one to publish)
	late.Reply[*nameInput, lookedUp]
}

type lookedUp struct {
	row readmodel.PublishReviewer
	err error
}

// nameChar reports whether s is one character a reviewer's name may hold.
func nameChar(s string) bool {
	if len(s) != 1 {
		return false
	}
	c := s[0]
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_' || c == '/' || c == '@'
}

// key handles a key on the + line: submit is the name typed when enter was pressed, closed
// that esc (or enter on nothing) closed the line.
func (in *nameInput) key(s string) (submit string, closed bool) {
	if in.busy {
		return "", false
	}
	switch s {
	case "esc":
		return "", true
	case "enter":
		t := strings.TrimSpace(in.text)
		if t == "" {
			return "", true
		}
		return t, false
	case "backspace", "ctrl+h":
		in.text, in.err = dropLast(in.text), ""
	default:
		if nameChar(s) && len(in.text) < maxTypedName {
			in.text += s
			in.err = ""
		}
	}
	return "", false
}

// lines are the + line and why the last name was not added.
func (in *nameInput) lines(l i18n.Lang, w int) []string {
	out := []string{cut(tRevNameLine.F(l, in.text)+caretBar(), w)}
	switch {
	case in.busy:
		out = append(out, stDim.Render(tRevAsking.In(l)))
	case in.err != "":
		out = append(out, wrap(stErr.Render(in.err), "   ", w)...)
	}
	return out
}

// lookupName looks the name typed on in up for change id's screen (send: the one to respond).
func (m *Model) lookupName(in *nameInput, id, name string, send bool) tea.Cmd {
	p := m.opt.Publish
	return func() tea.Msg {
		row, err := p.LookupReviewer(m.ctx, me, id, name)
		return revLookupMsg{id: id, send: send, Reply: late.Of(in, lookedUp{row: row, err: err})}
	}
}

// sourceMark is how a row shows where it comes from (design.md 2.2).
func sourceMark(l i18n.Lang, source string) string {
	switch source {
	case readmodel.SourceAgent:
		return tRevSrcAgent.F(l, gl().Agent)
	case readmodel.SourceSettings:
		return tRevSrcConfig.In(l)
	case readmodel.SourceEarlier:
		return tRevSrcBefore.In(l)
	}
	return ""
}

// reviewerLine is one reviewer's row of w cells, the cursor's (cur) reversed and the ones
// that cannot be picked dimmed.
func reviewerLine[S ~string](l i18n.Lang, name S, source string, team, selected, canPick bool, why string, cur bool, w int) string {
	line := reviewerText(l, name, source, team, selected, canPick, why)
	switch {
	case cur:
		return selLine(line, w, true)
	case !canPick:
		return stDim.Render(cut(line, w))
	}
	return cut(line, w)
}

// reviewerText is one reviewer's row: the box (none when it cannot be picked), the name,
// where it comes from, whether it is a team, and why it cannot be picked.
// name is a termsafe.Text (drawn as it is), or a string made of one and the app's own words.
func reviewerText[S ~string](l i18n.Lang, name S, source string, team, selected, canPick bool, why string) string {
	box := "    "
	if canPick {
		box = check(selected) + " "
	}
	kind := ""
	if team {
		kind = tRevTeam.In(l)
	}
	line := "  " + box + fit(shown(name), 22) + " " + fit(sourceMark(l, source), 14) + " " + fit(kind, 7)
	if why != "" {
		line += " " + termsafe.String(why)
	}
	return strings.TrimRight(line, " ")
}

// typedName checks a typed name before it is looked up: its form, and whether the screen
// has it already (picked then, when it may be).
func typedName(s string) (review.ReviewerName, error) {
	n, err := review.ParseReviewerName(s)
	if err != nil {
		return n, errors.New(termsafe.ErrorText(&review.ReviewerError{Name: review.ShowName(s), Err: err}).String())
	}
	return n, nil
}

// gotLookup adds the row looked up to its screen, also with another change opened meanwhile:
// dropped, the line would wait for it for good (#347).
func (m *Model) gotLookup(msg revLookupMsg) {
	var in *nameInput
	snd, ps := m.sendShown(msg.id), m.pubPart(msg.id)
	list := m.toSendView()
	if list != nil && (list.change != msg.id || // (its cursor stays while the name is typed)
		list.add == nil || !msg.send) {
		list = nil
	}
	switch {
	case list != nil:
		in = list.add
	case msg.send && snd != nil && snd.resp != nil:
		in = snd.add
	case !msg.send && ps != nil:
		in = ps.add
	}
	got, ok := msg.Take(late.At(in).If(in != nil))
	if !ok {
		return
	}
	added := func(r readmodel.PublishReviewer) {
		if msg.id == m.changeID { // (not said over another change's screen)
			m.setStatus(tRevAdded.F(m.lang, oneLine(r.Name)))
		}
	}
	in.busy = false
	if got.err != nil {
		in.err = termsafe.ErrorText(got.err).String()
		return
	}
	r := got.row
	if list != nil {
		if in.err = list.addedReviewer(m, r); in.err == "" {
			added(r)
		}
		return
	}
	if msg.send {
		ss := snd
		ss.add = nil
		for i := range ss.resp.Reviewers {
			x := &ss.resp.Reviewers[i]
			if x.Team == r.Team && strings.EqualFold(x.Login.String(), r.Name.String()) {
				if x.CanPick() {
					x.Selected = true
				}
				added(r)
				return
			}
		}
		ss.resp.Reviewers = append(ss.resp.Reviewers, readmodel.RespondReviewer{ID: r.ID, Login: r.Name, Team: r.Team,
			Source: r.Source, Selected: r.Selected && r.CanPick(), Why: r.Why})
		added(r)
		return
	}
	ps.add = nil
	for i := range ps.pv.Reviewers {
		x := &ps.pv.Reviewers[i]
		if x.Team == r.Team && strings.EqualFold(x.Name.String(), r.Name.String()) {
			if x.CanPick() {
				x.Selected = true
			}
			added(r)
			return
		}
	}
	r.Selected = r.Selected && r.CanPick()
	ps.pv.Reviewers = append(ps.pv.Reviewers, r)
	ps.revSel = len(ps.pv.Reviewers) - 1
	added(r)
}

// nameKey hands a key to the + line of change id's screen (send: the one to respond).
// local finds the typed name among the screen's rows: found, and why it cannot be picked
// ("" when it was picked).
func (m *Model) nameKey(in **nameInput, s, id string, send bool, local func(review.ReviewerName) (bool, string)) tea.Cmd {
	t, closed := (*in).key(s)
	if closed {
		*in = nil
		return nil
	}
	if t == "" {
		return nil
	}
	n, err := typedName(t)
	if err != nil {
		(*in).err = err.Error()
		return nil
	}
	if found, why := local(n); found {
		if why != "" {
			(*in).err = why
			return nil
		}
		*in = nil
		m.setStatus(tRevChosen.F(m.lang, n.Name))
		return nil
	}
	if m.opt.Publish == nil {
		return nil
	}
	(*in).busy, (*in).err = true, ""
	return m.lookupName(*in, id, n.Name, send)
}

// showLines is the scroll off moved so that n lines from line are on a screen of room
// lines.
func showLines(off, line, n, room int) int {
	if line+n > off+room {
		off = line + n - room
	}
	if line < off {
		off = line
	}
	return off
}

// pickedCount is how many rows are picked.
func pickedCount[R any](rows []R, picked func(R) bool) int {
	n := 0
	for _, r := range rows {
		if picked(r) {
			n++
		}
	}
	return n
}
