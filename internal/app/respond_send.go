package app

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Sending an approval to respond (openspec/changes/archive/2026-12-04-review-response design.md 6.2-6.5).
// sendOne has checked the signatures of o's approval and that it was not revoked; o is the
// row whose signature was checked, and what is sent is its payload, never a value read
// again from the store (a sandbox can write the store).

// sendRespond sends v, the next operation of an approval to respond.
func (p *Publish) sendRespond(ctx context.Context, v outbox.Verified, approval []outbox.Op, s opsState, c review.Change,
	m review.RepoMeta, res *readmodel.SendResult) (bool, string, error) {
	o := v.Op()
	ap := o.Respond
	if ap == nil {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tNoRespondPayload.In(i18n.Default())}, res)
	}
	// The target first, and, for a reply or a comment, the look for it (6.5): before the
	// fingerprint, so that a reply GitHub has is never sent again, whatever changed since.
	var seen outbox.Seen
	marked := o.Kind == outbox.KindReply || o.Kind == outbox.KindComment || o.Kind == outbox.KindReviewBody
	if marked || o.Kind == outbox.KindResolve {
		seen = p.remote.Look(ctx, v)
		if seen.Failed != nil {
			return p.finish(ctx, o, *seen.Failed, res)
		}
	}
	if marked {
		others, err := p.verifiedOthers(s.all, o)
		if err != nil {
			return false, "", err
		}
		var col outbox.Collation
		if o.Kind == outbox.KindReviewBody {
			// The pending review's body and the viewer's submitted reviews (design-pending.md 3 章).
			col = outbox.CollateBody(o, others, seen.Pending, seen.Comments, p.remote.Now())
		} else {
			col = outbox.Collate(o, others, seen.Comments, p.remote.Now())
		}
		if len(col.Others) > 0 {
			if err := p.recordFound(ctx, col.Others); err != nil {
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
			msg, err := p.heldBodyWhy(ctx, o, approval, c, m, col.Hold, msg)
			if err != nil {
				return false, "", err
			}
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
		case outbox.WaitMore:
			return false, tLooking.In(i18n.Default()), nil
		}
	}
	// Where it goes: the thread must be of the approved pull request (6.2), and still take
	// a reply.
	switch o.Kind {
	case outbox.KindReply, outbox.KindResolve:
		switch {
		case !seen.Found:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tThreadGone.In(i18n.Default())}, res)
		case seen.PullRequestID != ap.PRNodeID:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tNotThisPR.In(i18n.Default())}, res)
		case o.Kind == outbox.KindReply && (!seen.CanReply || !seen.Open):
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tCannotReplyNow.In(i18n.Default())}, res)
		case o.Kind == outbox.KindResolve && (seen.StarterID == "" || seen.StarterID != o.Viewer.ID):
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: review.ErrNotStarter.Error()}, res)
		}
		if o.Kind == outbox.KindResolve {
			// The first comment GitHub has now must be the one recorded as the thread's
			// start (review.StarterRecorded).
			ok, err := p.starterRecorded(ctx, c, o.Target, seen.StarterCommentID)
			if err != nil {
				return false, "", err
			}
			if !ok {
				return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: review.ErrStarterUnknown.Error()}, res)
			}
		}
	case outbox.KindComment, outbox.KindReviewBody:
		switch {
		case !seen.Found || seen.PullRequestID != ap.PRNodeID:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tNotThisPR.In(i18n.Default())}, res)
		case !seen.Open:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tPRNotOpenErr.In(i18n.Default())}, res)
		}
	}
	// The fingerprint, made again from what is there now (6.2).
	cur, msg, err := p.respondNow(ctx, o, approval, c, m)
	if err != nil {
		return false, "", err
	}
	if msg != "" {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
	}
	if outbox.RespondDigest(o.Kind, cur, o.Viewer.ID) != o.Digest || outbox.RespondDigest(o.Kind, *ap, o.Viewer.ID) != o.Digest {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: changedAfter(joined(outbox.RespondChanges(o.Kind, *ap, cur)))}, res)
	}
	viewer, err := p.remote.Viewer(ctx)
	switch {
	case err != nil:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.NotSent, Message: termsafe.String(err.Error())}, res)
	case viewer.ID != o.Viewer.ID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: viewerChanged(o.Viewer.Login, viewer.Login)}, res)
	}
	if o.Kind == outbox.KindResolve && seen.Resolved {
		// Resolved on GitHub already: nothing to send (6.5 の 6).
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: seen.At}}, res)
	}
	if handled, done, msg, err := p.begin(ctx, &o, marked, res); handled {
		return done, msg, err
	}
	var r outbox.Report
	switch o.Kind {
	case outbox.KindPush:
		r = p.remote.Push(ctx, v)
	case outbox.KindPendingReview:
		body, err := p.bodyToMake(ctx, o, approval, c, m)
		if err != nil {
			return false, "", err
		}
		r = p.remote.EnsurePending(ctx, v, body)
	case outbox.KindReviewBody:
		r = p.remote.ReviewBody(ctx, v)
	case outbox.KindReply, outbox.KindComment:
		r = p.remote.Reply(ctx, v)
	case outbox.KindResolve:
		r = p.remote.Resolve(ctx, v)
	case outbox.KindRequest:
		r = p.remote.RequestReviews(ctx, v)
	default:
		r = outbox.Report{Outcome: outbox.Refused, Message: tUnknownOp.In(i18n.Default())}
	}
	return p.finish(ctx, o, r, res)
}

