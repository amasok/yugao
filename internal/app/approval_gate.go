package app

import (
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The store's stage of the confirmation screens (openspec/changes/archive/2026-12-14-approval-list design.md
// 4.2): what approval show and the list of approvals both judge before git is read, as
// pure functions of the values read. They return sentinel errors only.

// prSeen is a change's pull request as the last sync wrote it, as far as the gates look
// (the tasks' prState: that name is taken in this package).
type prSeen struct {
	synced   bool // false before the first sync
	state    string
	headOID  string
	base     string // GitHub's base, as the snapshot has it
	syncedAt time.Time
}

// prSeenOf is the gates' view of snapshot snap (ok false before the first sync).
func prSeenOf(snap review.PRSnapshot, ok bool) prSeen {
	if !ok {
		return prSeen{}
	}
	return prSeen{synced: true, state: snap.State, headOID: snap.HeadOID, base: snap.BaseBranch, syncedAt: snap.SyncedAt}
}

// againOf reports whether the screen of approval kind opens to approve again: the latest
// approval it would discard has a held or a failed operation. A rewrite's screen
// (edit_pr) looks at the rewrites only, the others at every other approval: approving one
// never discards a held rewrite (canRespond refuses while one is there,
// openspec/changes/archive/2026-12-15-pr-edit design.md 4.5). Neither looks at an operation
// that puts an artifact (artifact_pr is not in s.all): approving another kind again never
// discards one (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4 章), nor at one
// that stopped with only its stack left (stackLeft).
func againOf(s opsState, kind outbox.ApprovalKind) bool {
	edit := kind == outbox.ApprovalEdit
	var latest string
	for _, o := range s.all {
		if (o.ApprovalKind == outbox.ApprovalEdit) == edit && !stackLeft(o) {
			latest = o.ApprovalID
		}
	}
	if latest == "" {
		return false
	}
	for _, o := range s.byApprov[latest] {
		if o.State == outbox.Held || o.State == outbox.Failed {
			return true
		}
	}
	return false
}

// planIn is how an approval is planned: the one time of everything approved at once, and
// whether it is approved with others by ApproveAll (together) or on a screen of its own.
type planIn struct {
	now      time.Time
	together bool
}

// together is s as a screen of kind approved by ApproveAll looks at it (#419,
// openspec/changes/archive/2026-12-26-send-all design-approve.md 3 章): anything on its way to GitHub still
// stops every screen (ErrStillSending), but what is held or failed stops, and is thrown away
// by, an approval that takes its place only. A rewrite, an artifact (of its name) and a
// merge are each on their own; the replies take the place of what is left of the others.
//
// The screens approved alone, the browser's and the groups' keep the rules of againOf,
// editOps and canRespond on the whole of s.
func (s opsState) together(kind outbox.ApprovalKind) (opsState, error) {
	if s.blocking || s.counted {
		return s, ErrStillSending
	}
	if kind == outbox.ApprovalArtifact {
		return s, nil // artifactOnly's, which asks its name
	}
	var ops []outbox.Op
	for _, o := range s.all {
		edit, merge := o.ApprovalKind == outbox.ApprovalEdit, o.ApprovalKind == outbox.ApprovalMerge
		if edit == (kind == outbox.ApprovalEdit) && !merge {
			ops = append(ops, o)
		}
	}
	out := opsStateOf(ops)
	out.linkAwaiting = s.linkAwaiting
	if kind == outbox.ApprovalRespond {
		out = out.forRespond() // (sent again, or given up, from its own row: RetryStack, StopSending)
	}
	return out, nil
}

// opening is how a screen is opened: again, to approve again what is held or failed, or
// together with others (which looks for itself whether anything is).
type opening struct{ again, together bool }

// on is s as the screen of kind opened so looks at it, and whether it approves again.
func (o opening) on(s opsState, kind outbox.ApprovalKind) (opsState, bool, error) {
	if !o.together {
		return s, o.again, nil
	}
	s, err := s.together(kind)
	return s, s.unfinished(), err
}

// prOpen is nil when change c's pull request was synced, is open, and still goes into the
// base c records: one whose base GitHub changed opens no screen (#367,
// openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章; on the store's copy, to say it early: the
// send reads GitHub again).
func prOpen(c review.Change, pr prSeen) error {
	if !pr.synced {
		return errNotRead
	}
	if pr.state != review.PROpen {
		return ErrPRNotOpen
	}
	if review.BaseDiffers(c.BaseBranch, pr.base) {
		return review.ErrBaseMoved
	}
	return nil
}

// respondGate is the store's stage of the screen to respond.
func respondGate(c review.Change, s opsState, again bool, pr prSeen) error {
	if err := canRespond(c, s, again); err != nil {
		return err
	}
	return prOpen(c, pr)
}

// mergeGate is the store's stage of the screen to merge.
func mergeGate(c review.Change, pr prSeen) error {
	if err := canMergeChange(c); err != nil {
		return err
	}
	return prOpen(c, pr)
}

// mergeListGate is mergeGate with the operations the list can tell apart: one blocking, or
// a rewrite unfinished, keeps the screen to merge closed as the local stage does
// (mergeOps). The others' kinds are not told apart in the list's counts, so a merge held
// again is not judged here. An artifact's operation held or failed is none of them (it
// stops no merge); one pending or being sent is blocking.
func mergeListGate(c review.Change, s opsState, pr prSeen) error {
	if err := mergeGate(c, pr); err != nil {
		return err
	}
	if s.blocking || slices.ContainsFunc(s.all, func(o outbox.Op) bool {
		return o.ApprovalKind == outbox.ApprovalEdit && o.State.Unfinished()
	}) {
		return mergeBlocked([]error{whyUnfinished})
	}
	return nil
}

// reviewGate is the store's stage of the screen to send the review of another person's
// pull request: its head must still be the one synced.
func reviewGate(c review.Change, s opsState, again bool, pr prSeen) error {
	if err := canReview(c, s, again); err != nil {
		return err
	}
	if err := prOpen(c, pr); err != nil {
		return err
	}
	if pr.headOID != c.HeadOID {
		return ErrTheirsPushed
	}
	return nil
}

// editSeen is a change's proposal of rewriting its pull request as the gates look at it
// (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 3・4 章): whether there is one, whether a field it
// changes moved on the store's copy since (design.md 4.2 の 1), and whether it changes a
// body whose copy was cut (4.2 の 3).
type editSeen struct {
	has                   bool
	staleTitle, staleBody bool
	bodyCut               bool
}

// editSeenOf is proposal e (nil: none) on the copy snap (ok false before the first sync):
// a field changed on a copy whose text was not read counts as moved.
func editSeenOf(e *review.PREdit, snap review.PRSnapshot, ok bool) editSeen {
	if e == nil {
		return editSeen{}
	}
	read := ok && snap.TextRead
	title, body := e.Stale(snap)
	return editSeen{has: true, staleTitle: title || e.Title != nil && !read, staleBody: body || e.Body != nil && !read,
		bodyCut: e.Body != nil && snap.BodyCut}
}

// editShown reports whether the screen of a rewrite is listed: there is a proposal, or a
// rewrite is held or failed (approval show and the list, design-ui.md 3 章).
func editShown(es editSeen, s opsState) bool {
	again, _, _ := editOps(s)
	return es.has || again
}

// editStoreGate is the store's stage of the screen of a rewrite (design.md 4.2 の 1・3〜6 on
// the store's copy): every reason it does not open, as PrepareEdit gives them.
func editStoreGate(c review.Change, s opsState, pr prSeen, es editSeen) error {
	if err := c.CheckEditable(); err != nil {
		return err
	}
	if err := prOpen(c, pr); err != nil {
		return err
	}
	var why []error
	if es.staleTitle {
		why = append(why, whyEditMovedTitle)
	}
	if es.staleBody {
		why = append(why, whyEditMovedBody)
	}
	if es.bodyCut {
		why = append(why, whyEditTooLong)
	}
	_, others, sending := editOps(s)
	if others {
		why = append(why, whyEditOthers)
	}
	if sending {
		why = append(why, review.ErrEditSending)
	}
	if len(why) > 0 {
		return editBlocked(why)
	}
	return nil
}

// linkSeen is a change's link proposal as the gates look at it (openspec/changes/archive/2026-12-15-link-own-pr
// design.md 4.2): whether it is live (review.LinkProposal.Live), and its values the store's
// stage compares with the change and the repository. Not trusted: they only choose whether
// the screen, which reads GitHub again, opens.
type linkSeen struct {
	live       bool
	repo       string // the proposal's owner/name
	metaRepo   string // repo_meta's owner/name
	head, base string
	number     int
	by         string
	at         time.Time
}

// linkSeenOf is proposal p (ok false: none) of change c, in the repository m names.
func linkSeenOf(c review.Change, p review.LinkProposal, ok bool, metaRepo string) linkSeen {
	if !ok || !p.Live(c) {
		return linkSeen{}
	}
	return linkSeen{live: true, repo: p.Repo, metaRepo: metaRepo, head: p.HeadBranch, base: p.BaseBranch, number: p.Number,
		by: string(p.ProposedBy), at: p.ProposedAt}
}

// LinkBlockedError is the link's confirmation screen refused: every reason it does not
// open, in words (as MergeBlockedError).
type LinkBlockedError struct {
	Reasons []string
	why     []error
}

// linkBlocked is the LinkBlockedError of why.
func linkBlocked(why []error) *LinkBlockedError {
	e := &LinkBlockedError{why: why}
	for _, w := range why {
		e.Reasons = append(e.Reasons, i18n.Message(i18n.Default(), w))
	}
	return e
}

func (e *LinkBlockedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *LinkBlockedError) Localize(l i18n.Lang) string {
	rs := make([]string, len(e.why))
	for i, w := range e.why {
		rs[i] = i18n.Message(l, w)
	}
	return tLinkBlocked.F(l, strings.Join(rs, tReasonsJoin.In(l)))
}

// Is lets errors.Is find each reason.
func (e *LinkBlockedError) Is(target error) bool {
	return slices.Contains(e.why, target)
}

// whyLinkRepo is a proposal of another repository than repo_meta's.
var whyLinkRepo = i18n.Errorf(tLinkRepoDiffers)

// linkGate is the store's stage of the link's confirmation screen (design.md 4.2): a live
// proposal, of the repository repo_meta names, no operation unfinished, and of the
// change's head and base. Every reason is given (a *LinkBlockedError).
func linkGate(c review.Change, s opsState, ls linkSeen) error {
	if !ls.live {
		return review.ErrNoLinkProposal
	}
	var why []error
	if ls.metaRepo == "" || !strings.EqualFold(ls.repo, ls.metaRepo) {
		why = append(why, whyLinkRepo)
	}
	if s.mayStillSend() {
		why = append(why, ErrUnfinished)
	}
	if ls.head != c.HeadBranch || ls.base != c.BaseBranch {
		why = append(why, review.ErrLinkPRChanged)
	}
	if len(why) > 0 {
		return linkBlocked(why)
	}
	return nil
}

// gate is one screen of a change as the store judges it: err is why it does not open
// (nil when it may), asOf when the pull request it is judged on was synced (zero for
// publish_pr).
type gate struct {
	kind string
	err  error
	asOf time.Time
}

// gatesOf are the screens the TUI may open on change c, as approval show's screens
// chooses them, each judged on the store alone; es is the change's proposal of rewriting
// its pull request, ls its proposal of linking it to the user's own pull request (the
// screen link_pr comes first while it waits: publish_pr does not open meanwhile).
func gatesOf(c review.Change, s opsState, pr prSeen, es editSeen, ls linkSeen) []gate {
	// The screens below are all of approvals other than a rewrite's: the same again.
	again := againOf(s, outbox.ApprovalRespond)
	var asOf time.Time
	if pr.synced {
		asOf = pr.syncedAt
	}
	switch {
	case c.State == review.StateClosed:
		return nil
	case c.IsTheirs():
		return []gate{{kind: readmodel.ScreenReview, err: reviewGate(c, s, again, pr), asOf: asOf}}
	case c.State == review.StateOpen && ls.live:
		s.linkAwaiting = true
		return []gate{{kind: readmodel.ScreenLink, err: linkGate(c, s, ls), asOf: ls.at},
			{kind: readmodel.ScreenPublish, err: canApprove(c, s, again)}}
	case c.State == review.StateOpen:
		return []gate{{kind: readmodel.ScreenPublish, err: canApprove(c, s, again)}}
	}
	out := []gate{
		{kind: readmodel.ScreenRespond, err: respondGate(c, s, again, pr), asOf: asOf},
		{kind: readmodel.ScreenMerge, err: mergeListGate(c, s, pr), asOf: asOf},
	}
	if editShown(es, s) {
		out = append(out, gate{kind: readmodel.ScreenEdit, err: editStoreGate(c, s, pr, es), asOf: asOf})
	}
	return out
}

// artifactSeen is what a change has of artifacts to put on its pull request, as approval
// show and the list look at it (#387, openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 8 章):
// how many proposals, and whether an operation of artifact_pr is held or failed.
type artifactSeen struct {
	drafts int
	stuck  bool
}

// artifactGate is the screen artifact_pr of change c, one a change, judged on the store
// alone: listed (false: not) for one's own published change with a proposal, or with an
// operation of artifact_pr held or failed, whatever the turn. It does not open while an
// operation of the change, of any kind, is being sent or ready to be sent (those held or
// failed stop it no more than it stops them), nor on a pull request not read or not open.
// It waits in no group: gatesOf, which the groups' items are judged with, has none.
func artifactGate(c review.Change, s opsState, pr prSeen, as artifactSeen) (gate, bool) {
	if c.IsTheirs() || c.State != review.StatePublished || as.drafts <= 0 && !as.stuck {
		return gate{}, false
	}
	g := gate{kind: readmodel.ScreenArtifact}
	if pr.synced {
		g.asOf = pr.syncedAt
	}
	switch {
	case s.blocking:
		g.err = ErrUnfinished
	case !pr.synced:
		g.err = errNotRead
	case pr.state != review.PROpen:
		g.err = review.ErrArtifactPRNotOpen
	}
	return g, true
}
