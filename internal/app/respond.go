package app

import (
	"context"
	"fmt"
	"regexp"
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

// Responding to a published change's review (openspec/changes/archive/2026-12-04-review-response design.md
// 5.4, 6 章, spec pr-publish): the confirmation screen (PrepareRespond) made from what the
// sync it runs read on GitHub, kept in memory; the user's approval of what it shows
// (ApproveRespond), checked against the store and git in one transaction; and the sending
// of its operations (sendRespond, from Send), each looked at on GitHub and fingerprinted
// again before it goes.

var (
	// ErrPRNotOpen is a pull request that is closed or merged.
	ErrPRNotOpen = i18n.Errorf(tPRNotOpenErr)
	// ErrGitHubAhead is GitHub's branch with commits the local one does not have.
	ErrGitHubAhead = i18n.Errorf(tGitHubAhead)
	// ErrNoRemoteBranch is a pull request whose branch is not on GitHub.
	ErrNoRemoteBranch = i18n.Errorf(tNoRemoteBranch)
	// ErrAgentTurnRespond is the screen refused while it is the agent's turn.
	ErrAgentTurnRespond = i18n.Errorf(tAgentTurnRespond)
)

// RespondRemote is what responding asks of GitHub: a part of RemoteSender (ghsync.Sender).
type RespondRemote interface {
	Look(ctx context.Context, v outbox.Verified) outbox.Seen
	// LookPR reads the pull request of v alone (found, open, its base's name now): the
	// look of a push, a review request and the pending review's making (#367).
	LookPR(ctx context.Context, v outbox.Verified) outbox.Seen
	Reply(ctx context.Context, v outbox.Verified) outbox.Report
	Resolve(ctx context.Context, v outbox.Verified) outbox.Report
	RequestReviews(ctx context.Context, v outbox.Verified) outbox.Report
	// EnsurePending finds or makes the viewer's pending review (openspec/changes/archive/2026-12-06-review-others
	// design-pending.md 2 章), with body (the approval's review body, nil none) when it makes
	// one: GitHub lets a body be put on a pending review only as it is made. ReviewBody
	// writes nothing: it finds the body by its marker, or holds it. Both read the pending
	// review on GitHub first.
	EnsurePending(ctx context.Context, v outbox.Verified, body *outbox.Verified) outbox.Report
	ReviewBody(ctx context.Context, v outbox.Verified) outbox.Report
}

// ErrPendingHasBody is the conversation's reply stacked on a pending review whose body is
// not empty (design-pending.md 4 章).
var ErrPendingHasBody = i18n.Errorf(tPendingHasBody)

// ErrPendingNoBody is a body stacked on a pending review there already whose body is empty:
// GitHub refuses to put one on it ("Could not edit a review with a missing body.").
var ErrPendingNoBody = i18n.Errorf(outbox.ErrPendingNoBody)

// bodyBlockedErr is why a body cannot be stacked on pending review pr (there already).
func bodyBlockedErr(pr *readmodel.RespondPending) error {
	if pr != nil && pr.HasBody {
		return ErrPendingHasBody
	}
	return ErrPendingNoBody
}

// WithSendMode sets how the screen to respond sends the replies at first (the settings'
// [review] send, design-pending.md 1 章): readmodel.SendPending stacks them on the pending
// review; anything else sends them at once.
func (p *Publish) WithSendMode(mode string) *Publish {
	p.sendMode = sendModeOf(mode)
	return p
}

func sendModeOf(mode string) string {
	if mode == readmodel.SendPending {
		return readmodel.SendPending
	}
	return readmodel.SendSubmit
}

// WithResponding lets the publishing use cases respond to reviews: sync reads the pull
// request for the confirmation screen.
func (p *Publish) WithResponding(sync *Sync) *Publish {
	p.sync = sync
	return p
}

// canRespond is nil when the change may get an approval to respond: published, the user's
// turn, and no operation unfinished (or, approving again, none being sent).
func canRespond(c review.Change, s opsState, again bool) error {
	if err := c.CheckOp(actor.OpApproveRespond); err != nil {
		return err
	}
	switch c.State {
	case review.StateOpen:
		return ErrNotPublished
	case review.StateClosed:
		return review.ErrChangeClosed
	}
	if c.Turn != review.TurnUser {
		return ErrAgentTurnRespond
	}
	// A rewrite not finished stops it whatever again says: its approval would discard the
	// rewrite held without a word (openspec/changes/archive/2026-12-15-pr-edit design.md 4.5).
	if editAgain, _, editSending := editOps(s); editAgain && !s.blocking && !editSending {
		return ErrEditUnfinished
	} else if editAgain || editSending {
		return ErrUnfinished
	}
	if s.blocking || (!again && s.unfinished()) {
		return ErrUnfinished
	}
	return nil
}

// oidRE is a whole commit id.
var oidRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// fixesOf are the fix commits of thread threadID a reply links to (design.md 6.3): not
// lost, whole oids, in head's history; at most outbox.MaxFixLinks.
func (p approvalLocal) fixesOf(ctx context.Context, tx ReadTx, threadID review.ThreadID, head string) ([]string, error) {
	links, err := tx.FixLinks(threadID)
	if err != nil {
		return nil, err
	}
	// Not written yet, the links the head read would make (approval show: design.md 3.1).
	links = p.plan.linksOf(threadID, links)
	var out []string
	for _, l := range links {
		if l.Lost || !oidRE.MatchString(l.OID) || len(out) >= outbox.MaxFixLinks {
			continue
		}
		ok, err := p.git.IsAncestor(ctx, l.OID, head)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, l.OID)
		}
	}
	return out, nil
}

