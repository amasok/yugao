package app

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The sending side of publishing (design.md 7.3): the approved operations are drained one
// at a time, each verified (approvalCore.verify) and then sent by the handler of its kind
// (opHandlers), and what came of it is recorded in one place (finish). Which kinds may be
// sent, and how each is looked for, checked, written and finished, is the table's alone: an
// operation of a kind the table does not have is refused, never sent.

// sender sends what was approved: what Publish.Send runs, apart from the approvals.
type sender struct {
	deps
	git    PublishGit
	reads  RemoteReader // the checks before a send (the account, the branches)
	remote RemoteSender // nothing else holds one (archtest/remote_test.go)
	lock   SendLock
	signer Signer
	linker LinkSigner    // signs the link to a pull request a create made (nil: none)
	loc    approvalLocal // reads git and the store as the approval did
	merged *MergeProofs  // the merges made, for the cleanup (nil: not kept)
	// noArtifacts: the settings turn the artifacts off, and none is put (WithoutArtifacts).
	noArtifacts bool
	// pause waits before GitHub is asked once more for a stack it was changing.
	pause func(ctx context.Context, d time.Duration) error
	// handlers is what is sent, and how (opHandlers).
	handlers map[opKey]opHandler
	// away is what the operation sendOne tried last did not reach (finish; drain clears it).
	away reach
}

// sender is p's sending side, with what p was given since NewPublish (With*).
func (p *Publish) sender() *sender {
	s := *p.out
	s.linker, s.loc, s.merged, s.noArtifacts, s.pause = p.linker, p.local(), p.merged, p.noArtifacts, p.pause
	return &s
}

// core is the sender's approvalCore.
func (p *sender) core() approvalCore { return approvalCore{store: p.store, signer: p.signer} }

// Send sends the approved operations (design.md 7.3): holding the send lock, those left
// sending by a process that ended are put back to be looked for first; then each change's
// operations go in order, each only after those it waits for are done (outbox.NextOf).
func (p *Publish) Send(ctx context.Context) (readmodel.SendResult, error) {
	s := p.sender()
	for try := 1; ; try++ {
		res, err := s.drain(ctx)
		if err != nil {
			return res, err
		}
		err = s.tellWaiting(ctx, &res)
		// Busy while a merge waits, it may be only a look at that (FollowMerges, here or in
		// another yugao): over soon, and it sends nothing.
		if err != nil || !res.Busy || len(res.Waiting) == 0 || try == busyTries {
			return res, err
		}
		if err := p.pause(ctx, busyPause); err != nil {
			return res, err
		}
	}
}

// How often a send held up by a look at a merge is tried, and how long after.
const (
	busyTries = 5
	busyPause = time.Second
)

// maxSendSteps is how many operations one send tries besides those pending when it began
// (approved meanwhile).
const maxSendSteps = 64

// drain is Send.
func (p *sender) drain(ctx context.Context) (readmodel.SendResult, error) {
	var res readmodel.SendResult
	unlock, err := p.lock.LockSend(ctx)
	if errors.Is(err, ErrSendBusy) {
		res.Busy = true
		return res, nil
	}
	if err != nil {
		return res, err
	}
	defer unlock()
	now := p.now()
	steps := maxSendSteps
	if err := p.store.Update(ctx, func(tx Tx) error {
		left, err := tx.OpsInState(outbox.Sending)
		if err != nil {
			return err
		}
		for _, o := range left {
			o.Recover(now)
			if err := tx.UpdateOp(o); err != nil {
				return err
			}
		}
		pending, err := tx.OpsInState(outbox.Pending)
		steps = maxSendSteps + len(pending)
		return err
	}); err != nil {
		return res, err
	}
	// What was done and is not revoked is revoked before anything is sent (#231).
	if err := p.healRevokes(ctx, &res); err != nil {
		return res, err
	}
	res.RevokesNearFull = p.signer.RevokedNearFull()
	if err := p.lookAsked(ctx, &res); err != nil {
		return res, err
	}
	// The operations tried in this send: each is tried once, whatever became of it, so that
	// the send ends (one to be looked for or tried again waits for the next send).
	tried := map[string]bool{}
	for range steps {
		next, ops, err := p.pick(ctx, tried)
		if err != nil || next == nil {
			return res, err
		}
		tried[next.ID] = true
		p.away = reachedAll
		done, msg, err := p.sendOne(ctx, *next, &res)
		if err != nil {
			return res, err
		}
		if done {
			continue
		}
		if msg != "" {
			res.Stopped = msg
			if err := p.noteStop(ctx, *next, msg, &res); err != nil {
				return res, err
			}
		}
		if err := p.holdBehind(ctx, next.ChangeID); err != nil {
			return res, err
		}
		switch p.away {
		case gitHubAway:
			return res, p.noteUntried(ctx, tried, msg, &res) // the others would not go either: left pending
		case remoteAway:
			var of []string
			for _, o := range ops {
				if !tried[o.ID] && outbox.NeedsPush(o, ops) {
					tried[o.ID] = true
					if o.State == outbox.Pending {
						of = append(of, outbox.ChangesOf(o)...)
					}
				}
			}
			if len(of) > 0 && msg != "" {
				res.Stops = append(res.Stops, readmodel.SendStop{Changes: of, Why: msg})
			}
		}
	}
	return res, nil
}

// noteUntried notes in res that what is pending and was not tried waits for why, GitHub not
// being reached.
func (p *sender) noteUntried(ctx context.Context, tried map[string]bool, why string, res *readmodel.SendResult) error {
	if why == "" {
		return nil
	}
	return p.store.View(ctx, func(tx ReadTx) error {
		ops, err := tx.OpsInState(outbox.Pending)
		if err != nil {
			return err
		}
		var of []string
		for _, o := range ops {
			if !tried[o.ID] {
				of = append(of, outbox.ChangesOf(o)...)
			}
		}
		if len(of) > 0 {
			res.Stops = append(res.Stops, readmodel.SendStop{Changes: of, Why: why})
		}
		return nil
	})
}

