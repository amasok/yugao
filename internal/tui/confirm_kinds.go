package tui

import (
	"context"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// What differs by the kind of a confirmation screen, in one table
// (openspec/changes/archive/2026-12-25-approval-flow design-tui.md 2.2). A kind of readmodel.Screen* with no
// row here is found by TestConfirmKindsOfEveryScreen.

// confirmKind is one kind of approval.
type confirmKind struct {
	word i18n.Text // what an item of it sends (groupKindWord)
	// prepare makes the screen of change as its confirmation screen does: nil, not a screen
	// of zero values, when it fails. again: approved once already, and held or failed.
	prepare func(ctx context.Context, m *Model, change string, again bool) (readmodel.Screen, error)
	// gist is what pv sends, in a line ("" of a screen of another kind).
	gist func(l i18n.Lang, pv readmodel.Screen) string
	// flow is how its own screen goes (confirm_flow.go). The screen to send's has the
	// approval only (sendFlow): it is read its own way, never with askConfirm.
	flow *confirmFlow
}

// confirmKinds are the kinds by their name (readmodel.Screen*). Filled in init: the flows
// read screens again, which looks here.
var confirmKinds map[string]confirmKind

func init() {
	confirmKinds = map[string]confirmKind{
		readmodel.ScreenPublish: kindOf(tGroupKindPublish, func(ctx context.Context, m *Model, change string, again bool) (readmodel.PublishPreview, error) {
			return m.opt.Publish.Prepare(ctx, me, change, again)
		}, publishGist).through(pubFlow()),
		readmodel.ScreenRespond: kindOf(tGroupKindRespond, func(ctx context.Context, m *Model, change string, again bool) (readmodel.RespondPreview, error) {
			return m.opt.Publish.PrepareRespond(ctx, me, change, again)
		}, func(l i18n.Lang, pv readmodel.RespondPreview) string {
			return respondGist(l, pv.Number, pv.Replies, pv.Resolves)
		}).through(sendFlow()),
		readmodel.ScreenReview: kindOf(tGroupKindReview, func(ctx context.Context, m *Model, change string, again bool) (readmodel.ReviewPreview, error) {
			return m.opt.Publish.PrepareReview(ctx, me, change, again)
		}, reviewGist).through(sendFlow()),
		readmodel.ScreenMerge: kindOf(tGroupKindMerge, func(ctx context.Context, m *Model, change string, _ bool) (readmodel.MergePreview, error) {
			return m.opt.Publish.PrepareMerge(ctx, me, change)
		}, func(l i18n.Lang, pv readmodel.MergePreview) string {
			return "#" + itoa(pv.Number) + " " + tGroupSumMerge.F(l, pv.Method)
		}).through(mergeFlow()),
		readmodel.ScreenEdit: kindOf(tGroupKindEdit, func(ctx context.Context, m *Model, change string, _ bool) (readmodel.EditPreview, error) {
			return m.opt.Publish.PrepareEdit(ctx, me, change)
		}, editGist).through(editFlow()),
		readmodel.ScreenLink: kindOf(tGroupKindLink, func(ctx context.Context, m *Model, change string, _ bool) (readmodel.LinkPreview, error) {
			if m.opt.Sync == nil {
				return readmodel.LinkPreview{}, errGroupNoLink
			}
			return m.opt.Sync.PrepareLink(ctx, me, change)
		}, func(l i18n.Lang, pv readmodel.LinkPreview) string {
			return tGroupSumLink.F(l, pv.Number, oneLine(pv.Title))
		}).through(linkFlow()),
		// In no group (#367): its word and gist are its own screen's only.
		readmodel.ScreenAlignBase: kindOf(tAlignKind, func(ctx context.Context, m *Model, change string, _ bool) (readmodel.AlignBasePreview, error) {
			return m.opt.Publish.PrepareAlignBase(ctx, me, change)
		}, func(l i18n.Lang, pv readmodel.AlignBasePreview) string {
			return tAlignGist.F(l, pv.Number, oneLine(pv.From), oneLine(pv.To))
		}).through(alignFlow()),
		// In no group either (#387): its screen is of one proposal, opened by the proposal's
		// name from the artifacts' screen (prepareArtifact) and not by this entry, which refuses.
		readmodel.ScreenArtifact: kindOf(tArtifactKind, func(context.Context, *Model, string, bool) (readmodel.ArtifactPreview, error) {
			return readmodel.ArtifactPreview{}, app.ErrArtifactByName
		}, func(l i18n.Lang, pv readmodel.ArtifactPreview) string {
			return tArtifactGist.F(l, pv.Number, oneLine(pv.Name))
		}).through(artifactFlow()),
	}
}

// kindOf is the kind whose screen's values are a T: what makes them and what reads them
// are of the same type.
func kindOf[T readmodel.Screen](word i18n.Text, prepare func(context.Context, *Model, string, bool) (T, error),
	gist func(i18n.Lang, T) string) confirmKind {
	return confirmKind{
		word: word,
		prepare: func(ctx context.Context, m *Model, change string, again bool) (readmodel.Screen, error) {
			pv, err := prepare(ctx, m, change, again)
			if err != nil {
				return nil, err
			}
			return pv, nil
		},
		gist: func(l i18n.Lang, pv readmodel.Screen) string {
			if v, ok := pv.(T); ok {
				return gist(l, v)
			}
			return ""
		},
	}
}

// through is k with its own screen going as f.
func (k confirmKind) through(f *confirmFlow) confirmKind {
	k.flow = f
	return k
}

var errGroupNoLink = i18n.Errorf(tGroupNotOpened)

// prepareItem makes the screen of kind of change: nil when it fails.
func (m *Model) prepareItem(ctx context.Context, kind, change string) (readmodel.Screen, error) {
	k, ok := confirmKinds[kind]
	if !ok {
		return nil, errGroupNoLink
	}
	s, err := k.prepare(ctx, m, change, false)
	if pv, ok := s.(readmodel.MergePreview); ok && err == nil && pv.Stack != nil {
		return nil, app.ErrStackAlone // approved on its own screen only
	}
	if pv, ok := s.(readmodel.PublishPreview); ok && err == nil && pv.Stack != nil {
		return nil, app.ErrLayersAlone // the same: each layer is looked at there
	}
	return s, err
}

// groupKindWord is what an item of kind sends, in words.
func groupKindWord(l i18n.Lang, kind string) string {
	k, ok := confirmKinds[kind]
	if !ok {
		return "?"
	}
	return k.word.In(l)
}

// groupGist is the line of item n's screen pv the first y lists: what it sends.
func groupGist(l i18n.Lang, n int, pv readmodel.Screen) string {
	head := "[" + itoa(n) + "]"
	if pv == nil {
		return head
	}
	if k, ok := confirmKinds[pv.ScreenKind()]; ok {
		if s := k.gist(l, pv); s != "" {
			return head + " " + s
		}
	}
	return head
}

func publishGist(l i18n.Lang, pv readmodel.PublishPreview) string {
	return bodyGist(l, pv.BodyThreads) + tGroupSumPR.F(l, oneLine(pv.Title))
}

func editGist(l i18n.Lang, pv readmodel.EditPreview) string {
	return "#" + itoa(pv.Number) + " " + bodyGist(l, pv.BodyThreads) + tGroupSumEdit.F(l, oneLine(pv.BeforeTitle), oneLine(pv.AfterTitle))
}

func reviewGist(l i18n.Lang, pv readmodel.ReviewPreview) string {
	lines := 0
	for _, it := range pv.Lines {
		if it.Selected {
			lines++
		}
	}
	kind := pv.Event
	switch {
	case pv.IsPending():
		kind = tGroupSumStack.In(l) // no kind is sent
	case eventProposed(pv):
		kind += " " + tProposalMark.In(l)
	}
	s := "#" + itoa(pv.Number) + " " + kind + tSep.In(l) + tGroupSumLines.N(l, lines, lines) +
		tSep.In(l) + respondGist(l, pv.Number, pv.Replies, pv.Resolves)
	if pv.AsProposed() && pv.Proposal.ReasonToQuote() != "" {
		s += tSep.In(l) + tGroupSumReason.F(l, pv.Proposal.ReasonToQuote())
	}
	return s
}