// replyBody is what reply r of thread th sends (but the marker), linking the fix commits in
// head's history with headings in l.
func (p approvalLocal) replyBody(ctx context.Context, tx ReadTx, link review.PRLink, th review.Thread, r review.GHReply, head string, l i18n.Lang) (string, error) {
	var fixes []string
	if th.GH.Subject != review.SubjectConversation {
		var err error
		if fixes, err = p.fixesOf(ctx, tx, th.ID, head); err != nil {
			return "", err
		}
	}
	return outbox.ReplyBody(l, r.Body, link.Owner, link.Name, link.Number, fixes), nil
}

// threadLabel names a GitHub thread on the screen: its place and who began it.
func threadLabel(th review.Thread, first string) string {
	place := tConversation.In(i18n.Default())
	switch {
	case th.GH.Subject == review.SubjectConversation:
	case th.Anchor != nil && th.Anchor.Line > 0 && th.Anchor.StartLine > 0 && th.Anchor.StartLine < th.Anchor.Line:
		// A range is shown whole, and the old side told, as the lists show them (#42).
		place = fmt.Sprintf("%s:%d-%d", termsafe.Path(th.Anchor.Path), th.Anchor.StartLine, th.Anchor.Line) + leftWord(th.Anchor.Side)
	case th.Anchor != nil && th.Anchor.Line > 0:
		place = fmt.Sprintf("%s:%d", termsafe.Path(th.Anchor.Path), th.Anchor.Line) + leftWord(th.Anchor.Side)
	case th.Anchor != nil:
		place = termsafe.Path(th.Anchor.Path)
	case th.GH.Path != "":
		place = termsafe.Path(th.GH.Path)
	default:
		place = tThreadWord.In(i18n.Default())
	}
	if first != "" {
		place += " (" + termsafe.String(first) + ")"
	}
	return place
}

// leftWord is " (LEFT)" for the old side, as the TUI's lists say it; nothing for the new.
func leftWord(s anchor.Side) string {
	if s == anchor.Left {
		return " (LEFT)"
	}
	return ""
}

// PrepareRespond is the confirmation screen to respond (design.md 5.4): it syncs the pull
// request, reads the head again, asks GitHub who the token is of and where its branch is,
// and keeps what GitHub gave in the screen. again: approving again after a held or failed
// operation. It refuses, saying why, when the screen may not open.
func (p *Publish) PrepareRespond(ctx context.Context, by actor.Actor, changeRef string, again bool) (readmodel.RespondPreview, error) {
	return p.prepareRespond(ctx, by, changeRef, opening{again: again})
}

