package app

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// What differs by the kind of a confirmation screen (openspec/changes/archive/2026-12-25-approval-flow design.md
// 2.2), in two tables: screenKinds, which needs no Publish (the groups' digest and
// discarding, and a challenge's check, have none), and Publish.screenFlow. A kind is added
// to both, to review.GroupKinds and to readmodel's list; approval_kinds_test.go fails when
// one is forgotten. The fast-forward is in neither: it does not pass the outbox. A kind that
// waits in no group (align_base, artifact_pr) comes after those of review.GroupKinds, and is
// not in it: the rows with group true are review.GroupKinds, in its order.

// screenKind is a kind of confirmation screen. What is not written is refused: a kind is
// approved in a group, or in the browser, only when its row says so.
type screenKind struct {
	name string   // readmodel.Screen*
	op   actor.Op // what the writer who approves it needs
	// group and web: it may be approved in a group, and in the browser. (Whether this one
	// screen may be is asked besides: webui's whyNotWeb. kindsOf must not give the browser's
	// list a kind with web false: its screen is an error there.)
	group, web bool
	// is reports whether a screen is of this kind: a value of its very type.
	is func(readmodel.Screen) bool
	// put writes a screen of this kind in what the browser's screen is made of.
	put func(*readmodel.ApprovalScreenIn, readmodel.Screen) error
	// picks is a screen of this kind with the browser's picks put on a copy; nil: nothing
	// can be picked on it.
	picks func(readmodel.Screen, WebPicks) (readmodel.Screen, error)
	// materials are what the group's digest is made of for this kind (GroupDigest).
	materials func(ReadTx, review.Change) ([]any, error)
	// discard throws away the agent's proposal when its group is discarded; nil: this kind
	// has none. The TUI's question (discardText) says the same kinds.
	discard func(Tx, actor.Actor, time.Time, review.ChangeID) error
	// seen are the things the user must have seen of what approving a screen of this kind
	// queued (toSee), for ApproveAll; nil: ApproveAll does not take the kind.
	seen func(context.Context, seeing, readmodel.Screen, []outbox.Op) ([]review.SendItem, error)
}

// screenRow is a screenKind as written in the table, on its own type of screen T.
type screenRow[T readmodel.Screen] struct {
	op         actor.Op
	group, web bool
	put        func(*readmodel.ApprovalScreenIn, *T)
	picks      func(T, WebPicks) (readmodel.Screen, error)
	materials  func(ReadTx, review.Change) ([]any, error)
	discard    func(Tx, actor.Actor, time.Time, review.ChangeID) error
	// seen is written in every row, nil too (archtest).
	seen func(context.Context, seeing, T, []outbox.Op) ([]review.SendItem, error)
}

// kindOf is row as a screenKind, of T's kind.
func kindOf[T readmodel.Screen](row screenRow[T]) screenKind {
	var zero T
	k := screenKind{name: zero.ScreenKind(), op: row.op, group: row.group, web: row.web, materials: row.materials, discard: row.discard}
	k.is = func(s readmodel.Screen) bool {
		_, err := screenAs[T](s)
		return err == nil
	}
	k.put = func(in *readmodel.ApprovalScreenIn, s readmodel.Screen) error {
		pv, err := screenAs[T](s)
		if err != nil {
			return err
		}
		row.put(in, &pv)
		return nil
	}
	if row.picks != nil {
		k.picks = func(s readmodel.Screen, w WebPicks) (readmodel.Screen, error) {
			pv, err := screenAs[T](s)
			if err != nil {
				return nil, err
			}
			return row.picks(pv, w)
		}
	}
	if row.seen != nil {
		k.seen = func(ctx context.Context, in seeing, s readmodel.Screen, ops []outbox.Op) ([]review.SendItem, error) {
			pv, err := screenAs[T](s)
			if err != nil {
				return nil, err
			}
			return row.seen(ctx, in, pv, ops)
		}
	}
	return k
}

// screenAs is s as the type of screen T: refused when it is another, nil, or a pointer to
// one. No method of s is called.
func screenAs[T readmodel.Screen](s readmodel.Screen) (T, error) {
	pv, ok := s.(T)
	if !ok {
		return pv, i18n.Errorf(tBadScreen, s)
	}
	return pv, nil
}

