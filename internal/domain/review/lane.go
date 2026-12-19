package review

import "github.com/amasok/yugao/internal/i18n"

// Lane is the mark an approval waiting for the user carries (#221,
// openspec/changes/archive/2026-12-19-approval-lane design.md 3・6 章): only to narrow and show the waiting
// approvals, never in what is approved, its fingerprint or its signature. It is what an
// agent names itself, never checked. "" is no lane.
type Lane string

// MaxLaneLen is the longest lane in bytes.
const MaxLaneLen = 64

var tBadLane = i18n.New("レーンの形が違います (英数字で始まり、英数字と - _ . の 64 字まで)",
	"the lane is not in its form (a letter or digit first, then letters, digits and - _ . up to 64 characters)")

// ErrBadLane is a lane not in its form (ValidLane).
var ErrBadLane = i18n.Errorf(tBadLane)

// ValidLane reports whether s is a lane: ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$. It neither
// trims nor folds (a space or a different case is refused, not changed). "" is not a
// lane (no lane is the empty Lane, which whoever takes one checks apart).
func ValidLane(s string) bool {
	if len(s) == 0 || len(s) > MaxLaneLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case i > 0 && (c == '.' || c == '_' || c == '-'):
		default:
			return false
		}
	}
	return true
}

// LaneOf is s as a lane read from a store: a value not in its form (a store written
// directly) is read as no lane.
func LaneOf(s string) Lane {
	if !ValidLane(s) {
		return ""
	}
	return Lane(s)
}

// ItemLane is the lane an approval waiting shows (design.md 5.1): the group's when it
// waits in a group (inGroup: not excluded, not approved, the same head), else the
// change's.
func ItemLane(groupLane Lane, inGroup bool, changeLane Lane) Lane {
	if inGroup {
		return groupLane
	}
	return changeLane
}
