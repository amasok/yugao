package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// What the user has seen of what is to be sent (openspec/changes/archive/2026-12-26-send-all design-approve.md
// 1 章). A record is written when the user (user:tui) puts a thing in what to send as it was
// shown, or saves a text of one's own; it is signed, so that no other process that writes
// the store makes one. Who a text says wrote it decides nothing: a record of the very
// content does. ApproveAll asks for the records (approve_all.go).

var (
	tNoSeenSigner   = i18n.New("見た記録を残す仕組みがありません", "there is nothing to record what was seen with")
	errNoSeenSigner = i18n.Errorf(tNoSeenSigner)
)

// SeenVerifier checks the signature of a record of what the user saw. No key yet is no
// valid signature.
type SeenVerifier interface {
	VerifySeen(msg []byte, sig string) (bool, error)
}

// SeenSigner signs the records too, with a key of their own (the TUI only).
type SeenSigner interface {
	SeenVerifier
	SignSeen(msg []byte) (string, error)
}

// PushRunsReader reads what runs on a push to remote (PublishGit's).
type PushRunsReader interface {
	PushRuns(ctx context.Context, remote string) ([]outbox.PushRun, error)
}

// WithSendSeen lets the use cases record what the user saw (without it nothing is recorded,
// and MarkSendSeen is refused).
func (r *Review) WithSendSeen(signer SeenSigner, runs PushRunsReader) *Review {
	mustHave("WithSendSeen", "the signer of what was seen", signer)
	mustHave("WithSendSeen", "the reader of what runs on a push", runs)
	r.seen, r.pushRuns = signer, runs
	return r
}

// MarkSendSeen records that the user saw item of the change as it was shown: shown is the
// digest (review.SeenDigest) of what the screen had. When what is to be sent is another
// now, or there is none, nothing is recorded (ErrChanged).
func (r *Review) MarkSendSeen(ctx context.Context, by actor.Actor, changeRef string, item review.SendItemName, shown string) error {
	if err := actor.Check(by, actor.OpMarkSendSeen); err != nil {
		return err
	}
	if r.seen == nil {
		return errNoSeenSigner
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return err
	}
	return r.store.Update(ctx, func(tx Tx) error {
		now, ok, err := sendItemNow(ctx, tx, r.pushRuns, id, item)
		if err != nil {
			return err
		}
		if !ok || review.SeenDigest(now) != shown {
			return ErrChanged
		}
		s, err := r.signSeen(tx, id, now)
		if err != nil {
			return err
		}
		return tx.PutSendSeen(s)
	})
}

// signSeen is the signed record that item of change id is seen now.
func (r *Review) signSeen(tx ReadTx, id review.ChangeID, item review.SendItem) (review.SendSeen, error) {
	m, _, err := tx.RepoMeta()
	if err != nil {
		return review.SendSeen{}, err
	}
	s := review.SendSeen{ChangeID: id, Item: item.Name(), Digest: review.SeenDigest(item), SeenAt: r.now()}
	s.MAC, err = r.seen.SignSeen(review.SeenMessage(m.Repo(), s))
	return s, err
}

// keepSeen records item name of change id as it is in tx, after the user's write there
// (accepting a proposal as it was shown, saving a text). Nothing is recorded for another
// writer, for what is not sent, nor when the record cannot be signed: the write itself
// needs no key, and what has no record is only shown as not seen.
func (r *Review) keepSeen(ctx context.Context, tx Tx, by actor.Actor, id review.ChangeID, name review.SendItemName) error {
	if r.seen == nil || !by.Can(actor.OpMarkSendSeen) {
		return nil
	}
	now, ok, err := sendItemNow(ctx, tx, r.pushRuns, id, name)
	if err != nil || !ok {
		return err
	}
	s, err := r.signSeen(tx, id, now)
	if err != nil {
		return nil
	}
	return tx.PutSendSeen(s)
}

// sawNow reports whether the user has seen item name of change id as it is in tx: what the
// writes ask before they change it. A signature that cannot be checked is none.
func (r *Review) sawNow(ctx context.Context, tx Tx, id review.ChangeID, name review.SendItemName) (bool, error) {
	if r.seen == nil {
		return false, nil
	}
	now, ok, err := sendItemNow(ctx, tx, r.pushRuns, id, name)
	if err != nil || !ok {
		return false, err
	}
	seen, err := sendSeenOf(tx, r.seen, id, now)
	return err == nil && seen[name], nil
}