// noteStop notes in res that o was tried and stopped for why, by the changes it is of: of one
// that publishes layers, how it is left (StackLeft): with only its stack left, for the user to
// settle (stackLeft) or pending, for the next send to go on with by itself; or before that
// (Making). What the rows of one say it is of is not told when they are not as they were
// approved (StoppedElse).
func (p *sender) noteStop(ctx context.Context, o outbox.Op, why string, res *readmodel.SendResult) error {
	var left *readmodel.StackLeft
	var of []string
	err := p.store.View(ctx, func(tx ReadTx) error {
		left, of = nil, nil
		x, err := tx.Op(o.ID)
		if err != nil {
			return err
		}
		approval, err := tx.OpsOfApproval(x.ApprovalID)
		if err != nil {
			return err
		}
		if ok, err := p.core().verifySigned(approval); err != nil || !ok {
			return nil // (a key that does not read is why it stopped: told already)
		}
		if x.PublishStack == nil && !outbox.LayersMatch(x) {
			return nil
		}
		if of = outbox.ChangesOf(x); x.PublishStack != nil {
			left = &readmodel.StackLeft{Changes: of, Why: why, Unasked: len(x.Unasked()) > 0, Pending: x.State == outbox.Pending, Making: !stackedAll(x)}
		}
		return nil
	})
	switch {
	case err != nil:
		return err
	case left != nil:
		res.StackLeft = append(res.StackLeft, *left)
	case of != nil:
		res.Stops = append(res.Stops, readmodel.SendStop{Changes: of, Why: why})
	default:
		res.StoppedElse = why
	}
	return nil
}

// sendJob is one operation to send, verified, with its handler and what was read for it.
type sendJob struct {
	v        outbox.Verified
	h        opHandler
	approval []outbox.Op // the operation's approval, as verified
	s        opsState
	c        review.Change
	m        review.RepoMeta
	res      *readmodel.SendResult
}

// sendOne sends operation o (pending, next in its approval) and reports whether it is done
// now, and else why not.
func (p *sender) sendOne(ctx context.Context, o outbox.Op, res *readmodel.SendResult) (bool, string, error) {
	var c review.Change
	var m review.RepoMeta
	var s opsState
	if err := p.store.View(ctx, func(tx ReadTx) error {
		id, err := storedChange(o.ChangeID)
		if err != nil {
			return err
		}
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if m, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		s, err = readOps(tx, id)
		return err
	}); err != nil {
		return false, "", err
	}
	approval := s.byApprov[o.ApprovalID]

	// The signature and the revocations first (design.md 7.5, approvalCore.verify): a row
	// the TUI did not approve on this host (one written to the store from elsewhere, or
	// changed since), or one of an approval discarded or done, is neither sent nor looked
	// for. From here on o is the row that was verified, and only v reaches RemoteSender.
	v, err := p.core().verify(o, approval)
	switch {
	case errors.Is(err, errNotInApproval):
		return false, outbox.ErrBadSignature.Error(), nil
	case err != nil:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: verifyMessage(err)}, res)
	}
	o = v.Op()
	h, ok := p.handlerOf(o)
	if !ok {
		// Not a kind the table sends: refused before anything is looked for or sent.
		why := tUnknownOp
		if !p.approvalKnown(o.ApprovalKind) {
			why = tUnknownApproval
		}
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: why.In(i18n.Default())}, res)
	}
	return h.send(p, ctx, sendJob{v: v, h: h, approval: approval, s: s, c: c, m: m, res: res})
}

// sendNow sends o, the operation of j its checks let through: recorded as being sent
// first (begin), then its handler's write, then what came of it (finish).
func (p *sender) sendNow(ctx context.Context, j sendJob, o outbox.Op) (bool, string, error) {
	if handled, done, msg, err := p.begin(ctx, &o, j.h.first, j.res); handled {
		return done, msg, err
	}
	r, err := j.h.write(p, ctx, j)
	if err != nil {
		return false, "", err
	}
	return p.finish(ctx, o, r, j.res)
}

// begin records o as being sent, first, so that a process that ends now leaves it to be
// looked for (first: and when it was first sent, GitHub's time). What is sent is o, whose
// signature was checked; the row read again here gives only its state, and must be what
// was checked (it may have been written meanwhile, while git was read and GitHub asked).
// handled: o is not to be sent, and done, msg and err are what sendOne returns.
func (p *sender) begin(ctx context.Context, o *outbox.Op, first bool, res *readmodel.SendResult) (handled, done bool, msg string, err error) {
	sentAt := p.remote.Now()
	if err := p.store.Update(ctx, func(tx Tx) error {
		cur, err := tx.Op(o.ID)
		if err != nil {
			return err
		}
		if !bytes.Equal(outbox.SignedMessage(cur), outbox.SignedMessage(*o)) || cur.Signature != o.Signature {
			return outbox.ErrBadSignature
		}
		if err := cur.BeginSend(p.now()); err != nil {
			return err
		}
		if first {
			cur.SentFirst(sentAt)
		}
		o.State, o.Verify, o.Attempts, o.FirstSentAt, o.Result, o.UpdatedAt =
			cur.State, cur.Verify, cur.Attempts, cur.FirstSentAt, cur.Result, cur.UpdatedAt
		return tx.UpdateOp(*o)
	}); err != nil {
		switch {
		case errors.Is(err, outbox.ErrNotPending):
			return true, false, "", nil // discarded meanwhile
		case errors.Is(err, outbox.ErrBadSignature):
			done, msg, err := p.finish(ctx, *o, outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrBadSignature.Error()}, res)
			return true, done, msg, err
		}
		return true, false, "", err
	}
	return false, false, "", nil
}

// baseMoved is the report o ends with when the pull request j's look read (seen) is the
// approved one (pr) with another base on GitHub now than the base of the change's signed
// link (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章): it is not sent. The store's
// copy of the pull request is not asked: the base may have moved since the last sync, and
// the store can be written. Called only after the look for o did not find it on GitHub
// already (a reply that reached is recorded done, never thrown away and written again).
//
// Left to the checks that follow: a pull request not found or another (the target says
// so: pullTarget for the operations with no target of their own), a thread resolved
// already (done, not sent), a link that does not check out (the fingerprint holds it: its
// base is not the user's to compare with), and what reached GitHub before its answer was
// lost (reachedUnseen: the write finds it there and writes nothing).
func (p *sender) baseMoved(j sendJob, seen outbox.Seen, pr string) (outbox.Report, bool) {
	switch {
	case !seen.Found || seen.PullRequestID != pr:
		return outbox.Report{}, false
	case j.h.doneIfResolved && seen.Resolved:
		return outbox.Report{}, false
	case reachedUnseen(j.v.Op(), seen):
		return outbox.Report{}, false
	case !linkVerified(p.linker, j.c, j.m):
		return outbox.Report{}, false
	}
	return outbox.BaseCheck(j.c.BaseBranch, seen.BaseBranch)
}