// bodyToMake is the review body of pending_review o's approval (whose signatures sendOne
// checked) to put on the pending review it makes (nil: none). GitHub lets a body be put on a
// pending review only as it is made ("Could not edit a review with a missing body."), so it
// goes with it: only a review body not sent yet, still what was approved (its fingerprint
// made again from what is there now). Else the pending review is made without one and the
// review body is held by its own look.
func (p *Publish) bodyToMake(ctx context.Context, o outbox.Op, approval []outbox.Op, c review.Change,
	m review.RepoMeta) (*outbox.Verified, error) {
	for _, x := range approval {
		if x.Kind != outbox.KindReviewBody || x.ApprovalID != o.ApprovalID || x.State != outbox.Pending {
			continue
		}
		switch {
		case x.Respond != nil:
			cur, msg, err := p.respondNow(ctx, x, approval, c, m)
			if err != nil {
				return nil, err
			}
			if msg != "" || outbox.RespondDigest(x.Kind, cur, x.Viewer.ID) != x.Digest ||
				outbox.RespondDigest(x.Kind, *x.Respond, x.Viewer.ID) != x.Digest {
				return nil, nil
			}
		case x.Review != nil:
			cur, msg, err := p.reviewNow(ctx, x, c, m)
			if err != nil {
				return nil, err
			}
			if msg != "" || outbox.ReviewDigest(x.Kind, cur, x.Viewer.ID) != x.Digest ||
				outbox.ReviewDigest(x.Kind, *x.Review, x.Viewer.ID) != x.Digest {
				return nil, nil
			}
		default:
			return nil, nil
		}
		// Verified on its own as well, to be handed to the Remote: its signature was
		// checked with its approval's, but it was not taken through verify. Refused here it
		// cannot be today (verify checked every row of the approval and its revocation);
		// should it be, the pending review is made without it, and the body is held by
		// its own send.
		b, err := p.core().check(x)
		switch {
		case errors.Is(err, outbox.ErrBadSignature) || errors.Is(err, outbox.ErrRevoked):
			return nil, nil
		case err != nil:
			return nil, err
		}
		return &b, nil
	}
	return nil, nil
}

