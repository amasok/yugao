package readmodel

import (
	"slices"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The list of everything a change sends to GitHub (#419, openspec/changes/send-all design.md
// 2・3 章): the TUI's only, never in JSON. app.Publish.SendList makes it.

// SendKind is what a row of the list is.
type SendKind string

const (
	SendRowPush     SendKind = "push"
	SendRowEdit     SendKind = "edit"     // the pull request's title and body rewritten
	SendRowReply    SendKind = "reply"    // to a review thread
	SendRowComment  SendKind = "comment"  // on the conversation
	SendRowResolve  SendKind = "resolve"  // of a thread without a reply
	SendRowRequest  SendKind = "request"  // of one reviewer
	SendRowArtifact SendKind = "artifact" // an artifact put
	SendRowOther    SendKind = "other"    // an operation left of what is not in the list now
)

// SendList is what a change has to send to GitHub, in the order it goes.
type SendList struct {
	ChangeID   string
	Repo       termsafe.Text // owner/name
	Number     int
	Title      termsafe.Text
	Head, Base termsafe.Text
	Viewer     termsafe.Text // "" when GitHub was not read
	Draft      bool          // of the pull request on GitHub
	Rows       []SendRow
	// Respond, Edit and Artifacts are the screens the rows are of (nil, or not there: none
	// opened). A row's At is its place in them.
	Respond   *RespondPreview
	Edit      *EditPreview
	Artifacts []ArtifactPreview
	// Why nothing of the replies' part can go, however many rows it has (nil: it can).
	Why error
	// Offline is why GitHub was not read: only what Sending has is known (nil: it was read).
	Offline error
	Sending SendProgress
	Kept    SendKept
	// Group is the group the change waits in ("": none) with its rev.
	Group    string
	GroupRev int
}

// SendRow is one thing to send.
type SendRow struct {
	Kind SendKind
	// Key tells the row from the others of the change, and stays when the list is read again.
	Key string
	// At is the row's place in Respond.Replies (a reply, a comment), Respond.Resolves,
	// Respond.Reviewers or Artifacts; -1 when its screen did not open.
	At int
	// Name is the thing as the user sees it: a thread's label, a reviewer, an artifact.
	Name termsafe.Text
	// By is who wrote it ("" when nobody did), Agent whether that is an agent; the store's
	// word, shown only.
	By    termsafe.Text
	Agent bool
	Wrote time.Time // zero when not known
	// Item is the record that the user saw it asks for ("": none, the row says it all), and
	// Digest what the record is of (review.SeenDigest). Seen: there is one of this content.
	Item   review.SendItemName
	Digest string
	Seen   bool
	// RunsDigest is, of a push, the record what runs on it asks for ("": all is usual).
	RunsDigest string
	RunsSeen   bool
	// Picked is whether it goes: at first as design.md 3.3 has it, then as the user has it.
	// TakenOut: the user took it out.
	Picked, TakenOut bool
	// Why it cannot be picked (nil: it can).
	Why error
	// NeedsPush: a reply that links to a commit GitHub gets only by the push.
	NeedsPush bool
	// Threads counts the threads about the title and the body not resolved (an edit's).
	Threads int
	// Offer: a reviewer the settings name, or one GitHub asks already: shown, not counted.
	Offer bool
	// Memo: the user's draft set aside as a local memo.
	Memo bool
	// Thread is the thread the row is about ("": none).
	Thread string
	// Op is how the last approval of it stands, when it was not all sent (nil: nothing left).
	Op *SendOp
}

// Screens are the screens of what is picked in l, as ApproveAll takes them: a kind with
// nothing picked is not there. A draft left out is set aside unless the user took it out
// (SendItem.Aside).
func (l SendList) Screens() []Screen {
	var out []Screen
	if pv, picked := l.respond(); picked {
		out = append(out, pv)
	}
	for _, r := range l.Rows {
		switch {
		case !r.Picked:
		case r.Kind == SendRowEdit && l.Edit != nil:
			out = append(out, *l.Edit)
		case r.Kind == SendRowArtifact && r.At >= 0:
			out = append(out, l.Artifacts[r.At])
		}
	}
	return out
}

// TakenOut is the screen to respond when nothing of it is picked, so that it is not one of
// Screens, and the user took a draft of it out: ApproveAll sets that one aside all the same
// (SendSelection.TakenOut). nil: there is no such.
func (l SendList) TakenOut() *RespondPreview {
	pv, picked := l.respond()
	if picked || !slices.ContainsFunc(l.Rows, func(r SendRow) bool {
		return r.TakenOut && r.At >= 0 && (r.Kind == SendRowReply || r.Kind == SendRowComment)
	}) {
		return nil
	}
	return &pv
}

// respond is the screen to respond with what is picked in l, and whether anything is.
func (l SendList) respond() (pv RespondPreview, picked bool) {
	if l.Respond == nil {
		return pv, false
	}
	pv = *l.Respond
	pv.PushOff = pv.Push
	pv.Replies, pv.Resolves = slices.Clone(pv.Replies), slices.Clone(pv.Resolves)
	pv.Reviewers = slices.Clone(pv.Reviewers)
	for _, r := range l.Rows {
		switch {
		case r.Kind == SendRowPush:
			pv.PushOff = pv.Push && !r.Picked
		case r.At < 0:
			continue
		case r.Kind == SendRowReply || r.Kind == SendRowComment:
			pv.Replies[r.At].Selected, pv.Replies[r.At].Aside = r.Picked, !r.Picked && !r.TakenOut
		case r.Kind == SendRowResolve:
			pv.Resolves[r.At].Selected = r.Picked
		case r.Kind == SendRowRequest:
			pv.Reviewers[r.At].Selected = r.Picked
		default:
			continue
		}
		picked = picked || r.Picked
	}
	return pv, picked
}

// AllSeen reports whether everything of r the user is to see was seen.
func (r SendRow) AllSeen() bool {
	return (r.Item == "" || r.Seen) && (r.RunsDigest == "" || r.RunsSeen)
}

// SendOp is one approved operation as the list shows it.
type SendOp struct {
	ID    string
	Kind  SendKind
	Asks  string // outbox.Kind: what a SendRowOther is
	Name  termsafe.Text
	State string // outbox.State
	// Verify: it may have reached GitHub, which is being asked.
	Verify  bool
	Message termsafe.Text // why it was held or failed
	// Replaced: thrown away by a later approval that did not take it, not by the user.
	Replaced bool
	// Earlier: left of an approval before the last one.
	Earlier bool
}

// Stuck reports whether o was held or failed.
func (o SendOp) Stuck() bool {
	return o.State == string(outbox.Held) || o.State == string(outbox.Failed) || o.Replaced
}

// Waits reports whether o is on its way: waiting, being sent, or being looked for.
func (o SendOp) Waits() bool {
	return o.State == string(outbox.Pending) || o.State == string(outbox.Sending) || o.State == string(outbox.Waiting)
}

// SendProgress is how what the last y approved stands, from the store alone.
type SendProgress struct {
	At  time.Time // of the approval (zero: nothing was approved)
	Ops []SendOp
	// Active: something of the change is on its way: nothing else is approved meanwhile.
	Active bool
}

// Count is how many of the operations are done, and how many there are (those thrown away
// left out).
func (p SendProgress) Count() (done, all int) {
	for _, o := range p.Ops {
		switch o.State {
		case string(outbox.Discarded):
		case string(outbox.Done):
			done++
			all++
		default:
			all++
		}
	}
	return done, all
}

// Count is l as the tabs show it: what is there to send, and what of it was not seen.
func (l SendList) Count() SendCount {
	out := SendCount{Active: l.Sending.Active}
	if out.Active {
		out.Done, out.All = l.Sending.Count()
		return out
	}
	for _, r := range l.Rows {
		if op := r.Op; op != nil && !op.Replaced {
			if op.State == string(outbox.Failed) {
				out.Failed++
			} else {
				out.Held++
			}
		}
		if r.Memo || r.Offer {
			continue
		}
		out.Rows++
		if !r.AllSeen() {
			out.Unseen++
		}
	}
	return out
}

// SendKept counts what the list says is not sent.
type SendKept struct {
	Talks int // the threads of here only
	Memos int // the drafts set aside (in Rows, Memo)
	Lines int // the new line comments, which one's own pull request cannot send
}

// SendCount is the number at the right of the tabs (design-entry.md 2 章): from the store
// alone, a hint. A signature is not checked and a push is not counted as not seen.
type SendCount struct {
	Rows, Unseen int
	Held, Failed int
	Active       bool
	Done, All    int // while Active
}