// reachedUnseen reports whether o, an operation no collation looks for, was sent before
// (outbox.Tried) and is on GitHub as seen read it: a push whose commit is the pull
// request's head, the making of a pending review that is there. Such a one is not thrown
// away for a base moved (design-base.md 3 章: only what was not found is): its write, which
// finds it and changes nothing, records it done. (A review request has nothing to be found
// by: asked again or not, nothing of the pull request differs.)
func reachedUnseen(o outbox.Op, seen outbox.Seen) bool {
	if !o.Tried() {
		return false
	}
	switch o.Kind {
	case outbox.KindPush:
		return o.Respond != nil && review.ValidOID(o.Respond.HeadOID) && seen.HeadOID == o.Respond.HeadOID
	case outbox.KindPendingReview:
		return seen.Pending != nil
	}
	return false
}

// pullTarget: the approved pull request, read (LookPR). The target of the operations that
// had none before the base was read (#367): one GitHub does not give, or another, has no
// base to compare, and nothing goes to it. Open or not is left as it was.
func pullTarget(_ *sender, _ context.Context, _ sendJob, seen outbox.Seen, pr string) (outbox.Report, bool, error) {
	if !seen.Found || seen.PullRequestID != pr {
		return outbox.Report{Outcome: outbox.Moved, Message: tPRNotRead.In(i18n.Default())}, true, nil
	}
	return outbox.Report{}, false, nil
}

// dropForBase ends o, whose pull request's base GitHub changed (r, outbox.BaseMoved): it
// is thrown away, with why, and so is the rest of its approval that was never sent, in one
// transaction (design-base.md 3 章). Not held nor failed: those keep the change from being
// closed, and the approval is made again once the base is put right. An operation of the
// rest that may have reached GitHub (outbox.Tried) stays, to be looked for; with its
// approval revoked it is held, never sent.
func (p *sender) dropForBase(ctx context.Context, o outbox.Op, r outbox.Report) (bool, string, error) {
	now := p.now()
	if err := p.store.Update(ctx, func(tx Tx) error {
		ops, err := tx.OpsOfApproval(o.ApprovalID)
		if err != nil {
			return err
		}
		for _, x := range ops {
			if x.State != outbox.Pending || (x.ID != o.ID && x.Tried()) {
				continue
			}
			x.Note(r.Message)
			if _, err := discardOp(tx, x, false, p.signer.Revoke, now); err != nil {
				return err
			}
		}
		// The approval did not end sent: told once, as one that failed is (event-feed), so
		// that who waits for it learns it is over.
		id, err := review.ParseChangeID(o.ChangeID)
		if err != nil {
			return nil // no change's operation: nothing to tell of
		}
		return tx.AddEvent(review.Event{Kind: review.EventApprovalFailed, Reason: review.EventFailed,
			Approval: eventApproval(o.ApprovalKind), By: review.EventByUser, At: now, ChangeID: id})
	}); err != nil {
		return false, "", err
	}
	return false, termsafe.String(r.Message), nil
}

// finish records what came of o, and, when it is done, what its handler records of it
// (finishFunc), in the same transaction; what the handler tells and revokes follows.
func (p *sender) finish(ctx context.Context, o outbox.Op, r outbox.Report, res *readmodel.SendResult) (bool, string, error) {
	p.away = awayOf(o.ApprovalKind, r)
	if r.Outcome == outbox.BaseMoved {
		return p.dropForBase(ctx, o, r)
	}
	now := p.now()
	// o is the verified row (or, held by verify, the one read): its handler, not the row's
	// as it may have been written since, says what a done one records.
	h, _ := p.handlerOf(o)
	var after func(*readmodel.SendResult)
	err := p.store.Update(ctx, func(tx Tx) error {
		after = nil
		cur, err := tx.Op(o.ID)
		if err != nil {
			return err
		}
		if cur.State != outbox.Sending && cur.State != outbox.Pending && cur.State != outbox.Waiting {
			return nil // discarded meanwhile (only a pending one can be)
		}
		if err := cur.Apply(r, now); err != nil {
			return err
		}
		if err := tx.UpdateOp(cur); err != nil {
			return err
		}
		if cur.State == outbox.Done && h.finish != nil {
			// What was sent is o's payload, whose signature was checked.
			sent := o
			sent.State, sent.Result = cur.State, cur.Result
			if after, err = h.finish(p, ctx, tx, sent, cur, r, now); err != nil {
				return err
			}
		}
		if cur.State == outbox.Done {
			if err := dropSendSeen(ctx, tx, o); err != nil {
				return err
			}
		}
		if r.Stack != nil && cur.State != outbox.Done && o.Merge != nil {
			// A part of a stack went in all the same: those changes are closed.
			if err := recordLayers(tx, r, now); err != nil {
				return err
			}
			after = func(res *readmodel.SendResult) { tellLayers(res, *o.Merge, r) }
		}
		if cur.State == outbox.Failed && h.failed != nil {
			if after, err = h.failed(tx, o, r, now); err != nil {
				return err
			}
		}
		o = cur
		return sendEvent(tx, now, cur)
	})
	if err != nil {
		return false, "", err
	}
	if o.State == outbox.Done {
		res.Sent++
		// A reply sent at once that GitHub added to the viewer's pending review: the user is
		// told it was stacked, as when it was sent so.
		res.Stacked = res.Stacked || o.Result.Pending
		if after != nil {
			after(res)
		}
		return true, "", nil
	}
	if after != nil {
		after(res)
	}
	if o.State == outbox.Waiting {
		return false, "", nil // not stopped: GitHub is at it (SendResult.Waiting)
	}
	return false, termsafe.String(o.Result.Message), nil
}

// The table of what is sent (opHandlers).