func (p *Publish) prepareRespond(ctx context.Context, by actor.Actor, changeRef string, how opening) (readmodel.RespondPreview, error) {
	var out readmodel.RespondPreview
	if err := actor.Check(by, actor.OpPrepare); err != nil {
		return out, err
	}
	if p.sync == nil {
		return out, i18n.Errorf(tNoRespondSender)
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	c, m, s, err := p.local().load(ctx, id)
	if err != nil {
		return out, err
	}
	s, again, err := how.on(s, outbox.ApprovalRespond)
	if err != nil {
		return out, err
	}
	if err := canRespond(c, s, again); err != nil {
		return out, err
	}
	if !linkVerified(p.linker, c, m) {
		return out, review.ErrLinkUnverified
	}
	if _, err := p.refresh(ctx, by, id); err != nil {
		return out, err
	}
	_, read, err := p.sync.ReadForSend(ctx, by, id)
	if err != nil {
		return out, err
	}
	return p.respondOn(ctx, id, how, read, p.remote.Viewer)
}

// askViewer asks GitHub who the token is of (RemoteReader.Viewer, or what it gave already).
type askViewer func(ctx context.Context) (outbox.Viewer, error)

// respondOn is prepareRespond on read, just read on GitHub for a send of change id.
func (p *Publish) respondOn(ctx context.Context, id review.ChangeID, how opening, read review.PRRead, ask askViewer) (readmodel.RespondPreview, error) {
	var out readmodel.RespondPreview
	if err := p.keepMine(ctx, id, read); err != nil {
		return out, err
	}
	c, m, s, err := p.local().load(ctx, id)
	if err != nil {
		return out, err
	}
	s, again, err := how.on(s, outbox.ApprovalRespond)
	if err != nil {
		return out, err
	}
	if err := canRespond(c, s, again); err != nil {
		return out, err
	}
	link := review.LinkOf(c, m)
	if !linkVerified(p.linker, c, m) || read.Snapshot.NodeID != link.NodeID || read.Snapshot.Number != link.Number {
		return out, review.ErrLinkUnverified
	}
	if read.Snapshot.State != review.PROpen {
		return out, ErrPRNotOpen
	}
	// GitHub changed the base (#367): said before the screen opens, on what was just read.
	if review.BaseDiffers(c.BaseBranch, read.Snapshot.BaseBranch) {
		return out, review.ErrBaseMoved
	}
	viewer, err := ask(ctx)
	if err != nil {
		return out, err
	}
	l, err := p.local().localRespond(ctx, c, m, s, again, read, p.remote.RemoteBranch, nil)
	if err != nil {
		return out, err
	}
	return p.completeRespond(ctx, l, c, m, read, viewer)
}

// completeRespond is the GitHub stage of the screen to respond (PrepareRespond) after its
// local stage l: the viewer, the reviewers looked up (kept in memory for the approval),
// and the failed checks as read.
func (p *Publish) completeRespond(ctx context.Context, l respondLocal, c review.Change, m review.RepoMeta,
	read review.PRRead, viewer outbox.Viewer) (readmodel.RespondPreview, error) {
	out := l.out
	out.Viewer, out.ViewerID = termsafe.TextOf(viewer.Login), viewer.ID
	out.Title = termsafe.TextOf(review.CutLinkTitle(read.RawTitle))
	cands := notViewer(l.cands, viewer.Login)
	cands = notViewer(cands, read.Snapshot.ViewerLogin)
	looked := p.lookup(ctx, m.Owner, cands)
	keys := respondCandidates(cands, looked, read, &out)
	p.keepCandidates(c.ID, viewer.Login, keys)
	if !out.Push && len(out.Replies) == 0 && len(out.Resolves) == 0 && len(keys) == 0 {
		return out, outbox.ErrNothingToSend
	}
	if w := ciWarning(read.Snapshot); w != "" {
		out.Warnings = append(out.Warnings, termsafe.TextOf(w))
	}
	return out, nil
}

// pushedCommits are the commits the push sends (GitHub's head to the local one), marked
// when they came after the head last asked to review.
func (p approvalLocal) pushedCommits(ctx context.Context, c review.Change, from, to string, out *readmodel.RespondPreview) error {
	cs, err := p.git.Commits(ctx, from, to)
	if err != nil {
		return err
	}
	since := c.StartOID
	if err := p.store.View(ctx, func(tx ReadTx) error {
		r, ok, err := tx.LastRequestedRound(c.ID)
		if ok {
			since = r.RequestedOID
		}
		return err
	}); err != nil {
		return err
	}
	out.UnreviewedOf = since
	unreviewed := map[string]bool{}
	if since != to {
		later, err := p.git.Commits(ctx, since, to)
		if err != nil {
			return err
		}
		for _, x := range later {
			unreviewed[x.OID] = true
		}
	}
	for _, x := range cs {
		u := unreviewed[x.OID]
		if u {
			out.Unreviewed++
		}
		out.Commits = append(out.Commits, readmodel.PublishCommit{OID: x.OID, Subject: termsafe.TextOf(x.Subject), Unreviewed: u})
	}
	return nil
}

// respondItems fills the replies, the resolves and the reviewers of the screen from the
// store's drafts and choices, joined to what was read on GitHub: a thread whose node id the
// reading did not have (one the store says is of this pull request but GitHub does not) is
// left out (design.md 6.2).
func (p approvalLocal) respondItems(ctx context.Context, c review.Change, link review.PRLink, read review.PRRead, head string,
	out *readmodel.RespondPreview) error {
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
		answered := map[review.ThreadID]bool{} // the threads this approval answers
		for _, th := range v.threads {
			if _, ok := live[th.ID]; ok && !th.IsGitHub() && th.IsOwnLineThread(c) {
				out.LineMemos++
			}
			if !th.IsGitHub() || th.GH.Gone {
				continue
			}
			// Every draft is on the screen (openspec/changes/archive/2026-12-17-tui-redesign design-send.md 2.1):
			// selected at first only when it is in what to send (the user's, or one taken);
			// a memo or an agent's proposal is shown out.
			r, hasReply := live[th.ID]
			if !hasReply && !th.ResolveOnSend {
				continue
			}
			conv := th.GH.Subject == review.SubjectConversation
			var gt review.GHThreadRead
			if !conv {
				var ok bool
				if gt, ok = byNode[th.GH.NodeID]; !ok || th.GH.NodeID == "" {
					out.Unshown++
					continue
				}
			}
			first := ""
			for _, cm := range v.comments[th.ID] {
				if cm.IsGitHub() {
					first = review.LoginOf(cm.Author)
					break
				}
			}
			// Resolved only when the viewer started the thread, as GitHub's reading says (the
			// store's choice may have been written by another process, design.md 5.3).
			// And only when that first comment is the one the store recorded as the thread's
			// start (review.StarterRecorded): else it is not the viewer's for the approval
			// either.
			started := !conv && gt.StartedBy(read.Snapshot.ViewerLogin)
			recorded := !conv && review.StarterRecorded(th, gt.FirstCommentID, v.threads, replies)
			mine := started && recorded
			item := readmodel.RespondItem{ThreadID: string(th.ID), NodeID: gt.NodeID, Label: termsafe.TextOf(threadLabel(th, first)),
				CanResolve: !conv && gt.CanResolve && !gt.Resolved && mine, Mine: mine}
			if hasReply {
				item.Kind, item.ReplyID = string(outbox.KindReply), r.ID
				if conv {
					item.Kind = string(outbox.KindComment)
				}
				item.WrittenBy, item.AuthorKind = termsafe.TextOf(string(r.WrittenBy)), string(r.WrittenBy.Kind())
				body, err := p.replyBody(ctx, tx, link, th, r, head, i18n.Default())
				if err != nil {
					return err
				}
				item.Body, item.Hidden = termsafe.TextOf(body), termsafe.TextsOf(review.HiddenParts(body))
				item.CanSend = conv || gt.CanReply
				if !item.CanSend {
					item.Why = termsafe.TextOf(tCannotReply.In(i18n.Default()))
				} else if why := cannotGoAsShown(body); why != nil {
					item.CanSend, item.Why = false, termsafe.ErrorText(why)
				}
				item.Memo, item.Proposal = r.Memo, r.IsProposal()
				item.Selected = item.CanSend && r.Picked
				if r.Picked {
					item.Resolve = th.ResolveOnSend && item.CanResolve
				}
				out.Replies = append(out.Replies, item)
				if item.Selected {
					answered[th.ID] = true
				}
				if r.Picked || !th.ResolveOnSend {
					continue
				}
				// A draft not in what to send leaves the thread's resolve a row of its own, as
				// before (put the reply in with space; the resolve goes all the same).
				item = readmodel.RespondItem{ThreadID: item.ThreadID, NodeID: item.NodeID, Label: item.Label,
					CanResolve: item.CanResolve, Mine: item.Mine}
			}
			item.Kind = string(outbox.KindResolve)
			item.CanSend = item.CanResolve
			switch {
			case item.CanSend:
			case conv:
				item.Why = termsafe.TextOf(tCannotResolveCv.In(i18n.Default()))
			case !started:
				item.Why = termsafe.ErrorText(review.ErrNotStarter)
			case !recorded:
				item.Why = termsafe.ErrorText(review.ErrStarterUnknown)
			default:
				item.Why = termsafe.TextOf(tCannotResolve.In(i18n.Default()))
			}
			item.Selected = item.CanSend
			out.Resolves = append(out.Resolves, item)
			if item.Selected {
				answered[th.ID] = true
			}
		}
		// Who may be asked again: the repository's people whose latest review asked for
		// changes or commented, not asked now; chosen at first only when none of their
		// threads is left unanswered (design.md 5.4).
		left := 0
		for _, r := range read.Snapshot.Reviewers {
			if !r.Insider || r.Requested || r.ID == "" || (r.State != "CHANGES_REQUESTED" && r.State != "COMMENTED") {
				continue
			}
			if strings.EqualFold(r.Login, read.Snapshot.ViewerLogin) {
				continue
			}
			n := 0
			for _, th := range v.threads {
				if !th.IsGitHub() || th.GH.Gone || th.State == review.ThreadResolved || answered[th.ID] ||
					th.GH.Subject == review.SubjectConversation {
					continue
				}
				for _, cm := range v.comments[th.ID] {
					if cm.IsGitHub() && strings.EqualFold(review.LoginOf(cm.Author), r.Login) {
						n++
						break
					}
				}
			}
			out.Reviewers = append(out.Reviewers, readmodel.RespondReviewer{ID: r.ID, Login: termsafe.TextOf(r.Login),
				State: r.State, Selected: n == 0, Left: n})
		}
		for _, th := range v.threads {
			if th.IsGitHub() && !th.GH.Gone && th.State != review.ThreadResolved && !answered[th.ID] &&
				th.GH.Subject != review.SubjectConversation {
				left++
			}
		}
		if left > 0 {
			out.Warnings = append(out.Warnings, termsafe.TextOf(tThreadsLeft.N(i18n.Default(), left, left)))
		}
		if out.Unshown > 0 {
			out.Warnings = append(out.Warnings, termsafe.TextOf(tRespondUnshown.N(i18n.Default(), out.Unshown, out.Unshown)))
		}
		return nil
	})
}

