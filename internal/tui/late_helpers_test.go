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

// enteredOf is what an enteredMsg msg holds.
func enteredOf(msg tea.Msg) (enteredRepo, bool) {
	m, ok := msg.(enteredMsg)
	return readOf(m), ok
}
