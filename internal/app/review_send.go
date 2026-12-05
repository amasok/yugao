package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Sending the review of another person's pull request (openspec/changes/review-others
// design.md 3 章, design-review.md 2・3 章): the confirmation screen (PrepareReview) made from
// what the sync it runs read on GitHub, kept in memory; the user's approval of what it
// shows, with the kind of review only the user picks (ApproveReview); and the sending of its
// operations (sendReview, from Send), each looked for on GitHub and fingerprinted again
// before it goes. Nothing here is reachable from an agent's entry (archtest).

// ReviewRemote is what sending a review asks of GitHub besides Remote (ghsync.Sender).
type ReviewRemote interface {
	LookReview(ctx context.Context, o outbox.Op) outbox.Seen
	SubmitReview(ctx context.Context, o outbox.Op) outbox.Report
	AddReviewThread(ctx context.Context, o outbox.Op) outbox.Report
}

var (
	// ErrTheirsPushed is the screen refused when GitHub's head is not the one fetched.
	ErrTheirsPushed = errors.New("GitHub の PR に新しい push があります。F で取ってきてから S で開いてください")
	// ErrPendingExists is a review to make and submit while the viewer has a pending one.
	ErrPendingExists = errors.New("GitHub に下書きのレビューがあります。p で積むに切り替えるか、GitHub で Submit か削除をしてから")
	// ErrLinesBlocked is a line comment stacked on a pending review of another commit.
	ErrLinesBlocked = errors.New("GitHub の下書きのレビューは古いコミットのものです。行のコメントを外すか、GitHub で Submit か削除をしてから")
)

// Why an operation to review is held.
const msgAuthorPushed = "作者が push しました。もう一度 S で開いてください"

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
	return termsafe.Visible(p) + " (" + side + ")"
}

// reviewLineOf is where the line draft of thread th goes on the diff of head (files): its
// place now, checked to be in the diff (ADR 0105); ok false, with why, when it cannot go.
func reviewLineOf(th review.Thread, head string, files []anchor.File) (outbox.ReviewLine, string, bool) {
	if th.Anchor == nil || th.Current == nil || th.Outdated {
		return outbox.ReviewLine{}, "位置が差分の外になりました", false
	}
	cur := th.Current
	a := anchor.Anchor{Path: cur.Path, Side: th.Anchor.Side, StartLine: cur.StartLine, Line: cur.Line, CommitOID: head}
	if a.StartLine == 0 {
		a.StartLine = a.Line
	}
	if err := anchor.Validate(a, files); err != nil {
		return outbox.ReviewLine{}, "位置が差分の外になりました", false
	}
	l := outbox.ReviewLine{ThreadID: th.ID, Path: cur.Path, Side: string(a.Side), StartLine: a.StartLine, Line: a.Line}
	if l.StartLine == l.Line {
		l.StartLine = 0
	}
	return l, "", true
}

// draftBody is what draft r sends but the marker: its body without what reads as a marker.
func draftBody(r review.GHReply) string { return outbox.ReplyBody(r.Body, "", "", 0, nil) }