// heldBodyWhy is why review body o is held when its look found the pending review without a
// body (hold outbox.HoldPendingNoBody): its draft changed since the approval (so bodyToMake
// made the pending review without it) is said as such (#42), else why.
func (p *Publish) heldBodyWhy(ctx context.Context, o outbox.Op, approval []outbox.Op, c review.Change,
	m review.RepoMeta, hold outbox.HoldWhy, why string) (string, error) {
	if o.Kind != outbox.KindReviewBody || hold != outbox.HoldPendingNoBody {
		return why, nil
	}
	switch {
	case o.Respond != nil:
		cur, msg, err := p.respondNow(ctx, o, approval, c, m)
		switch {
		case err != nil:
			return "", err
		case msg != "":
			return msg, nil
		case outbox.RespondDigest(o.Kind, cur, o.Viewer.ID) != o.Digest || outbox.RespondDigest(o.Kind, *o.Respond, o.Viewer.ID) != o.Digest:
			return changedAfter(joined(outbox.RespondChanges(o.Kind, *o.Respond, cur))), nil
		}
	case o.Review != nil:
		cur, msg, err := p.reviewNow(ctx, o, c, m)
		switch {
		case err != nil:
			return "", err
		case msg != "":
			return msg, nil
		case outbox.ReviewDigest(o.Kind, cur, o.Viewer.ID) != o.Digest || outbox.ReviewDigest(o.Kind, *o.Review, o.Viewer.ID) != o.Digest:
			return changedAfter(joined(outbox.ReviewChanges(o.Kind, *o.Review, cur))), nil
		}
	}
	return why, nil
}

// verifiedOthers are the change's operations a look for o searches the markers of: of the
// same target, not done, discarded ones too (6.5 の 2), whose signatures check out (a row
// written to the store from elsewhere is not one of them).
func (p *Publish) verifiedOthers(all []outbox.Op, o outbox.Op) ([]outbox.Op, error) {
	var out []outbox.Op
	for _, x := range all {
		if x.ID == o.ID || (x.Target != o.Target && !outbox.ShareDrafts(x, o)) || x.Marker == "" || x.State == outbox.Done ||
			(x.Kind != outbox.KindReply && x.Kind != outbox.KindComment && x.Kind != outbox.KindReviewBody &&
				x.Kind != outbox.KindSubmitReview && x.Kind != outbox.KindReviewThread) {
			continue
		}
		ok, err := p.signer.Verify(outbox.SignedMessage(x), x.Signature)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, x)
		}
	}
	return out, nil
}