// ApproveRespond queues what the confirmation screen to respond showed and the user kept
// selected (spec: 返信の承認は内容に結ぶ): in one transaction, the screen's values (GitHub's,
// as read when it opened) are compared with the store and git as they are now — the link's
// signature, the drafts' threads and bodies, the head, the push URL and what runs on push
// — and ErrChanged is returned when one differs. Only the TUI's user approves (archtest).
func (p *Publish) ApproveRespond(ctx context.Context, by actor.Actor, pv readmodel.RespondPreview) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveInTUI); err != nil {
		return nil, err
	}
	pl, err := p.planRespond(ctx, pv, planIn{now: p.now()})
	if err != nil {
		return nil, err
	}
	return p.core().queue(ctx, by, pl, nil)
}

// respondWant is one operation an approval to respond asks for: the screen's item and the
// operation's kind.
type respondWant struct {
	item readmodel.RespondItem
	kind outbox.Kind
}

// respondPlan is an approval to respond, checked before its transaction.
type respondPlan struct {
	p                 *Publish
	pv                readmodel.RespondPreview
	id                review.ChangeID
	pending           bool
	wants             []respondWant
	picked            []readmodel.RespondReviewer
	ids, tokens       []string
	pushID, pendingID string
	planIn
}

func (pl *respondPlan) at() time.Time { return pl.now }