// opHandler is how operations of one kind, in approvals of one kind, are sent and finished.
// What is left nil is not done for the kind.
type opHandler struct {
	// send is the kind's way through: it looks (look, collate), checks where it goes
	// (target) and the approval's fingerprint, and ends in sendNow (or finish).
	send func(p *sender, ctx context.Context, j sendJob) (bool, string, error)
	// look reads, before anything else, what GitHub has of the operation's target.
	look func(p *sender, ctx context.Context, v outbox.Verified) outbox.Seen
	// collate looks for the operation by its marker among what look read: found, it is
	// not sent again.
	collate func(o outbox.Op, others []outbox.Op, seen outbox.Seen, now time.Time) outbox.Collation
	// target checks that what look read is still where the operation goes (pr: the
	// approved pull request's node id). stop: o ends with r.
	target func(p *sender, ctx context.Context, j sendJob, seen outbox.Seen, pr string) (r outbox.Report, stop bool, err error)
	// doneIfResolved: a thread look found resolved already is done, not sent.
	doneIfResolved bool
	// findMade: a create that may have been made (o.Verify) is looked for first
	// (sendPublish).
	findMade bool
	// first: when it is first sent is recorded (begin), for a look for it should the
	// process end while it is sent.
	first bool
	// write is the operation's one write to GitHub.
	write func(p *sender, ctx context.Context, j sendJob) (outbox.Report, error)
	// record records what a done operation made, in the transaction that records it done:
	// for one found sent by a look for another (recordFound) as well.
	record func(p *sender, ctx context.Context, tx Tx, o outbox.Op, own bool, now time.Time) error
	// finish records, in the transaction that records o done (sent: o's verified payload
	// with its new state; cur: the row), what the operation and its approval made, and
	// returns what is told and revoked after the transaction (nil: nothing more).
	finish func(p *sender, ctx context.Context, tx Tx, sent, cur outbox.Op, r outbox.Report, now time.Time) (func(*readmodel.SendResult), error)
	// failed records, in the transaction that records o failed, what else says so, and
	// returns what is told after it.
	failed func(tx Tx, o outbox.Op, r outbox.Report, now time.Time) (func(*readmodel.SendResult), error)
}

// opKey is an operation's kind in the kind of its approval.
type opKey struct {
	approval outbox.ApprovalKind
	kind     outbox.Kind
}

// opHandlers is every kind of operation that is sent: the pairs outbox.KindOf allows.
var opHandlers = newOpHandlers()

// handlerOf is the handler of o's kind; false: it is not sent (one of no approval kind
// among them: the store reads the first stage's rows as publish_pr's).
func (p *sender) handlerOf(o outbox.Op) (opHandler, bool) {
	h, ok := p.handlers[opKey{o.ApprovalKind, o.Kind}]
	return h, ok
}

// approvalKnown reports whether the table sends any operation of approvals of kind a.
func (p *sender) approvalKnown(a outbox.ApprovalKind) bool {
	for k := range p.handlers {
		if k.approval == a {
			return true
		}
	}
	return false
}

func newOpHandlers() map[opKey]opHandler {
	respond := func(h opHandler) opHandler {
		h.send, h.record, h.finish = (*sender).sendRespond, (*sender).recordRespond, finishRespond
		return h
	}
	review := func(h opHandler) opHandler {
		h.record, h.finish = (*sender).recordReview, finishReview
		if h.send == nil {
			h.send, h.look, h.target = (*sender).sendReview, reviewLook(ReviewRemote.LookReview), reviewTarget
		}
		return h
	}
	reviewThread := func(h opHandler) opHandler {
		h.send, h.look = (*sender).sendReviewThread, lookWith(RespondRemote.Look)
		return review(h)
	}
	look := lookWith(RespondRemote.Look)
	// The operations with no target of their own still read their pull request, for its
	// base (#367): none goes to a pull request whose base moved (baseMoved).
	lookPR := lookWith(RespondRemote.LookPR)
	return map[opKey]opHandler{
		{outbox.ApprovalPublish, outbox.KindPush}: {send: (*sender).sendPublish, write: pushWrite},
		{outbox.ApprovalPublish, outbox.KindCreatePR}: {send: (*sender).sendPublish, findMade: true, first: true, write: createWrite,
			finish: finishCreate},
		{outbox.ApprovalPublish, outbox.KindRequest}: {send: (*sender).sendPublishRequest, write: publishRequestWrite,
			finish: finishPublishRequest},
		// openspec/changes/archive/2026-12-25-stacked-prs design-github.md 4.3 (it has several writes: sendLayers).
		{outbox.ApprovalPublishStack, outbox.KindPublishStack}: {send: (*sender).sendLayers, finish: finishLayers},

		{outbox.ApprovalRespond, outbox.KindPush}: respond(opHandler{look: lookPR, target: pullTarget, write: pushWrite}),
		{outbox.ApprovalRespond, outbox.KindReply}: respond(opHandler{look: look, collate: collateReply, target: replyTarget,
			first: true, write: writeWith(RespondRemote.Reply)}),
		{outbox.ApprovalRespond, outbox.KindComment}: respond(opHandler{look: look, collate: collateReply, target: prTarget,
			first: true, write: writeWith(RespondRemote.Reply)}),
		{outbox.ApprovalRespond, outbox.KindResolve}: respond(opHandler{look: look, target: resolveTarget, doneIfResolved: true,
			write: writeWith(RespondRemote.Resolve)}),
		{outbox.ApprovalRespond, outbox.KindRequest}:       respond(opHandler{look: lookPR, target: pullTarget, write: writeWith(RespondRemote.RequestReviews)}),
		{outbox.ApprovalRespond, outbox.KindPendingReview}: respond(opHandler{look: lookPR, target: pullTarget, write: pendingWrite}),
		{outbox.ApprovalRespond, outbox.KindReviewBody}: respond(opHandler{look: look, collate: collateBody, target: prTarget,
			first: true, write: writeWith(RespondRemote.ReviewBody)}),

		{outbox.ApprovalMerge, outbox.KindMerge}: {send: (*sender).sendMerge, first: true, write: mergeWrite,
			finish: finishMerge},
		// GitHub's branch after it (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 4 章).
		{outbox.ApprovalMerge, outbox.KindDeleteBranch}: {send: (*sender).sendDeleteBranch, write: deleteBranchWrite,
			finish: finishDeleteBranch, failed: failedDeleteBranch},

		// openspec/changes/archive/2026-12-15-pr-edit design.md 6 章.
		{outbox.ApprovalEdit, outbox.KindUpdatePR}: {send: (*sender).sendEdit, first: true, write: editWrite, finish: finishEdit},

		// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 6 章.
		{outbox.ApprovalArtifact, outbox.KindPutArtifact}: {send: (*sender).sendArtifact, first: true, write: artifactWrite, finish: finishArtifact},

		{outbox.ApprovalReview, outbox.KindSubmitReview}: review(opHandler{collate: collateSubmit, first: true,
			write: reviewWrite(ReviewRemote.SubmitReview)}),
		{outbox.ApprovalReview, outbox.KindPendingReview}: review(opHandler{write: pendingWrite}),
		{outbox.ApprovalReview, outbox.KindReviewThread}: review(opHandler{collate: collateReply, first: true,
			write: reviewWrite(ReviewRemote.AddReviewThread)}),
		{outbox.ApprovalReview, outbox.KindReviewBody}: review(opHandler{collate: collateBody, first: true,
			write: writeWith(RespondRemote.ReviewBody)}),
		{outbox.ApprovalReview, outbox.KindReply}: reviewThread(opHandler{collate: collateReply, target: replyTarget, first: true,
			write: writeWith(RespondRemote.Reply)}),
		{outbox.ApprovalReview, outbox.KindResolve}: reviewThread(opHandler{target: resolveTarget, doneIfResolved: true,
			write: writeWith(RespondRemote.Resolve)}),
	}
}

