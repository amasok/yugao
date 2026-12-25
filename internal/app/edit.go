package app

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Rewriting a published change's pull request's title and body (#166,
// openspec/changes/archive/2026-12-15-pr-edit design.md 4〜6 章): the confirmation screen (PrepareEdit) reads
// GitHub's title and body (before) and makes the after from the proposal (pr_edits); the
// user's approval (ApproveEdit) is checked against the proposal as it is in the
// transaction; and the rewrite (sendEdit, from Send) reads the pull request again and is
// sent only when GitHub still has the before.

// EditRemote is what rewriting asks of GitHub: a part of RemoteSender (ghsync.Sender).
type EditRemote interface {
	// PullRequestText reads again the pull request of the rewrite v: whether its title and
	// body are the approved before or after (GitHub's text is not handed out).
	PullRequestText(ctx context.Context, v outbox.Verified) outbox.EditSeen
	// UpdatePullRequest sends the rewrite v: only the fields it changes.
	UpdatePullRequest(ctx context.Context, v outbox.Verified) outbox.Report
}

// EditBlockedError is the screen of a rewrite refused: what is not as it must be, in words
// (as MergeBlockedError). Moved: the only reason is that GitHub changed a field the
// proposal changes after it was made (the TUI offers to write it again on GitHub's).
type EditBlockedError struct {
	Reasons []string
	Moved   bool
	why     []error
}

// editBlocked is the EditBlockedError of why.
func editBlocked(why []error) *EditBlockedError {
	e := &EditBlockedError{why: why, Moved: len(why) > 0}
	for _, w := range why {
		e.Reasons = append(e.Reasons, i18n.Message(i18n.Default(), w))
		if w != whyEditMovedTitle && w != whyEditMovedBody {
			e.Moved = false
		}
	}
	return e
}

func (e *EditBlockedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *EditBlockedError) Localize(l i18n.Lang) string {
	rs := make([]string, len(e.why))
	for i, w := range e.why {
		rs[i] = i18n.Message(l, w)
	}
	return tEditBlocked.F(l, strings.Join(rs, tReasonsJoin.In(l)))
}

// Why the screen of a rewrite does not open (design.md 4.2): compared as values (but the
// unsafe ones, which name the character).
var (
	whyEditMovedTitle = i18n.Errorf(tWhyEditMovedTitle)
	whyEditMovedBody  = i18n.Errorf(tWhyEditMovedBody)
	whyEditTooLong    = i18n.Errorf(tWhyEditTooLong)
	whyEditAfterLong  = i18n.Errorf(tWhyEditAfterLong)
	whyEditOthers     = i18n.Errorf(tWhyEditOthers)
)

// editOps tells how a change's operations stand for a rewrite (design.md 4.5): others, an
// operation of another approval is not finished; sending, a rewrite is pending or being
// sent; again, a rewrite is held or failed (the approval discards it). An operation that
// puts an artifact (not in s.all) is another approval's only while it is pending or being
// sent: held or failed, it stops no rewrite (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md
// 4 章).
func editOps(s opsState) (again, others, sending bool) {
	for _, o := range s.artifacts {
		if o.State == outbox.Pending || o.State == outbox.Sending {
			others = true
		}
	}
	for _, o := range s.all {
		switch {
		case !o.State.Unfinished():
		case o.ApprovalKind != outbox.ApprovalEdit:
			others = true
		case o.State == outbox.Pending || o.State == outbox.Sending:
			sending = true
		default:
			again = true
		}
	}
	return again, others, sending
}

// editOnly is s with only the rewrites' operations: what an approval of a rewrite
// discards (queue) are the earlier rewrites only.
func editOnly(s opsState) opsState {
	var ops []outbox.Op
	for _, o := range s.all {
		if o.ApprovalKind == outbox.ApprovalEdit {
			ops = append(ops, o)
		}
	}
	return opsStateOf(ops)
}

// firstUnsafe names the first character of s that termsafe.Safe refuses ("U+XXXX"), as a
// character is judged after the one before it.
func firstUnsafe(s string) string {
	if !utf8.ValidString(s) {
		return "U+FFFD"
	}
	prev := ""
	for _, r := range s {
		cur := string(r)
		if !termsafe.Safe(prev + cur) {
			return fmt.Sprintf("U+%04X", r)
		}
		prev = cur
	}
	return "U+FFFD"
}

// unsafeText is nil when s may be shown as it is; else why not, naming the character.
func unsafeText(s string, t i18n.Text) error {
	if utf8.ValidString(s) && termsafe.Safe(s) {
		return nil
	}
	return i18n.Errorf(t, "⟨"+firstUnsafe(s)+"⟩")
}

// editAfter is the title and body sent for proposal e on GitHub's before (design.md 4.4):
// a field the proposal changes is its value (the body with the before's markers carried
// over), else the before.
func editAfter(e *review.PREdit, beforeTitle, beforeBody string) (title, body string) {
	title, body = beforeTitle, beforeBody
	if e == nil {
		return title, body
	}
	if e.Title != nil {
		title = *e.Title
	}
	if e.Body != nil {
		body = outbox.WithInherited(*e.Body, beforeBody)
	}
	return title, body
}

// editMatches reports whether proposal e (nil: none) makes the payload p: each field p
// sets is e's after on p's before, and e's writer is p's. A field p does not set is not
// compared (its before was not kept).
func editMatches(e *review.PREdit, p outbox.EditPayload) bool {
	if e == nil || string(e.CreatedBy) != p.ProposedBy {
		return false
	}
	if p.SetTitle && (e.Title == nil || *e.Title != p.AfterTitle) {
		return false
	}
	if p.SetBody && (e.Body == nil || outbox.WithInherited(*e.Body, p.BeforeBody) != p.AfterBody) {
		return false
	}
	return true
}

// EditDiff is the lines of before to after as a rewrite's screen shows them (the TUI's
// writing again on GitHub's text, design-ui.md 1.2): kept, removed and added, with their
// counts.
func EditDiff(before, after string) (lines []readmodel.EditLine, added, removed int) {
	return lineDiff(before, after)
}

// lineDiff is the lines of before to after: kept, removed and added, with their counts
// (anchor.TextHunks with the lines between its hunks).
func lineDiff(before, after string) (out []readmodel.EditLine, added, removed int) {
	a := strings.Split(before, "\n")
	line := func(op, s string) { out = append(out, readmodel.EditLine{Op: op, Text: termsafe.TextOf(s)}) }
	next := 0 // the first line of before not shown yet
	keep := func(to int) {
		for _, s := range a[next:to] {
			line(" ", s)
		}
		next = to
	}
	for _, h := range anchor.TextHunks(before, after) {
		if h.OldLines > 0 {
			keep(h.OldStart - 1)
		} else {
			keep(h.OldStart) // lines put after OldStart
		}
		for _, l := range h.Lines {
			if l.Kind == anchor.Del {
				line("-", l.Text)
			} else {
				line("+", l.Text)
			}
		}
		next += h.OldLines
		added, removed = added+h.NewLines, removed+h.OldLines
	}
	keep(len(a))
	return out, added, removed
}

// editGate is the store's stage of the screen of a rewrite (design.md 4.2 の 4〜6): a
// published change of one's own, no other approval unfinished, no rewrite being sent, the
// pull request open.
func editGate(c review.Change, s opsState, pr prSeen) error {
	if err := c.CheckEditable(); err != nil {
		return err
	}
	_, others, sending := editOps(s)
	switch {
	case others:
		return whyEditOthers
	case sending:
		return review.ErrEditSending
	}
	return prOpen(c, pr)
}

// PrepareEdit is the confirmation screen of rewriting the change's pull request's title
// and body (design.md 4.1): it syncs the pull request, reads GitHub's title and body, and
// opens only when they may be shown and the proposal was made on them; else it returns a
// *EditBlockedError with what is not. Without a proposal it opens with the after the
// before (Unchanged).
func (p *Publish) PrepareEdit(ctx context.Context, by actor.Actor, changeRef string) (readmodel.EditPreview, error) {
	return p.prepareEdit(ctx, by, changeRef, opening{})
}

func (p *Publish) prepareEdit(ctx context.Context, by actor.Actor, changeRef string, how opening) (readmodel.EditPreview, error) {
	var out readmodel.EditPreview
	if err := actor.Check(by, actor.OpPrepare); err != nil {
		return out, err
	}
	if p.sync == nil {
		return out, i18n.Errorf(tNoEditSender)
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	c, m, _, err := p.local().load(ctx, id)
	if err != nil {
		return out, err
	}
	if err := c.CheckEditable(); err != nil {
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
	return p.editOn(ctx, id, how, read, p.remote.Viewer)
}

// editOn is prepareEdit on read, just read on GitHub for a send of change id.
func (p *Publish) editOn(ctx context.Context, id review.ChangeID, how opening, read review.PRRead, ask askViewer) (readmodel.EditPreview, error) {
	var out readmodel.EditPreview
	c, m, s, err := p.local().load(ctx, id)
	if err != nil {
		return out, err
	}
	if s, _, err = how.on(s, outbox.ApprovalEdit); err != nil {
		return out, err
	}
	if err := c.CheckEditable(); err != nil {
		return out, err
	}
	link := review.LinkOf(c, m)
	snap := read.Snapshot
	if !linkVerified(p.linker, c, m) || snap.NodeID != link.NodeID || snap.Number != link.Number {
		return out, review.ErrLinkUnverified
	}
	if snap.State != review.PROpen {
		return out, ErrPRNotOpen
	}
	if review.BaseDiffers(c.BaseBranch, snap.BaseBranch) { // GitHub changed the base (#367)
		return out, review.ErrBaseMoved
	}
	var edit *review.PREdit
	var ths []review.Thread
	if err := p.store.View(ctx, func(tx ReadTx) error {
		e, ok, err := tx.PREdit(id)
		if err != nil {
			return err
		}
		if ok {
			edit = &e
		}
		ths, err = tx.Threads(id)
		return err
	}); err != nil {
		return out, err
	}
	if out, err = editPreview(c, m, s, edit, ths, read.RawTitle, read.RawBody, read.ReadAt); err != nil {
		return out, err
	}
	viewer, err := ask(ctx)
	if err != nil {
		return readmodel.EditPreview{}, err
	}
	out.Viewer, out.ViewerID = termsafe.TextOf(viewer.Login), viewer.ID
	return out, nil
}

// editPreview is the screen of a rewrite of change c (PrepareEdit's local stage) from
// GitHub's title and body as read (raw), by proposal edit (nil: none): a *EditBlockedError
// with what is not as it must be (design.md 4.2), or the screen but the viewer. ths are c's
// threads: those about the title or the body not resolved are only counted.
func editPreview(c review.Change, m review.RepoMeta, s opsState, edit *review.PREdit, ths []review.Thread, rawTitle, rawBody string,
	readAt time.Time) (readmodel.EditPreview, error) {
	var out readmodel.EditPreview
	if err := c.CheckEditable(); err != nil {
		return out, err
	}
	beforeTitle, beforeBody := review.NormalizeNL(rawTitle), review.NormalizeNL(rawBody)
	var why []error
	titleBad, bodyBad := unsafeText(beforeTitle, tWhyEditUnsafeTitle), unsafeText(beforeBody, tWhyEditUnsafeBody)
	if edit != nil {
		// 1: a field the proposal changes that GitHub changed since (not when it is one that
		// cannot be shown: its copy, made safe, always differs).
		if edit.Title != nil && titleBad == nil && review.TextDigest(beforeTitle) != edit.SeenTitle {
			why = append(why, whyEditMovedTitle)
		}
		if edit.Body != nil && bodyBad == nil && review.TextDigest(beforeBody) != edit.SeenBody {
			why = append(why, whyEditMovedBody)
		}
	}
	// 2: what GitHub has must be shown as it is.
	for _, bad := range []error{titleBad, bodyBad} {
		if bad != nil {
			why = append(why, bad)
		}
	}
	// 3: a body proposed on one too large to have been read whole.
	if edit != nil && edit.Body != nil && len(beforeBody) > review.MaxImportedBody {
		why = append(why, whyEditTooLong)
	}
	again, others, sending := editOps(s)
	if others {
		why = append(why, whyEditOthers)
	}
	if sending {
		why = append(why, review.ErrEditSending)
	}
	afterTitle, afterBody := editAfter(edit, beforeTitle, beforeBody)
	// Only a body that is sent is bounded (a title's rewrite leaves GitHub's body as it is).
	if edit != nil && edit.Body != nil && len(afterBody) > outbox.MaxSentBody {
		why = append(why, whyEditAfterLong)
	}
	if len(why) > 0 {
		return out, editBlocked(why)
	}
	link := review.LinkOf(c, m)
	out = readmodel.EditPreview{ChangeID: string(c.ID), Repo: termsafe.TextOf(m.Repo()), Owner: m.Owner, Name: m.Name,
		Number: link.Number, PRNodeID: link.NodeID, ReadAt: readAt.UTC(),
		BeforeTitle: termsafe.TextOf(beforeTitle), AfterTitle: termsafe.TextOf(afterTitle),
		BeforeBody: termsafe.TextOf(beforeBody), AfterBody: termsafe.TextOf(afterBody),
		BodyDiff: []readmodel.EditLine{}, Warnings: []termsafe.Text{}, Reapprove: again,
		BodyThreads: unresolvedBody(ths)}
	if edit != nil {
		out.HasProposal, out.ProposedBy, out.ProposedAt = true, termsafe.TextOf(string(edit.CreatedBy)), edit.UpdatedAt.UTC()
		out.ProposerKind = string(edit.CreatedBy.Kind())
	}
	out.SetTitle = afterTitle != beforeTitle
	out.SetBody = afterBody != beforeBody
	out.Unchanged = !out.SetTitle && !out.SetBody
	if out.SetBody {
		out.BodyDiff, out.Added, out.Removed = lineDiff(beforeBody, afterBody)
		out.Markers = len(review.OwnMarkers(beforeBody))
		out.CRLF = strings.Contains(rawBody, "\r\n")
	}
	if again {
		l := i18n.Default()
		for _, o := range s.stuck {
			if o.ApprovalKind != outbox.ApprovalEdit {
				continue
			}
			t := tEditHeldBefore
			if o.State == outbox.Failed {
				t = tEditFailedBefore
			}
			out.Warnings = append(out.Warnings, termsafe.TextOf(t.F(l, termsafe.String(o.Result.Message))))
		}
	}
	return out, nil
}

// ApproveEdit records the user's approval of the rewrite the screen shows (pv): the
// proposal is compared with the store as it is now, and ErrChanged is returned when it
// differs. An earlier rewrite held or failed is discarded. Only the TUI's user approves
// here (the browser through ApproveVerified).
func (p *Publish) ApproveEdit(ctx context.Context, by actor.Actor, pv readmodel.EditPreview) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveInTUI); err != nil {
		return nil, err
	}
	pl, err := p.planEdit(ctx, pv, planIn{now: p.now()})
	if err != nil {
		return nil, err
	}
	return p.core().queue(ctx, by, pl, nil)
}

// editPlan is an approval of a rewrite, checked before its transaction.
type editPlan struct {
	p          *Publish
	pv         readmodel.EditPreview
	id         review.ChangeID
	apID, opID string
	planIn
}

func (pl *editPlan) at() time.Time { return pl.now }

func (pl *editPlan) screen() (review.ChangeID, string) { return pl.id, readmodel.ScreenEdit }

// planEdit checks pv before the transaction and makes the new operation's ids.
func (p *Publish) planEdit(ctx context.Context, pv readmodel.EditPreview, in planIn) (*editPlan, error) {
	id, err := p.changeID(ctx, pv.ChangeID)
	if err != nil {
		return nil, err
	}
	if pv.ViewerID == "" || pv.PRNodeID == "" || !pv.HasProposal {
		if !pv.HasProposal {
			return nil, outbox.ErrEditUnchanged
		}
		return nil, ErrChanged
	}
	apID, err := p.newID(outbox.PrefixApproval)
	if err != nil {
		return nil, err
	}
	opID, err := p.newID(outbox.PrefixOp)
	if err != nil {
		return nil, err
	}
	return &editPlan{p: p, pv: pv, id: id, apID: apID, opID: opID, planIn: in}, nil
}

// build compares the screen's values with the change and its proposal as they are now and
// makes the rewrite's operation, writing nothing (design.md 5.2). The state it returns has
// the rewrites' operations only: those are what the approval discards.
func (pl *editPlan) build(_ context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error) {
	p, pv := pl.p, pl.pv
	c, err := tx.Change(pl.id)
	if err != nil {
		return nil, opsState{}, err
	}
	m, _, err := tx.RepoMeta()
	if err != nil {
		return nil, opsState{}, err
	}
	s, err := readOps(tx, pl.id)
	if err != nil {
		return nil, opsState{}, err
	}
	if pl.together {
		if s, err = s.together(outbox.ApprovalEdit); err != nil {
			return nil, opsState{}, err
		}
		if !pv.Reapprove && s.unfinished() {
			return nil, opsState{}, ErrChanged
		}
		// The list says how many threads on the texts are not resolved and asks nothing after y:
		// one more by then is to be seen first.
		ths, err := tx.Threads(pl.id)
		if err != nil {
			return nil, opsState{}, err
		}
		if unresolvedBody(ths) != pv.BodyThreads {
			return nil, opsState{}, ErrChanged
		}
	}
	snap, ok, err := tx.PRSnapshot(pl.id)
	if err != nil {
		return nil, opsState{}, err
	}
	if err := editGate(c, s, prSeenOf(snap, ok)); err != nil {
		return nil, opsState{}, err
	}
	link := review.LinkOf(c, m)
	if !samePR(p.linker, c, m, shownPR{Owner: pv.Owner, Name: pv.Name, Number: pv.Number, NodeID: pv.PRNodeID}) {
		return nil, opsState{}, ErrChanged
	}
	e, ok, err := tx.PREdit(pl.id)
	if err != nil {
		return nil, opsState{}, err
	}
	if !ok {
		return nil, opsState{}, ErrChanged
	}
	beforeTitle, beforeBody := pv.BeforeTitle.String(), pv.BeforeBody.String()
	// The proposal is still the one made on the before the screen read, and makes its after.
	afterTitle, afterBody := editAfter(&e, beforeTitle, beforeBody)
	if (e.Title != nil && review.TextDigest(beforeTitle) != e.SeenTitle) || (e.Body != nil && review.TextDigest(beforeBody) != e.SeenBody) ||
		afterTitle != pv.AfterTitle.String() || afterBody != pv.AfterBody.String() ||
		(afterTitle != beforeTitle) != pv.SetTitle || (afterBody != beforeBody) != pv.SetBody ||
		string(e.CreatedBy) != pv.ProposedBy.String() {
		return nil, opsState{}, ErrChanged
	}
	pay := outbox.EditPayload{Owner: m.Owner, Name: m.Name, Number: link.Number, PRNodeID: link.NodeID, ProposedBy: string(e.CreatedBy)}
	if pv.SetTitle {
		pay.SetTitle, pay.BeforeTitle, pay.AfterTitle = true, beforeTitle, afterTitle
	}
	if pv.SetBody {
		pay.SetBody, pay.BeforeBody, pay.AfterBody = true, beforeBody, afterBody
	}
	ops, err := outbox.NewEditApproval(outbox.EditApproval{ChangeID: string(c.ID), ApprovalID: pl.apID, ID: pl.opID, By: by, At: pl.now,
		Viewer: outbox.Viewer{ID: pv.ViewerID, Login: pv.Viewer.String()}, Edit: pay})
	return ops, editOnly(s), err
}

// sendEdit sends j's operation, the rewrite of an approval to rewrite (design.md 6.1),
// verified by sendOne: what is checked here first, then GitHub read again, and the
// rewrite at once.
func (p *sender) sendEdit(ctx context.Context, j sendJob) (bool, string, error) {
	v, c, m, res := j.v, j.c, j.m, j.res
	o := v.Op()
	ap := o.Edit
	if ap == nil {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tNoEditPayload.In(i18n.Default())}, res)
	}
	// 0. Here first, to keep short the time from the read to the write: the link and the
	// fingerprint (3), the proposal (4), the viewer.
	if !linkVerified(p.linker, c, m) {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tLinkChanged.In(i18n.Default())}, res)
	}
	link := review.LinkOf(c, m)
	cur := *ap
	cur.Owner, cur.Name, cur.Number, cur.PRNodeID = link.Owner, link.Name, link.Number, link.NodeID
	if outbox.EditDigest(cur, o.Viewer.ID) != o.Digest || outbox.EditDigest(*ap, o.Viewer.ID) != o.Digest {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: changedAfter(joined(outbox.EditChangesIn(i18n.Default(), *ap, cur)))}, res)
	}
	var edit *review.PREdit
	if err := p.store.View(ctx, func(tx ReadTx) error {
		e, ok, err := tx.PREdit(c.ID)
		if ok {
			edit = &e
		}
		return err
	}); err != nil {
		return false, "", err
	}
	if !editMatches(edit, *ap) {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tEditProposalMoved.In(i18n.Default())}, res)
	}
	if stop, done, msg, err := p.checkViewer(ctx, o, res); stop {
		return done, msg, err
	}
	moved, stop, err := p.pushMoved(ctx, j)
	if err != nil {
		return false, "", err
	}
	// 1・2. GitHub read again: done when it has the after already, held when it has
	// neither the before nor the after, thrown away when GitHub changed its base (#367:
	// the base of the link, whose signature was checked above).
	var r EditRemote = p.remote
	seen := r.PullRequestText(ctx, v)
	if rep, decided := outbox.EditCheck(*ap, seen, c.BaseBranch); decided {
		return p.finish(ctx, o, rep, res)
	}
	if stop {
		return p.finish(ctx, o, moved, res)
	}
	// 5. The rewrite at once (editWrite).
	return p.sendNow(ctx, j, o)
}