// keepSeenThread is keepSeen of the draft on thread th of change c. The screens hand the
// draft's text over, not its line: a draft whose line moved since it was made may have been
// shown at another, and is left to be seen again.
func (r *Review) keepSeenThread(ctx context.Context, tx Tx, by actor.Actor, c review.Change, th review.Thread) error {
	if !th.IsGitHub() && !atItsLine(th) {
		return nil
	}
	return r.keepSeen(ctx, tx, by, c.ID, threadItem(c, th))
}

// atItsLine reports whether local thread th points at the line it was made on.
func atItsLine(th review.Thread) bool {
	a, now := th.Anchor, th.Current
	if a == nil || now == nil {
		return false
	}
	start := func(start, line int) int {
		if start == 0 {
			return line
		}
		return start
	}
	return a.Path == now.Path && a.Line == now.Line && start(a.StartLine, a.Line) == start(now.StartLine, now.Line)
}

// TextsShown is what the input of a title and body was opened on, besides the texts written:
// the branches of a pull request not made yet, or GitHub's title and body (CanonBody) that a
// rewrite changes.
type TextsShown struct{ Base, Head, Title, Body string }

// now reports whether change c still has what was shown.
func (s TextsShown) now(tx ReadTx, c review.Change) (bool, error) {
	if c.State != review.StatePublished {
		return s.Base == c.BaseBranch && s.Head == c.HeadBranch, nil
	}
	snap, ok, err := tx.PRSnapshot(c.ID)
	return ok && s.Title == snap.Title && s.Body == review.CanonBody(snap.Body), err
}

// keepSeenTexts runs write, the user's writing of change c's title and body (each nil when
// it is not written), and records them as seen when the whole was seen before write. Else
// they are recorded only if shown (the user was shown the texts written whole, and what they
// are put on as it is now) and write leaves no text in what is sent that was not written
// here: the title and the body are one thing to send.
func (r *Review) keepSeenTexts(ctx context.Context, tx Tx, by actor.Actor, c review.Change, title, body *string, shown bool, write func() error) error {
	if r.seen == nil || !by.Can(actor.OpMarkSendSeen) {
		return write()
	}
	name := review.SendPublish
	if c.State == review.StatePublished {
		name = review.SendEdit
	}
	whole, err := r.sawNow(ctx, tx, c.ID, name)
	if err != nil {
		return err
	}
	if err := write(); err != nil {
		return err
	}
	if !whole && !shown {
		return nil
	}
	if !whole {
		needTitle, needBody := true, true
		if name == review.SendEdit {
			e, _, err := tx.PREdit(c.ID)
			if err != nil {
				return err
			}
			needTitle, needBody = e.Title != nil, e.Body != nil
		}
		if (needTitle && title == nil) || (needBody && body == nil) {
			return nil
		}
	}
	return r.keepSeen(ctx, tx, by, c.ID, name)
}

// sendSeenOf tells which of items, things to send of change id with the content they have
// now, the user has seen: those with a record of that very content whose signature checks
// out with v, of this repository, change and item.
func sendSeenOf(tx ReadTx, v SeenVerifier, id review.ChangeID, items ...review.SendItem) (map[review.SendItemName]bool, error) {
	m, _, err := tx.RepoMeta()
	if err != nil {
		return nil, err
	}
	out := map[review.SendItemName]bool{}
	for _, it := range items {
		s, ok, err := tx.SendSeen(id, it.Name())
		if err != nil {
			return nil, err
		}
		if !ok || s.Digest != review.SeenDigest(it) {
			continue
		}
		// The message is of what is asked, not of what the row says.
		msg := review.SeenMessage(m.Repo(), review.SendSeen{ChangeID: id, Item: it.Name(), Digest: s.Digest})
		if ok, err = v.VerifySeen(msg, s.MAC); err != nil {
			return nil, err
		}
		if ok {
			out[it.Name()] = true
		}
	}
	return out, nil
}

// threadItem names what the draft on thread th of change c is sent as: the review's body on
// the conversation of another person's pull request, else the thread's own.
func threadItem(c review.Change, th review.Thread) review.SendItemName {
	if c.IsTheirs() && th.IsGitHub() && th.GH.Subject == review.SubjectConversation {
		return review.SendReview
	}
	return review.ThreadItemName(th.ID)
}