// The looks and writes: each gets the part of the Remote its kind needs.

// lookWith is a look of a RespondRemote method.
func lookWith(f func(RespondRemote, context.Context, outbox.Verified) outbox.Seen) func(*sender, context.Context, outbox.Verified) outbox.Seen {
	return func(p *sender, ctx context.Context, v outbox.Verified) outbox.Seen { return f(p.remote, ctx, v) }
}

// reviewLook is a look of a ReviewRemote method.
func reviewLook(f func(ReviewRemote, context.Context, outbox.Verified) outbox.Seen) func(*sender, context.Context, outbox.Verified) outbox.Seen {
	return func(p *sender, ctx context.Context, v outbox.Verified) outbox.Seen { return f(p.remote, ctx, v) }
}

// writeWith is the write of a RespondRemote method.
func writeWith(f func(RespondRemote, context.Context, outbox.Verified) outbox.Report) func(*sender, context.Context, sendJob) (outbox.Report, error) {
	return func(p *sender, ctx context.Context, j sendJob) (outbox.Report, error) {
		return f(p.remote, ctx, j.v), nil
	}
}

// reviewWrite is the write of a ReviewRemote method.
func reviewWrite(f func(ReviewRemote, context.Context, outbox.Verified) outbox.Report) func(*sender, context.Context, sendJob) (outbox.Report, error) {
	return func(p *sender, ctx context.Context, j sendJob) (outbox.Report, error) {
		return f(p.remote, ctx, j.v), nil
	}
}

// pusher is the Remote's push.
type pusher interface {
	Push(ctx context.Context, v outbox.Verified) outbox.Report
}

// pushWrite pushes the approved commit.
func pushWrite(p *sender, ctx context.Context, j sendJob) (outbox.Report, error) {
	var r pusher = p.remote
	return r.Push(ctx, j.v), nil
}

// creator is the Remote's create of a pull request.
type creator interface {
	Create(ctx context.Context, v outbox.Verified, tokens []string) outbox.Report
}

// createWrite makes the pull request.
func createWrite(p *sender, ctx context.Context, j sendJob) (outbox.Report, error) {
	var r creator = p.remote
	return r.Create(ctx, j.v, j.s.tokens()), nil
}

// publishRequester is the Remote's review request of an approval to publish.
type publishRequester interface {
	RequestPublished(ctx context.Context, v outbox.Verified, prID string) outbox.Report
}

// linkedLooker is the Remote's reading of the signed link's pull request.
type linkedLooker interface {
	LookLinked(ctx context.Context, v outbox.Verified, prID string) outbox.Seen
}

// publishRequestWrite asks the reviewers of an approval to publish to review the pull
// request of the change's signed link (sendPublishRequest checked it).
func publishRequestWrite(p *sender, ctx context.Context, j sendJob) (outbox.Report, error) {
	var rq publishRequester = p.remote
	r := rq.RequestPublished(ctx, j.v, review.LinkOf(j.c, j.m).NodeID)
	switch {
	case r.Outcome == outbox.Refused && r.Dropped:
		// Asking the same again is dropped again: no "S で頼み直せます".
		r.Message = termsafe.String(tRequestRefused.F(i18n.Default(), r.Message))
	case r.Outcome == outbox.Refused:
		r.Message = termsafe.String(tRequestRefusedS.F(i18n.Default(), r.Message))
	}
	return r, nil
}

// pendingWrite finds the viewer's pending review or makes one, with the approval's review
// body when it may go with it (bodyToMake).
func pendingWrite(p *sender, ctx context.Context, j sendJob) (outbox.Report, error) {
	body, err := p.bodyToMake(ctx, j.v.Op(), j.approval, j.c, j.m)
	if r, away := unreadReport(err); away {
		return r, nil
	}
	if err != nil {
		return outbox.Report{}, err
	}
	var r RespondRemote = p.remote
	return r.EnsurePending(ctx, j.v, body), nil
}

// mergeWrite merges with the approved head as expectedHeadOid, or asks for the merge of a
// stack's layers.
func mergeWrite(p *sender, ctx context.Context, j sendJob) (outbox.Report, error) {
	if ap := j.v.Op().Merge; ap != nil && ap.IsStack() {
		return p.askStack(ctx, j.v), nil
	}
	var r MergeRemote = p.remote
	return r.Merge(ctx, j.v), nil
}

// deleteBranchWrite deletes GitHub's branch, which the Remote looks at again right before.
func deleteBranchWrite(p *sender, ctx context.Context, j sendJob) (outbox.Report, error) {
	var r MergeRemote = p.remote
	return r.DeleteBranch(ctx, j.v), nil
}

// The collations (design.md 6.5, design-pending.md 3 章, design-review.md 3.3).

func collateReply(o outbox.Op, others []outbox.Op, seen outbox.Seen, now time.Time) outbox.Collation {
	return outbox.Collate(o, others, seen.Comments, now)
}

// collateBody looks in the pending review's body and the viewer's submitted reviews.
func collateBody(o outbox.Op, others []outbox.Op, seen outbox.Seen, now time.Time) outbox.Collation {
	return outbox.CollateBody(o, others, seen.Pending, seen.Comments, now)
}