// editWrite sends the rewrite's fields.
func editWrite(p *sender, ctx context.Context, j sendJob) (outbox.Report, error) {
	var r EditRemote = p.remote
	return r.UpdatePullRequest(ctx, j.v), nil
}

// finishEdit records a rewrite done (design.md 6.2), in the transaction that records it:
// the proposal goes when it is still the one sent, and GitHub's title and body as it
// answered are copied as the sync copies them, so that a proposal made next is not on a
// copy older than the rewrite. The approval is revoked.
func finishEdit(p *sender, _ context.Context, tx Tx, sent, cur outbox.Op, r outbox.Report, now time.Time) (func(*readmodel.SendResult), error) {
	id, err := storedChange(cur.ChangeID)
	if err != nil {
		return nil, err
	}
	if sent.Edit != nil {
		e, ok, err := tx.PREdit(id)
		if err != nil {
			return nil, err
		}
		if ok && editMatches(&e, *sent.Edit) {
			if err := tx.DeletePREdit(id); err != nil {
				return nil, err
			}
		}
	}
	if r.Edited != nil {
		snap, ok, err := tx.PRSnapshot(id)
		if err != nil {
			return nil, err
		}
		if ok {
			snap.Title, snap.Body, snap.BodyCut = review.CopyPRText(r.Edited.Title, r.Edited.Body)
			snap.TextRead = true
			at := r.Result.At
			if at.IsZero() {
				at = p.remote.Now()
			}
			if at.After(snap.ReadAt) {
				snap.ReadAt = at.UTC()
			}
			snap.SyncedAt = now
			if err := tx.PutPRSnapshot(snap); err != nil {
				return nil, err
			}
		}
	}
	return func(res *readmodel.SendResult) {
		p.revoke(res, cur.ApprovalID)
		res.Edited = append(res.Edited, cur.ChangeID)
	}, nil
}
