package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Sending the review of another person's pull request (openspec/changes/archive/2026-12-06-review-others
// design.md 3 章, design-review.md 2・3 章): the confirmation screen (PrepareReview) made from
// what the sync it runs read on GitHub, kept in memory; the user's approval of what it
// shows, with the kind of review only the user picks (ApproveReview); and the sending of its
// operations (sendReview, from Send), each looked for on GitHub and fingerprinted again
// before it goes. Nothing here is reachable from an agent's entry (archtest).

// ReviewRemote is what sending a review asks of GitHub: a part of RemoteSender (ghsync.Sender).
type ReviewRemote interface {
	LookReview(ctx context.Context, v outbox.Verified) outbox.Seen
	SubmitReview(ctx context.Context, v outbox.Verified) outbox.Report
	AddReviewThread(ctx context.Context, v outbox.Verified) outbox.Report
}

var (
	// ErrTheirsPushed is the screen refused when GitHub's head is not the one fetched.
	ErrTheirsPushed = i18n.Errorf(tTheirsPushed)
	// ErrPendingExists is a review to make and submit while the viewer has a pending one.
	ErrPendingExists = i18n.Errorf(tPendingExists)
	// ErrLinesBlocked is a line comment stacked on a pending review of another commit.
	ErrLinesBlocked = i18n.Errorf(tLinesBlocked)
)

// canReview is nil when change c may get an approval to review: another person's, open, the
// user's turn, and no operation unfinished (or, approving again, none being sent).
func canReview(c review.Change, s opsState, again bool) error {
	if err := c.CheckOp(actor.OpApproveReview); err != nil {
		return err
	}
	if c.State != review.StateOpen {
		return review.ErrChangeClosed
	}
	if c.Turn != review.TurnUser {
		return ErrAgentTurnRespond
	}
	if s.blocking || (!again && s.unfinished()) {
		return ErrUnfinished
	}
	return nil
}

// linePlace is a line comment's place on the screen.
func linePlace(path string, side string, start, line int) string {
	p := fmt.Sprintf("%s:%d", path, line)
	if start > 0 && start != line {
		p = fmt.Sprintf("%s:%d-%d", path, start, line)
	}
	return termsafe.Path(p) + " (" + side + ")"
}

// reviewLineOf is where the line draft of thread th goes on the diff of head (files): its
// place now, checked to be in the diff (ADR 0105); ok false, with why, when it cannot go.
func reviewLineOf(th review.Thread, head string, files []anchor.File) (outbox.ReviewLine, string, bool) {
	if th.Anchor == nil || th.Current == nil || th.Outdated {
		return outbox.ReviewLine{}, tOutOfDiff.In(i18n.Default()), false
	}
	cur := th.Current
	a := anchor.Anchor{Path: cur.Path, Side: th.Anchor.Side, StartLine: cur.StartLine, Line: cur.Line, CommitOID: head}
	if a.StartLine == 0 {
		a.StartLine = a.Line
	}
	if err := anchor.Validate(a, files); err != nil {
		return outbox.ReviewLine{}, tOutOfDiff.In(i18n.Default()), false
	}
	l := outbox.ReviewLine{ThreadID: string(th.ID), Path: cur.Path, Side: string(a.Side), StartLine: a.StartLine, Line: a.Line}
	if l.StartLine == l.Line {
		l.StartLine = 0
	}
	return l, "", true
}

// draftBody is what draft r sends but the marker: its body without what reads as a marker.
func draftBody(r review.GHReply) string { return outbox.ReplyBody(i18n.En, r.Body, "", "", 0, nil) }