// collateSubmit looks in the viewer's reviews. A pending review of the viewer's that
// appeared after the approval (made in the browser) holds the review, not fails it: GitHub
// allows one (design-review.md 3.3).
func collateSubmit(o outbox.Op, others []outbox.Op, seen outbox.Seen, now time.Time) outbox.Collation {
	col := outbox.CollateSubmit(o, others, seen.Comments, seen.Pending, now)
	if col.Verdict == outbox.SendNow && seen.Pending != nil {
		col.Verdict, col.Why, col.Hold = outbox.HoldIt, ErrPendingExists.Error(), outbox.HoldOther
	}
	return col
}

// The targets: where the operation goes must still be what was approved (6.2).

// threadOf checks the thread a reply or resolve goes to is of the approved pull request.
func threadOf(seen outbox.Seen, pr string) (outbox.Report, bool) {
	switch {
	case !seen.Found:
		return outbox.Report{Outcome: outbox.Refused, Message: tThreadGone.In(i18n.Default())}, true
	case seen.PullRequestID != pr:
		return outbox.Report{Outcome: outbox.Moved, Message: tNotThisPR.In(i18n.Default())}, true
	}
	return outbox.Report{}, false
}

// replyTarget: the thread, still taking a reply.
func replyTarget(_ *sender, _ context.Context, _ sendJob, seen outbox.Seen, pr string) (outbox.Report, bool, error) {
	if r, stop := threadOf(seen, pr); stop {
		return r, true, nil
	}
	if !seen.CanReply || !seen.Open {
		return outbox.Report{Outcome: outbox.Refused, Message: tCannotReplyNow.In(i18n.Default())}, true, nil
	}
	return outbox.Report{}, false, nil
}

// resolveTarget: the thread, started by the viewer as GitHub says now (design.md 0 章の 5),
// its first comment the one recorded as the thread's start (review.StarterRecorded): one
// deleted leaves a reply (the viewer's, say) heading another's thread.
func resolveTarget(p *sender, ctx context.Context, j sendJob, seen outbox.Seen, pr string) (outbox.Report, bool, error) {
	if r, stop := threadOf(seen, pr); stop {
		return r, true, nil
	}
	o := j.v.Op()
	if seen.StarterID == "" || seen.StarterID != o.Viewer.ID {
		return outbox.Report{Outcome: outbox.Refused, Message: review.ErrNotStarter.Error()}, true, nil
	}
	ok, err := p.starterRecorded(ctx, j.c, o.Target, seen.StarterCommentID)
	if err != nil {
		return outbox.Report{}, true, err
	}
	if !ok {
		return outbox.Report{Outcome: outbox.Refused, Message: review.ErrStarterUnknown.Error()}, true, nil
	}
	return outbox.Report{}, false, nil
}

// prTarget: the approved pull request, still open.
func prTarget(_ *sender, _ context.Context, _ sendJob, seen outbox.Seen, pr string) (outbox.Report, bool, error) {
	switch {
	case !seen.Found || seen.PullRequestID != pr:
		return outbox.Report{Outcome: outbox.Moved, Message: tNotThisPR.In(i18n.Default())}, true, nil
	case !seen.Open:
		return outbox.Report{Outcome: outbox.Refused, Message: tPRNotOpenErr.In(i18n.Default())}, true, nil
	}
	return outbox.Report{}, false, nil
}

// reviewTarget: the approved pull request, still open, at the head reviewed.
func reviewTarget(p *sender, ctx context.Context, j sendJob, seen outbox.Seen, pr string) (outbox.Report, bool, error) {
	if r, stop, err := prTarget(p, ctx, j, seen, pr); stop || err != nil {
		return r, stop, err
	}
	if ap := j.v.Op().Review; ap != nil && seen.HeadOID != ap.HeadOID {
		return outbox.Report{Outcome: outbox.Moved, Message: tAuthorPushed.In(i18n.Default())}, true, nil
	}
	return outbox.Report{}, false, nil
}

// checkTarget runs j's target, if any: stop, o is finished with what it says.
func (p *sender) checkTarget(ctx context.Context, j sendJob, o outbox.Op, seen outbox.Seen, pr string) (stop, done bool, msg string, err error) {
	if j.h.target == nil {
		return false, false, "", nil
	}
	r, stop, err := j.h.target(p, ctx, j, seen, pr)
	switch {
	case err != nil:
		return true, false, "", err
	case !stop:
		return false, false, "", nil
	}
	done, msg, err = p.finish(ctx, o, r, j.res)
	return true, done, msg, err
}

// The finishes: what a done operation's approval records, tells and revokes.

// finishRespond records what o made (design.md 6.4); the approval through is revoked and
// told as responded.
func finishRespond(p *sender, ctx context.Context, tx Tx, sent, cur outbox.Op, _ outbox.Report, now time.Time) (func(*readmodel.SendResult), error) {
	if err := p.recordRespond(ctx, tx, sent, true, now); err != nil {
		return nil, err
	}
	through, err := approvalDone(tx, cur.ApprovalID)
	switch {
	case err != nil:
		return nil, err
	case !through && cur.Kind == outbox.KindRequest:
		// A resolve is left (the request does not wait for it): the request alone is revoked,
		// for nothing on GitHub tells that it was sent (owedRevokes).
		return func(res *readmodel.SendResult) { p.revokeDone(res, cur, false) }, nil
	case !through:
		return nil, nil
	}
	ops, err := tx.OpsOfApproval(cur.ApprovalID)
	if err != nil {
		return nil, err
	}
	pushOnly := !slices.ContainsFunc(ops, func(o outbox.Op) bool { return o.Kind != outbox.KindPush })
	return func(res *readmodel.SendResult) {
		p.revoke(res, cur.ApprovalID)
		res.Responded = append(res.Responded, cur.ChangeID)
		if pushOnly {
			res.PushOnly = append(res.PushOnly, cur.ChangeID)
		}
		res.Stacked = res.Stacked || (cur.Respond != nil && cur.Respond.IsPending())
	}, nil
}

