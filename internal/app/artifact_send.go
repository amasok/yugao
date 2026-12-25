package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// Putting an artifact a change proposes on its own pull request (#387, openspec/changes/archive/
// 2026-12-25-pr-artifacts design-write.md 4〜7 章), as edit.go rewrites a title and body: the
// confirmation screen of one proposal (PrepareArtifact) reads the pull request and the
// viewer's artifacts on GitHub; the user's approval (ApproveArtifact) is checked against
// the proposal as it is in the transaction; and the send (sendArtifact, from Send) reads
// GitHub again and puts it only when it is as it was approved. An approval held or failed is
// sent again (RetryArtifact) or thrown away (DiscardArtifact) from the artifacts' screen
// alone.

// ArtifactRemote is what putting an artifact asks of GitHub: a part of RemoteSender
// (ghsync.Sender).
type ArtifactRemote interface {
	// LookArtifact reads again the pull request of v and the viewer's artifacts of its name.
	LookArtifact(ctx context.Context, v outbox.Verified) outbox.ArtifactSeen
	// PutArtifact puts v's artifact, once.
	PutArtifact(ctx context.Context, v outbox.Verified) outbox.Report
}

// WithoutArtifacts makes the publishing use cases put no artifact ([github] artifacts =
// false): no screen opens, and one approved before is held.
func (p *Publish) WithoutArtifacts() *Publish {
	p.noArtifacts = true
	return p
}

// ArtifactBlockedError is the screen that puts an artifact refused: everything that is not
// as it must be, in words. Moved: the only reason is that GitHub's artifact changed after
// the proposal was made (writing the proposal again on what GitHub has now settles it).
// Preview is the proposal (with no Confirm: it cannot be approved), to be read and thrown
// away all the same.
type ArtifactBlockedError struct {
	Reasons []string
	Moved   bool
	Preview readmodel.ArtifactPreview
	// DraftMark is the version of the proposal shown (review.ArtifactDraft.Mark).
	DraftMark string
	why       []error
}

func artifactBlocked(pv readmodel.ArtifactPreview, d review.ArtifactDraft, why []error) *ArtifactBlockedError {
	e := &ArtifactBlockedError{Preview: pv, DraftMark: d.Mark(), why: why, Moved: len(why) == 1 && why[0] == whyArtMoved}
	for _, w := range why {
		e.Reasons = append(e.Reasons, i18n.Message(i18n.Default(), w))
	}
	return e
}

func (e *ArtifactBlockedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *ArtifactBlockedError) Localize(l i18n.Lang) string {
	rs := make([]string, len(e.why))
	for i, w := range e.why {
		rs[i] = i18n.Message(l, w)
	}
	return tArtBlocked.F(l, strings.Join(rs, tReasonsJoin.In(l)))
}

// Why the screen does not open (design-write.md 4 章), compared as values.
var (
	whyArtLink    = i18n.Errorf(tWhyArtLink)
	whyArtFork    = i18n.Errorf(tWhyArtFork)
	whyArtAuthor  = i18n.Errorf(tWhyArtAuthor)
	whyArtViewer  = i18n.Errorf(tWhyArtViewer)
	whyArtHead    = i18n.Errorf(tWhyArtHead)
	whyArtMoved   = i18n.Errorf(tWhyArtMoved)
	whyArtType    = i18n.Errorf(tWhyArtType)
	whyArtTooLong = i18n.Errorf(tWhyArtTooLong)
	whyArtUnsafe  = i18n.Errorf(tWhyArtUnsafe)
	// whyArtSending is an operation of the change, of any kind, pending or being sent.
	whyArtSending = i18n.Errorf(tWhyArtSending)
)

// artifactDraftNamed is the proposal named name of change id (nil: none).
func artifactDraftNamed(tx ReadTx, id review.ChangeID, name string) (*review.ArtifactDraft, error) {
	ds, err := tx.ArtifactDrafts(id)
	if err != nil {
		return nil, err
	}
	for i := range ds {
		if ds[i].Name == name {
			return &ds[i], nil
		}
	}
	return nil, nil
}

