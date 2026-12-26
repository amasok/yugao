package review

import "time"

// What yugao moved here by itself to be as on GitHub (openspec/changes/archive/2026-12-26-send-all
// design-follow.md 5 章): shown on the overview, and used for no check.

// AutoFollowKind is what was moved.
type AutoFollowKind string

const (
	// FollowBase: the change's base, from a branch's name to another's.
	FollowBase AutoFollowKind = "base"
	// FollowHead: the local branch, from a commit to another.
	FollowHead AutoFollowKind = "head"
)

// MaxAutoFollows is how many of a change are kept, the newest.
const MaxAutoFollows = 50

// AutoFollow is one of them.
type AutoFollow struct {
	ID       int64 // the order they were made in (0: not in the store yet)
	ChangeID ChangeID
	Kind     AutoFollowKind
	From, To string // the base's names, or the heads
	Commits  int    // how many commits the head moved by
	At       time.Time
}