// screenKinds are the kinds of confirmation screens, in the order of review.GroupKinds.
var screenKinds = []screenKind{
	kindOf(screenRow[readmodel.PublishPreview]{
		op: actor.OpApprove, group: true, web: true,
		put:       func(in *readmodel.ApprovalScreenIn, pv *readmodel.PublishPreview) { in.Publish = pv },
		picks:     applyPublish,
		materials: publishMaterials,
		seen:      seeOps[readmodel.PublishPreview],
	}),
	kindOf(screenRow[readmodel.RespondPreview]{
		op: actor.OpApproveRespond, group: true, web: true,
		put:       func(in *readmodel.ApprovalScreenIn, pv *readmodel.RespondPreview) { in.Respond = pv },
		picks:     applyRespond,
		materials: respondMaterials,
		seen:      seeOps[readmodel.RespondPreview],
	}),
	kindOf(screenRow[readmodel.MergePreview]{
		op: actor.OpApproveMerge, group: true, web: true,
		put:       func(in *readmodel.ApprovalScreenIn, pv *readmodel.MergePreview) { in.Merge = pv },
		picks:     applyMerge,
		materials: mergeMaterials,
		seen:      nil, // merged from its own screen (openspec/changes/archive/2026-12-26-send-all design-approve.md 3 章)
	}),
	kindOf(screenRow[readmodel.ReviewPreview]{
		op: actor.OpApproveReview, group: true, web: true,
		put:       func(in *readmodel.ApprovalScreenIn, pv *readmodel.ReviewPreview) { in.Review = pv },
		picks:     applyReview,
		materials: reviewMaterials,
		seen:      seeReview,
		discard: func(tx Tx, _ actor.Actor, _ time.Time, id review.ChangeID) error {
			return discardReviewProposalTx(tx, id)
		},
	}),
	kindOf(screenRow[readmodel.EditPreview]{
		op: actor.OpApproveEdit, group: true, web: true,
		put:       func(in *readmodel.ApprovalScreenIn, pv *readmodel.EditPreview) { in.Edit = pv },
		materials: editMaterials,
		seen:      seeOps[readmodel.EditPreview],
		discard:   discardEditTx,
	}),
	kindOf(screenRow[readmodel.LinkPreview]{
		op: actor.OpApproveLink, group: true, web: true,
		put:       func(in *readmodel.ApprovalScreenIn, pv *readmodel.LinkPreview) { in.LinkRead = pv },
		materials: linkMaterials,
		seen:      seeOps[readmodel.LinkPreview], // nothing is sent: it queues no operation
		discard:   discardLinkProposalTx,
	}),
	// The base GitHub changed taken as the change's (#367): in no group (an agent proposes
	// nothing of it), in the browser as in the TUI.
	kindOf(screenRow[readmodel.AlignBasePreview]{
		op: actor.OpApproveAlignBase, web: true,
		put:  func(in *readmodel.ApprovalScreenIn, pv *readmodel.AlignBasePreview) { in.Align = pv },
		seen: nil, // aligned from its own screen
	}),
	// An artifact put on one's own pull request (#387, openspec/changes/archive/2026-12-25-pr-artifacts
	// design-write.md 5 章): in no group and not in the browser, so approved alone in the
	// TUI only. Its proposal is thrown away on the artifacts' screen, not with a group.
	kindOf(screenRow[readmodel.ArtifactPreview]{
		op: actor.OpApproveArtifact,
		put: func(in *readmodel.ApprovalScreenIn, pv *readmodel.ArtifactPreview) {
			in.Artifacts = append(in.Artifacts, *pv)
		},
		seen: seeOps[readmodel.ArtifactPreview],
	}),
}

// ErrArtifactByName is the screen that puts an artifact asked for by its change alone: it
// is of one proposal, opened by the proposal's name from the artifacts' screen
// (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4 章), never by the entry the other kinds
// share.
var ErrArtifactByName = i18n.Errorf(tArtifactByName)

// kindNamed is the row of the kind named name.
func kindNamed(name string) (screenKind, bool) {
	for _, k := range screenKinds {
		if k.name == name {
			return k, true
		}
	}
	return screenKind{}, false
}

// webKind reports whether name is a kind the browser may approve.
func webKind(name string) bool {
	k, ok := kindNamed(name)
	return ok && k.web
}

// kindOfScreen is the row of preview's kind. What is none of the screens, nil and a
// pointer to a screen are refused here, before a method of theirs is called.
func kindOfScreen(preview readmodel.Screen) (screenKind, error) {
	for _, k := range screenKinds {
		if k.is(preview) {
			return k, nil
		}
	}
	return screenKind{}, i18n.Errorf(tBadScreen, preview)
}

// approvedIn is where a screen is approved besides alone in the TUI: in a group, in the
// browser, or with others by ApproveAll.
type approvedIn struct{ group, web, together bool }

// opIn is what the writer needs to approve preview, a screen of k, in: refused where k's
// row does not say it may be.
func (k screenKind) opIn(preview readmodel.Screen, in approvedIn) (actor.Op, error) {
	if in.group && !k.group || in.web && !k.web || in.together && k.seen == nil {
		return "", i18n.Errorf(tBadScreen, preview)
	}
	if pv, ok := preview.(readmodel.MergePreview); ok && pv.Stack != nil && in.group {
		return "", ErrStackAlone
	}
	if pv, ok := preview.(readmodel.PublishPreview); ok && pv.Stack != nil && (in.group || in.together) && len(pv.Stack.Layers) != 1 {
		return "", ErrLayersAlone
	}
	return k.op, nil
}

// opOf is the operation approving preview, in, needs: the caller checks its writer has it
// before anything is read.
func opOf(preview readmodel.Screen, in approvedIn) (actor.Op, error) {
	k, err := kindOfScreen(preview)
	if err != nil {
		return "", err
	}
	return k.opIn(preview, in)
}

