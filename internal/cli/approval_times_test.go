package cli

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The times of a review's second line (openspec/changes/archive/2026-12-25-approval-times design.md 4.1), in
// the form and zone of the item's own: no proposal takes none, a proposal with no kind
// neither, and no draft no time.
func TestReviewMarksLineTimes(t *testing.T) {
	at := time.Date(2026, 12, 25, 14, 3, 0, 0, time.Local)
	drafts := readmodel.ReviewDrafts{Waiting: 3, Accepted: 1}
	for name, tc := range map[string]struct {
		m      readmodel.ReviewMarks
		ja, en string
	}{
		"both": {readmodel.ReviewMarks{ProposedEvent: review.EventRequestChanges, ProposedAt: at.UTC(), Drafts: drafts,
			DraftsUpdatedAt: at.Add(7 * time.Minute).UTC()},
			"案: 変更の依頼 (12/25 14:03) ・ 受け入れ待ち 3 ・ 済み 1 ・ 下書き 12/25 14:10",
			"proposed: request changes (12/25 14:03) · 3 to accept · 1 ready · drafts 12/25 14:10"},
		"only a way of sending": {readmodel.ReviewMarks{ProposedAt: at, Drafts: readmodel.ReviewDrafts{Accepted: 2},
			DraftsUpdatedAt: at.Add(-27 * time.Hour)},
			"案なし ・ 受け入れ待ち 0 ・ 済み 2 ・ 下書き 12/24 11:03", "no proposal · 0 to accept · 2 ready · drafts 12/24 11:03"},
		"no draft": {readmodel.ReviewMarks{ProposedEvent: review.EventApprove, ProposalOld: true, ProposedAt: at},
			"案: 承認 (12/25 14:03) ・ 受け入れ待ち 0 ・ 済み 0 ・ ⚠ 案が古い",
			"proposed: approve (12/25 14:03) · 0 to accept · 0 ready · ⚠ outdated proposal"},
		"hidden drafts after the time": {readmodel.ReviewMarks{Drafts: readmodel.ReviewDrafts{Waiting: 1, Hidden: 2}, DraftsUpdatedAt: at},
			"案なし ・ 受け入れ待ち 1 ・ 済み 0 ・ 下書き 12/25 14:03 ・ ほかの下書き 2",
			"no proposal · 1 to accept · 0 ready · drafts 12/25 14:03 · 2 other drafts"},
		"no time": {readmodel.ReviewMarks{ProposedEvent: review.EventComment, Drafts: drafts},
			"案: コメント ・ 受け入れ待ち 3 ・ 済み 1", "proposed: comment · 3 to accept · 1 ready"},
	} {
		if ja, en := reviewMarksLine(i18n.Ja, tc.m), reviewMarksLine(i18n.En, tc.m); ja != tc.ja || en != tc.en {
			t.Errorf("%s:\n%s\n%s\nwant\n%s\n%s", name, ja, en, tc.ja, tc.en)
		}
	}
}