// recordFound records the operations a look found sent (6.5 の 3): done, with what they
// made recorded as their own sending would (6.4), their drafts posted only when they are
// still what was sent.
func (p *Publish) recordFound(ctx context.Context, found []outbox.FoundOp) error {
	now := p.now()
	return p.store.Update(ctx, func(tx Tx) error {
		for _, f := range found {
			cur, err := tx.Op(f.Op.ID)
			if err != nil {
				return err
			}
			if cur.State == outbox.Done || cur.Signature != f.Op.Signature || string(outbox.SignedMessage(cur)) != string(outbox.SignedMessage(f.Op)) {
				continue
			}
			cur.FoundSent(f.Result, now)
			if err := tx.UpdateOp(cur); err != nil {
				return err
			}
			x := f.Op
			x.State, x.Result = cur.State, cur.Result
			if x.ApprovalKind == outbox.ApprovalReview {
				if err := p.recordReview(ctx, tx, x, false, now); err != nil {
					return err
				}
				continue
			}
			if err := p.recordRespond(ctx, tx, x, false, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// respondNow is o's payload with what is there now in place of what may change (6.2): the
// link and the push URL, the local head, GitHub's branch, what runs on push, and o's own
// target and draft. msg says why o is held outright (a link that does not check out).
func (p *Publish) respondNow(ctx context.Context, o outbox.Op, approval []outbox.Op, c review.Change,
	m review.RepoMeta) (outbox.RespondPayload, string, error) {
	ap := *o.Respond
	cur := ap
	lang, ok := outbox.ParseBodyLang(ap.Lang)
	if !ok {
		return cur, outbox.ErrBadLang.Error(), nil
	}
	if !linkVerified(p.linker, c, m) {
		return cur, tLinkChanged.In(i18n.Default()), nil
	}
	link := review.LinkOf(c, m)
	cur.Owner, cur.Name, cur.Number, cur.PRNodeID, cur.Branch = link.Owner, link.Name, link.Number, link.NodeID, c.HeadBranch
	u, err := p.git.PushURL(ctx, m.Remote, m.Owner, m.Name)
	if err != nil {
		return cur, termsafe.String(changedAfter(tPushTo.F(i18n.Default(), i18n.Message(i18n.Default(), err)))), nil
	}
	cur.PushURL = u
	if cur.HeadOID, err = p.git.BranchOID(ctx, c.HeadBranch); err != nil {
		return cur, changedAfterErr(err), nil
	}
	pushed := !ap.Push
	for _, x := range approval {
		if x.Kind == outbox.KindPush && x.State == outbox.Done {
			pushed = true
		}
	}
	// GitHub's branch: the head approved on GitHub until the push is done, the local head
	// approved after it (the push itself may find it there already).
	gh, found, err := p.remote.RemoteBranch(ctx, u, c.HeadBranch)
	if err != nil {
		return cur, termsafe.String(tCannotReadBranch.F(i18n.Default(), i18n.Message(i18n.Default(), err))), nil
	}
	switch {
	case !found:
		cur.GitHubOID = ""
	case o.Kind == outbox.KindPush && (gh == ap.GitHubOID || gh == ap.HeadOID):
		cur.GitHubOID = ap.GitHubOID
	case pushed && gh == ap.HeadOID:
		cur.GitHubOID = ap.GitHubOID
	case !pushed && gh == ap.GitHubOID:
	default:
		cur.GitHubOID = gh
	}
	if ap.Push && !pushed {
		runs, err := p.git.PushRuns(ctx, m.Remote)
		if err != nil {
			return cur, changedAfterErr(err), nil
		}
		cur.PushRuns = outbox.PushRunsDigest(runs)
	}
	// The operation's own: its thread and draft as the store has them now.
	if o.Kind == outbox.KindPush || o.Kind == outbox.KindRequest || o.Kind == outbox.KindPendingReview {
		return cur, "", nil
	}
	err = p.store.View(ctx, func(tx ReadTx) error {
		th, err := tx.Thread(o.Target)
		if err != nil || th.ChangeID != c.ID || !th.IsGitHub() || th.GH.Gone {
			cur.ThreadNodeID, cur.Body = "\x00gone", ""
			return nil
		}
		if o.Kind != outbox.KindComment && o.Kind != outbox.KindReviewBody {
			cur.ThreadNodeID = th.GH.NodeID
		}
		if o.Kind == outbox.KindResolve {
			return nil
		}
		r, ok, err := tx.Reply(ap.ReplyID)
		if err != nil {
			return err
		}
		if !ok || r.State != review.ReplyDraft || r.ThreadID != th.ID {
			cur.Body = ""
			return nil
		}
		cur.Body, err = p.local().replyBody(ctx, tx, link, th, r, ap.HeadOID, lang)
		return err
	})
	return cur, "", err
}

// approvalDone reports whether every operation of approval id is done.
func approvalDone(tx ReadTx, id string) (bool, error) {
	ops, err := tx.OpsOfApproval(id)
	if err != nil {
		return false, err
	}
	for _, x := range ops {
		if x.State != outbox.Done {
			return false, nil
		}
	}
	return len(ops) > 0, nil
}

// recordRespond records what a done operation to respond made (design.md 6.4), in the
// transaction that records it done; a change closed meanwhile is written all the same, and
// a comment the sync put in first stays as it is. own: o was sent now (its draft becomes
// posted); else o was found sent by a look for another, and its draft becomes posted only
// when it is still what o sent.
func (p *Publish) recordRespond(ctx context.Context, tx Tx, o outbox.Op, own bool, now time.Time) error {
	ap := o.Respond
	if ap == nil {
		return nil
	}
	at := o.Result.At
	if at.IsZero() {
		at = p.remote.Now()
	}
	th, err := tx.Thread(o.Target)
	hasThread := err == nil && th.IsGitHub()
	if err != nil && !isNotFound(err) {
		return err
	}
	switch o.Kind {
	case outbox.KindReply, outbox.KindComment, outbox.KindReviewBody:
		// Stacked on the pending review (design-pending.md 5 章): posted and on_pending, its
		// node id the comment's (a review body's: the pending review's); not a comment of the
		// thread (the sync does not copy the viewer's pending ones) and nobody is answered yet.
		// A reply sent at once that GitHub added to the viewer's pending review all the same
		// (Result.Pending) is recorded as one stacked.
		stacked := o.Kind == outbox.KindReviewBody || ap.Pending || o.Result.Pending
		post := own
		if !own {
			r, ok, err := tx.Reply(ap.ReplyID)
			if err != nil {
				return err
			}
			if ok && r.State == review.ReplyDraft && hasThread {
				// An approval to review's reply is its draft as it is (no fix commits, design-review.md 4.3).
				body := draftBody(r)
				bodyOK := true
				if o.ApprovalKind != outbox.ApprovalReview {
					var lang i18n.Lang
					if lang, bodyOK = outbox.ParseBodyLang(ap.Lang); bodyOK {
						link := review.PRLink{Owner: ap.Owner, Name: ap.Name, Number: ap.Number}
						if body, err = p.local().replyBody(ctx, tx, link, th, r, ap.HeadOID, lang); err != nil {
							return err
						}
					}
				}
				post = bodyOK && body == ap.Body
			}
		}
		if post {
			if _, err := tx.PostReply(ap.ReplyID, o.Target, ap.Body, o.Result.NodeID, o.Result.URL, stacked, now); err != nil {
				return err
			}
		}
		if stacked || !hasThread || o.Result.NodeID == "" {
			return nil
		}
		id, err := p.newID(review.PrefixComment)
		if err != nil {
			return err
		}
		kind := review.KindReviewComment
		if o.Kind == outbox.KindComment {
			kind = review.KindPRComment
		}
		cm := review.Comment{ID: id, ThreadID: th.ID, Author: actor.Actor("github:" + o.Viewer.Login), State: review.SentLocal,
			Body: ap.Body, CreatedAt: at, UpdatedAt: at, Origin: review.OriginGitHub, Seen: true, AgentVisible: true,
			GH: review.GHComment{NodeID: o.Result.NodeID, URL: o.Result.URL, Kind: kind, AuthorType: "User", LocalAt: at}}
		if err := tx.AddPostedComment(cm); err != nil {
			return err
		}
		th.GH.Awaiting, th.UpdatedAt = false, now
		return ignoreNotFound(tx.UpdateGHThread(th))
	case outbox.KindResolve:
		if !hasThread {
			return nil
		}
		th.State, th.ResolveOnSend, th.GH.Awaiting, th.GH.LocalAt, th.UpdatedAt = review.ThreadResolved, false, false, at, now
		if err := ignoreNotFound(tx.UpdateGHThread(th)); err != nil {
			return err
		}
		return ignoreNotFound(tx.SetThreadChoices(th))
	case outbox.KindRequest:
		snap, ok, err := tx.PRSnapshot(o.ChangeID)
		if err != nil || !ok {
			return err
		}
		asked := map[string]bool{}
		for _, r := range ap.Reviewers {
			asked[r.ID] = true
		}
		for i := range snap.Reviewers {
			if asked[snap.Reviewers[i].ID] {
				snap.Reviewers[i].Requested = true
			}
		}
		return tx.PutPRSnapshot(snap)
	}
	return nil
}

func isNotFound(err error) bool { return err != nil && errors.Is(err, review.ErrNotFound) }

func ignoreNotFound(err error) error {
	if isNotFound(err) {
		return nil
	}
	return err
}
