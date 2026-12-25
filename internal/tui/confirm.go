package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
)

// What the confirmation screens have in common (openspec/changes/archive/2026-12-25-approval-flow
// design-tui.md 2.1): the change and the kind each is of, what it gives back to a group's
// screen, and the state that holds its y. What differs by kind only is confirm_kinds.go's.

// confirmScreen is a confirmation screen of one approval. The fast-forward's (ffView) is
// none: its approval has no kind and passes no outbox; it is a busyView only.
type confirmScreen interface {
	busyView
	// screenOf is the change and the kind of the screen (readmodel.Screen*; "" of a screen
	// with nothing on it).
	screenOf() (change, kind string)
	// chosen is what the approval of a group takes when the item was opened from the
	// group's screen (ok false: nothing, the item stays as it was).
	chosen() (c choice, ok bool)
	base() *confirmBase
}

// confirmBase is the state every confirmation screen has (embedded in it).
type confirmBase struct {
	busy bool // approving
	off  int  // the scroll
	// name tells apart the screens of a kind one change has many of (an artifact's: its
	// proposal's); "" of the other kinds.
	name string
	// The screen is read again: y waits for the last of it (#43).
	reads  int  // the reads again on their way (after e and c)
	stale  bool // the title and body's screen was opened from it (c): read again once back
	unread bool // reading it again failed: a group keeps its choices only (chosen)
}

func (b *confirmBase) base() *confirmBase { return b }
func (b *confirmBase) approving() bool    { return b.busy }

// rereading reports whether what the screen shows is about to be replaced: it is read again,
// or will be as the title and body's screen was opened from it, or could not be (unread).
// sendAllView's y waits for its loading besides (refuses): that is set without reads too.
func (b *confirmBase) rereading() bool { return b.stale || b.reads > 0 || b.unread }

// rereader is a confirmation screen the title and body's screen opens from (c, which makes
// it stale): reread reads it again, saying note as an error once it is there (nil: nothing
// is read).
type rereader interface {
	confirmScreen
	reread(m *Model, note string) tea.Cmd
}

// choice is what a confirmation screen gives back to the group's: its values with the
// user's choices, or, without them (screen nil), that the item's screen is made again with
// the choices again keeps. The zero choice makes it again as it is.
type choice struct {
	screen readmodel.Screen
	again  pickAgain
}

func (v *pubView) screenOf() (string, string) { return v.pv.ChangeID, readmodel.ScreenPublish }
func (v *pubView) chosen() (choice, bool) {
	if v.rereading() {
		return choice{again: pickAgain{keep: v.choices()}}, true // (not what is there now)
	}
	return choice{screen: v.chosenPreview()}, true
}

// chosenPreview is the screen's values with the user's choices.
func (v *pubView) chosenPreview() readmodel.PublishPreview {
	pv := v.pv
	pv.Draft, pv.TaskOff = v.draft, v.taskOff
	pv.Stack = v.chosenStack()
	return pv
}

func (v *editView) screenOf() (string, string) { return v.pv.ChangeID, readmodel.ScreenEdit }
func (v *editView) chosen() (choice, bool) {
	switch {
	case v.rereading():
		return choice{}, true
	case v.blocked != nil:
		return choice{}, false
	}
	return choice{screen: v.pv}, true
}

func (v *linkView) screenOf() (string, string) { return v.pv.ChangeID, readmodel.ScreenLink }
func (v *linkView) chosen() (choice, bool) {
	if len(v.reasons) > 0 {
		return choice{}, false
	}
	return choice{screen: v.pv}, true
}

// (align_base waits in no group: nothing is taken of it.)
func (v *alignView) screenOf() (string, string) { return v.pv.ChangeID, readmodel.ScreenAlignBase }
func (v *alignView) chosen() (choice, bool)     { return choice{}, false }

func (v *mergeView) screenOf() (string, string) { return v.pv.ChangeID, readmodel.ScreenMerge }
func (v *mergeView) chosen() (choice, bool) {
	if v.blocked != nil {
		return choice{}, false
	}
	return choice{screen: v.pv}, true
}

func (v *sendAllView) screenOf() (string, string) {
	switch {
	case v.rev != nil:
		return v.rev.ChangeID, readmodel.ScreenReview
	case v.resp != nil:
		return v.resp.ChangeID, readmodel.ScreenRespond
	}
	return "", ""
}
func (v *sendAllView) chosen() (choice, bool) {
	switch {
	case v.rev != nil:
		return choice{screen: cloneReview(*v.rev)}, true
	case v.resp != nil:
		return choice{screen: cloneRespond(*v.resp)}, true
	}
	return choice{}, false
}

// cloneReview is pv with its own items (the screen's space changes its own).
func cloneReview(pv readmodel.ReviewPreview) readmodel.ReviewPreview {
	if pv.Body != nil {
		b := *pv.Body
		pv.Body = &b
	}
	pv.Lines = slices.Clone(pv.Lines)
	pv.Replies = slices.Clone(pv.Replies)
	pv.Resolves = slices.Clone(pv.Resolves)
	return pv
}

// cloneRespond is pv with its own items.
func cloneRespond(pv readmodel.RespondPreview) readmodel.RespondPreview {
	pv.Replies = slices.Clone(pv.Replies)
	pv.Resolves = slices.Clone(pv.Resolves)
	pv.Reviewers = slices.Clone(pv.Reviewers)
	return pv
}

var (
	_ rereader      = (*pubView)(nil)
	_ rereader      = (*editView)(nil)
	_ confirmScreen = (*linkView)(nil)
	_ confirmScreen = (*alignView)(nil)
	_ confirmScreen = (*mergeView)(nil)
	_ confirmScreen = (*sendAllView)(nil)
	_ busyView      = (*ffView)(nil)
)