// PrepareArtifact is the confirmation screen of putting the proposal named name on the pull
// request of changeRef's change (design-write.md 4 章): the pull request synced, then it and
// all the viewer's artifacts read on GitHub. What keeps it from opening is all told, in one
// *ArtifactBlockedError.
func (p *Publish) PrepareArtifact(ctx context.Context, by actor.Actor, changeRef, name string) (readmodel.ArtifactPreview, error) {
	var none readmodel.ArtifactPreview
	if err := actor.Check(by, actor.OpPrepare); err != nil {
		return none, err
	}
	// The browser prepares its screens too, but never this one.
	if err := actor.Check(by, actor.OpApproveArtifact); err != nil {
		return none, err
	}
	if p.noArtifacts {
		return none, ErrArtifactsOff
	}
	if p.sync == nil {
		return none, i18n.Errorf(tNoArtifactSender)
	}
	if err := review.ValidArtifactDraftName(name, termsafe.Safe, textfit.Fold); err != nil {
		return none, inputErr("name", err)
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return none, err
	}
	c, m, _, err := p.local().load(ctx, id)
	if err != nil {
		return none, err
	}
	if err := c.CheckEditable(); err != nil {
		return none, err
	}
	if !linkVerified(p.linker, c, m) {
		return none, review.ErrLinkUnverified
	}
	if _, err := p.refresh(ctx, by, id); err != nil {
		return none, err
	}
	if _, _, err := p.sync.ReadForSend(ctx, by, id); err != nil {
		return none, err
	}
	return p.artifactOn(ctx, id, name, p.remote.ArtifactTarget)
}

// artifactOn is PrepareArtifact of change id, just synced; target reads the pull request with
// the viewer's artifacts (RemoteReader.ArtifactTarget, or what it gave already).
func (p *Publish) artifactOn(ctx context.Context, id review.ChangeID, name string,
	target func(context.Context, review.PRLink) (review.ArtifactTarget, error)) (readmodel.ArtifactPreview, error) {
	var none readmodel.ArtifactPreview
	c, m, s, err := p.local().load(ctx, id)
	if err != nil {
		return none, err
	}
	if err := c.CheckEditable(); err != nil {
		return none, err
	}
	if !linkVerified(p.linker, c, m) {
		return none, review.ErrLinkUnverified
	}
	link := review.LinkOf(c, m)
	at, err := target(ctx, link)
	if err != nil {
		return none, err
	}
	var d *review.ArtifactDraft
	var snap review.PRSnapshot
	if err := p.store.View(ctx, func(tx ReadTx) error {
		var err error
		if d, err = artifactDraftNamed(tx, id, name); err != nil {
			return err
		}
		snap, _, err = tx.PRSnapshot(id)
		return err
	}); err != nil {
		return none, err
	}
	if d == nil {
		return none, review.ErrNoArtifactDraft
	}
	pv, err := artifactPreview(c, m, s, *d, at)
	if err != nil {
		return none, err
	}
	// The approval compares the head with the store's copy, just synced: a push between the
	// two readings is looked at again.
	if snap.HeadOID != pv.Confirm.CommitOID {
		return none, ErrChanged
	}
	return pv, nil
}