func (pl *respondPlan) screen() (review.ChangeID, string) { return pl.id, readmodel.ScreenRespond }

// pushes reports whether the approval pushes: the screen has a push the user left in.
func (pl *respondPlan) pushes() bool { return pl.pv.Push && !pl.pv.PushOff }

// ErrNeedsPush is a reply that links to a commit GitHub has only after the push the user
// took out: it goes with the push.
var ErrNeedsPush = i18n.Errorf(tNeedsPush)

// planRespond checks pv before the transaction and makes the new operations' ids.
func (p *Publish) planRespond(ctx context.Context, pv readmodel.RespondPreview, in planIn) (*respondPlan, error) {
	if n := pv.Ops(); n > outbox.MaxRespondOps {
		return nil, outbox.ErrTooManyOps
	}
	// The push is taken out only where each thing is approved by itself (ApproveAll's list).
	if pv.PushOff && (!in.together || !pv.Push) {
		return nil, ErrChanged
	}
	id, err := p.changeID(ctx, pv.ChangeID)
	if err != nil {
		return nil, err
	}
	if pv.ViewerID == "" || pv.PRNodeID == "" {
		return nil, ErrChanged
	}
	if pv.SendMode != "" && pv.SendMode != readmodel.SendSubmit && pv.SendMode != readmodel.SendPending {
		return nil, ErrChanged
	}
	pending := pv.IsPending()
	if pv.SubmitBlocked() {
		// A reply sent at once would go to the viewer's pending review (GitHub adds a reply
		// without a review's id to it), as the review of another person's pull request.
		return nil, ErrPendingExists
	}
	type want = respondWant
	var wants []want
	// A thread's reply goes once, and it is resolved once (as a review's, planReview): the
	// screen's values are not trusted to hold each once.
	seenReply, seenResolve := map[string]bool{}, map[string]bool{}
	for _, r := range pv.Replies {
		if !r.Selected {
			continue
		}
		if !r.CanSend || seenReply[r.ThreadID] {
			return nil, ErrChanged
		}
		seenReply[r.ThreadID] = true
		k := outbox.Kind(r.Kind)
		if k == outbox.KindComment && pending {
			// The conversation's reply is the pending review's body (design-pending.md 3 章).
			if pv.BodyBlocked() {
				return nil, bodyBlockedErr(pv.PendingReview)
			}
			k = outbox.KindReviewBody
		}
		wants = append(wants, want{r, k})
		if r.Resolve {
			if !r.CanResolve {
				return nil, ErrChanged
			}
			seenResolve[r.ThreadID] = true // (the first of the thread: its reply goes once)
			wants = append(wants, want{r, outbox.KindResolve})
		}
	}
	for _, r := range pv.Resolves {
		if r.Selected {
			if !r.CanSend || seenResolve[r.ThreadID] {
				return nil, ErrChanged
			}
			seenResolve[r.ThreadID] = true
			wants = append(wants, want{r, outbox.KindResolve})
		}
	}
	var picked []readmodel.RespondReviewer
	for _, r := range pv.Reviewers {
		if r.Selected {
			picked = append(picked, r)
		}
	}
	if len(picked) > maxReviewers {
		return nil, i18n.Errorf(tTooManyReviewers, maxReviewers)
	}
	// Only a thread the screen read on GitHub as the viewer's is resolved, whatever the
	// values handed back say (決めたこと 7).
	for _, w := range wants {
		if w.kind == outbox.KindResolve && !p.isMine(string(id), w.item.NodeID) {
			return nil, ErrChanged
		}
	}
	ids := make([]string, len(wants)+2) // the approval, the request, then each of wants
	for i := range ids {
		prefix := outbox.PrefixOp
		if i == 0 {
			prefix = outbox.PrefixApproval
		}
		if ids[i], err = p.newID(prefix); err != nil {
			return nil, err
		}
	}
	tokens := make([]string, len(wants))
	for i := range tokens {
		if tokens[i], err = p.token(); err != nil {
			return nil, err
		}
	}
	pushID, err := p.newID(outbox.PrefixOp)
	if err != nil {
		return nil, err
	}
	pendingID, err := p.newID(outbox.PrefixOp)
	if err != nil {
		return nil, err
	}
	return &respondPlan{p: p, pv: pv, id: id, pending: pending, wants: wants, picked: picked, ids: ids, tokens: tokens,
		pushID: pushID, pendingID: pendingID, planIn: in}, nil
}

