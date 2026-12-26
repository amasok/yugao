package readmodel

import (
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// An agent's groups of approvals as they are shown (#213, openspec/changes/archive/2026-12-19-approval-groups
// design-ui.md 4 章). The rationale is the agent's text: it is held as termsafe.Text, never
// trusted, and the list gives only whether there is one (its first line only for the TUI
// and the web, not in JSON).

// The bounds of what a group shows.
const (
	maxReasonLine     = 120 // characters of the rationale's first line in a list
	maxGroupCreatedBy = 64
)

// groupStates are the states an item may show (review.GroupItemStates).
var groupStates = func() []string {
	out := make([]string, len(review.GroupItemStates))
	for i, s := range review.GroupItemStates {
		out[i] = string(s)
	}
	return out
}()

// GroupItemView is one item of a group: its number, change, kind of screen, label ("group")
// and state (review.GroupItemState).
type GroupItemView struct {
	N        int    `json:"n"`
	ChangeID string `json:"change_id"`
	Kind     string `json:"kind"`
	Group    string `json:"group,omitempty"`
	State    string `json:"state"`
	// Open: neither excluded nor approved. Of a label, the TUI approves all such items or none.
	Open bool `json:"-"`
}

// GroupItemIn is an item as the app judged it, its values not checked yet.
type GroupItemIn struct {
	N        int
	ChangeID string
	Kind     string
	Label    string
	State    review.GroupItemState
	Open     bool
}

// groupItemOf is in, its values checked: the change's id visible and cut, the kind and the
// state of their sets ("?" else), a label not of its form left out.
func groupItemOf(in GroupItemIn) GroupItemView {
	v := GroupItemView{N: min(max(in.N, 0), review.MaxGroupItems),
		ChangeID: textfit.Clip(termsafe.Visible(in.ChangeID), maxListChangeIDChars),
		Kind:     oneOf(in.Kind, false, screenKinds...), State: oneOf(string(in.State), false, groupStates...),
		Open: in.Open}
	if review.ValidGroupLabel(in.Label) {
		v.Group = in.Label
	}
	return v
}

// groupID is id when it is of the form of a group's, "" else.
func groupID(id string) string {
	if review.ValidGroupID(id) {
		return id
	}
	return ""
}

// rationaleOf is a stored rationale as it is shown whole: safe, at most
// review.MaxStoredReason characters.
func rationaleOf(reason string) termsafe.Text {
	return termsafe.TextOf(reason).Clip(review.MaxStoredReason)
}

// HasRationale reports whether stored rationale reason says anything once made safe (the
// list's items and groups judge it alike).
func HasRationale(reason string) bool { return strings.TrimSpace(termsafe.String(reason)) != "" }

// ReasonLine is the first line of rationale reason as a list shows it: safe, on one line,
// at most 120 characters ("" for none).
func ReasonLine(reason string) termsafe.Text {
	first, _, _ := strings.Cut(termsafe.String(reason), "\n")
	return termsafe.TextOf(textfit.OneLine(strings.TrimSpace(first))).Clip(maxReasonLine)
}

// GroupCreated is the answer to an agent that made a group (design-store.md 3.3).
type GroupCreated struct {
	GroupID string `json:"group_id"`
	// Lane is the group's lane (#221), when it has one.
	Lane       string             `json:"lane,omitempty"`
	Items      []GroupCreatedItem `json:"items"`
	ReasonKept bool               `json:"reason_kept"`
	NextAction termsafe.Text      `json:"next_action"`
}

// GroupCreatedItem is one item of a group made, with the path of its change's screen in
// the browser ("" when the repository has no scope to show).
type GroupCreatedItem struct {
	N        int    `json:"n"`
	ChangeID string `json:"change_id"`
	Kind     string `json:"kind"`
	Group    string `json:"group,omitempty"`
	WebPath  string `json:"web_path,omitempty"`
}

// GroupScreen is a group as its screen shows it (design-ui.md 1.2): every item judged on
// its contents' digest, which of them the approval would take, and the rationale whole.
type GroupScreen struct {
	Scope      string          `json:"scope"`
	ID         string          `json:"id"`
	Rev        int             `json:"rev"`
	CreatedBy  termsafe.Text   `json:"created_by"`
	CreatedAt  time.Time       `json:"created_at"`
	Rationale  termsafe.Text   `json:"rationale,omitempty"`
	Items      []GroupItemView `json:"items"`
	Approvable []int           `json:"approvable"`
	Notes      []termsafe.Text `json:"notes,omitempty"`
	// Lane is the group's lane (#221), when it has one.
	Lane string `json:"lane,omitempty"`
}

// GroupScreenIn is a group's screen as the app judged it, its values not checked yet.
// Notes are the app's words (why items are not approved with the group).
type GroupScreenIn struct {
	Scope      string
	ID         string
	Rev        int
	CreatedBy  string
	CreatedAt  time.Time
	Reason     string
	Items      []GroupItemIn
	Approvable []int
	Notes      []string
	Lane       review.Lane
}

// GroupScreenOf is in, its values checked; ok false when its id is not of its form or its
// writer is not an agent's. Approvable keeps only the numbers of its items.
func GroupScreenOf(in GroupScreenIn) (GroupScreen, bool) {
	id := groupID(in.ID)
	if id == "" || !actor.Actor(in.CreatedBy).IsAgent() {
		return GroupScreen{}, false
	}
	g := GroupScreen{Scope: termsafe.Visible(in.Scope), ID: id, Rev: max(in.Rev, 0),
		CreatedBy: termsafe.TextOf(termsafe.Clip(in.CreatedBy, maxGroupCreatedBy)), CreatedAt: in.CreatedAt.UTC(),
		Rationale: rationaleOf(in.Reason), Items: []GroupItemView{}, Approvable: []int{},
		Lane: string(review.LaneOf(string(in.Lane)))}
	has := map[int]bool{}
	for _, it := range in.Items {
		if len(g.Items) == review.MaxGroupItems {
			break
		}
		v := groupItemOf(it)
		has[v.N] = true
		g.Items = append(g.Items, v)
	}
	for _, n := range in.Approvable {
		if has[n] && !slices.Contains(g.Approvable, n) {
			g.Approvable = append(g.Approvable, n)
		}
	}
	for _, s := range in.Notes {
		g.Notes = append(g.Notes, termsafe.TextOf(s))
	}
	return g, true
}

// ApprovalGroupSummary is a group as the list of approvals counts it (design-ui.md 4.1):
// its items by state, and whether it has a rationale (whose first line, ReasonLine, only
// the TUI and the web show).
type ApprovalGroupSummary struct {
	Scope        string        `json:"scope"`
	ID           string        `json:"id"`
	CreatedBy    termsafe.Text `json:"created_by"`
	CreatedAt    time.Time     `json:"created_at"`
	HasRationale bool          `json:"has_rationale"`
	Items        int           `json:"items"`
	Waiting      int           `json:"waiting"`
	Excluded     int           `json:"excluded"`
	Approved     int           `json:"approved"` // sending, sent, held or failed
	Sent         int           `json:"sent"`
	Failed       int           `json:"failed"` // held or failed
	ReasonLine   termsafe.Text `json:"-"`
	// Lane is the group's lane (#221; "" for none).
	Lane string `json:"lane"`
}

// ApprovalGroupIn is a group of the list as the app judged it, its values not checked yet.
type ApprovalGroupIn struct {
	Scope     string
	ID        string
	CreatedBy string
	CreatedAt time.Time
	Reason    string
	States    []review.GroupItemState // its items'
	Lane      review.Lane
}

// ApprovalGroupSummaryOf is in counted, its values checked; ok false when the list does not
// show it (an id not of its form, or no item that waits, is changed, blocked, on its way or
// stuck).
func ApprovalGroupSummaryOf(in ApprovalGroupIn) (ApprovalGroupSummary, bool) {
	id := groupID(in.ID)
	if id == "" || !actor.Actor(in.CreatedBy).IsAgent() || !slices.ContainsFunc(in.States, review.GroupItemState.Shown) {
		return ApprovalGroupSummary{}, false
	}
	g := ApprovalGroupSummary{Scope: termsafe.Visible(in.Scope), ID: id,
		CreatedBy: termsafe.TextOf(termsafe.Clip(in.CreatedBy, maxGroupCreatedBy)), CreatedAt: in.CreatedAt.UTC(),
		HasRationale: HasRationale(in.Reason), ReasonLine: ReasonLine(in.Reason),
		Items: min(len(in.States), review.MaxGroupItems), Lane: string(review.LaneOf(string(in.Lane)))}
	for _, s := range in.States[:g.Items] {
		switch s {
		case review.GroupWaiting:
			g.Waiting++
		case review.GroupExcluded:
			g.Excluded++
		case review.GroupSending:
			g.Approved++
		case review.GroupSent:
			g.Approved++
			g.Sent++
		case review.GroupHeld, review.GroupFailed:
			g.Approved++
			g.Failed++
		}
	}
	return g, true
}

// ListedGroup is a group as the TUI's dashboard shows it (design-ui.md 1.1): its summary,
// and its items with their states as the list judges them (on the store alone).
type ListedGroup struct {
	Summary ApprovalGroupSummary
	Items   []GroupItemView
	// Lane is the group's lane (#221; Summary.Lane, "" for none).
	Lane string
}

// ListedGroupOf is in counted with its items, their values checked; ok false when the
// list does not show it (ApprovalGroupSummaryOf).
func ListedGroupOf(in ApprovalGroupIn, items []GroupItemIn) (ListedGroup, bool) {
	s, ok := ApprovalGroupSummaryOf(in)
	if !ok {
		return ListedGroup{}, false
	}
	g := ListedGroup{Summary: s, Items: []GroupItemView{}, Lane: s.Lane}
	for _, it := range items {
		if len(g.Items) == review.MaxGroupItems {
			break
		}
		g.Items = append(g.Items, groupItemOf(it))
	}
	return g, true
}

// ApprovalScreenGroup is the group a confirmation screen waits in (design-ui.md 4.2,
// approval show's approval_group): the screen's item (its label and state), the group's
// writer, when it was made, the rationale whole, and every item.
type ApprovalScreenGroup struct {
	ID        string          `json:"id"`
	Label     string          `json:"label,omitempty"`
	State     string          `json:"state"`
	CreatedBy termsafe.Text   `json:"created_by"`
	CreatedAt time.Time       `json:"created_at"`
	Rationale termsafe.Text   `json:"rationale,omitempty"`
	Items     []GroupItemView `json:"items"`
	// Lane is the group's lane (#221), when it has one.
	Lane string `json:"lane,omitempty"`
}

// ApprovalScreenGroupIn is the group of a screen as the app judged it, not checked yet.
type ApprovalScreenGroupIn struct {
	ID        string
	Label     string
	State     review.GroupItemState
	CreatedBy string
	CreatedAt time.Time
	Reason    string
	Items     []GroupItemIn
	Lane      review.Lane
}

// ApprovalScreenGroupOf is in, its values checked (nil when its id is not of its form or
// its writer is not an agent's).
func ApprovalScreenGroupOf(in ApprovalScreenGroupIn) *ApprovalScreenGroup {
	id := groupID(in.ID)
	if id == "" || !actor.Actor(in.CreatedBy).IsAgent() {
		return nil
	}
	g := &ApprovalScreenGroup{ID: id, State: oneOf(string(in.State), false, groupStates...),
		CreatedBy: termsafe.TextOf(termsafe.Clip(in.CreatedBy, maxGroupCreatedBy)), CreatedAt: in.CreatedAt.UTC(),
		Rationale: rationaleOf(in.Reason), Items: []GroupItemView{}, Lane: string(review.LaneOf(string(in.Lane)))}
	if review.ValidGroupLabel(in.Label) {
		g.Label = in.Label
	}
	for _, it := range in.Items {
		if len(g.Items) == review.MaxGroupItems {
			break
		}
		g.Items = append(g.Items, groupItemOf(it))
	}
	return g
}