// sendItemNow is item name of change id with the content the store has now; ok is false
// when there is nothing to send of that name. GitHub's side is the last sync's copy: when
// it has moved since, what an approval makes is of another digest, and so not seen. runs is
// asked for push-runs only.
func sendItemNow(ctx context.Context, tx ReadTx, runs PushRunsReader, id review.ChangeID, name review.SendItemName) (review.SendItem, bool, error) {
	none := func(err error) (review.SendItem, bool, error) { return review.SendItem{}, false, err }
	c, err := tx.Change(id)
	if err != nil {
		return none(err)
	}
	m, _, err := tx.RepoMeta()
	if err != nil || m.Repo() == "" {
		return none(err)
	}
	// (another person's pull request is an open change until it is closed)
	mine, published := !c.IsTheirs(), c.State == review.StatePublished
	if c.State != review.StateOpen && (!mine || !published) {
		return none(nil)
	}
	switch name {
	case review.SendPush:
		if !mine {
			return none(nil)
		}
		// Before the pull request nothing says what GitHub has: what is shown, and so seen, is
		// what is over the base, which an agent may change.
		from, oid := c.BaseOID, c.HeadOID
		if published {
			snap, ok, err := tx.PRSnapshot(id)
			if err != nil || !ok {
				return none(err)
			}
			from = snap.HeadOID
			rs, err := tx.Requests(id)
			if err != nil {
				return none(err)
			}
			// An accepted fix (@f) is what is pushed, over the head it was asked on.
			if fix := acceptedFixOf(rs); fix != nil && fix.HeadOID == from {
				oid = fix.AcceptedOID
			}
		}
		return review.SeenPushItem(m.Repo(), c.HeadBranch, from, oid), true, nil
	case review.SendPushRuns:
		if !mine || runs == nil {
			return none(nil)
		}
		rs, err := runs.PushRuns(ctx, m.Remote)
		if err != nil {
			return none(&pushRunsError{err})
		}
		return review.SeenPushRunsItem(outbox.PushRunsDigest(rs)), true, nil
	case review.SendPublish:
		if !mine || published {
			return none(nil)
		}
		return review.SeenPublishItem(m.Repo(), c.BaseBranch, c.HeadBranch, c.Title, c.Body), true, nil
	case review.SendEdit:
		if !mine || !published {
			return none(nil)
		}
		return editItemNow(tx, c)
	case review.SendVerdict:
		if mine {
			return none(nil)
		}
		p, ok, err := tx.ReviewProposal(id)
		if err != nil || !ok || !p.Current(c) {
			return none(err)
		}
		return review.SeenVerdictItem(c.PRNodeID, p), true, nil
	case review.SendReview:
		if mine {
			return none(nil)
		}
		ths, err := tx.Threads(id)
		if err != nil {
			return none(err)
		}
		for _, th := range ths {
			if threadItem(c, th) == name {
				return draftItemNow(tx, c, th)
			}
		}
		return none(nil)
	}
	if thID, ok := name.Thread(); ok {
		th, err := tx.Thread(thID)
		if err != nil {
			return none(ignoreNotFound(err))
		}
		if threadItem(c, th) != name {
			return none(nil)
		}
		return draftItemNow(tx, c, th)
	}
	if art, ok := name.Artifact(); ok && mine && published {
		return artifactItemNow(tx, c, art)
	}
	return none(nil)
}

// editItemNow is the rewrite of published change c's pull request as its proposal makes it
// on the copy of GitHub's.
func editItemNow(tx ReadTx, c review.Change) (review.SendItem, bool, error) {
	e, ok, err := tx.PREdit(c.ID)
	if err != nil || !ok {
		return review.SendItem{}, false, err
	}
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil || !ok || !snap.TextRead || (e.Body != nil && snap.BodyCut) {
		return review.SendItem{}, false, err
	}
	afterTitle, afterBody := editAfter(&e, snap.Title, snap.Body)
	var title, body *review.SeenChange
	if afterTitle != snap.Title {
		title = &review.SeenChange{Before: snap.Title, After: afterTitle}
	}
	if afterBody != snap.Body {
		body = &review.SeenChange{Before: snap.Body, After: afterBody}
	}
	if title == nil && body == nil {
		return review.SendItem{}, false, nil
	}
	return review.SeenEditItem(c.PRNodeID, title, body), true, nil
}

// draftItemNow is the draft on thread th of change c with where it goes: false for a draft
// that goes nowhere (a local memo, a question, a line out of the diff) and for no draft.
func draftItemNow(tx ReadTx, c review.Change, th review.Thread) (review.SendItem, bool, error) {
	rp, ok, err := tx.LiveReply(th.ID)
	if err != nil || !ok {
		return review.SendItem{}, false, err
	}
	it, ok := seenDraftItem(c, th, rp)
	return it, ok, nil
}