// PrepareReview is the confirmation screen to send the review of another person's pull
// request (design-review.md 2 章): it syncs the pull request (which fetches a new head),
// asks GitHub who the token is of, and keeps what GitHub gave in the screen. again: approving
// again after a held or failed operation. It refuses, saying why, when the screen may not
// open.
func (p *Publish) PrepareReview(ctx context.Context, by actor.Actor, changeRef string, again bool) (readmodel.ReviewPreview, error) {
	var out readmodel.ReviewPreview
	if err := actor.Check(by, actor.OpPrepare); err != nil {
		return out, err
	}
	if p.sync == nil {
		return out, i18n.Errorf(tNoReviewSender)
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	c, m, s, err := p.local().load(ctx, id)
	if err != nil {
		return out, err
	}
	if err := canReview(c, s, again); err != nil {
		return out, err
	}
	if !linkVerified(p.linker, c, m) {
		return out, review.ErrLinkUnverified
	}
	_, read, err := p.sync.ReadForSend(ctx, by, id)
	if err != nil {
		return out, err
	}
	if c, m, s, err = p.local().load(ctx, id); err != nil {
		return out, err
	}
	if err := canReview(c, s, again); err != nil {
		return out, err
	}
	link := review.LinkOf(c, m)
	if !linkVerified(p.linker, c, m) || read.Snapshot.NodeID != link.NodeID || read.Snapshot.Number != link.Number {
		return out, review.ErrLinkUnverified
	}
	if read.Snapshot.State != review.PROpen {
		return out, ErrPRNotOpen
	}
	// GitHub changed the base (#367): said before the head, which it may have moved too.
	if review.BaseDiffers(c.BaseBranch, read.Snapshot.BaseBranch) {
		return out, review.ErrBaseMoved
	}
	if read.Snapshot.HeadOID != c.HeadOID {
		return out, ErrTheirsPushed
	}
	viewer, err := p.remote.Viewer(ctx)
	if err != nil {
		return out, err
	}
	if out, err = p.local().localReview(ctx, c, m, s, again, read, viewer.Login); err != nil {
		return out, err
	}
	out.Viewer, out.ViewerID = termsafe.TextOf(viewer.Login), viewer.ID
	return out, nil
}

// localReview is the local stage of the screen to send the review of change c, another
// person's pull request (PrepareReview), from the pull request as read (read) with viewer
// the account it was read as: the line drafts on the diff, the body, the replies and the
// resolves. The screen but the viewer.
func (p approvalLocal) localReview(ctx context.Context, c review.Change, m review.RepoMeta, s opsState, again bool,
	read review.PRRead, viewer string) (readmodel.ReviewPreview, error) {
	var out readmodel.ReviewPreview
	if err := canReview(c, s, again); err != nil {
		return out, err
	}
	link := review.LinkOf(c, m)
	files, err := p.git.Diff(ctx, c.BaseOID, c.HeadOID)
	if err != nil {
		return out, err
	}
	out = readmodel.ReviewPreview{ChangeID: string(c.ID), Repo: termsafe.TextOf(m.Repo()), Owner: m.Owner, Name: m.Name, Number: link.Number,
		PRNodeID: link.NodeID, Title: termsafe.TextOf(c.Title),
		HeadOID: c.HeadOID, SendMode: sendModeOf(p.sendMode), Event: readmodel.ReviewComment, Lines: []readmodel.ReviewItem{},
		Replies: []readmodel.RespondItem{}, Resolves: []readmodel.RespondItem{}, Warnings: []termsafe.Text{}, Reapprove: again}
	if read.Theirs != nil {
		out.Author = termsafe.TextOf(read.Theirs.Author.Login)
	}
	if pr := read.Pending; pr != nil {
		out.PendingReview = &readmodel.RespondPending{NodeID: pr.NodeID, CommitOID: pr.CommitOID, Comments: pr.Comments,
			HasBody: pr.HasBody}
	}
	err = p.store.View(ctx, func(tx ReadTx) error {
		prop, ok, err := tx.ReviewProposal(c.ID)
		if err != nil {
			return err
		}
		if ok {
			out.Proposal = proposalView(prop, c, s)
		}
		ths, err := tx.Threads(c.ID)
		if err != nil {
			return err
		}
		replies, err := tx.RepliesOfChange(c.ID)
		if err != nil {
			return err
		}
		live, marks, err := loadDrafts(tx, c, ths, replies)
		if err != nil {
			return err
		}
		// The suggestions to withdraw accepted drafts, told first (#318, openspec/changes/
		// archive/2026-12-24-withdraw-accepted design.md 5 章): they change no choice.
		if n := suggestedToSend(live, marks); n > 0 {
			out.Warnings = append(out.Warnings, termsafe.TextOf(SuggestedNote(i18n.Default(), n)))
		}
		// Told until the next review is approved, whatever is pushed meanwhile (#316,
		// openspec/changes/archive/2026-12-24-withdraw-proposals design.md 5 章): only how many.
		if out.WithdrawnTold, err = withdrawnTold(tx, c, s.all); err != nil {
			return err
		}
		if n := len(out.WithdrawnTold); n > 0 {
			out.Warnings = append(out.Warnings, termsafe.TextOf(WithdrawnNote(i18n.Default(), n)))
		}
		picked := 0
		for _, th := range ths {
			r := live[th.ID]
			if r == nil {
				continue
			}
			body := draftBody(*r)
			item := readmodel.ReviewItem{ThreadID: string(th.ID), ReplyID: r.ID, WrittenBy: termsafe.TextOf(string(r.WrittenBy)),
				AuthorKind: string(r.WrittenBy.Kind()), Body: termsafe.TextOf(body), Hidden: termsafe.TextsOf(review.HiddenParts(body)),
				CanSend: true, Memo: r.Memo, Proposal: r.IsProposal()}
			if why := cannotGoAsShown(body); why != nil {
				item.CanSend, item.Why = false, termsafe.ErrorText(why)
			}
			switch {
			case th.IsGitHub() && th.GH.Subject == review.SubjectConversation && !th.GH.Gone:
				// A body of an earlier head (openspec/changes/archive/2026-12-23-review-parity design.md 3.5): an
				// agent's proposal not taken is left out (the draft stays); the user's text is
				// never put out, only noted.
				if r.OfOldHead(c) {
					if r.IsProposal() {
						out.OldBody = readmodel.OldBodyUnused
						out.Warnings = append(out.Warnings, termsafe.TextOf(tOldBodyUnused.F(i18n.Default(), review.ShortOID(r.HeadOID))))
						continue
					}
					out.OldBody = readmodel.OldBodyKept
					out.Warnings = append(out.Warnings, termsafe.TextOf(tOldBodyKept.F(i18n.Default(), review.ShortOID(r.HeadOID))))
				}
				item.Label = termsafe.TextOf(tBodyLabel.In(i18n.Default()))
				item.Selected = item.CanSend && r.Picked
				b := item
				out.Body = &b
			case th.IsLineDraftThread(c) && th.State != review.ThreadResolved:
				if s := marks[th.ID].suggestion; s != nil {
					shown := readmodel.FromSuggestion(*s, *r, c)
					item.Suggested = &shown
				}
				l, why, ok := reviewLineOf(th, c.HeadOID, files)
				if th.Anchor != nil {
					item.Label = termsafe.TextOf(linePlace(th.Anchor.Path, string(th.Anchor.Side), th.Anchor.StartLine, th.Anchor.Line))
				}
				if ok {
					item.Path, item.Side, item.StartLine, item.Line = l.Path, l.Side, l.StartLine, l.Line
					item.Label = termsafe.TextOf(linePlace(l.Path, l.Side, l.StartLine, l.Line))
				} else if item.CanSend {
					item.CanSend, item.Why = false, termsafe.TextOf(why)
				}
				item.Selected = item.CanSend && r.Picked && picked < outbox.MaxReviewLines
				item.Capped = item.CanSend && r.Picked && !item.Selected
				if item.Selected {
					picked++
				}
				out.Lines = append(out.Lines, item)
			}
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if err := p.reviewThreadItems(ctx, c, read, viewer, &out); err != nil {
		return out, err
	}
	p.applyProposal(&out)
	if n := len(out.Lines); n > outbox.MaxReviewLines {
		out.Warnings = append(out.Warnings, termsafe.TextOf(tTooManyLines.F(i18n.Default(), outbox.MaxReviewLines, n)))
	}
	if out.PendingReview != nil {
		n := out.PendingReview.Comments
		out.Warnings = append(out.Warnings, termsafe.TextOf(tPendingWarn.N(i18n.Default(), n, n)))
	}
	return out, nil
}

// proposalView is change c's review proposal p as the screen shows it (#168,
// openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 4 章): whether it is of c's head,
// and whether a review of c was approved after it was put (decision 1 C: the outbox's
// review_pr approvals' times, read only).
func proposalView(p review.ReviewProposal, c review.Change, s opsState) *readmodel.ReviewProposalView {
	v := &readmodel.ReviewProposalView{Event: p.Event, SendMode: p.SendMode, Reason: termsafe.TextOf(p.Reason),
		By: termsafe.TextOf(string(p.ProposedBy)), At: p.ProposedAt, Current: p.Current(c)}
	for _, o := range s.all {
		if o.ApprovalKind == outbox.ApprovalReview && sentAfter(p, o.ApprovedAt) {
			v.SentAfter = true
			break
		}
	}
	return v
}

// sentAfter reports whether a review approved at approvedAt was approved after proposal p
// was put: p is not used any more. The one rule of the screen (proposalView) and of the
// list of approvals (reviewMarks).
func sentAfter(p review.ReviewProposal, approvedAt time.Time) bool {
	return approvedAt.After(p.ProposedAt)
}

// applyProposal makes the screen's first choice the proposal's when it is used
// (ReviewProposalView.Used): its way of sending, and its kind. APPROVE only when the user's
// setting [review] approve_proposal takes it, and never on a screen to approve again (a
// proposal put after a send failed is Used): the user picks it alone then
// (openspec/changes/archive/2026-12-23-approve-proposal design.md 2 章). Then what cannot be stacked on the
// pending review as it is is put out, as the TUI does, so that the TUI, approval show and
// the browser begin alike.
func (p approvalLocal) applyProposal(out *readmodel.ReviewPreview) {
	if v := out.Proposal; v.Used() {
		if v.SendMode != "" {
			out.SendMode = v.SendMode
		}
		switch v.Event {
		case review.EventComment, review.EventRequestChanges:
			out.Event = v.Event
		case review.EventApprove:
			if out.Reapprove || p.approveProposal == nil {
				break
			}
			on, refused := p.approveProposal()
			if on {
				out.Event, out.FromProposal = readmodel.ReviewApprove, true
			} else {
				out.ApproveProposalRefused = refused
			}
		}
	}
	out.UnpickBlocked()
}

// WithApproveProposal lets an agent's proposal of APPROVE be the first choice of the screen
// to review while the user's setting says so ([review] approve_proposal,
// openspec/changes/archive/2026-12-23-approve-proposal design.md 1 章): setting gives whether it is on, and why
// it is not used though it is set ("" otherwise). It is called every time a screen with
// such a proposal is made, and again when the user approves it.
func (p *Publish) WithApproveProposal(setting func() (on bool, refused string)) *Publish {
	p.approveProposal = setting
	return p
}

// proposalStands is nil when the proposal pv's APPROVE came from is still the store's,
// every field as shown, and still used; ErrChanged when it was rewritten, taken away or is
// no longer used (openspec/changes/archive/2026-12-23-approve-proposal design.md 3 章). c and s are the change
// and its operations as they are in tx.
func proposalStands(tx ReadTx, pv readmodel.ReviewPreview, c review.Change, s opsState) error {
	prop, ok, err := tx.ReviewProposal(c.ID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrChanged
	}
	if now := proposalView(prop, c, s); !now.Used() || now.Event != readmodel.ReviewApprove || !now.Same(pv.Proposal) {
		return ErrChanged
	}
	return nil
}

// reviewThreadItems are the screen's replies to GitHub review threads and its resolves
// (design-review.md 4.3): a thread with a draft picked or the user's choice to resolve it,
// found in what the sync read on GitHub now. Whether it is the viewer's (and so may be
// resolved) is what GitHub said of its first comment, never the store's (another process
// may have written the choice into it).
func (p approvalLocal) reviewThreadItems(ctx context.Context, c review.Change, read review.PRRead, viewer string,
	out *readmodel.ReviewPreview) error {
	byNode := map[string]review.GHThreadRead{}
	for _, t := range read.Threads {
		byNode[t.NodeID] = t
	}
	return p.store.View(ctx, func(tx ReadTx) error {
		v, err := loadView(tx, c)
		if err != nil {
			return err
		}
		replies, err := tx.RepliesOfChange(c.ID)
		if err != nil {
			return err
		}
		live := liveDrafts(replies, c.ID)
		unshown := 0
		for _, th := range v.threads {
			if !th.IsGitHub() || th.GH.Gone || th.GH.Subject == review.SubjectConversation {
				continue
			}
			// Every draft is on the screen, selected at first only when it is in what to send
			// (openspec/changes/archive/2026-12-17-tui-redesign design-send.md 2.1).
			r, hasReply := live[th.ID]
			if !hasReply && !th.ResolveOnSend {
				continue
			}
			gt, ok := byNode[th.GH.NodeID]
			if !ok || th.GH.NodeID == "" {
				unshown++
				continue
			}
			// The label is GitHub's thread as read now (its place and who started it): what
			// is sent goes to that node, whatever the store says of it.
			shown := th
			shown.Anchor, shown.GH.Path, shown.GH.Subject = gt.Anchor, gt.Path, gt.Subject
			// The viewer's: GitHub's first comment is the viewer's, and it is the one the store
			// recorded as the thread's start (else it may be a reply heading the thread now
			// that its first comment was deleted).
			started := gt.StartedBy(viewer)
			recorded := review.StarterRecorded(th, gt.FirstCommentID, v.threads, replies)
			mine := started && recorded
			item := readmodel.RespondItem{ThreadID: string(th.ID), NodeID: gt.NodeID, Label: termsafe.TextOf(threadLabel(shown, review.LoginOf(gt.Starter))),
				CanResolve: gt.CanResolve && !gt.Resolved && mine, Mine: mine}
			replyStuck := false // the thread's draft cannot go
			if hasReply {
				body := draftBody(r)
				item.Kind, item.ReplyID = string(outbox.KindReply), r.ID
				item.WrittenBy, item.AuthorKind = termsafe.TextOf(string(r.WrittenBy)), string(r.WrittenBy.Kind())
				item.Body, item.Hidden = termsafe.TextOf(body), termsafe.TextsOf(review.HiddenParts(body))
				item.CanSend = gt.CanReply
				switch {
				case !item.CanSend:
					item.Why = termsafe.TextOf(tCannotReply.In(i18n.Default()))
				case strings.TrimSpace(body) == "":
					item.CanSend, item.Why = false, termsafe.TextOf(tReplyEmpty.In(i18n.Default()))
				default:
					if why := cannotGoAsShown(body); why != nil {
						item.CanSend, item.Why = false, termsafe.ErrorText(why)
					}
				}
				item.Memo, item.Proposal = r.Memo, r.IsProposal()
				item.Selected = item.CanSend && r.Picked
				if item.Selected {
					item.Resolve = th.ResolveOnSend && item.CanResolve
					out.Replies = append(out.Replies, item)
					continue
				}
				// A reply that cannot go, or not in what to send, is shown as it is, and its
				// thread's resolve, when chosen, as a resolve of its own row (shown, and put out
				// with space).
				out.Replies = append(out.Replies, item)
				if !th.ResolveOnSend {
					continue
				}
				replyStuck = !item.CanSend
				item = readmodel.RespondItem{ThreadID: item.ThreadID, NodeID: item.NodeID, Label: item.Label,
					CanResolve: item.CanResolve, Mine: item.Mine}
			}
			item.Kind = string(outbox.KindResolve)
			item.CanSend = item.CanResolve
			switch {
			case item.CanSend:
			case !started:
				item.Why = termsafe.ErrorText(review.ErrNotStarter)
			case !recorded:
				item.Why = termsafe.ErrorText(review.ErrStarterUnknown)
			case gt.Resolved:
				item.Why = termsafe.TextOf(tResolvedOnGH.In(i18n.Default()))
			default:
				item.Why = termsafe.TextOf(tCannotResolve.In(i18n.Default()))
			}
			// Chosen with a reply that cannot go, the resolve is not selected at first (Issue
			// #399): the thread would be resolved with nothing said. The user may still
			// select it.
			item.Selected = item.CanSend && !replyStuck
			out.Resolves = append(out.Resolves, item)
		}
		if unshown > 0 {
			out.Warnings = append(out.Warnings, termsafe.TextOf(tReviewUnshown.N(i18n.Default(), unshown, unshown)))
		}
		return nil
	})
}

// ApproveReview queues the review the confirmation screen showed, with the kind and the
// drafts the user kept selected (design-review.md 2 章): in one transaction, the screen's
// values are compared with the store and git as they are now — the link's signature, the
// head, each draft's thread, place and body — and ErrChanged is returned when one differs.
// Only the TUI's user approves (archtest), and only the user picks the kind.
func (p *Publish) ApproveReview(ctx context.Context, by actor.Actor, pv readmodel.ReviewPreview) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveInTUI); err != nil {
		return nil, err
	}
	pl, err := p.planReview(ctx, pv, planIn{now: p.now()})
	if err != nil {
		return nil, err
	}
	return p.core().queue(ctx, by, pl, nil)
}

// reviewPlan is an approval to review, checked before its transaction.
type reviewPlan struct {
	p                        *Publish
	pv                       readmodel.ReviewPreview
	id                       review.ChangeID
	pending                  bool
	event                    string
	lines                    []readmodel.ReviewItem
	body                     *readmodel.ReviewItem
	replies, resolves        []readmodel.RespondItem
	c0                       review.Change
	files                    []anchor.File
	opIDs, tokens, threadIDs []string
	replyTokens              []string
	approvalID               string
	planIn
}

func (pl *reviewPlan) at() time.Time { return pl.now }

func (pl *reviewPlan) screen() (review.ChangeID, string) { return pl.id, readmodel.ScreenReview }

// planReview checks pv before the transaction, reads the diff its lines are placed on and
// makes the new operations' ids.
func (p *Publish) planReview(ctx context.Context, pv readmodel.ReviewPreview, in planIn) (*reviewPlan, error) {
	id, err := p.changeID(ctx, pv.ChangeID)
	if err != nil {
		return nil, err
	}
	if pv.ViewerID == "" || pv.PRNodeID == "" || !review.ValidOID(pv.HeadOID) {
		return nil, ErrChanged
	}
	pending := pv.IsPending()
	switch {
	case pv.SendMode != readmodel.SendSubmit && pv.SendMode != readmodel.SendPending:
		return nil, ErrChanged
	case !pending && !outbox.ValidEvent(pv.Event):
		return nil, outbox.ErrBadEvent
	case pv.SubmitBlocked():
		return nil, ErrPendingExists
	}
	// An agent's APPROVE the user did not pick: only while the setting takes it (read again),
	// and never when approving again. build compares the proposal.
	if pv.AsProposed() {
		if pv.Reapprove || p.approveProposal == nil {
			return nil, ErrChanged
		}
		if on, _ := p.approveProposal(); !on {
			return nil, ErrChanged
		}
	}
	event := pv.Event
	if pending {
		event = ""
	}
	var lines []readmodel.ReviewItem
	seenThread := map[string]bool{}
	for _, l := range pv.Lines {
		if l.Selected {
			// A thread (and its draft) goes once: the screen's values are not trusted to
			// hold each once.
			if !l.CanSend || seenThread[l.ThreadID] || (pv.Body != nil && l.ThreadID == pv.Body.ThreadID) {
				return nil, ErrChanged
			}
			seenThread[l.ThreadID] = true
			lines = append(lines, l)
		}
	}
	var body *readmodel.ReviewItem
	if pv.Body != nil && pv.Body.Selected {
		if !pv.Body.CanSend {
			return nil, ErrChanged
		}
		body = pv.Body
	}
	// The replies and the resolves (design-review.md 4.3): a thread once each, and resolved
	// only when GitHub said, as the screen opened, that the viewer started it.
	var replies, resolves []readmodel.RespondItem
	seenReply, seenResolve := map[string]bool{}, map[string]bool{}
	resolve := func(it readmodel.RespondItem) error {
		if !it.CanResolve || !it.Mine || it.NodeID == "" || seenResolve[it.ThreadID] {
			return ErrChanged
		}
		seenResolve[it.ThreadID] = true
		resolves = append(resolves, it)
		return nil
	}
	for _, it := range pv.Replies {
		if it.Selected {
			if !it.CanSend || it.NodeID == "" || it.ReplyID == "" || seenReply[it.ThreadID] || seenThread[it.ThreadID] {
				return nil, ErrChanged
			}
			seenReply[it.ThreadID] = true
			replies = append(replies, it)
		}
		if it.Resolve {
			if err := resolve(it); err != nil {
				return nil, err
			}
		}
	}
	for _, it := range pv.Resolves {
		if it.Selected {
			if err := resolve(it); err != nil {
				return nil, err
			}
		}
	}
	review0 := event == outbox.EventApprove || body != nil || len(lines) > 0
	threads := len(replies) + len(resolves)
	switch {
	case len(lines) > outbox.MaxReviewLines:
		return nil, outbox.ErrTooManyLines
	case len(lines) > 0 && pv.LinesBlocked():
		return nil, ErrLinesBlocked
	case body != nil && pv.BodyBlocked():
		return nil, bodyBlockedErr(pv.PendingReview)
	case !pending && !review0 && (event != outbox.EventComment || threads == 0):
		return nil, outbox.ErrReviewEmpty
	case pending && body == nil && len(lines) == 0 && threads == 0:
		return nil, outbox.ErrNothingToSend
	case len(lines)+threads+2 > outbox.MaxReviewOps:
		return nil, outbox.ErrTooManyReviewOps
	}
	var c0 review.Change
	if err := p.store.View(ctx, func(tx ReadTx) error {
		var err error
		c0, err = tx.Change(id)
		return err
	}); err != nil {
		return nil, err
	}
	if c0.HeadOID != pv.HeadOID {
		return nil, ErrChanged
	}
	files, err := p.git.Diff(ctx, c0.BaseOID, c0.HeadOID)
	if err != nil {
		return nil, err
	}
	opIDs := make([]string, len(lines)+2)
	for i := range opIDs {
		if opIDs[i], err = p.newID(outbox.PrefixOp); err != nil {
			return nil, err
		}
	}
	tokens := make([]string, len(lines)+1)
	for i := range tokens {
		if tokens[i], err = p.token(); err != nil {
			return nil, err
		}
	}
	threadIDs := make([]string, threads)
	for i := range threadIDs {
		if threadIDs[i], err = p.newID(outbox.PrefixOp); err != nil {
			return nil, err
		}
	}
	replyTokens := make([]string, len(replies))
	for i := range replyTokens {
		if replyTokens[i], err = p.token(); err != nil {
			return nil, err
		}
	}
	approvalID, err := p.newID(outbox.PrefixApproval)
	if err != nil {
		return nil, err
	}
	return &reviewPlan{p: p, pv: pv, id: id, pending: pending, event: event, lines: lines, body: body, replies: replies,
		resolves: resolves, c0: c0, files: files, opIDs: opIDs, tokens: tokens, threadIDs: threadIDs, replyTokens: replyTokens,
		approvalID: approvalID, planIn: in}, nil
}

// build compares the screen's values with the change, its threads and drafts as they are
// now (ErrChanged when one differs) and makes the operations, writing nothing.
func (pl *reviewPlan) build(ctx context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error) {
	pv, id, pending, event, lines, body, replies, resolves := pl.pv, pl.id, pl.pending, pl.event, pl.lines, pl.body, pl.replies, pl.resolves
	p, c0, files, opIDs, tokens, threadIDs, replyTokens, approvalID, now := pl.p, pl.c0, pl.files, pl.opIDs, pl.tokens, pl.threadIDs,
		pl.replyTokens, pl.approvalID, pl.now
	var ops []outbox.Op
	var s opsState
	err := func() error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		s, err = readOps(tx, id)
		if err != nil {
			return err
		}
		if err := canReview(c, s, pv.Reapprove); err != nil {
			return err
		}
		link := review.LinkOf(c, m)
		if !samePR(p.linker, c, m, shownPR{Owner: pv.Owner, Name: pv.Name, Number: pv.Number, NodeID: pv.PRNodeID}) ||
			c.HeadOID != pv.HeadOID || c.BaseOID != c0.BaseOID {
			return ErrChanged
		}
		if pv.AsProposed() {
			if err := proposalStands(tx, pv, c, s); err != nil {
				return err
			}
		}
		// The approval ends the word of what was withdrawn: one the screen did not tell is
		// told first (#316, openspec/changes/archive/2026-12-24-withdraw-proposals design.md 6 章).
		told, err := withdrawnTold(tx, c, s.all)
		if err != nil {
			return err
		}
		for _, w := range told {
			if !slices.Contains(pv.WithdrawnTold, w) {
				return ErrChanged
			}
		}
		if err := checkSuggestionsShown(tx, c, pv.Lines); err != nil {
			return err
		}
		var rls []outbox.ReviewLine
		for _, item := range lines {
			th, err := storedThreadOf(tx, item.ThreadID)
			if err != nil || !th.IsLineDraftThread(c) || th.State == review.ThreadResolved {
				return ErrChanged
			}
			l, _, ok := reviewLineOf(th, c.HeadOID, files)
			if !ok || l.Path != item.Path || l.Side != item.Side || l.StartLine != item.StartLine || l.Line != item.Line {
				return ErrChanged
			}
			r, ok, err := tx.Reply(item.ReplyID)
			if err != nil {
				return err
			}
			sent, same, _ := sameDraft(r, ok, th.ID, c.ID, item.Body, draftBodyOf(r))
			if !same {
				return ErrChanged
			}
			l.ReplyID, l.Body = r.ID, sent
			rls = append(rls, l)
		}
		var rb *outbox.ReviewBody
		if body != nil {
			th, err := storedThreadOf(tx, body.ThreadID)
			if err != nil || th.ChangeID != c.ID || !th.IsGitHub() || th.GH.Subject != review.SubjectConversation || th.GH.Gone {
				return ErrChanged
			}
			r, ok, err := tx.Reply(body.ReplyID)
			if err != nil {
				return err
			}
			sent, same, _ := sameDraft(r, ok, th.ID, c.ID, body.Body, draftBodyOf(r))
			if !same {
				return ErrChanged
			}
			rb = &outbox.ReviewBody{ThreadID: string(th.ID), ReplyID: r.ID, Body: sent}
		}
		// A reply's and a resolve's thread: the change's review thread on GitHub, still the
		// node the screen read (its id is GitHub's, not the store's).
		ghThreadOf := func(it readmodel.RespondItem) (review.Thread, error) {
			th, err := storedThreadOf(tx, it.ThreadID)
			if err != nil || th.ChangeID != c.ID || !th.IsGitHub() || th.GH.Subject == review.SubjectConversation ||
				th.GH.Gone || th.GH.NodeID != it.NodeID {
				return th, ErrChanged
			}
			return th, nil
		}
		var rrs []outbox.ReviewReply
		for i, it := range replies {
			th, err := ghThreadOf(it)
			if err != nil {
				return err
			}
			r, ok, err := tx.Reply(it.ReplyID)
			if err != nil {
				return err
			}
			sent, same, _ := sameDraft(r, ok, th.ID, c.ID, it.Body, draftBodyOf(r))
			if !same {
				return ErrChanged
			}
			rrs = append(rrs, outbox.ReviewReply{ThreadID: string(th.ID), ThreadNodeID: it.NodeID, ReplyID: r.ID, Body: sent,
				ID: threadIDs[i], Token: replyTokens[i]})
		}
		var rss []outbox.ReviewResolve
		for i, it := range resolves {
			th, err := ghThreadOf(it)
			if err != nil {
				return err
			}
			rss = append(rss, outbox.ReviewResolve{ThreadID: string(th.ID), ThreadNodeID: it.NodeID, ID: threadIDs[len(replies)+i]})
		}
		whole := outbox.ReviewPayload{Owner: m.Owner, Name: m.Name, Number: link.Number, PRNodeID: link.NodeID, HeadOID: c.HeadOID,
			Mode: outbox.ModeSubmit}
		if pending {
			whole.Mode = outbox.ModePending
			if pv.PendingReview != nil {
				whole.PendingCommit = pv.PendingReview.CommitOID
			}
		}
		ops, err = outbox.NewReviewApproval(outbox.ReviewApproval{ChangeID: string(c.ID), ApprovalID: approvalID, By: by, At: now,
			Viewer: outbox.Viewer{ID: pv.ViewerID, Login: pv.Viewer.String()}, Whole: whole, Event: event, Body: rb, Lines: rls,
			Replies: rrs, Resolves: rss, OpIDs: opIDs, Tokens: tokens})
		return err
	}()
	return ops, s, err
}

// sendReview sends j's operation, the next of an approval to review, but for a reply to a
// thread or a resolve (sendReviewThread).
func (p *sender) sendReview(ctx context.Context, j sendJob) (bool, string, error) {
	o, s, c, m, res := j.v.Op(), j.s, j.c, j.m, j.res
	ap := o.Review
	if ap == nil {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tNoReviewPayload.In(i18n.Default())}, res)
	}
	// The look first (design.md 3.3): before the fingerprint, so that what GitHub has is
	// never sent again, whatever changed since.
	seen := j.h.look(p, ctx, j.v)
	if seen.Failed != nil {
		return p.finish(ctx, o, *seen.Failed, res)
	}
	if j.h.collate != nil {
		others, err := p.verifiedOthers(s.all, o)
		if err != nil {
			return false, "", err
		}
		// A pending review of the viewer's that appeared after the approval holds a
		// submit_review (collateSubmit).
		col := j.h.collate(o, others, seen, p.remote.Now())
		// A submit_review found in the pending review was not submitted: not recorded.
		if found := col.Recordable(); len(found) > 0 {
			if err := p.recordFound(ctx, found); err != nil {
				return false, "", err
			}
		}
		switch col.Verdict {
		case outbox.FoundIt:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Sent, Result: col.Result, Found: true}, res)
		case outbox.HoldIt:
			msg := outbox.ErrSentBefore.In(i18n.Default())
			if col.Why != "" {
				msg = col.Why
			}
			msg, err := p.heldBodyWhy(ctx, o, s.byApprov[o.ApprovalID], c, m, col.Hold, msg)
			if err != nil {
				return false, "", err
			}
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
		case outbox.WaitMore:
			return false, tLooking.In(i18n.Default()), nil
		}
	}
	// Not to a pull request whose base GitHub changed (#367), said before its head is
	// compared: GitHub may have moved both.
	if r, moved := p.baseMoved(j, seen, ap.PRNodeID); moved {
		return p.finish(ctx, o, r, res)
	}
	// The approved pull request, open, at the head reviewed (reviewTarget).
	if stop, done, msg, err := p.checkTarget(ctx, j, o, seen, ap.PRNodeID); stop {
		return done, msg, err
	}
	cur, msg, err := p.reviewNow(ctx, o, c, m)
	if err != nil {
		return false, "", err
	}
	if msg != "" {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
	}
	if outbox.ReviewDigest(o.Kind, cur, o.Viewer.ID) != o.Digest || outbox.ReviewDigest(o.Kind, *ap, o.Viewer.ID) != o.Digest {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: changedAfter(joined(outbox.ReviewChanges(o.Kind, *ap, cur)))}, res)
	}
	if stop, done, msg, err := p.checkViewer(ctx, o, res); stop {
		return done, msg, err
	}
	return p.sendNow(ctx, j, o)
}