// artifactPreview is the screen of proposal d on the pull request read as at, or the
// *ArtifactBlockedError with every reason it does not open.
func artifactPreview(c review.Change, m review.RepoMeta, s opsState, d review.ArtifactDraft, at review.ArtifactTarget) (readmodel.ArtifactPreview, error) {
	link := review.LinkOf(c, m)
	pv := readmodel.ArtifactPreview{ChangeID: string(c.ID), Repo: termsafe.TextOf(m.Repo()), Number: link.Number,
		Name: termsafe.TextOf(d.Name), Type: review.ArtifactMarkdown, Body: termsafe.TextOf(d.Body),
		ProposedBy: termsafe.TextOf(string(d.ProposedBy)), ProposerKind: string(d.ProposedBy.Kind()), ProposedAt: d.UpdatedAt.UTC()}
	var why []error
	add := func(bad bool, w error) {
		if bad {
			why = append(why, w)
		}
	}
	if !at.Found || at.NodeID != link.NodeID {
		return pv, artifactBlocked(pv, d, append(why, whyArtLink)) // nothing else was read of it
	}
	add(at.State != review.PROpen, ErrPRNotOpen)
	add(at.CrossRepository, whyArtFork)
	add(!at.AuthorIsViewer, whyArtAuthor)
	add(at.ViewerID == "" || at.ViewerDBID <= 0, whyArtViewer)
	add(!review.ValidArtifactCommit(at.HeadOID), whyArtHead)

	// What GitHub has of the name, among what the viewer made.
	var alike []review.Artifact
	for _, a := range at.Mine {
		if textfit.Fold(a.Name) == textfit.Fold(d.Name) {
			alike = append(alike, a)
		}
	}
	var before *review.Artifact
	switch {
	case len(alike) > 1:
		why = append(why, i18n.Errorf(tWhyArtAlikeMany, len(alike)))
	case len(alike) == 1 && alike[0].Name != d.Name:
		why = append(why, i18n.Errorf(tWhyArtAlike, termsafe.VisibleText(alike[0].Name)))
	default:
		if len(alike) == 1 {
			before = &alike[0]
		}
		num, sha := 0, ""
		if before != nil {
			num, sha = before.Number, before.BodySHA
		}
		add(num != d.SeenNumber || sha != d.SeenSHA, whyArtMoved)
	}
	if before != nil {
		pv.Replaces = before.Number
		switch {
		case before.Type != review.ArtifactMarkdown:
			why = append(why, whyArtType)
		case before.BodyBytes > review.MaxArtifactBody:
			why = append(why, whyArtTooLong)
		case !before.BodyExact:
			why = append(why, whyArtUnsafe)
		case outbox.ArtifactBodyEqual(before.Body, d.Body) && before.CommitOID == at.HeadOID:
			why = append(why, outbox.ErrArtifactUnchanged)
		}
	}
	add(s.blocking, whyArtSending)
	if len(why) > 0 {
		return pv, artifactBlocked(pv, d, why)
	}

	cf := &readmodel.ArtifactConfirm{Owner: link.Owner, RepoName: link.Name, PRNodeID: link.NodeID,
		Viewer: termsafe.TextOf(at.ViewerLogin), ViewerID: at.ViewerID, ViewerDBID: at.ViewerDBID, ReadAt: at.ReadAt.UTC(),
		DraftMark: d.Mark(), CommitOID: at.HeadOID}
	if before != nil {
		by := before.Updater
		if by == "" {
			by = before.Creator
		}
		cf.Before = &readmodel.ArtifactBefore{Number: before.Number, SHA: before.BodySHA, CommitOID: before.CommitOID,
			UpdatedAt: before.UpdatedAt.UTC(), Mine: before.Mine(at.ViewerDBID), By: termsafe.TextOf(by)}
		cf.Diff, cf.Added, cf.Removed = lineDiff(before.Body, d.Body)
	}
	l := i18n.Default()
	for _, o := range artifactOnly(s, d.Name).stuck {
		t := tArtHeldBefore
		if o.State == outbox.Failed {
			t = tArtFailedBefore
		}
		cf.Reapprove = true
		cf.Earlier = append(cf.Earlier, termsafe.TextOf(t.F(l, termsafe.String(o.Result.Message))))
	}
	pv.Confirm = cf
	return pv, nil
}

// ApproveArtifact records the user's approval of the screen pv: the proposal, the link and
// the head are compared with the store as it is now, and ErrChanged is returned when one
// differs. An earlier approval of the same name held or failed is discarded; another
// name's, or another kind's, is not touched. Only the TUI's user approves.
func (p *Publish) ApproveArtifact(ctx context.Context, by actor.Actor, pv readmodel.ArtifactPreview) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveArtifact); err != nil {
		return nil, err
	}
	pl, err := p.planArtifact(ctx, pv, planIn{now: p.now()})
	if err != nil {
		return nil, err
	}
	return p.core().queue(ctx, by, pl, nil)
}

// artifactPlan is an approval to put an artifact, checked before its transaction.
type artifactPlan struct {
	p          *Publish
	pv         readmodel.ArtifactPreview
	id         review.ChangeID
	apID, opID string
	// pushed is the head a push approved with it sends ("": none is): the artifact is bound
	// to it, not to GitHub's head now (#419, openspec/changes/send-all design-approve.md 4.1).
	pushed string
	planIn
}

func (pl *artifactPlan) at() time.Time { return pl.now }

func (pl *artifactPlan) screen() (review.ChangeID, string) { return pl.id, readmodel.ScreenArtifact }

