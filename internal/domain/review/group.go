package review

import (
	"encoding/base32"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// An agent's group of approvals with the reason it asks for them (#213,
// openspec/changes/archive/2026-12-19-approval-groups design-store.md 1 章・4 章, design-approve.md 1 章): up to
// MaxGroupItems screens of changes of one store, approved together by the user. The group
// is bound to each screen's contents (its digest); its rationale only says why, and is
// never checked.

// The bounds of a group.
const (
	MaxGroupItems    = 10   // items of one group
	MaxLiveGroups    = 50   // live groups of one store (ErrGroupFull past it)
	MaxRationale     = 500  // characters (runes) of a rationale
	MaxRationaleLine = 20   // lines of a rationale ("\n", U+2028 and U+2029, and one)
	MaxGroupLabel    = 64   // characters of an item's label
	MaxStoredReason  = 6000 // characters of a rationale's visible form as stored
)

// GroupID is a group's id: "grp_" and 20 characters of lower case base32.
type GroupID string

// PrefixGroup is what a group's id begins with.
const PrefixGroup = "grp_"

var groupIDRE = regexp.MustCompile(`^grp_[a-z2-7]{20}$`)

// groupB32 is base32 in lower case, without padding.
var groupB32 = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// NewGroupID is the id made of random, which the caller reads from a source of randomness
// (the domain does not reach one): its first 100 bits.
func NewGroupID(random [16]byte) GroupID {
	return GroupID(PrefixGroup + groupB32.EncodeToString(random[:])[:20])
}

// ValidGroupID reports whether s is of the form of a group's id.
func ValidGroupID(s string) bool { return groupIDRE.MatchString(s) }

// ParseGroupID is s as a group's id; ErrBadGroupID when s is not of its form.
func ParseGroupID(s string) (GroupID, error) {
	if !ValidGroupID(s) {
		return "", ErrBadGroupID
	}
	return GroupID(s), nil
}

// String is the id as text.
func (id GroupID) String() string { return string(id) }

var groupLabelRE = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// ValidGroupLabel reports whether s may be an item's label ("" is none, and valid).
func ValidGroupLabel(s string) bool { return s == "" || groupLabelRE.MatchString(s) }

// GroupKinds are the kinds of screen an item may be of (the confirmation screens' kinds).
var GroupKinds = []string{"publish_pr", "respond_pr", "merge_pr", "review_pr", "edit_pr", "link_pr"}

// ValidGroupKind reports whether k is one of GroupKinds.
func ValidGroupKind(k string) bool { return slices.Contains(GroupKinds, k) }

// GroupItemIn is one item an agent asks a group to hold: a change (as the agent names it),
// the kind of its screen, and a label the items to be approved or excluded together share
// ("" for none).
type GroupItemIn struct {
	Change string
	Kind   string
	Label  string
}

// GroupItemState is an item's state (design-approve.md 1 章).
type GroupItemState string

// The states of an item.
const (
	GroupWaiting  GroupItemState = "waiting"  // awaits the group's approval
	GroupExcluded GroupItemState = "excluded" // the user excluded it
	GroupChanged  GroupItemState = "changed"  // its contents changed since the group was made
	GroupBlocked  GroupItemState = "blocked"  // its screen does not open
	GroupSending  GroupItemState = "sending"  // approved, being sent
	GroupSent     GroupItemState = "sent"     // approved and sent
	GroupHeld     GroupItemState = "held"     // approved, an operation held
	GroupFailed   GroupItemState = "failed"   // approved, an operation failed
	GroupGone     GroupItemState = "gone"     // no more: the change closed, the screen went, the approval discarded
)

// GroupItemStates are the states in their order.
var GroupItemStates = []GroupItemState{GroupWaiting, GroupExcluded, GroupChanged, GroupBlocked, GroupSending, GroupSent,
	GroupHeld, GroupFailed, GroupGone}

// Shown reports whether a group with an item in state s is still listed: one waits, is
// changed or blocked, or is on its way or stuck.
func (s GroupItemState) Shown() bool {
	switch s {
	case GroupWaiting, GroupChanged, GroupBlocked, GroupSending, GroupHeld, GroupFailed:
		return true
	}
	return false
}

// Group is a group as stored. Reason is the rationale's visible form ("" for none).
type Group struct {
	ID          GroupID
	Reason      string
	CreatedBy   actor.Actor
	CreatedAt   time.Time
	Rev         int
	DiscardedAt time.Time // zero while it is not discarded
	DiscardedBy actor.Actor
	// Lane is the group's lane (#221): set when it is made, never changed.
	Lane Lane
}

// Discarded reports whether the user discarded the group.
func (g Group) Discarded() bool { return !g.DiscardedAt.IsZero() }

// GroupItem is one item of a group as stored.
type GroupItem struct {
	GroupID GroupID
	N       int // 1 to MaxGroupItems
	Change  ChangeID
	Kind    string
	Digest  string // the contents' digest when the group was made
	HeadOID string // the change's head (the store's) when the group was made
	Label   string
	// ExcludedAt is when the user excluded it (zero: not excluded), and by whom.
	ExcludedAt time.Time
	ExcludedBy actor.Actor
	// ApprovedAt is when it was approved (zero: not yet); ApprovalID the approval's id
	// ("" for link_pr, which has no operation).
	ApprovedAt time.Time
	ApprovalID string
}

// Excluded reports whether the user excluded the item.
func (i GroupItem) Excluded() bool { return !i.ExcludedAt.IsZero() }

// Approved reports whether the item was approved.
func (i GroupItem) Approved() bool { return !i.ApprovedAt.IsZero() }

// Waits reports whether the item still waits in its group: neither excluded nor approved.
func (i GroupItem) Waits() bool { return !i.Excluded() && !i.Approved() }

// The errors of groups.
var (
	ErrBadGroupID     = i18n.Errorf(tBadGroupID)
	ErrGroupTooMany   = i18n.Errorf(tGroupTooMany, MaxGroupItems)
	ErrGroupDupChange = i18n.Errorf(tGroupDupChange)
	ErrBadGroupLabel  = i18n.Errorf(tBadGroupLabel)
	ErrBadGroupKind   = i18n.Errorf(tBadGroupKind)
	// ErrInGroup is a screen approved alone while it waits in a group (InGroupError says
	// which).
	ErrInGroup      = i18n.Errorf(tInGroup)
	ErrGroupChanged = i18n.Errorf(tGroupChanged)
	// ErrGroupApproved is an item approved: it is not excluded, and a change approved
	// while its group was made is not put in it.
	ErrGroupApproved = i18n.Errorf(tGroupApproved)
	ErrGroupNothing  = i18n.Errorf(tGroupNothing)
	ErrGroupFull     = i18n.Errorf(tGroupFull, MaxLiveGroups)
	// ErrBadRationale is a rationale refused (too long, or a character that may not be in
	// it): the error says where, never what it holds.
	ErrBadRationale = i18n.Errorf(tBadRationale)
)

// InGroupError is ErrInGroup naming group id.
func InGroupError(id GroupID) error { return i18n.Errorf(tInGroupAt, ErrInGroup, string(id)) }

// rationaleSpace is a space trimmed off a rationale's ends: not a control, which is
// refused wherever it is.
func rationaleSpace(r rune) bool { return unicode.IsSpace(r) && !rationaleControl(r) }

// rationaleControl is a character a rationale may not hold: C0 but "\n" and tab, DEL, C1.
func rationaleControl(r rune) bool {
	return r < 0x20 && r != '\n' && r != '\t' || r == 0x7f || r >= 0x80 && r <= 0x9f
}

// CheckRationale checks an agent's rationale (design-store.md 4 章) and returns the form it
// is stored and shown in: the spaces at its ends trimmed ("" for none), U+2028 and U+2029
// made "\n", each line through visible (termsafe.Visible, which the domain does not
// import: the caller passes it), so that a direction or an invisible character shows as
// ⟨U+202E⟩. Over MaxRationale characters or MaxRationaleLine lines, invalid UTF-8, a C0
// control but "\n" and tab, DEL or a C1 control are ErrBadRationale, saying which
// character, never copying it.
func CheckRationale(s string, visible func(string) string) (string, error) {
	if len(s) > 4*MaxRationale {
		return "", i18n.Errorf(tRationaleLong, ErrBadRationale, MaxRationale, MaxRationaleLine)
	}
	s = strings.TrimFunc(s, rationaleSpace)
	if s == "" {
		return "", nil
	}
	n, lines := 0, 1
	for i, r := range s {
		n++
		if r == utf8.RuneError {
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				return "", i18n.Errorf(tRationaleNoUTF8, ErrBadRationale, n)
			}
		}
		if rationaleControl(r) {
			return "", i18n.Errorf(tRationaleChar, ErrBadRationale, n, fmt.Sprintf("U+%04X", r))
		}
		if r == '\n' || r == 0x2028 || r == 0x2029 {
			lines++
		}
	}
	if n > MaxRationale || lines > MaxRationaleLine {
		return "", i18n.Errorf(tRationaleLong, ErrBadRationale, MaxRationale, MaxRationaleLine)
	}
	s = strings.NewReplacer(" ", "\n", " ", "\n").Replace(s)
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		ls[i] = visible(l)
	}
	return strings.Join(ls, "\n"), nil
}
