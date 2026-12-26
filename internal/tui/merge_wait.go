package tui

// The screen to merge while the pull request cannot be merged yet
// (openspec/changes/archive/2026-12-26-send-all specs/pr-publish: merge の確認の画面は条件がそろったときだけ開く):
// it says what is there and all that is not, and takes no y.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// waitingMerge is the screen of the open change, not to be merged for why.
func waitingMerge(m *Model, id string, why *app.MergeBlockedError) *mergeView {
	ms := &mergeView{pv: readmodel.MergePreview{ChangeID: id}, cur: -1, blocked: why}
	if ov := m.ov; ov != nil && ov.ID == id {
		ms.pv.Repo, ms.pv.Number, ms.pv.Head, ms.pv.Base = ov.Repo, ov.PRNumber, ov.Head, ov.Base
	}
	return ms
}

func (ms *mergeView) waitKey(m *Model, s string) tea.Cmd {
	switch s {
	case "esc", "q":
		m.pop()
	case "ctrl+r":
		return m.openMerge()
	case "o":
		cmd, _ := m.publishOverviewKey("o")
		return cmd
	case "j", "down":
		ms.off++
	case "k", "up":
		ms.off = max(ms.off-1, 0)
	case "y":
		m.setStatus(tMergeWaitNoY.In(m.lang))
	}
	return nil
}

func (ms *mergeView) waitLines(m *Model, w int) []string {
	l := m.lang
	out := append(wrap(tMergeWaitLead.In(l), " ", w), "")
	row := func(mark, s string) { out = append(out, hang("  "+mark+" "+oneLine(termsafe.TextOf(s)), w)...) }
	if ov := m.ov; ov != nil && ov.ID == ms.pv.ChangeID {
		if n := m.toSendCount(); n.Rows+n.Held+n.Failed == 0 {
			row("✓", tMergeWaitNothing.In(l))
		} else {
			row(gl().Dot, tMergeWaitLeft.F(l, max(n.Rows, n.Held+n.Failed)))
		}
		if pr := ov.PR; pr != nil && pr.GitHubHeadOID != "" && pr.GitHubHeadOID == ov.HeadOID {
			row("✓", tMergeWaitSame.F(l, shortOID(ov.HeadOID)))
		}
	}
	for _, s := range ms.blocked.Each(l) {
		row(gl().Dot, s)
	}
	if ov := m.ov; ov != nil && ov.ID == ms.pv.ChangeID && ov.PR != nil {
		if d := decisionWord(l, ov.PR.ReviewDecision); d != "" {
			row(waitMark(ov.PR.ReviewDecision == "APPROVED"), tMergeWaitReview.F(l, d))
		}
		if c := ov.PR.Checks; c.State != "" {
			mark := waitMark(c.State == "SUCCESS")
			if c.State == "PENDING" || c.State == "EXPECTED" {
				mark = gl().Ellipsis
			}
			row(mark, "CI "+ciWords(l, c))
		}
	}
	out = append(out, "")
	return append(out, wrap(tMergeWaitApart.In(l), " ", w)...)
}

func waitMark(ok bool) string {
	if ok {
		return "✓"
	}
	return gl().Dot
}

var (
	tMergeWaitLead    = i18n.New("まだ merge できません。次がそろうと、この画面で merge できます。", "It cannot be merged yet. Once all of this is there, this screen merges it.")
	tMergeWaitNothing = i18n.New("送っていないものはありません", "nothing is left to send")
	tMergeWaitLeft    = i18n.New("送っていないものが %d 件あります (S で送れます)", "%d not sent yet (S sends them)")
	tMergeWaitSame    = i18n.New("手元と GitHub のコミットが同じです (%s)", "the commit here is the one on GitHub (%s)")
	tMergeWaitReview  = i18n.New("レビュー: %s", "review: %s")
	tMergeWaitApart   = i18n.New("merge は取り消せないので、「送るもの」の y には入りません。そろったら、ここで方法と片付けを選び、もう一度 y を押します。",
		"A merge cannot be taken back, so the y of what to send never merges. Once all is there, choose the method and the cleanup here, then press y.")
	tMergeWaitKeys = i18n.New("ctrl+r 読み直す  o GitHub で開く  esc 戻る", "ctrl+r read again  o open on GitHub  esc back")
	tMergeWaitNoY  = i18n.New("まだ merge できません。ctrl+r で読み直せます", "it cannot be merged yet; ctrl+r reads it again")
)