// finishReview records what o made (design-review.md 3.4); the approval through records
// the head reviewed, is revoked, and is told as a review, or as replies sent when it made
// no review (only replies and resolves, #42).
func finishReview(p *sender, ctx context.Context, tx Tx, sent, cur outbox.Op, _ outbox.Report, now time.Time) (func(*readmodel.SendResult), error) {
	if err := p.recordReview(ctx, tx, sent, true, now); err != nil {
		return nil, err
	}
	reviewed, err := approvalDone(tx, cur.ApprovalID)
	if err != nil || !reviewed {
		return nil, err
	}
	if err := recordReviewed(tx, sent, now); err != nil {
		return nil, err
	}
	// Stacked: the approval had a pending review (only resolves reach at once).
	ops, err := tx.OpsOfApproval(cur.ApprovalID)
	if err != nil {
		return nil, err
	}
	stacked, made := false, false
	for _, x := range ops {
		stacked = stacked || x.Kind == outbox.KindPendingReview
		made = made || x.Kind == outbox.KindPendingReview || x.Kind == outbox.KindSubmitReview
	}
	did := readmodel.ReviewSentOf(ops)
	return func(res *readmodel.SendResult) {
		p.revoke(res, cur.ApprovalID)
		if made {
			res.Reviewed = append(res.Reviewed, cur.ChangeID)
			res.Review = &did
			res.Stacked = res.Stacked || stacked
			return
		}
		res.Responded = append(res.Responded, cur.ChangeID)
	}, nil
}

// finishMerge records the merge (design.md 6.6 の 3) and what is to be removed after it, as
// the payload sent says (whose signature was checked); the approval is revoked, its cleanup
// is not (outbox.RevokeCleanupID). With GitHub's branch still to delete, only the merge is
// (as finishCreate), the approval when that is done.
func finishMerge(p *sender, _ context.Context, tx Tx, sent, cur outbox.Op, r outbox.Report, now time.Time) (func(*readmodel.SendResult), error) {
	stack := sent.Merge != nil && sent.Merge.IsStack() && r.Stack != nil
	if stack {
		if err := recordLayers(tx, r, now); err != nil {
			return nil, err
		}
		for _, l := range r.Stack.Merged {
			if err := recordCleanup(tx, sent, l.ChangeID, l.OtherHead(), now); err != nil {
				return nil, err
			}
		}
	} else {
		if err := recordMerged(tx, cur.ChangeID, now); err != nil {
			return nil, err
		}
		if err := recordCleanup(tx, sent, sent.ChangeID, r.OtherHead, now); err != nil {
			return nil, err
		}
	}
	through, err := approvalDone(tx, cur.ApprovalID)
	if err != nil {
		return nil, err
	}
	return func(res *readmodel.SendResult) {
		p.revokeDone(res, cur, through)
		if stack {
			for _, l := range r.Stack.Merged {
				if !l.OtherHead() {
					p.merged.add(sent.ApprovalID, l.HeadOID, l.Commit)
				}
			}
			tellLayers(res, *sent.Merge, r)
			return
		}
		if sent.Merge != nil && !r.OtherHead {
			p.merged.add(sent.ApprovalID, sent.Merge.HeadOID, r.MergeCommit)
		}
		res.Merged = append(res.Merged, cur.ChangeID)
		if m := sent.Merge; m != nil {
			res.Made = append(res.Made, readmodel.MergeMade{ChangeID: cur.ChangeID, Number: m.Number, Base: termsafe.VisibleText(m.BaseBranch),
				Method: readmodel.MethodWord(m.Method), Commit: r.MergeCommit})
		}
	}, nil
}

// revokeDone revokes o, done: the whole of its approval when all of it is (through), or o
// alone, so that the rest can be sent still.
func (p *sender) revokeDone(res *readmodel.SendResult, o outbox.Op, through bool) {
	if through {
		p.revoke(res, o.ApprovalID)
		return
	}
	p.revoke(res, revokeID(o.ApprovalID, o.Seq))
}

// finishDeleteBranch records how the deletion of GitHub's branch ended (deleted, or kept and
// why); the approval to merge is through, unless another layer's branch of a stack is not.
func finishDeleteBranch(p *sender, _ context.Context, tx Tx, sent, cur outbox.Op, r outbox.Report, now time.Time) (func(*readmodel.SendResult), error) {
	tell, err := putGHBranch(tx, sent, r.Cleanup, false, now)
	if err != nil {
		return nil, err
	}
	through, err := approvalDone(tx, cur.ApprovalID)
	if err != nil {
		return nil, err
	}
	return func(res *readmodel.SendResult) {
		p.revokeDone(res, cur, through)
		tell(res)
	}, nil
}

// failedDeleteBranch records that GitHub's branch could not be deleted; the operation stays
// for the user to send again or discard, and the merge as it is.
func failedDeleteBranch(tx Tx, o outbox.Op, r outbox.Report, now time.Time) (func(*readmodel.SendResult), error) {
	why := r.Cleanup
	if why == "" {
		why = review.FailedStep
	}
	return putGHBranch(tx, o, why, true, now)
}

// putGHBranch writes the cleanup's step of GitHub's branch as o, its deletion, ended.
func putGHBranch(tx Tx, o outbox.Op, why review.CleanupReason, failed bool, now time.Time) (func(*readmodel.SendResult), error) {
	id, err := storedChange(o.ChangeID)
	if err != nil {
		return nil, err
	}
	row := review.CleanupRow{ChangeID: id, ApprovalID: o.ApprovalID, Step: review.CleanupGHBranch, State: review.CleanupDone, Reason: why, UpdatedAt: now}
	switch {
	case failed:
		row.State = review.CleanupFailed
	case why != "":
		row.State = review.CleanupKept
	}
	if err := tx.PutCleanup(row); err != nil {
		return nil, err
	}
	return func(res *readmodel.SendResult) {
		if o.Merge == nil {
			return
		}
		res.Branches = append(res.Branches, readmodel.CleanupChange{ChangeID: id, Number: o.Merge.Number, Steps: []readmodel.CleanupDone{{
			Step: row.Step, State: row.State, Reason: why, Shown: termsafe.VisibleText(o.Merge.Branch),
			Why: readmodel.StepWhy(i18n.Default(), row.Step, why, review.WorktreeCheck{})}}})
	}, nil
}

