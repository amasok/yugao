// Package late keeps what was read behind a screen away from a screen it was not read for
// (Issue #344). A reading carries a ticket P, the place it was asked for at (a number that
// changes when the place is left, a change, a file...), and its answer can be read only by
// showing the place on show now: the answer of another is not handed out.
//
// It is a package of its own so that the compiler keeps this: the answer's field cannot be
// named outside of it.
package late

// Reply is the answer v of a reading asked for with the ticket from.
type Reply[P comparable, T any] struct {
	from P
	v    T
}

// Of is the answer v of a reading asked for at from: the place when it was asked for, not
// when it ended.
func Of[P comparable, T any](from P, v T) Reply[P, T] { return Reply[P, T]{from: from, v: v} }

// Slot is the place on show now, which takes the replies asked for at it. The zero Slot is
// shut: it takes none.
type Slot[P comparable] struct {
	at   P
	open bool
}

// At is the open slot of the place at.
func At[P comparable](at P) Slot[P] { return Slot[P]{at: at, open: true} }

// If is s, shut unless ok: what else must hold for a reply to be taken.
func (s Slot[P]) If(ok bool) Slot[P] {
	s.open = s.open && ok
	return s
}

// Take is the answer when it was asked for at s, else the zero T and false.
func (r Reply[P, T]) Take(s Slot[P]) (T, bool) { return r.TakeOr(s, nil) }

// TakeOr is Take that gives an answer not taken to drop, for what it holds to be let go (a
// store to close, a folder to remove). Nothing of it is to be shown.
func (r Reply[P, T]) TakeOr(s Slot[P], drop func(T)) (T, bool) {
	if s.open && r.from == s.at {
		return r.v, true
	}
	if drop != nil {
		drop(r.v)
	}
	var none T
	return none, false
}
