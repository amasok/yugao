package tui

import (
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// giveView gives c the answer v of a reading of the view asked for now.
func giveView[T any](c *CrossModel, v T) (tea.Model, tea.Cmd) {
	return c.Update(late.Of(c.ticket(), v))
}

// peekOf is a repository's store read (peekMsg).
type peekOf struct {
	name string
	repo readmodel.CrossRepo
}

func (p peekOf) at(at crossTicket) tea.Msg {
	return peekMsg{name: p.name, Reply: late.Of(at, repoPeek{repo: p.repo})}
}

// givePeek gives c the reading p of a repository asked for now.
func givePeek(c *CrossModel, p peekOf) (tea.Model, tea.Cmd) { return c.Update(p.at(c.ticket())) }

// giveInner gives c the message msg of the screen gone into now.
func giveInner(c *CrossModel, msg tea.Msg) (tea.Model, tea.Cmd) { return giveView(c, msg) }

// readOf is what r holds, wherever it was asked for: only a test may look.
func readOf[P comparable, T any](r late.Reply[P, T]) (v T) {
	r.TakeOr(late.Slot[P]{}, func(x T) { v = x })
	return v
}

// fetchedOf is the store of key read after its fetch, asked for now (at no place).
func fetchedOf(c *CrossModel, key string, repo readmodel.CrossRepo, f *fetchFollow) fetchPeekMsg {
	return fetchPeekMsg{key: key, Reply: late.Of(c.ticket(), fetchedRepo{repo: repo, follow: f})}
}

// wtOf is msg with what it read changed by edit, asked for now.
func wtOf(c *CrossModel, msg wtListMsg, edit func(*wtRead)) wtListMsg {
	read := readOf(msg.Reply)
	edit(&read)
	msg.Reply = late.Of(c.ticket(), read)
	return msg
}

// readFor is the answer v of a reading for key.
func readFor[T any](key string, v T) late.Reply[keyTicket, T] { return late.Of(keyTicket(key), v) }

// originErr is the code of thread id not read, fixErr the fix's diff for key.
func originErr(id, err string) originMsg { return readFor(id, originRead{err: errors.New(err)}) }
func fixErr(key, err string) fixDiffMsg  { return readFor(key, fixDiffRead{err: errors.New(err)}) }

// overviewOf is the overview of change id, read during at.
func overviewOf(id string, at readSpan, ov readmodel.Overview) overviewMsg {
	return late.Of(changeTicket(id), overviewRead{readSpan: at, ov: ov})
}

// versionsOf are the versions of thread th's proposals, read on change.
func versionsOf(change string, vs []readmodel.ProposalVersion, err error) versionsMsg {
	return versionsMsg{thread: "th", Reply: late.Of(changeTicket(change), versionsRead{vs: vs, err: err})}
}

// The readings of change id's confirmation screens, given at no place: they replace the
// screen there, or open where the user is.

func pubPrep(id string, pv readmodel.PublishPreview, err error) prepMsg {
	return prepMsg{prepAsk: prepAsk{id: id}, Reply: late.Of(changeTicket(id), prepRead[readmodel.PublishPreview]{pv, err})}
}

func respPrep(id string, pv readmodel.RespondPreview, err error) respPrepMsg {
	return respPrepMsg{prepAsk: prepAsk{id: id}, Reply: late.Of(changeTicket(id), prepRead[readmodel.RespondPreview]{pv, err})}
}

func reviewPrep(id string, pv readmodel.ReviewPreview, err error) reviewPrepMsg {
	return reviewPrepMsg{prepAsk: prepAsk{id: id}, Reply: late.Of(changeTicket(id), prepRead[readmodel.ReviewPreview]{pv, err})}
}

func mergePrep(id string, pv readmodel.MergePreview, err error) confirmReadMsg {
	return confirmPrep(readmodel.ScreenMerge, id, pv, err)
}

func confirmPrep(kind, id string, pv readmodel.Screen, err error) confirmReadMsg {
	if err != nil {
		pv = nil // (as confirmKind.prepare gives it)
	}
	return confirmReadMsg{prepAsk: prepAsk{id: id}, kind: kind, Reply: late.Of(changeTicket(id), confirmRead{screen: pv, err: err})}
}

func editPrep(id string, pv readmodel.EditPreview, err error) editPrepMsg {
	return editPrepMsg{prepAsk: prepAsk{id: id}, Reply: late.Of(changeTicket(id), prepRead[readmodel.EditPreview]{pv, err})}
}

func ffPrep(id string, pv readmodel.FFPreview, err error) ffPrepMsg {
	return ffPrepMsg{prepAsk: prepAsk{id: id}, Reply: late.Of(changeTicket(id), prepRead[readmodel.FFPreview]{pv, err})}
}

// enteredOf is what an enteredMsg msg holds.
func enteredOf(msg tea.Msg) (enteredRepo, bool) {
	m, ok := msg.(enteredMsg)
	return readOf(m), ok
}
