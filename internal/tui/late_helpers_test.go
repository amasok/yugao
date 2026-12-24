package tui

import (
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

func mergePrep(id string, pv readmodel.MergePreview, err error) mergePrepMsg {
	return mergePrepMsg{prepAsk: prepAsk{id: id}, Reply: late.Of(changeTicket(id), mergeRead{pv: pv, err: err})}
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