// PrepareReview is the confirmation screen to send the review of another person's pull
// request (design-review.md 2 章): it syncs the pull request (which fetches a new head),
// asks GitHub who the token is of, and keeps what GitHub gave in the screen. again: approving
// again after a held or failed operation. It refuses, saying why, when the screen may not
// open.
func (p *Publish) PrepareReview(ctx context.Context, by actor.Actor, changeRef string, again bool) (readmodel.ReviewPreview, error) {
	var out readmodel.ReviewPreview
	if err := actor.Check(by, actor.OpApproveReview); err != nil {
		return out, err
	}
	if p.sync == nil {
		return out, errors.New("レビューを送る仕組みがありません")
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	c, m, s, err := p.load(ctx, id)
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
	if c, m, s, err = p.load(ctx, id); err != nil {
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
	if read.Snapshot.HeadOID != c.HeadOID {
		return out, ErrTheirsPushed
	}
	viewer, err := p.remote.Viewer(ctx)
	if err != nil {
		return out, err
	}
	files, err := p.git.Diff(ctx, c.BaseOID, c.HeadOID)
	if err != nil {
		return out, err
	}
	out = readmodel.ReviewPreview{ChangeID: c.ID, Repo: termsafe.String(m.Repo()), Owner: m.Owner, Name: m.Name, Number: link.Number,
		PRNodeID: link.NodeID, Title: termsafe.String(c.Title), Viewer: termsafe.String(viewer.Login), ViewerID: viewer.ID,
		HeadOID: c.HeadOID, SendMode: sendModeOf(p.sendMode), Event: readmodel.ReviewComment, Lines: []readmodel.ReviewItem{},
		Warnings: []string{}, Reapprove: again}
	if read.Theirs != nil {
		out.Author = termsafe.String(read.Theirs.Author.Login)
	}
	if pr := read.Pending; pr != nil {
		out.PendingReview = &readmodel.RespondPending{NodeID: pr.NodeID, CommitOID: pr.CommitOID, Comments: pr.Comments,
			HasBody: pr.HasBody}
	}
	err = p.store.View(ctx, func(tx Tx) error {
		ths, err := tx.Threads(c.ID)
		if err != nil {
			return err
		}
		replies, err := tx.RepliesOfChange(c.ID)
		if err != nil {
			return err
		}
		live := map[string]review.GHReply{}
		for _, r := range replies {
			if r.State == review.ReplyDraft && r.ChangeID == c.ID {
				live[r.ThreadID] = r
			}
		}
		picked := 0
		for _, th := range ths {
			r, ok := live[th.ID]
			if !ok {
				continue
			}
			body := draftBody(r)
			item := readmodel.ReviewItem{ThreadID: th.ID, ReplyID: r.ID, WrittenBy: termsafe.String(string(r.WrittenBy)),
				AuthorKind: string(r.WrittenBy.Kind()), Body: body, Hidden: review.HiddenParts(body), CanSend: true}
			if outbox.CheckSent(body) != nil {
				item.CanSend, item.Why = false, outbox.ErrBodyTooLong.Error()
			}
			switch {
			case th.IsGitHub() && th.GH.Subject == review.SubjectConversation && !th.GH.Gone:
				item.Label = "本文"
				item.Selected = item.CanSend && r.Picked
				b := item
				out.Body = &b
			case th.IsLineDraftThread(c) && th.State != review.ThreadResolved:
				l, why, ok := reviewLineOf(th, c.HeadOID, files)
				if th.Anchor != nil {
					item.Label = linePlace(th.Anchor.Path, string(th.Anchor.Side), th.Anchor.StartLine, th.Anchor.Line)
				}
				if ok {
					item.Path, item.Side, item.StartLine, item.Line = l.Path, l.Side, l.StartLine, l.Line
					item.Label = linePlace(l.Path, l.Side, l.StartLine, l.Line)
				} else if item.CanSend {
					item.CanSend, item.Why = false, why
				}
				item.Selected = item.CanSend && r.Picked && picked < outbox.MaxReviewLines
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
	if n := len(out.Lines); n > outbox.MaxReviewLines {
		out.Warnings = append(out.Warnings, fmt.Sprintf("行のコメントは一度に %d までです (下書きは %d)", outbox.MaxReviewLines, n))
	}
	if out.PendingReview != nil {
		out.Warnings = append(out.Warnings, fmt.Sprintf("GitHub に下書きのレビューがあります (コメント %d 件)", out.PendingReview.Comments))
	}
	return out, nil
}

// ApproveReview queues the review the confirmation screen showed, with the kind and the
// drafts the user kept selected (design-review.md 2 章): in one transaction, the screen's
// values are compared with the store and git as they are now — the link's signature, the
// head, each draft's thread, place and body — and ErrChanged is returned when one differs.
// Only the TUI's user approves (archtest), and only the user picks the kind.
func (p *Publish) ApproveReview(ctx context.Context, by actor.Actor, pv readmodel.ReviewPreview) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveReview); err != nil {
		return nil, err
	}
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
	switch {
	case len(lines) > outbox.MaxReviewLines:
		return nil, outbox.ErrTooManyLines
	case len(lines) > 0 && pv.LinesBlocked():
		return nil, ErrLinesBlocked
	case body != nil && pv.BodyBlocked():
		return nil, ErrPendingHasBody
	case !pending && event != outbox.EventApprove && body == nil && len(lines) == 0:
		return nil, outbox.ErrReviewEmpty
	case pending && body == nil && len(lines) == 0:
		return nil, outbox.ErrNothingToSend
	}
	var c0 review.Change
	if err := p.store.View(ctx, func(tx Tx) error {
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
	approvalID, err := p.newID(outbox.PrefixApproval)
	if err != nil {
		return nil, err
	}
	now := p.now()
	var ops []outbox.Op
	err = p.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		s, err := readOps(tx, id)
		if err != nil {
			return err
		}
		if err := canReview(c, s, pv.Reapprove); err != nil {
			return err
		}
		link := review.LinkOf(c, m)
		if !linkVerified(p.linker, c, m) || !strings.EqualFold(link.Owner, pv.Owner) || !strings.EqualFold(link.Name, pv.Name) ||
			link.Number != pv.Number || link.NodeID != pv.PRNodeID || c.HeadOID != pv.HeadOID || c.BaseOID != c0.BaseOID {
			return ErrChanged
		}
		var rls []outbox.ReviewLine
		for _, item := range lines {
			th, err := tx.Thread(item.ThreadID)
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
			if !ok || r.State != review.ReplyDraft || r.ThreadID != th.ID || r.ChangeID != c.ID || draftBody(r) != item.Body {
				return ErrChanged
			}
			l.ReplyID, l.Body = r.ID, item.Body
			rls = append(rls, l)
		}
		var rb *outbox.ReviewBody
		if body != nil {
			th, err := tx.Thread(body.ThreadID)
			if err != nil || th.ChangeID != c.ID || !th.IsGitHub() || th.GH.Subject != review.SubjectConversation || th.GH.Gone {
				return ErrChanged
			}
			r, ok, err := tx.Reply(body.ReplyID)
			if err != nil {
				return err
			}
			if !ok || r.State != review.ReplyDraft || r.ThreadID != th.ID || r.ChangeID != c.ID || draftBody(r) != body.Body {
				return ErrChanged
			}
			rb = &outbox.ReviewBody{ThreadID: th.ID, ReplyID: r.ID, Body: body.Body}
		}
		whole := outbox.ReviewPayload{Owner: m.Owner, Name: m.Name, Number: link.Number, PRNodeID: link.NodeID, HeadOID: c.HeadOID,
			Mode: outbox.ModeSubmit}
		if pending {
			whole.Mode = outbox.ModePending
			if pv.PendingReview != nil {
				whole.PendingCommit = pv.PendingReview.CommitOID
			}
		}
		for _, o := range s.all {
			if o.State == outbox.Held || o.State == outbox.Failed || o.State == outbox.Pending {
				// Revoked first: should the transaction fail, the approval is held, not sent.
				if err := p.signer.Revoke(o.ApprovalID); err != nil {
					return err
				}
				if err := o.Discard(now); err != nil {
					return err
				}
				if err := tx.UpdateOp(o); err != nil {
					return err
				}
			}
		}
		ops, err = outbox.NewReviewApproval(outbox.ReviewApproval{ChangeID: c.ID, ApprovalID: approvalID, By: by, At: now,
			Viewer: outbox.Viewer{ID: pv.ViewerID, Login: pv.Viewer}, Whole: whole, Event: event, Body: rb, Lines: rls,
			OpIDs: opIDs, Tokens: tokens})
		if err != nil {
			return err
		}
		for i := range ops {
			if ops[i].Signature, err = p.signer.Sign(outbox.SignedMessage(ops[i])); err != nil {
				return err
			}
		}
		for _, o := range ops {
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	})
	return ops, err
}

// sendReview sends o, the next operation of an approval to review.
func (p *Publish) sendReview(ctx context.Context, o outbox.Op, s opsState, c review.Change, m review.RepoMeta,
	res *readmodel.SendResult) (bool, string, error) {
	ap := o.Review
	if ap == nil {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: "レビューの中身がありません"}, res)
	}
	switch o.Kind {
	case outbox.KindSubmitReview, outbox.KindPendingReview, outbox.KindReviewThread, outbox.KindReviewBody:
	default:
		// The replies and the resolves of another person's pull request are stage 4's.
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: "この種類の操作はまだ送れません"}, res)
	}
	// The look first (design.md 3.3): before the fingerprint, so that what GitHub has is
	// never sent again, whatever changed since.
	seen := p.remote.LookReview(ctx, o)
	if seen.Failed != nil {
		return p.finish(ctx, o, *seen.Failed, res)
	}
	marked := o.Kind != outbox.KindPendingReview
	if marked {
		others, err := p.verifiedOthers(s.all, o)
		if err != nil {
			return false, "", err
		}
		var col outbox.Collation
		switch o.Kind {
		case outbox.KindSubmitReview:
			col = outbox.CollateSubmit(o, others, seen.Comments, seen.Pending, p.remote.Now())
		case outbox.KindReviewBody:
			col = outbox.CollateBody(o, others, seen.Pending, seen.Comments, p.remote.Now())
		default:
			col = outbox.Collate(o, others, seen.Comments, p.remote.Now())
		}
		// A submit_review found in the pending review was not submitted: not recorded.
		if found := col.Recordable(); len(found) > 0 {
			if err := p.recordFound(ctx, found); err != nil {
				return false, "", err
			}
		}
		// A pending review of the viewer's appeared after the approval (made in the browser):
		// GitHub allows one, so the review is held, not failed (design-review.md 3.3).
		if o.Kind == outbox.KindSubmitReview && col.Verdict == outbox.SendNow && seen.Pending != nil {
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: ErrPendingExists.Error()}, res)
		}
		switch col.Verdict {
		case outbox.FoundIt:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Sent, Result: col.Result, Found: true}, res)
		case outbox.HoldIt:
			msg := outbox.ErrSentBefore
			if col.Why != "" {
				msg = col.Why
			}
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
		case outbox.WaitMore:
			return false, msgLooking, nil
		}
	}
	switch {
	case !seen.Found || seen.PullRequestID != ap.PRNodeID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msgNotThisPR}, res)
	case !seen.Open:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: msgPRNotOpen}, res)
	case seen.HeadOID != ap.HeadOID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msgAuthorPushed}, res)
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
			Message: msgChangedAfter + strings.Join(outbox.ReviewChanges(o.Kind, *ap, cur), "、")}, res)
	}
	viewer, err := p.remote.Viewer(ctx)
	switch {
	case err != nil:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.NotSent, Message: termsafe.String(err.Error())}, res)
	case viewer.ID != o.Viewer.ID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: termsafe.String("GitHub のアカウントが承認したときと違います (@" + o.Viewer.Login + " → @" + viewer.Login + ")")}, res)
	}
	if handled, done, msg, err := p.begin(ctx, &o, marked, res); handled {
		return done, msg, err
	}
	var r outbox.Report
	switch o.Kind {
	case outbox.KindSubmitReview:
		r = p.remote.SubmitReview(ctx, o)
	case outbox.KindPendingReview:
		r = p.remote.EnsurePending(ctx, o)
	case outbox.KindReviewThread:
		r = p.remote.AddReviewThread(ctx, o)
	case outbox.KindReviewBody:
		r = p.remote.ReviewBody(ctx, o)
	}
	return p.finish(ctx, o, r, res)
}

