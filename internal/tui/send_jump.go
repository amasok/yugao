package tui

import (
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What to send (send.go) shows of an accepted fix, and what the diff opened from one of its
// rows knows of it.

// sendJump is where the diff was opened from what to send: the threads sent, the one the
// row was on, and the row's place in the list.
type sendJump struct {
	threads map[string]bool
	thread  string
	nth, of int
}

// sendFixFilesShown is how many of a fix's files are listed.
const sendFixFilesShown = 8

var (
	tSendFixFrom = i18n.New("@f の修正: %s (%s) ・ %s → %s ・ 手元のブランチは動かしません",
		"the fix (@f): %s (%s), %s → %s; the local branch is not moved")
	tSendFixMoreFiles = i18n.NewN("ほか %d ファイル", "%d more file", "%d more files")
	tSendFixBinary    = i18n.New("2 進", "binary")
	tSendFixWord      = i18n.New("agent の申告 (yugao は確かめていません)「%s」", "the agent's word (not checked by yugao): %s")
	tSendFixDiff      = i18n.New("d で修正の差分の全文", "d shows the fix's whole diff")

	tSendNoMore  = i18n.New("この先に送るコメントはありません", "no more comments to send this way")
	tKindLine    = i18n.New("行のコメント", "Line comment")
	tGHReplyDone = i18n.New("GitHub ではスレッドへの reply (review comment)。送ったあと解決します", "on GitHub a reply to the thread (review comment), resolved once sent")

	// The input under the line (openspec/changes/archive/2026-12-17-tui-redesign design-send.md 1.3).
	tInputDraft    = i18n.New("✎ %s (下書き) ・ %s ・ あなた", "✎ %s (draft) · %s · you")
	tInputMemo     = i18n.New("✎ ローカルのメモ ・ %s ・ あなた (自分の PR の新しい行のコメントは送れません)", "✎ local memo · %s · you (new line comments on your own pull request cannot be sent)")
	tInputMemoHead = i18n.New("ローカルのメモ (GitHub には送りません)", "a local memo (not sent to GitHub)")
	tLineDraftSave = i18n.New("行の下書きを保存しました (GitHub に送るのは、S で確かめて承認したときだけです)", "line draft saved (it goes to GitHub only once you approve it on S)")
	tLineMemoSave  = i18n.New("ローカルのメモを保存しました (自分の PR の新しい行のコメントは送れません)", "local memo saved (new line comments on your own pull request cannot be sent)")
)

// fixLines are the accepted fix's (@f) lines under the push (openspec/changes/archive/
// 2026-12-17-tui-redesign design-send.md 2.3): its worktree and branch, the files it changes,
// the changes not committed, and the agent's word (not checked). The marks (⚠) are the first
// warnings; d shows its diff.
func (m *Model) fixLines(f *readmodel.RespondFix, w int) []string {
	if f == nil {
		return nil
	}
	l := m.lang
	out := []string{cut("   "+tSendFixFrom.F(l, oneLine(f.Worktree), f.Branch, shortOID(f.HeadOID), shortOID(f.OID)), w)}
	n := 0
	for _, x := range f.Files {
		if n == sendFixFilesShown {
			out = append(out, stDim.Render(cut("     "+tSendFixMoreFiles.N(l, len(f.Files)-n, len(f.Files)-n), w)))
			break
		}
		n++
		s := "     " + fit(termsafe.Visible(x.Status), 2) + " " + oneLine(x.Path) + "  +" + itoa(x.Added) + " −" + itoa(x.Deleted)
		if x.Binary {
			s = "     " + fit(termsafe.Visible(x.Status), 2) + " " + oneLine(x.Path) + "  " + tSendFixBinary.In(l)
		}
		out = append(out, cut(s, w))
	}
	if f.Dirty {
		out = append(out, stWarn.Render(cut("   ⚠ "+i18n.Message(l, review.ErrFixDirty), w)))
	}
	if f.Unchecked != "" {
		out = append(out, stWarn.Render(cut("   ⚠ "+oneLine(f.Unchecked), w)))
	}
	if f.Note != "" {
		out = append(out, cut("   "+tSendFixWord.F(l, oneLine(f.Note)), w))
	}
	return append(out, stDim.Render(cut("   "+tSendFixDiff.In(l), w)))
}
