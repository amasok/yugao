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

var (
	tKindPublish = i18n.New("PR を出す", "publish the PR")
	tKindRespond = i18n.New("返事を送る", "send the replies")
	tKindMerge   = i18n.New("マージする", "merge")
	tKindReview  = i18n.New("レビューを送る", "send the review")
	tKindEdit    = i18n.New("題と本文を書き換える", "rewrite the title and body")
	tKindLink    = i18n.New("PR を取り込む", "link the PR")
	tKindNotOpen = i18n.New("この確認の画面は開けません", "this confirmation cannot be opened")
)

// confirmKind is one kind of approval.
type confirmKind struct {
	word i18n.Text // what it sends (kindWord)
	// prepare makes the screen of change as its confirmation screen does: nil, not a screen
	// of zero values, when it fails. again: approved once already, and held or failed.
	prepare func(ctx context.Context, m *Model, change string, again bool) (readmodel.Screen, error)
	// flow is how its own screen goes (confirm_flow.go). The screen to send's has the
	// approval only (sendFlow): it is read its own way, never with askConfirm.
	flow *confirmFlow
}

// confirmKinds are the kinds by their name (readmodel.Screen*). Filled in init: the flows
// read screens again, which looks here.
var confirmKinds map[string]confirmKind

func init() {
	confirmKinds = map[string]confirmKind{
		readmodel.ScreenPublish: kindOf(tKindPublish, func(ctx context.Context, m *Model, change string, again bool) (readmodel.PublishPreview, error) {
			return m.opt.Publish.Prepare(ctx, me, change, again)
		}).through(pubFlow()),
		readmodel.ScreenRespond: kindOf(tKindRespond, func(ctx context.Context, m *Model, change string, again bool) (readmodel.RespondPreview, error) {
			return m.opt.Publish.PrepareRespond(ctx, me, change, again)
		}).through(sendFlow()),
		readmodel.ScreenReview: kindOf(tKindReview, func(ctx context.Context, m *Model, change string, again bool) (readmodel.ReviewPreview, error) {
			return m.opt.Publish.PrepareReview(ctx, me, change, again)
		}).through(sendFlow()),
		readmodel.ScreenMerge: kindOf(tKindMerge, func(ctx context.Context, m *Model, change string, _ bool) (readmodel.MergePreview, error) {
			return m.opt.Publish.PrepareMerge(ctx, me, change)
		}).through(mergeFlow()),
		readmodel.ScreenEdit: kindOf(tKindEdit, func(ctx context.Context, m *Model, change string, _ bool) (readmodel.EditPreview, error) {
			return m.opt.Publish.PrepareEdit(ctx, me, change)
		}).through(editFlow()),
		readmodel.ScreenLink: kindOf(tKindLink, func(ctx context.Context, m *Model, change string, _ bool) (readmodel.LinkPreview, error) {
			if m.opt.Sync == nil {
				return readmodel.LinkPreview{}, errKindNotOpen
			}
			return m.opt.Sync.PrepareLink(ctx, me, change)
		}).through(linkFlow()),
		readmodel.ScreenAlignBase: kindOf(tAlignKind, func(ctx context.Context, m *Model, change string, _ bool) (readmodel.AlignBasePreview, error) {
			return m.opt.Publish.PrepareAlignBase(ctx, me, change)
		}).through(alignFlow()),
		// With no screen of its own (#387): it is a row of what to send (send.go). This entry
		// refuses it.
		readmodel.ScreenArtifact: kindOf(tArtifactKind, func(context.Context, *Model, string, bool) (readmodel.ArtifactPreview, error) {
			return readmodel.ArtifactPreview{}, app.ErrArtifactByName
		}),
	}
}

// kindOf is the kind whose screen's values are a T.
func kindOf[T readmodel.Screen](word i18n.Text, prepare func(context.Context, *Model, string, bool) (T, error)) confirmKind {
	return confirmKind{
		word: word,
		prepare: func(ctx context.Context, m *Model, change string, again bool) (readmodel.Screen, error) {
			pv, err := prepare(ctx, m, change, again)
			if err != nil {
				return nil, err
			}
			return pv, nil
		},
	}
}

// through is k with its own screen going as f.
func (k confirmKind) through(f *confirmFlow) confirmKind {
	k.flow = f
	return k
}

var errKindNotOpen = i18n.Errorf(tKindNotOpen)

// kindWord is what an approval of kind sends, in words.
func kindWord(l i18n.Lang, kind string) string {
	k, ok := confirmKinds[kind]
	if !ok {
		return "?"
	}
	return k.word.In(l)
}