// reviewNow is o's payload with what is there now in place of what may change: the link,
// the change's head, and o's own drafts — each line's place on the head's diff and each
// draft's body as the store has them. msg says why o is held outright.
func (p *Publish) reviewNow(ctx context.Context, o outbox.Op, c review.Change, m review.RepoMeta) (outbox.ReviewPayload, string, error) {
	ap := *o.Review
	cur := ap
	cur.Lines = append([]outbox.ReviewLine(nil), ap.Lines...)
	if !linkVerified(p.linker, c, m) {
		return cur, msgLinkChanged, nil
	}
	link := review.LinkOf(c, m)
	cur.Owner, cur.Name, cur.Number, cur.PRNodeID, cur.HeadOID = link.Owner, link.Name, link.Number, link.NodeID, c.HeadOID
	var files []anchor.File
	if ap.Line != nil || len(ap.Lines) > 0 {
		var err error
		if files, err = p.git.Diff(ctx, c.BaseOID, c.HeadOID); err != nil {
			return cur, termsafe.String(msgChangedAfter + err.Error()), nil
		}
	}
	err := p.store.View(ctx, func(tx Tx) error {
		lineNow := func(l outbox.ReviewLine) (outbox.ReviewLine, error) {
			gone := outbox.ReviewLine{ThreadID: l.ThreadID, ReplyID: l.ReplyID}
			th, err := tx.Thread(l.ThreadID)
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
					(o.Kind != outbox.KindReviewBody || th.ID == o.Target) {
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
// what o sent.
func (p *Publish) recordReview(tx Tx, o outbox.Op, own bool, now time.Time) error {
	ap := o.Review
	if ap == nil {
		return nil
	}
	stacked := o.Kind != outbox.KindSubmitReview
	post := func(replyID, sent string, line bool) error {
		r, ok, err := tx.Reply(replyID)
		if err != nil || !ok || r.State != review.ReplyDraft || r.ChangeID != o.ChangeID {
			return err
		}
		if !own && draftBody(r) != sent {
			return nil
		}
		if _, err := tx.PostReply(r.ID, r.ThreadID, sent, o.Result.NodeID, o.Result.URL, stacked, now); err != nil {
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
// head is the one the review was of.
func recordReviewed(tx Tx, o outbox.Op, now time.Time) error {
	if o.Review == nil {
		return nil
	}
	c, err := tx.Change(o.ChangeID)
	if err != nil {
		return ignoreNotFound(err)
	}
	c.ReviewedOID, c.UpdatedAt = o.Review.HeadOID, now
	return tx.UpdateChange(c)
}