// planArtifact checks pv before the transaction and makes the new operation's ids. A
// screen that did not read GitHub (approval show's) is not approved.
func (p *Publish) planArtifact(ctx context.Context, pv readmodel.ArtifactPreview, in planIn) (*artifactPlan, error) {
	if p.noArtifacts {
		return nil, ErrArtifactsOff
	}
	if cf := pv.Confirm; cf == nil || cf.ViewerID == "" || cf.ViewerDBID <= 0 || cf.PRNodeID == "" || cf.DraftMark == "" {
		return nil, ErrChanged
	}
	id, err := p.changeID(ctx, pv.ChangeID)
	if err != nil {
		return nil, err
	}
	apID, err := p.newID(outbox.PrefixApproval)
	if err != nil {
		return nil, err
	}
	opID, err := p.newID(outbox.PrefixOp)
	if err != nil {
		return nil, err
	}
	return &artifactPlan{p: p, pv: pv, id: id, apID: apID, opID: opID, planIn: in}, nil
}

// build compares the screen's values with the change and its proposal as they are now and
// makes the operation, writing nothing. The state it returns has the operations of that
// name only: those are what the approval discards.
func (pl *artifactPlan) build(_ context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error) {
	p, pv, cf := pl.p, pl.pv, pl.pv.Confirm
	none := func(err error) ([]outbox.Op, opsState, error) { return nil, opsState{}, err }
	c, err := tx.Change(pl.id)
	if err != nil {
		return none(err)
	}
	if err := c.CheckEditable(); err != nil {
		return none(err)
	}
	m, _, err := tx.RepoMeta()
	if err != nil {
		return none(err)
	}
	s, err := readOps(tx, pl.id)
	if err != nil {
		return none(err)
	}
	if s.blocking {
		return none(whyArtSending)
	}
	if pl.together && !cf.Reapprove && len(artifactOnly(s, pv.Name.String()).stuck) > 0 {
		return none(ErrChanged)
	}
	snap, ok, err := tx.PRSnapshot(pl.id)
	if err != nil {
		return none(err)
	}
	if ok && snap.State != review.PROpen {
		return none(ErrPRNotOpen)
	}
	if !ok || snap.HeadOID != cf.CommitOID {
		return none(ErrChanged)
	}
	if !samePR(p.linker, c, m, shownPR{Owner: cf.Owner, Name: cf.RepoName, Number: pv.Number, NodeID: cf.PRNodeID}) {
		return none(ErrChanged)
	}
	d, err := artifactDraftNamed(tx, pl.id, pv.Name.String())
	if err != nil {
		return none(err)
	}
	// The very proposal shown: its version, and what the screen showed of it. What is sent
	// is the store's, compared with the screen's.
	if d == nil || d.Mark() != cf.DraftMark || d.Body != pv.Body.String() || string(d.ProposedBy) != pv.ProposedBy.String() {
		return none(ErrChanged)
	}
	link := review.LinkOf(c, m)
	pay := outbox.ArtifactPayload{Owner: link.Owner, Name: link.Name, Number: link.Number, PRNodeID: link.NodeID, ViewerDBID: cf.ViewerDBID,
		ArtifactName: d.Name, Type: review.ArtifactMarkdown, AfterBody: d.Body, CommitOID: cf.CommitOID, ProposedBy: string(d.ProposedBy)}
	if pl.pushed != "" {
		pay.CommitOID = pl.pushed
	}
	if b := cf.Before; b != nil {
		pay.HasBefore, pay.BeforeNumber, pay.BeforeSHA, pay.BeforeCommit = true, b.Number, b.SHA, b.CommitOID
	}
	// The proposal was made on what the screen read.
	if pay.BeforeNumber != d.SeenNumber || pay.BeforeSHA != d.SeenSHA {
		return none(ErrChanged)
	}
	ops, err := outbox.NewArtifactApproval(outbox.ArtifactApproval{ChangeID: string(c.ID), ApprovalID: pl.apID, ID: pl.opID, By: by, At: pl.now,
		Viewer: outbox.Viewer{ID: cf.ViewerID, Login: cf.Viewer.String()}, Artifact: pay})
	return ops, artifactOnly(s, d.Name), err
}

// artifactMatches reports whether proposal d (nil: none) is what payload p was approved of.
func artifactMatches(d *review.ArtifactDraft, p outbox.ArtifactPayload) bool {
	return d != nil && d.Name == p.ArtifactName && d.Body == p.AfterBody && string(d.ProposedBy) == p.ProposedBy
}