// sendReviewThread sends j's operation, a reply to a GitHub review thread or a resolve of
// one, of an approval to review (design-review.md 4.3). A reply is looked for on GitHub
// first (design.md 3.3), so that one GitHub has is never sent again; either goes only to a
// thread of the approved pull request, and a resolve only of a thread GitHub says now the
// viewer started (design.md 0 章の 5, resolveTarget). The fingerprint is made again from
// what is there now.
func (p *sender) sendReviewThread(ctx context.Context, j sendJob) (bool, string, error) {
	o, s, c, m, res := j.v.Op(), j.s, j.c, j.m, j.res
	ap := o.Review
	if ap == nil {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tNoReviewPayload.In(i18n.Default())}, res)
	}
	seen := j.h.look(p, ctx, j.v)
	if seen.Failed != nil {
		return p.finish(ctx, o, *seen.Failed, res)
	}
	if j.h.collate != nil {
		others, err := p.verifiedOthers(s.all, o)
		if err != nil {
			return false, "", err
		}
		col := j.h.collate(o, others, seen, p.remote.Now())
		if found := col.Recordable(); len(found) > 0 {
			if err := p.recordFound(ctx, found); err != nil {
				return false, "", err
			}
		}
		switch col.Verdict {
		case outbox.FoundIt:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Sent, Result: col.Result, Found: true}, res)
		case outbox.HoldIt:
			msg := outbox.ErrSentBefore.In(i18n.Default())
			if col.Why != "" {
				msg = col.Why
			}
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
		case outbox.WaitMore:
			return false, tLooking.In(i18n.Default()), nil
		}
	}
	if r, moved := p.baseMoved(j, seen, ap.PRNodeID); moved {
		return p.finish(ctx, o, r, res)
	}
	if stop, done, msg, err := p.checkTarget(ctx, j, o, seen, ap.PRNodeID); stop {
		return done, msg, err
	}
	cur, msg, err := p.reviewNow(ctx, o, c, m)
	if err != nil {
		return false, "", err
	}
	if msg != "" {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
	}
	if outbox.ReviewDigest(o.Kind, cur, o.Viewer.ID) != o.Digest || outbox.ReviewDigest(o.Kind, *ap, o.Viewer.ID) != o.Digest {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: changedAfter(joined(outbox.ReviewChanges(o.Kind, *ap, cur)))}, res)
	}
	if stop, done, msg, err := p.checkViewer(ctx, o, res); stop {
		return done, msg, err
	}
	if j.h.doneIfResolved && seen.Resolved {
		// Resolved on GitHub already: nothing to send.
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: seen.At}}, res)
	}
	return p.sendNow(ctx, j, o)
}