// build compares the screen's values with the change, its threads and replies and git as
// they are now (ErrChanged when one differs) and makes the operations, writing nothing.
func (pl *respondPlan) build(ctx context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error) {
	p, pv, id, pending, wants, picked, ids, tokens, now := pl.p, pl.pv, pl.id, pl.pending, pl.wants, pl.picked, pl.ids, pl.tokens, pl.now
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
		if pl.together {
			if s, err = s.together(outbox.ApprovalRespond); err != nil {
				return err
			}
		}
		if err := canRespond(c, s, pv.Reapprove); err != nil {
			return err
		}
		link := review.LinkOf(c, m)
		if !samePR(p.linker, c, m, shownPR{Owner: pv.Owner, Name: pv.Name, Number: pv.Number, NodeID: pv.PRNodeID}) ||
			c.HeadBranch != pv.Head.String() {
			return ErrChanged
		}
		// git is read inside the transaction: nothing else writes the store meanwhile, and
		// these reads are local and quick.
		pushURL, err := p.git.PushURL(ctx, m.Remote, m.Owner, m.Name)
		if err != nil || pushURL != pv.PushURL.String() {
			return ErrChanged
		}
		local, err := p.git.BranchOID(ctx, c.HeadBranch)
		if err != nil {
			return ErrChanged
		}
		// The accepted fix (@f) is what is pushed: the one the screen showed, checked again.
		fx, err := fixToPushTx(ctx, p.fix, tx, c, m)
		if err != nil {
			return err
		}
		if fx != nil && pv.Fix == nil && fx.req.HeadOID != pv.GitHubOID {
			// Pushed already, as the screen found it (else the screen was of another state).
			pushed, err := fixPushed(ctx, p.git, fx.info.OID, pv.GitHubOID)
			if err != nil {
				return err
			}
			if pushed {
				fx = nil
			}
		}
		if (fx == nil) != (pv.Fix == nil) || (fx != nil && (fx.req.ID != pv.Fix.Request || fx.info.OID != pv.Fix.OID ||
			fx.req.HeadOID != pv.GitHubOID)) {
			return ErrChanged
		}
		branch := local
		if fx != nil {
			local = fx.info.OID
		}
		if local != pv.LocalOID || pv.Push != (pv.GitHubOID != local) {
			return ErrChanged
		}
		push := pl.pushes()
		whole := outbox.RespondPayload{Owner: m.Owner, Name: m.Name, Number: link.Number, PRNodeID: link.NodeID,
			PushURL: pushURL, Remote: m.Remote, Branch: c.HeadBranch, HeadOID: local, GitHubOID: pv.GitHubOID, Push: push,
			Lang: outbox.BodyLang(i18n.Default())}
		switch {
		case pv.PushOff:
			// The push taken out, the head approved is the branch's as it is here, which the
			// send compares; the fix waits for its push.
			whole.HeadOID = branch
		case fx != nil:
			whole.FixRequest, whole.FixCommits = fx.req.ID, fx.info.CommitOIDs()
		}
		if pending {
			whole.Mode = outbox.ModePending
			if pv.PendingReview != nil {
				whole.PendingCommit = pv.PendingReview.CommitOID
			}
		}
		if push {
			runs, err := p.git.PushRuns(ctx, m.Remote)
			if err != nil {
				// The screen read them: git's settings changed since (#43).
				return changedBy(pushRunsWhat, err)
			}
			if len(runs) > readmodel.MaxPushRuns {
				return ErrTooManyPushRuns
			}
			if whole.PushRuns = outbox.PushRunsDigest(runs); whole.PushRuns != pv.PushRunsOf {
				return ErrChanged
			}
		}
		var rops []outbox.RespondOp
		for i, w := range wants {
			th, err := storedThreadOf(tx, w.item.ThreadID)
			if err != nil || th.ChangeID != c.ID || !th.IsGitHub() || th.GH.Gone {
				return ErrChanged
			}
			conv := th.GH.Subject == review.SubjectConversation
			if conv != (w.item.NodeID == "") || (!conv && th.GH.NodeID != w.item.NodeID) {
				return ErrChanged
			}
			op := outbox.RespondOp{Kind: w.kind, Target: string(th.ID), ID: ids[i+2], ThreadNodeID: w.item.NodeID}
			switch w.kind {
			case outbox.KindReply, outbox.KindComment, outbox.KindReviewBody:
				if conv != (w.kind == outbox.KindComment || w.kind == outbox.KindReviewBody) {
					return ErrChanged
				}
				r, ok, err := tx.Reply(w.item.ReplyID)
				if err != nil {
					return err
				}
				// The body is made after the draft is seen to be the one shown: it reads git.
				sent, same, err := sameDraft(r, ok, th.ID, c.ID, w.item.Body, func() (string, error) {
					return p.local().replyBody(ctx, tx, link, th, r, local, i18n.Default())
				})
				if err != nil {
					return err
				}
				if !same {
					return ErrChanged
				}
				if pv.PushOff && !conv {
					if err := p.linksOnGitHub(ctx, tx, th.ID, local, pv.GitHubOID); err != nil {
						return err
					}
				}
				op.ReplyID, op.Body, op.Token = r.ID, sent, tokens[i]
			case outbox.KindResolve:
				if conv {
					return ErrChanged
				}
			default:
				return ErrChanged
			}
			rops = append(rops, op)
		}
		// Only who the screen showed as ones that may be asked, with the same id and name
		// (request-reviewers design.md 4.4).
		var users []outbox.Reviewer
		var teams []outbox.TeamReviewer
		for _, r := range picked {
			if r.Requested {
				return ErrPickedUnknown
			}
			// The name asked is one kept when the screen was made: checkPicked refuses any other.
			login := r.Login.String()
			if err := p.checkPicked(string(id), m.Owner, r.Team, r.ID, login); err != nil {
				return err
			}
			if r.Team {
				teams = append(teams, outbox.TeamReviewer{ID: r.ID, Slug: login})
			} else {
				users = append(users, outbox.Reviewer{ID: r.ID, Login: login})
			}
		}
		if len(users)+len(teams) > 0 {
			rops = append(rops, outbox.RespondOp{Kind: outbox.KindRequest, ID: ids[1], Reviewers: users, Teams: teams})
		}
		ops, err = outbox.NewRespondApproval(outbox.RespondApproval{ChangeID: string(c.ID), ApprovalID: ids[0], By: by, At: now,
			Viewer: outbox.Viewer{ID: pv.ViewerID, Login: pv.Viewer.String()}, Whole: whole, PushID: pl.pushID, PendingID: pl.pendingID, Ops: rops})
		return err
	}()
	return ops, s, err
}

// linksOnGitHub is ErrNeedsPush when the reply to thread th links, on head, to a commit that
// is not in gh, GitHub's head: nobody could open the link.
func (p *Publish) linksOnGitHub(ctx context.Context, tx ReadTx, th review.ThreadID, head, gh string) error {
	fixes, err := p.local().fixesOf(ctx, tx, th, head)
	if err != nil {
		return err
	}
	for _, oid := range fixes {
		if there, err := fixPushed(ctx, p.git, oid, gh); err != nil {
			return err
		} else if !there {
			return ErrNeedsPush
		}
	}
	return nil
}

// maxReviewers is how many people one approval asks to review (GitHub's request takes
// that many).
const maxReviewers = 50

// replyInFlight reports whether an operation sending reply r is not finished (design.md
// 4.4: a reply being sent may not change): pending or sending, or to be looked for and not
// discarded.
func replyInFlight(tx ReadTx, r review.GHReply) (bool, error) {
	ops, err := tx.OpsOfChange(r.ChangeID)
	if err != nil {
		return false, err
	}
	for _, o := range ops {
		if !outbox.InFlight(o) {
			continue
		}
		for _, id := range o.Drafts() {
			if id == r.ID {
				return true, nil
			}
		}
	}
	return false, nil
}
