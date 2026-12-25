package readmodel

import (
	"encoding/json"

	"github.com/amasok/yugao/internal/termsafe"
)

// SendItem is what every draft on the confirmation screens has (ReviewItem, RespondItem): the
// text sent, whose it is, and whether it goes.
type SendItem struct {
	ThreadID string        `json:"thread_id"`
	ReplyID  string        `json:"reply_id"`
	Label    termsafe.Text `json:"label"`
	// WrittenBy is who wrote the draft last; AuthorKind user or agent.
	WrittenBy  termsafe.Text `json:"written_by"`
	AuthorKind string        `json:"author_kind"`
	// Body is what is sent but the marker, as the screen shows it: what the approval sends is
	// the store's, checked against it, never this field.
	Body termsafe.Text `json:"body"`
	// Hidden are the parts GitHub does not show, and the images it fetches from elsewhere.
	Hidden   []termsafe.Text `json:"hidden"`
	CanSend  bool            `json:"can_send"`
	Why      termsafe.Text   `json:"why"` // why it cannot be sent
	Selected bool            `json:"selected"`
	// Memo: the draft is a local memo (left out at a past approval, design-send.md 1.2);
	// Proposal: an agent's draft not taken yet. Neither is selected at first.
	Memo     bool `json:"memo"`
	Proposal bool `json:"proposal"`
	// Aside: not Selected because the list of what to send left it out (not seen, say), and
	// not because the user took it out: ApproveAll leaves the draft as it is, where one the
	// user took out becomes a local memo (#419). A screen approved alone does not look at it.
	Aside bool `json:"-"`
}

// The two items' JSON is written from the forms below and not from the types: the fields in
// common are not together in it, and an empty one is left out of one and not of the other.
// (The tags of the types' own fields only read it back.) A field added to a type is added to
// its form too, or has the tag "-": TestSendItemJSON.

// MarshalJSON writes i as reviewItemJSON.
func (i ReviewItem) MarshalJSON() ([]byte, error) {
	return json.Marshal(reviewItemJSON{ThreadID: i.ThreadID, ReplyID: i.ReplyID, Label: i.Label,
		Path: i.Path, Side: i.Side, StartLine: i.StartLine, Line: i.Line,
		WrittenBy: i.WrittenBy, AuthorKind: i.AuthorKind, Body: i.Body, Hidden: i.Hidden,
		CanSend: i.CanSend, Why: i.Why, Selected: i.Selected, Memo: i.Memo, Proposal: i.Proposal})
}

type reviewItemJSON struct {
	ThreadID   string          `json:"thread_id"`
	ReplyID    string          `json:"reply_id"`
	Label      termsafe.Text   `json:"label"`
	Path       string          `json:"path,omitempty"`
	Side       string          `json:"side,omitempty"`
	StartLine  int             `json:"start_line,omitempty"`
	Line       int             `json:"line,omitempty"`
	WrittenBy  termsafe.Text   `json:"written_by"`
	AuthorKind string          `json:"author_kind"`
	Body       termsafe.Text   `json:"body"`
	Hidden     []termsafe.Text `json:"hidden,omitempty"`
	CanSend    bool            `json:"can_send"`
	Why        termsafe.Text   `json:"why,omitempty"`
	Selected   bool            `json:"selected"`
	Memo       bool            `json:"memo,omitempty"`
	Proposal   bool            `json:"proposal,omitempty"`
}

// MarshalJSON writes i as respondItemJSON.
func (i RespondItem) MarshalJSON() ([]byte, error) {
	return json.Marshal(respondItemJSON{ThreadID: i.ThreadID, NodeID: i.NodeID, Kind: i.Kind, Label: i.Label, ReplyID: i.ReplyID,
		WrittenBy: i.WrittenBy, AuthorKind: i.AuthorKind, Body: i.Body, Hidden: i.Hidden,
		CanSend: i.CanSend, Why: i.Why, Selected: i.Selected,
		CanResolve: i.CanResolve, Resolve: i.Resolve, Mine: i.Mine, Memo: i.Memo, Proposal: i.Proposal})
}

type respondItemJSON struct {
	ThreadID   string          `json:"thread_id"`
	NodeID     string          `json:"node_id,omitempty"`
	Kind       string          `json:"kind"`
	Label      termsafe.Text   `json:"label"`
	ReplyID    string          `json:"reply_id,omitempty"`
	WrittenBy  termsafe.Text   `json:"written_by,omitempty"`
	AuthorKind string          `json:"author_kind,omitempty"`
	Body       termsafe.Text   `json:"body,omitempty"`
	Hidden     []termsafe.Text `json:"hidden,omitempty"`
	CanSend    bool            `json:"can_send"`
	Why        termsafe.Text   `json:"why,omitempty"`
	Selected   bool            `json:"selected"`
	CanResolve bool            `json:"can_resolve"`
	Resolve    bool            `json:"resolve"`
	Mine       bool            `json:"mine"`
	Memo       bool            `json:"memo,omitempty"`
	Proposal   bool            `json:"proposal,omitempty"`
}