// starterRecorded reports whether firstID, the first comment GitHub has now of the store's
// thread threadID of change c, is the one the store knows as its start
// (review.StarterRecorded).
func (p *sender) starterRecorded(ctx context.Context, c review.Change, threadID, firstID string) (bool, error) {
	ok := false
	err := p.store.View(ctx, func(tx ReadTx) error {
		th, err := storedThreadOf(tx, threadID)
		if err != nil || th.ChangeID != c.ID {
			return ignoreNotFound(err)
		}
		threads, err := tx.Threads(c.ID)
		if err != nil {
			return err
		}
		replies, err := tx.RepliesOfChange(c.ID)
		if err != nil {
			return err
		}
		ok = review.StarterRecorded(th, firstID, threads, replies)
		return nil
	})
	return ok, err
}

// reviewNow is o's payload with what is there now in place of what may change: the link,
// the change's head, and o's own drafts — each line's place on the head's diff and each
// draft's body as the store has them. msg says why o is held outright.
func (p *sender) reviewNow(ctx context.Context, o outbox.Op, c review.Change, m review.RepoMeta) (outbox.ReviewPayload, string, error) {
	ap := *o.Review
	cur := ap
	cur.Lines = append([]outbox.ReviewLine(nil), ap.Lines...)
	if !linkVerified(p.linker, c, m) {
		return cur, tLinkChanged.In(i18n.Default()), nil
	}
	link := review.LinkOf(c, m)
	cur.Owner, cur.Name, cur.Number, cur.PRNodeID, cur.HeadOID = link.Owner, link.Name, link.Number, link.NodeID, c.HeadOID
	var files []anchor.File
	if ap.Line != nil || len(ap.Lines) > 0 {
		var err error
		if files, err = p.git.Diff(ctx, c.BaseOID, c.HeadOID); err != nil {
			return cur, changedAfterErr(err), nil
		}
	}
	err := p.store.View(ctx, func(tx ReadTx) error {
		if o.Kind == outbox.KindReply || o.Kind == outbox.KindResolve {
			// The thread o goes to and, for a reply, its draft, as the store has them now.
			th, err := storedThreadOf(tx, o.Target)
			if err != nil || th.ChangeID != c.ID || !th.IsGitHub() || th.GH.Subject == review.SubjectConversation || th.GH.Gone {
				cur.ThreadNodeID, cur.Body = "\x00gone", ""
				return nil
			}
			cur.ThreadNodeID = th.GH.NodeID
			if o.Kind == outbox.KindResolve {
				return nil
			}
			cur.Body = ""
			r, ok, err := tx.Reply(ap.ReplyID)
			if err != nil {
				return err
			}
			if ok && r.State == review.ReplyDraft && r.ThreadID == th.ID && r.ChangeID == c.ID {
				cur.Body = draftBody(r)
			}
			return nil
		}
		lineNow := func(l outbox.ReviewLine) (outbox.ReviewLine, error) {
			gone := outbox.ReviewLine{ThreadID: l.ThreadID, ReplyID: l.ReplyID}
			th, err := storedThreadOf(tx, l.ThreadID)
			if err != nil || !th.IsLineDraftThread(c) || th.State == review.ThreadResolved {
				return gone, nil
			}
			now, _, ok := reviewLineOf(th, c.HeadOID, files)
			if !ok {
				return gone, nil
			}
			r, ok, err := tx.Reply(l.ReplyID)
			if err != nil {
				return gone, err
			}
			if !ok || r.State != review.ReplyDraft || r.ThreadID != th.ID {
				return gone, nil
			}
			now.ReplyID, now.Body = r.ID, draftBody(r)
			return now, nil
		}
		if ap.ReplyID != "" {
			cur.Body = ""
			r, ok, err := tx.Reply(ap.ReplyID)
			if err != nil {
				return err
			}
			if ok && r.State == review.ReplyDraft && r.ChangeID == c.ID {
				if th, err := tx.Thread(r.ThreadID); err == nil && th.IsGitHub() && th.GH.Subject == review.SubjectConversation &&
					(o.Kind != outbox.KindReviewBody || string(th.ID) == o.Target) {
					cur.Body = draftBody(r)
				}
			}
		}
		if ap.Line != nil {
			l, err := lineNow(*ap.Line)
			if err != nil {
				return err
			}
			cur.Line = &l
		}
		for i, l := range ap.Lines {
			var err error
			if cur.Lines[i], err = lineNow(l); err != nil {
				return err
			}
		}
		return nil
	})
	return cur, "", err
}