// sendArtifact sends j's operation, one artifact (design-write.md 6 章), verified by
// sendOne: what is checked here first, then GitHub read again, and the put at once.
func (p *sender) sendArtifact(ctx context.Context, j sendJob) (bool, string, error) {
	v, c, m, res := j.v, j.c, j.m, j.res
	o := v.Op()
	ap := o.Artifact
	held := func(msg string) (bool, string, error) {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
	}
	l := i18n.Default()
	switch {
	case ap == nil:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tNoArtifactPayload.In(l)}, res)
	case p.noArtifacts:
		return held(tArtifactsOff.In(l))
	case c.CheckEditable() != nil:
		// A change closed since the approval: nothing more goes to its pull request.
		return held(tArtNotPublishedNow.In(l))
	case !linkVerified(p.linker, c, m):
		return held(tLinkChanged.In(l))
	}
	link := review.LinkOf(c, m)
	cur := *ap
	cur.Owner, cur.Name, cur.Number, cur.PRNodeID = link.Owner, link.Name, link.Number, link.NodeID
	if outbox.ArtifactDigest(cur, o.Viewer.ID) != o.Digest || outbox.ArtifactDigest(*ap, o.Viewer.ID) != o.Digest {
		return held(changedAfter(joined(outbox.ArtifactChangesIn(l, *ap, cur))))
	}
	var d *review.ArtifactDraft
	if err := p.store.View(ctx, func(tx ReadTx) error {
		var err error
		d, err = artifactDraftNamed(tx, c.ID, ap.ArtifactName)
		return err
	}); err != nil {
		return false, "", err
	}
	if !artifactMatches(d, *ap) {
		return held(tArtDraftGone.In(l))
	}
	if stop, done, msg, err := p.checkViewer(ctx, o, res); stop {
		return done, msg, err
	}
	moved, stop, err := p.pushMoved(ctx, j)
	if err != nil {
		return false, "", err
	}
	var r ArtifactRemote = p.remote
	if rep, decided := outbox.ArtifactCheck(*ap, o.Viewer, r.LookArtifact(ctx, v)); decided {
		return p.finish(ctx, o, rep, res)
	}
	if stop {
		return p.finish(ctx, o, moved, res)
	}
	return p.sendNow(ctx, j, o)
}

// artifactWrite puts the artifact.
func artifactWrite(p *sender, ctx context.Context, j sendJob) (outbox.Report, error) {
	var r ArtifactRemote = p.remote
	return r.PutArtifact(ctx, j.v), nil
}

// finishArtifact records an artifact put (or found there already), in the transaction that
// records it: the proposal goes when it is still the one sent, and the artifact as GitHub
// answered is copied as the sync copies it. The approval is revoked.
func finishArtifact(p *sender, _ context.Context, tx Tx, sent, cur outbox.Op, r outbox.Report, _ time.Time) (func(*readmodel.SendResult), error) {
	id, err := storedChange(cur.ChangeID)
	if err != nil {
		return nil, err
	}
	name := outbox.ArtifactOf(sent)
	if sent.Artifact != nil {
		d, err := artifactDraftNamed(tx, id, name)
		if err != nil {
			return nil, err
		}
		if artifactMatches(d, *sent.Artifact) {
			if err := tx.DeleteArtifactDraft(id, name); err != nil {
				return nil, err
			}
		}
	}
	if r.Artifact != nil {
		// It is on GitHub: a copy that cannot be written is left to the next sync, never a
		// reason not to record it done (it would be sent again).
		_ = tx.PutArtifactCopy(id, *r.Artifact)
	}
	return func(res *readmodel.SendResult) {
		p.revoke(res, cur.ApprovalID)
		res.Artifacts = append(res.Artifacts, readmodel.ArtifactPut{ChangeID: cur.ChangeID, Name: termsafe.TextOf(name), Number: cur.Result.Number})
	}, nil
}

