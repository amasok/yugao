package readmodel

import (
	"slices"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The list of everything a change sends to GitHub (#419, openspec/changes/archive/2026-12-26-send-all design.md
// 2・3 章): the TUI's only, never in JSON. app.Publish.SendList makes it.

// SendKind is what a row of the list is.
type SendKind string

const (
	SendRowPush     SendKind = "push"
	SendRowPublish  SendKind = "publish"  // the pull request made, with its title and body
	SendRowEdit     SendKind = "edit"     // the pull request's title and body rewritten
	SendRowReview   SendKind = "review"   // of another person's: its kind and its body
	SendRowLine     SendKind = "line"     // a line comment of the review
	SendRowReply    SendKind = "reply"    // to a review thread
	SendRowComment  SendKind = "comment"  // on the conversation
	SendRowResolve  SendKind = "resolve"  // of a thread without a reply
	SendRowRequest  SendKind = "request"  // of one reviewer
	SendRowStack    SendKind = "stack"    // the pull request made put in a stack of GitHub's with those below it
	SendRowArtifact SendKind = "artifact" // an artifact put
	SendRowLink     SendKind = "link"     // the change linked to its pull request: nothing goes to GitHub
	SendRowOther    SendKind = "other"    // an operation left of what is not in the list now
)

// SendTogether is what a change has to send, with the other changes an agent asked for
// together with it (design-approve.md 5 章).
type SendTogether struct {
	// Group is what was asked for together (nil: the change is in none).
	Group *GroupScreen
	// Lists are the changes' lists in the group's order, the opened one's among them; alone
	// without a group. One that could not be read has its Why, and no rows.
	Lists []SendList
}

// Asked is the open item of the group of l's change ("" for its Kind: none).
func (t SendTogether) Asked(l SendList) GroupItemView {
	if t.Group != nil {
		for _, it := range t.Group.Items {
			if it.ChangeID == l.ChangeID && it.Open {
				return it
			}
		}
	}
	return GroupItemView{}
}

// Mates are the open items asked for together with r of l, its own left out: all of them go,
// or none does. nil when r is of no such item.
func (t SendTogether) Mates(l SendList, r SendRow) []GroupItemView {
	it := t.Asked(l)
	if it.Group == "" || it.Kind != l.Kind(r) {
		return nil
	}
	var out []GroupItemView
	for _, x := range t.Group.Items {
		if x.Open && x.Group == it.Group && x.N != it.N {
			out = append(out, x)
		}
	}
	return out
}

// Goes reports whether something of item it goes.
func (t SendTogether) Goes(it GroupItemView) bool {
	return slices.ContainsFunc(t.Lists, func(l SendList) bool {
		return l.ChangeID == it.ChangeID && slices.ContainsFunc(l.Rows, func(r SendRow) bool { return l.Goes(r) && l.Kind(r) == it.Kind })
	})
}

// JoinLabels puts out what is picked of an item while one asked for together with it has
// nothing that goes.
func (t SendTogether) JoinLabels() {
	for i := range t.Lists {
		l := &t.Lists[i]
		it := t.Asked(*l)
		for j := range l.Rows {
			r := &l.Rows[j]
			if it.Kind != "" && r.Picked && slices.ContainsFunc(t.Mates(*l, *r), func(x GroupItemView) bool { return !t.Goes(x) }) {
				for k := range l.Rows {
					if l.Kind(l.Rows[k]) == it.Kind {
						l.Rows[k].Picked = false
					}
				}
				break
			}
		}
	}
}

// Kind is the kind of the group's item r of l is approved as (Screen*), "" for none.
func (l SendList) Kind(r SendRow) string {
	switch {
	case r.Kind == SendRowLink:
		return ScreenLink
	case r.Kind == SendRowEdit:
		return ScreenEdit
	case r.Kind == SendRowArtifact, r.Kind == SendRowOther, r.Kind == SendRowStack && l.Publish == nil:
		return "" // (what is left of a stack is sent again, not approved: RetryStack)
	case l.Publish != nil:
		return ScreenPublish
	case l.Review != nil:
		return ScreenReview
	}
	return ScreenRespond
}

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
	// Publish is, before the pull request is made, the screen that makes it, and Review, of
	// another person's, the screen to review: each the only one then.
	Publish *PublishPreview
	Review  *ReviewPreview
	// Link is the screen of the pull request an agent asked, in a group, to link the change to
	// (nil: none). It is approved without anything else of the change.
	Link *LinkPreview
	// PushFrom is, with Publish, the base's commit the push is shown from (PushDiff).
	PushFrom string
	// Verdict is the record that the user saw the agent's proposal of the review ("": none
	// is there to use). The row of the review asks for it while the kind is the proposal's
	// (AskVerdict). VerdictSeen: there is one.
	Verdict     string
	VerdictSeen bool
	// Why nothing of the replies' part (before the pull request, and of another person's:
	// nothing at all) can go, however many rows it has (nil: it can).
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
	// At is the row's place in Replies (a reply, a comment) or Resolves of Respond or Review,
	// Reviewers of Respond or Publish, Review.Lines or Artifacts; -1 when its screen did not
	// open.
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
	// Verdict is, of a review, the record that the agent's proposal of its kind was seen, asked
	// for while the kind is the proposal's (SendList.AskVerdict).
	Verdict     string
	VerdictSeen bool
	// Picked is whether it goes: at first as design.md 3.3 has it, then as the user has it.
	// TakenOut: the user took it out.
	Picked, TakenOut bool
	// Why it cannot be picked (nil: it can).
	Why error
	// NeedsPush: a reply that links to a commit GitHub gets only by the push.
	NeedsPush bool
	// NeedsReview: a line comment (or a body set aside) out because the review it is of is
	// (JoinReview).
	NeedsReview bool
	// Unasked: of another pull request than the one opened, and not of the kind asked for
	// together: out until the user puts it in.
	Unasked bool
	// GivenUp: the user gave up sending it, and has not written it again since.
	GivenUp bool
	// Threads counts the threads about the title and the body not resolved (an edit's, and
	// the pull request's made).
	Threads int
	// Suggested is the agent's suggestion to withdraw a line comment (nil: none stands).
	Suggested *WithdrawSuggestion
	// Offer: a reviewer the settings name, one GitHub asks already, or a review with nothing
	// in it yet: shown, not counted.
	Offer bool
	// Memo: the user's draft set aside as a local memo.
	Memo bool
	// Advice is, of the row of the stack, what came of an agent's proposal of it.
	Advice StackAdvice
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
	if pv, picked := l.publish(); picked {
		out = append(out, pv)
	}
	if pv, picked := l.review(); picked {
		out = append(out, pv)
	}
	if pv, picked := l.respond(); picked {
		out = append(out, pv)
	}
	for _, r := range l.Rows {
		switch {
		case !r.Picked:
		case r.Kind == SendRowEdit && l.Edit != nil:
			out = append(out, *l.Edit)
		case r.Kind == SendRowLink && l.Link != nil:
			out = append(out, *l.Link)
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
	if l.Respond == nil || picked || !slices.ContainsFunc(l.Rows, func(r SendRow) bool {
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

// publish is the screen to make the pull request with what is picked in l, and whether it is
// made: the push and the making go together. Its Stack is there only when the row of the
// stack is picked, with the pull request as it is chosen now for its one layer.
func (l SendList) publish() (pv PublishPreview, picked bool) {
	if l.Publish == nil {
		return pv, false
	}
	pv = *l.Publish
	pv.Reviewers = slices.Clone(pv.Reviewers)
	st := pv.Stack.Clone()
	pv.Stack = nil
	stack := false
	for _, r := range l.Rows {
		switch {
		case r.Kind == SendRowRequest && r.At >= 0:
			pv.Reviewers[r.At].Selected = r.Picked
		case r.Kind == SendRowStack:
			stack = r.Picked
		}
	}
	if st != nil && st.CanStack && stack {
		one := pv
		one.Reviewers = slices.Clone(pv.Reviewers)
		st.Layers, st.Stack = []PublishPreview{one}, true
		pv.Stack = st
	}
	return pv, l.makesPR()
}

// StackLeft are the operations of l to be sent again as they were approved (RetryStack):
// those picked of which only the stack is left.
func (l SendList) StackLeft() []string {
	var out []string
	for _, r := range l.Rows {
		if r.Kind == SendRowStack && r.Picked && r.Op != nil && l.Publish == nil {
			out = append(out, r.Op.ID)
		}
	}
	return out
}

// makesPR reports whether the rows of the push and of the pull request are both picked.
func (l SendList) makesPR() bool {
	n := 0
	for _, r := range l.Rows {
		if r.Picked && (r.Kind == SendRowPush || r.Kind == SendRowPublish) {
			n++
		}
	}
	return n == 2
}

// JoinPublish puts out the push and the making of the pull request unless both are picked.
func (l *SendList) JoinPublish() {
	if l.Publish == nil || l.makesPR() {
		return
	}
	for i := range l.Rows {
		if r := &l.Rows[i]; r.Kind == SendRowPush || r.Kind == SendRowPublish {
			r.Picked = false
		}
	}
}

// Goes reports whether y sends r of l: picked and, of a request or the stack before the pull
// request is made, that one too.
func (l SendList) Goes(r SendRow) bool {
	return r.Picked && (r.Kind != SendRowRequest && r.Kind != SendRowStack || l.Publish == nil || l.makesPR())
}

// review is the screen to review with what is picked in l, and whether anything is. Without
// the review's row nothing is submitted: the replies and the resolves go alone.
func (l SendList) review() (pv ReviewPreview, picked bool) {
	if l.Review == nil {
		return pv, false
	}
	pv = *l.Review
	pv.Lines, pv.Replies, pv.Resolves = slices.Clone(pv.Lines), slices.Clone(pv.Replies), slices.Clone(pv.Resolves)
	if pv.Body != nil {
		b := *pv.Body
		b.Selected, b.Aside = false, true
		pv.Body = &b
	}
	put := func(it *SendItem, r SendRow) { it.Selected, it.Aside = r.Picked, !r.Picked && !r.TakenOut }
	for _, r := range l.Rows {
		switch {
		case r.Kind == SendRowReview:
			if pv.Body != nil && r.Thread == pv.Body.ThreadID {
				put(&pv.Body.SendItem, r)
			}
			if !r.Memo && !r.Picked && !pv.IsPending() {
				pv.Event, pv.FromProposal = ReviewComment, false
			}
		case r.At < 0:
			continue
		case r.Kind == SendRowLine:
			put(&pv.Lines[r.At].SendItem, r)
		case r.Kind == SendRowReply:
			put(&pv.Replies[r.At].SendItem, r)
			pv.Replies[r.At].Resolve = pv.Replies[r.At].Resolve && r.Picked
		case r.Kind == SendRowResolve:
			pv.Resolves[r.At].Selected = r.Picked
		default:
			continue
		}
		picked = picked || r.Picked
	}
	return pv, picked
}

// AskVerdict makes the row of the review ask for the record of the agent's proposal while
// the review is submitted as the kind it proposes and the user picked none.
func (l *SendList) AskVerdict() {
	pv := l.Review
	if pv == nil {
		return
	}
	for i := range l.Rows {
		r := &l.Rows[i]
		if r.Kind != SendRowReview || r.Memo {
			continue
		}
		r.Verdict, r.VerdictSeen = "", false
		if pv.AsTheAgentSays() {
			r.Verdict, r.VerdictSeen = l.Verdict, l.VerdictSeen
		}
	}
}

// CapLines leaves out of the line comments picked by themselves those beyond what one review
// takes; those chosen says the user picked stay and count first (nil: none was).
func (l *SendList) CapLines(chosen func(SendRow) bool) {
	mine := func(r SendRow) bool { return chosen != nil && chosen(r) }
	line := func(r SendRow) bool { return r.Kind == SendRowLine && r.Picked }
	n := 0
	for _, r := range l.Rows {
		if line(r) && mine(r) {
			n++
		}
	}
	for i := range l.Rows {
		if r := &l.Rows[i]; line(*r) && !mine(*r) {
			n++
			r.Picked = n <= outbox.MaxReviewLines
		}
	}
}

// JoinReview puts out of the rows picked those that cannot go as they are: of a review made
// and submitted at once the line comments go only with the row of the review, and that one
// only with something in it. What is stacked on the pending review goes each alone.
func (l *SendList) JoinReview() {
	pv := l.Review
	if pv == nil {
		return
	}
	at := slices.IndexFunc(l.Rows, func(r SendRow) bool { return r.Kind == SendRowReview && !r.Memo })
	if at < 0 {
		return
	}
	of := &l.Rows[at]
	in := !pv.IsPending() && pv.Event == ReviewApprove || of.Item != ""
	for i := range l.Rows {
		r := &l.Rows[i]
		if i == at || r.Kind != SendRowLine && r.Kind != SendRowReview {
			continue
		}
		r.NeedsReview = !pv.IsPending() && !of.Picked
		r.Picked = r.Picked && !r.NeedsReview
		in = in || r.Picked && !pv.IsPending()
	}
	of.Picked = of.Picked && in
}

// AllSeen reports whether everything of r the user is to see was seen.
func (r SendRow) AllSeen() bool {
	return (r.Item == "" || r.Seen) && (r.RunsDigest == "" || r.RunsSeen) && (r.Verdict == "" || r.VerdictSeen)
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
	Warning termsafe.Text // what it has to say though it went on
	// Stack is, of a SendRowStack, what it goes in (nil: another kind).
	Stack *SendStack
	// Replaced: thrown away by a later approval that did not take it, not by the user.
	Replaced bool
	// Earlier: left of an approval before the last one.
	Earlier bool
}

// SendStack is the stack an operation approved puts its pull requests in: the one the pull
// request Of is the top of (Adds), or a new one with Of, right under them (0: none is).
// Layers is how many the operation makes, and Unasked the reviewers it has not asked yet:
// giving it up asks them no more.
type SendStack struct {
	Of      int
	Adds    bool
	Layers  int
	Unasked []termsafe.Text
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
		if r.Memo || r.Offer || r.Kind == SendRowStack && r.Op == nil {
			continue // (how the pull request is made, not one thing more: app's sendCount)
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
	Arts  int // the artifacts proposed, which go once the pull request is made
}

// SendCount is the number at the right of the tabs (design-entry.md 2 章): from the store
// alone, a hint. A signature is not checked and a push is not counted as not seen.
type SendCount struct {
	Rows, Unseen int
	Held, Failed int
	Active       bool
	Done, All    int // while Active
}

// SendKindCount is how much of a kind a change has to send, and how much of it was not seen.
type SendKindCount struct {
	Kind      SendKind
	N, Unseen int
}

// SendCounts is SendCount with what it counts by kind, in the list's order: the dashboard's
// section 4 (design-entry.md 3 章).
type SendCounts struct {
	SendCount
	Kinds []SendKindCount
	// Merge: the pull request can be merged, as last synced.
	Merge bool
}

// OnlyMerge reports whether all there is to do is to merge the pull request.
func (c *SendCounts) OnlyMerge() bool {
	return c != nil && c.Merge && c.Rows+c.Held+c.Failed == 0 && !c.Active
}

// Add counts one thing of kind k, unseen when the user has to see it yet.
func (c *SendCounts) Add(k SendKind, unseen bool) {
	i := slices.IndexFunc(c.Kinds, func(x SendKindCount) bool { return x.Kind == k })
	if i < 0 {
		i, c.Kinds = len(c.Kinds), append(c.Kinds, SendKindCount{Kind: k})
	}
	c.Rows++
	c.Kinds[i].N++
	if unseen {
		c.Unseen++
		c.Kinds[i].Unseen++
	}
}