// recordReview records what a done operation to review made (design-review.md 3.4), in the
// transaction that records it done: its drafts posted (stacked on the pending review, but
// for a submitted review) and the local line threads resolved. own: o was sent now; else o
// was found sent by a look for another, and a draft becomes posted only when it is still
// what o sent. A reply to a GitHub thread and a resolve are recorded as those of an approval
// to respond are (the reply's draft posted, the thread answered or resolved).
func (p *sender) recordReview(ctx context.Context, tx Tx, o outbox.Op, own bool, now time.Time) error {
	ap := o.Review
	if ap == nil {
		return nil
	}
	if o.Kind == outbox.KindReply || o.Kind == outbox.KindResolve {
		x := o
		rp := ap.AsRespond()
		x.Respond = &rp
		return p.recordRespond(ctx, tx, x, own, now)
	}
	stacked := outbox.Stacked(o)
	post := func(replyID, sent string, line bool) error {
		r, ok, err := tx.Reply(replyID)
		if err != nil || !ok || r.State != review.ReplyDraft || string(r.ChangeID) != o.ChangeID {
			return err
		}
		if !own && draftBody(r) != sent {
			return nil
		}
		if _, err := tx.PostReply(review.PostedReply{ID: r.ID, ThreadID: r.ThreadID, Body: sent,
			NodeID: o.Result.NodeID, URL: o.Result.URL, OnPending: stacked}, now); err != nil {
			return err
		}
		if !line {
			return nil
		}
		th, err := tx.Thread(r.ThreadID)
		if err != nil {
			return ignoreNotFound(err)
		}
		if th.IsGitHub() || th.State == review.ThreadResolved {
			return nil
		}
		th.State, th.UpdatedAt = review.ThreadResolved, now
		return ignoreNotFound(tx.UpdateThread(th))
	}
	switch o.Kind {
	case outbox.KindSubmitReview:
		if ap.ReplyID != "" {
			if err := post(ap.ReplyID, ap.Body, false); err != nil {
				return err
			}
		}
		for _, l := range ap.Lines {
			if err := post(l.ReplyID, l.Body, true); err != nil {
				return err
			}
		}
	case outbox.KindReviewThread:
		if ap.Line != nil {
			return post(ap.Line.ReplyID, ap.Line.Body, true)
		}
	case outbox.KindReviewBody:
		return post(ap.ReplyID, ap.Body, false)
	}
	return nil
}

// recordReviewed is the end of an approval to review sent through: the change's reviewed
// head is the one the review was of. An approval of only replies and resolves is no review
// of the head (design-review.md 3.4: submit_review, or a line comment or the body stacked
// on the pending review; a pending review made only to stack replies is not).
func recordReviewed(tx Tx, o outbox.Op, now time.Time) error {
	if o.Review == nil {
		return nil
	}
	ops, err := tx.OpsOfApproval(o.ApprovalID)
	if err != nil {
		return err
	}
	reviewed := false
	for _, x := range ops {
		reviewed = reviewed || x.Kind == outbox.KindSubmitReview || x.Kind == outbox.KindReviewThread || x.Kind == outbox.KindReviewBody
	}
	if !reviewed {
		return nil
	}
	id, err := storedChange(o.ChangeID)
	if err != nil {
		return ignoreNotFound(err)
	}
	c, err := tx.Change(id)
	if err != nil {
		return ignoreNotFound(err)
	}
	c.ReviewedOID, c.UpdatedAt = o.Review.HeadOID, now
	return tx.UpdateChange(c)
}