// RetryArtifact puts the failed approval of the artifact named name back to be sent (the r
// of the artifacts' screen). A change no longer published sends nothing.
func (p *Publish) RetryArtifact(ctx context.Context, by actor.Actor, changeRef, name string) error {
	if err := actor.Check(by, actor.OpRetry); err != nil {
		return err
	}
	if p.noArtifacts {
		return ErrArtifactsOff
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return err
	}
	now := p.now()
	return p.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := c.CheckEditable(); err != nil {
			return err
		}
		s, err := readOps(tx, id)
		if err != nil {
			return err
		}
		n := 0
		for _, o := range artifactOnly(s, name).stuck {
			if o.State != outbox.Failed {
				continue
			}
			if err := o.Retry(now); err != nil {
				return err
			}
			if err := tx.UpdateOp(o); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			return ErrNothingToRetry
		}
		return nil
	})
}

// ArtifactDrop is what DiscardArtifact throws away.
type ArtifactDrop struct {
	Change string
	Name   string
	// Seen is the proposal's version as the screen showed it (readmodel.ArtifactDraft.Mark;
	// "": the screen showed no proposal, only an approval left behind).
	Seen string
}

// DiscardArtifact throws away the proposal in.Name and its approvals not finished, in one
// transaction (the x of the artifacts' screen): the user's only. A proposal that is no
// longer the one shown is review.ErrArtifactDraftMoved, and one being sent
// outbox.ErrSending: nothing is thrown away then. A change since closed can still be
// cleared of what it was left with.
func (p *Publish) DiscardArtifact(ctx context.Context, by actor.Actor, in ArtifactDrop) error {
	if err := actor.Check(by, actor.OpDiscardApproval); err != nil {
		return err
	}
	id, err := p.changeID(ctx, in.Change)
	if err != nil {
		return err
	}
	now := p.now()
	return p.store.Update(ctx, func(tx Tx) error {
		s, err := readOps(tx, id)
		if err != nil {
			return err
		}
		d, err := artifactDraftNamed(tx, id, in.Name)
		if err != nil {
			return err
		}
		switch {
		case d == nil && in.Seen != "":
			return review.ErrNoArtifactDraft
		case d != nil && d.Mark() != in.Seen:
			return review.ErrArtifactDraftMoved
		}
		left := slices.DeleteFunc(artifactOnly(s, in.Name).all, func(o outbox.Op) bool { return !o.State.Unfinished() })
		if d == nil && len(left) == 0 {
			return ErrNothingToDiscard
		}
		// One being sent may be on GitHub by now: nothing is taken away under it.
		if slices.ContainsFunc(left, func(o outbox.Op) bool { return o.State == outbox.Sending }) {
			return outbox.ErrSending
		}
		for _, o := range left {
			if _, err := discardOp(tx, o, false, p.signer.Revoke, now); err != nil {
				return err
			}
			// An approval to put an artifact has one operation: one event each.
			if err := approvalRejected(tx, by, now, id, eventApproval(o.ApprovalKind)); err != nil {
				return err
			}
		}
		if d == nil {
			return nil
		}
		return tx.DeleteArtifactDraft(id, in.Name)
	})
}

// artifactOpOf is how the last unfinished approval of the artifact named name stands (nil:
// none is unfinished).
func artifactOpOf(s opsState, name string) *readmodel.ArtifactOp {
	var out *readmodel.ArtifactOp
	for _, o := range s.artifacts {
		if o.State.Unfinished() && outbox.ArtifactOf(o) == name {
			out = &readmodel.ArtifactOp{State: string(o.State), Reason: termsafe.TextOf(o.Result.Message)}
		}
	}
	return out
}

// withArtifactOps puts on the user's list out how the approvals of s stand: on the
// proposal of their name, or in Left when it is gone.
func withArtifactOps(out *readmodel.Artifacts, s opsState) {
	has := map[string]bool{}
	for i := range out.Drafts {
		name := out.Drafts[i].Name.String()
		has[name] = true
		out.Drafts[i].Op = artifactOpOf(s, name)
	}
	for _, o := range s.artifacts {
		name := outbox.ArtifactOf(o)
		if !o.State.Unfinished() || has[name] {
			continue
		}
		has[name] = true
		left := readmodel.ArtifactDraft{Name: termsafe.TextOf(name), UpdatedAt: o.ApprovedAt.UTC().Format(time.RFC3339), Op: artifactOpOf(s, name)}
		if o.Artifact != nil {
			left.BodyBytes, left.Replaces = len(o.Artifact.AfterBody), o.Artifact.BeforeNumber
		}
		out.Left = append(out.Left, left)
	}
}