// screenFlow is what Publish does for a kind of confirmation screen.
type screenFlow struct {
	// prepare makes the browser's screen of a change, as the TUI opens it (nil with an
	// error, never a screen of zero values). again: the latest approval is approved again.
	prepare func(ctx context.Context, by actor.Actor, change string, again bool) (readmodel.Screen, error)
	// plan checks a screen (its values, with the user's picks) before the approval's
	// transaction. nil for link_pr, which has no outbox plan (design.md 5.4 of
	// openspec/changes/archive/2026-12-15-link-own-pr): it is approved by Sync.planLink only.
	plan func(ctx context.Context, preview readmodel.Screen, in planIn) (approvalPlan, error)
}

// screenFlow is the flow of kind (false for a kind that is none).
func (p *Publish) screenFlow(kind string) (screenFlow, bool) {
	switch kind {
	case readmodel.ScreenPublish:
		return screenFlow{prepareWith(func(ctx context.Context, by actor.Actor, change string, again bool) (readmodel.PublishPreview, error) {
			return p.preparePublish(ctx, by, change, again, true)
		}),
			planWith(func(ctx context.Context, pv readmodel.PublishPreview, in planIn) (approvalPlan, error) {
				return p.planPublishing(ctx, ApproveInputOf(pv), in)
			})}, true
	case readmodel.ScreenRespond:
		return screenFlow{prepareWith(func(ctx context.Context, by actor.Actor, change string, again bool) (readmodel.RespondPreview, error) {
			pv, err := p.PrepareRespond(ctx, by, change, again)
			if err == nil {
				// As the TUI opens it: what the way of sending cannot stack is put out (#168).
				pv.UnpickBlocked()
			}
			return pv, err
		}), planWith(p.planRespond)}, true
	case readmodel.ScreenMerge:
		return screenFlow{prepareWith(func(ctx context.Context, by actor.Actor, change string, _ bool) (readmodel.MergePreview, error) {
			pv, err := p.PrepareMerge(ctx, by, change)
			if err == nil {
				pv.Cleanup = p.webCleanup(ctx, by, pv)
			}
			return pv, err
		}), planWith(p.planMerge)}, true
	case readmodel.ScreenReview:
		return screenFlow{prepareWith(p.PrepareReview), planWith(p.planReview)}, true
	case readmodel.ScreenEdit:
		return screenFlow{prepareWith(func(ctx context.Context, by actor.Actor, change string, _ bool) (readmodel.EditPreview, error) {
			return p.PrepareEdit(ctx, by, change)
		}), planWith(p.planEdit)}, true
	case readmodel.ScreenLink:
		return screenFlow{prepare: prepareWith(func(ctx context.Context, by actor.Actor, change string, _ bool) (readmodel.LinkPreview, error) {
			// GitHub read again as the TUI's L reads it (design.md 4.2): of the scope, else the
			// registered repository, never repo_meta alone.
			if p.sync == nil {
				return readmodel.LinkPreview{}, ErrLinkNoReader
			}
			return p.sync.PrepareLink(ctx, by, change)
		})}, true
	case readmodel.ScreenAlignBase:
		// No outbox plan either: approved by Sync.approveAlign only.
		return screenFlow{prepare: prepareWith(func(ctx context.Context, by actor.Actor, change string, _ bool) (readmodel.AlignBasePreview, error) {
			return p.PrepareAlignBase(ctx, by, change)
		})}, true
	case readmodel.ScreenArtifact:
		// The screen is of one proposal, which a change's id does not name: prepare refuses
		// for good (the artifacts' screen opens it by the name, PrepareArtifact).
		return screenFlow{
			prepare: prepareWith(func(context.Context, actor.Actor, string, bool) (readmodel.ArtifactPreview, error) {
				return readmodel.ArtifactPreview{}, ErrArtifactByName
			}),
			plan: planWith(p.planArtifact),
		}, true
	}
	return screenFlow{}, false
}

// prepareWith is a screenFlow's prepare by f.
func prepareWith[T readmodel.Screen](f func(context.Context, actor.Actor, string, bool) (T, error)) func(context.Context, actor.Actor, string, bool) (readmodel.Screen, error) {
	return func(ctx context.Context, by actor.Actor, change string, again bool) (readmodel.Screen, error) {
		pv, err := f(ctx, by, change, again)
		if err != nil {
			return nil, err
		}
		return pv, nil
	}
}

// planWith is a screenFlow's plan by f.
func planWith[T readmodel.Screen, P approvalPlan](f func(context.Context, T, planIn) (P, error)) func(context.Context, readmodel.Screen, planIn) (approvalPlan, error) {
	return func(ctx context.Context, preview readmodel.Screen, in planIn) (approvalPlan, error) {
		pv, err := screenAs[T](preview)
		if err != nil {
			return nil, err
		}
		pl, err := f(ctx, pv, in)
		if err != nil {
			return nil, err
		}
		return pl, nil
	}
}