// finishCreate links the change to the pull request the create made, signed. The approval
// is through: none of it is to be sent again. Failing to note it leaves only what the
// store's states guard. With a review request after it, only the push and the create are
// (request-reviewers design.md 5.2), the approval when the request is through.
func finishCreate(p *sender, _ context.Context, tx Tx, _, cur outbox.Op, r outbox.Report, now time.Time) (func(*readmodel.SendResult), error) {
	id, err := storedChange(cur.ChangeID)
	if err != nil {
		return nil, err
	}
	if err := tx.SetPublished(review.PRCreated{ChangeID: id, Number: r.Result.Number, NodeID: r.Result.NodeID, URL: r.Result.URL}, now); err != nil {
		return nil, err
	}
	if err := p.signLink(tx, id); err != nil {
		return nil, err
	}
	hasRequest, err := approvalHasRequest(tx, cur.ApprovalID)
	if err != nil {
		return nil, err
	}
	return func(res *readmodel.SendResult) {
		if hasRequest {
			p.revoke(res, revokeID(cur.ApprovalID, 1), revokeID(cur.ApprovalID, 2))
		} else {
			p.revoke(res, cur.ApprovalID)
		}
		res.PRNumber, res.PRURL, res.PRFound = cur.Result.Number, termsafe.TextOf(cur.Result.URL), r.Found
		res.Created = append(res.Created, readmodel.PublishMade{ChangeID: cur.ChangeID, Number: res.PRNumber, URL: res.PRURL})
	}, nil
}

// finishPublishRequest: the approval to publish is through with its review request.
func finishPublishRequest(p *sender, _ context.Context, _ Tx, _, cur outbox.Op, _ outbox.Report, _ time.Time) (func(*readmodel.SendResult), error) {
	return func(res *readmodel.SendResult) { p.revoke(res, cur.ApprovalID) }, nil
}

// sendPublish sends a push or the create of an approval to publish (design.md 7.3).
func (p *sender) sendPublish(ctx context.Context, j sendJob) (bool, string, error) {
	o, s, c, m, res := j.v.Op(), j.s, j.c, j.m, j.res
	// A create that may have been made is looked for before anything else: a pull request
	// yugao made is never lost, even when what was approved changed since.
	if j.h.findMade && o.Verify {
		lk := p.remote.Find(ctx, j.v, s.tokens(), o.FirstSentAt)
		switch {
		case lk.Found != nil:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Sent, Result: *lk.Found, Found: true}, res)
		case lk.Failed != nil:
			return p.finish(ctx, o, *lk.Failed, res)
		case lk.Moved:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tRepoMoved.In(i18n.Default())}, res)
		case !lk.Complete:
			// Not every pull request of the branch could be read: counted, so that it
			// ends as failed (still to be looked for) and the user can retry or discard it.
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Retryable,
				Message: tLookingIncomplete.In(i18n.Default())}, res)
		case !o.FirstSentAt.IsZero() && p.remote.Now().Sub(o.FirstSentAt) < outbox.ResendAfter:
			return false, tLooking.In(i18n.Default()), nil
		}
		// Every pull request was read and none is the create's: it was not made.
	}

	cur, _, err := p.loc.current(ctx, c, m)
	approved := outbox.Approved(j.approval)
	// The link and body language are the approved ones: .asana.json is not read again (design.md 5 章).
	cur.Draft, cur.ViewerID, cur.TaskLink, cur.Lang = approved.Draft, approved.ViewerID, approved.TaskLink, approved.Lang
	switch {
	case err != nil:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: changedAfterErr(err)}, res)
	case !outbox.ValidBodyLang(approved.Lang):
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrBadLang.Error()}, res)
	case cur.Digest() != o.Digest:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: changedAfter(joined(outbox.Changes(approved, cur)))}, res)
	}
	// The account first: the base is read as gh's account now, and what another account
	// cannot see would be told as a base not on GitHub (#239).
	if stop, done, msg, err := p.checkViewer(ctx, o, res); stop {
		return done, msg, err
	}
	// The push sends what the base has that GitHub has not, too: the base approved must
	// be GitHub's, or one GitHub's has (ADR 0100).
	if o.Kind == outbox.KindPush {
		refuse, err := githubBase(ctx, p.reads, p.git, m, cur.PushURL, c.BaseBranch, cur.BaseOID)
		switch {
		case err != nil:
			// What git says (a key refused, a commit not read) is this push's trouble alone.
			r, api := unreadReport(err)
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.NotSent, RemoteAway: !api || r.RemoteAway, Message: termsafe.ErrorText(err).String()}, res)
		case refuse != nil:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
				Message: termsafe.String(i18n.Message(i18n.Default(), refuse))}, res)
		}
	}
	return p.sendNow(ctx, j, o)
}

// checkViewer checks the token's account is the one o was approved as: stop, o is finished
// with why not.
func (p *sender) checkViewer(ctx context.Context, o outbox.Op, res *readmodel.SendResult) (stop, done bool, msg string, err error) {
	r := p.viewerNow(ctx, o)
	if r == nil {
		return false, false, "", nil
	}
	done, msg, err = p.finish(ctx, o, *r, res)
	return true, done, msg, err
}

// viewerNow is why the token's account is not told to be the one o was approved as (nil: it
// is).
func (p *sender) viewerNow(ctx context.Context, o outbox.Op) *outbox.Report {
	viewer, err := p.reads.Viewer(ctx)
	switch {
	case err != nil:
		return &outbox.Report{Outcome: outbox.NotSent, Message: termsafe.ErrorText(err).String()}
	case viewer.ID != o.Viewer.ID:
		return &outbox.Report{Outcome: outbox.Moved, Message: viewerChanged(o.Viewer.Login, viewer.Login)}
	}
	return nil
}

// signLink signs the link of the change to the pull request its create just made, in the
// transaction that records the create done (openspec/changes/archive/2026-12-04-review-response design.md
// 2.5: the user approved it). A key that cannot sign leaves the link unsigned: the user
// links it again with B.
func (p *sender) signLink(tx Tx, changeID review.ChangeID) error {
	if p.linker == nil {
		return nil
	}
	c, err := tx.Change(changeID)
	if err != nil {
		return err
	}
	m, _, err := tx.RepoMeta()
	if err != nil {
		return err
	}
	link := review.LinkOf(c, m)
	if !link.Complete() {
		return nil
	}
	sig, err := p.linker.SignLink(link.Message())
	if err != nil {
		return nil
	}
	return tx.SetPRLinkSig(changeID, sig)
}