// seenDraftItem is draftItemNow for rp, the draft on thread th.
func seenDraftItem(c review.Change, th review.Thread, rp review.GHReply) (review.SendItem, bool) {
	none := review.SendItem{}
	if th.ChangeID != c.ID || th.Question || c.PRNodeID == "" || rp.ChangeID != c.ID {
		return none, false
	}
	switch {
	case !th.IsGitHub():
		if !th.IsLineDraftThread(c) || th.State == review.ThreadResolved || th.Anchor == nil || th.Current == nil || th.Outdated {
			return none, false
		}
		at := th.Current
		return review.SeenLineItem(th.ID, c.PRNodeID, at.Path, string(th.Anchor.Side), at.StartLine, at.Line, rp.Body), true
	case th.GH.Gone:
		return none, false
	case th.GH.Subject == review.SubjectConversation && c.IsTheirs():
		return review.SeenReviewItem(c.PRNodeID, rp.Body), true
	case th.GH.Subject == review.SubjectConversation:
		return review.SeenCommentItem(th.ID, c.PRNodeID, rp.Body), true
	case th.GH.NodeID == "":
		return none, false
	}
	return review.SeenReplyItem(th.ID, th.GH.NodeID, rp.Body), true
}

// artifactItemNow is change c's proposal of the artifact named name, over the copy of what
// GitHub has.
func artifactItemNow(tx ReadTx, c review.Change, name string) (review.SendItem, bool, error) {
	d, err := artifactDraftNamed(tx, c.ID, name)
	if err != nil || d == nil {
		return review.SendItem{}, false, err
	}
	copies, viewer, err := artifactCopies(tx, c.ID)
	if err != nil {
		return review.SendItem{}, false, err
	}
	before, _ := review.ArtifactBefore(copies, d.Name, viewer)
	return review.SeenArtifactItem(c.PRNodeID, d.Name, d.Body, before.Number, before.BodySHA), true, nil
}

// dropSendSeen takes away the records of what o, done, sent, in the transaction that records
// it. A draft, a proposal or an artifact of the same name put meanwhile keeps its own.
func dropSendSeen(ctx context.Context, tx Tx, o outbox.Op) error {
	drop := func(change string, names ...review.SendItemName) error {
		id, err := storedChange(change)
		if err != nil {
			return ignoreNotFound(err)
		}
		for _, n := range names {
			switch n {
			case review.SendPush, review.SendPushRuns, review.SendVerdict: // what they are of stays in the store
			default:
				if _, waits, err := sendItemNow(ctx, tx, nil, id, n); err == nil && waits {
					continue
				}
			}
			if err := tx.DeleteSendSeen(id, n); err != nil {
				return err
			}
		}
		return nil
	}
	thread := func(id string) error {
		if t, err := storedThread(id); err == nil {
			return drop(o.ChangeID, review.ThreadItemName(t))
		}
		return nil
	}
	switch o.Kind {
	case outbox.KindPush:
		if o.Push != nil {
			return nil // (with the pull request it is pushed for: refused, both are approved again)
		}
		return drop(o.ChangeID, review.SendPush, review.SendPushRuns)
	case outbox.KindCreatePR:
		return drop(o.ChangeID, review.SendPush, review.SendPushRuns, review.SendPublish)
	case outbox.KindPublishStack:
		if o.PublishStack == nil {
			return nil
		}
		for _, l := range o.PublishStack.Layers {
			if err := drop(l.ChangeID, review.SendPush, review.SendPushRuns, review.SendPublish); err != nil {
				return err
			}
		}
	case outbox.KindUpdatePR:
		return drop(o.ChangeID, review.SendEdit)
	case outbox.KindPutArtifact:
		return drop(o.ChangeID, review.ArtifactItemName(outbox.ArtifactOf(o)))
	case outbox.KindReply, outbox.KindComment:
		return thread(o.Target)
	case outbox.KindReviewThread:
		if o.Review != nil && o.Review.Line != nil {
			return thread(o.Review.Line.ThreadID)
		}
	case outbox.KindReviewBody:
		if o.ApprovalKind == outbox.ApprovalReview {
			return drop(o.ChangeID, review.SendReview)
		}
		return thread(o.Target) // the comment stacked on the pending review of one's own
	case outbox.KindSubmitReview:
		if o.Review != nil {
			for _, l := range o.Review.Lines {
				if err := thread(l.ThreadID); err != nil {
					return err
				}
			}
		}
		return drop(o.ChangeID, review.SendReview, review.SendVerdict)
	}
	return nil
}
