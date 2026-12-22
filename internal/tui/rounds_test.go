package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The overview and the diff of one's own pull request after an answer was sent
// (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 4・6・7 章).

// answered is the overview of canvasModel's change published as #42, answered once 25
// minutes ago, with two new replies since.
func answered(t *testing.T, w, h int) *Model {
	t.Helper()
	m := canvasModel(t, w, h)
	ago := func(min int) time.Time { return canvasNow.Add(-time.Duration(min) * time.Minute) }
	five, nine := strings.Repeat("5", 40), strings.Repeat("9", 40)
	resp := func(kind string) readmodel.PublishOp {
		return readmodel.PublishOp{Approval: "respond_pr", Kind: kind, State: "done"}
	}
	ask := resp("request_reviews")
	ask.Reviewers = termsafe.TextsOf([]string{"octocat"})
	ops := []readmodel.PublishOp{resp("push_branch"), resp("reply_thread"), resp("reply_thread"), ask}
	ov := m.ov
	ov.State, ov.PRNumber, ov.PRURL = "published", 42, "https://github.com/octo/hello/pull/42"
	ov.GH = &readmodel.GHBoard{NewComments: 2}
	ov.PR = &readmodel.PRState{Number: 42, State: "OPEN", ViewerLogin: "me", GitHubHeadOID: five, Complete: true, SyncedAt: canvasNow.Add(-30 * time.Second),
		Title: ov.Title, Body: ov.Body, MergeState: "CLEAN", Checks: readmodel.PRChecks{State: "SUCCESS", Passed: 2},
		Reviewers: []readmodel.PRReviewer{{Login: "octocat", State: "COMMENTED", Insider: true, At: ago(3), Withdrawn: true}}}
	ov.Outbox, ov.OutboxFingerprint = ops, strings.Repeat("0123456789ab", 5)
	ov.LastSent, ov.SentOID = &readmodel.Sending{Ops: ops, At: ago(25)}, five
	ov.Rounds = []readmodel.Round{{N: 1, SentAt: ago(25), Comments: 2, Talk: 4, Fixes: []string{five[:7]}, Replies: 2}}
	ov.Merge = &readmodel.MergeState{State: "CLEAN", Why: termsafe.TextsOf([]string{"push していないコミットがあります。S で送ってから"})}
	ov.Threads = append(ov.Threads, readmodel.Thread{ID: "th_gh1111", State: "resolved", Origin: "github",
		Comments: []readmodel.Comment{fakeComment("cg", "github:octocat", "ゼロの日付は?")},
		GitHub:   &readmodel.ThreadGitHub{Subject: "line", Path: "sort.go", Resolved: true, ResolvedBy: "octocat"}})
	m.gh.init()
	m.gh.head = &app.HeadRelation{Known: true, GitHubOID: five, LocalOID: nine, Ahead: 1}
	return m
}

// approvedPR is answered after the second answer, approved and ready to merge.
func approvedPR(t *testing.T, w, h int) *Model {
	t.Helper()
	m := answered(t, w, h)
	nine := strings.Repeat("9", 40)
	at := canvasNow.Add(-3 * time.Minute)
	m.ov.Rounds = append(m.ov.Rounds, readmodel.Round{N: 2, SentAt: at, Comments: 2, Fixes: []string{nine[:7]}, Replies: 1})
	m.ov.LastSent.At, m.ov.SentOID, m.ov.GH.NewComments = at, nine, 0
	m.ov.Merge = &readmodel.MergeState{Ready: true, State: "CLEAN"}
	m.ov.PR.ReviewDecision, m.ov.PR.GitHubHeadOID = "APPROVED", nine
	m.ov.PR.Reviewers = []readmodel.PRReviewer{{Login: "octocat", State: "APPROVED", Insider: true, At: at}}
	m.gh.head = &app.HeadRelation{Known: true, GitHubOID: nine, LocalOID: nine}
	return m
}

// sentRange is answered's diff since the last sending: sort.go changed, main.go did not.
func sentRange(t *testing.T, w, h int) *Model {
	t.Helper()
	m := answered(t, w, h)
	press(m, "3")
	m.ov.BaseOID = strings.Repeat("b", 40)
	d := &readmodel.Diff{Range: app.RangeSent, BaseOID: m.ov.SentOID, HeadOID: m.ov.HeadOID, Files: m.diff.Files[:1]}
	m.dview.rng = rangeState{mode: app.RangeSent, diff: d}
	return m
}

func hasAll(t *testing.T, name, s string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("%s: no %q in\n%s", name, w, s)
		}
	}
}

func TestOverviewAfterAnAnswer(t *testing.T) {
	t.Parallel()
	m := answered(t, 120, 60)
	s := screenOf(m)
	hasAll(t, "answered", s, "ラウンド 2 ・ ● 新しい返事 2 ・ 前に送ったのは 25 分前", "   CI       ✓ 成功 2", "            octocat の変更の依頼は取り下げられた",
		"送った   push ✓ → 返信 1/2 ✓ → 返信 2/2 ✓ →", "25 分前", "指紋 0123456789ab", "merge    まだ: push していない", "この PR のやりとり",
		"ラウンド 1   コメント 2 → agent と相談 4 → 修正 5555555 ・ 返信 2   ✓ 送った 25 分前", "octocat が解決")
	if strings.Contains(s, "─ 返信を送る") || strings.Contains(s, "承認   ") {
		t.Errorf("the progress is told twice, or an approval nobody gave:\n%s", s)
	}
	m = approvedPR(t, 120, 60)
	hasAll(t, "approved", screenOf(m), "✓ 承認された ・ merge できます", "merge    できる (CLEAN) ・ M で確認へ",
		"ラウンド 2   コメント 2 → 修正 9999999 ・ 返信 1", "承認         ✓ octocat ・ 3 分前")
	m.lang = i18n.En
	hasAll(t, "approved, English", screenOf(m), "✓ approved · can be merged", "can be merged (CLEAN) · M to check and merge",
		"round 1    2 comments → talk with the agent 4 → fixes 5555555 · 2 replies   ✓ sent 25m ago", "approved   ✓ octocat · 3m ago")

	// Where no review is required GitHub decides nothing: one of the repository's people
	// approves, anyone else does not.
	m = approvedPR(t, 120, 60)
	m.ov.PR.ReviewDecision = ""
	hasAll(t, "no decision", screenOf(m), "✓ 承認された", "✓ octocat")
	m.ov.PR.Reviewers[0].Insider = false
	if s := screenOf(m); strings.Contains(s, "✓ 承認された") || strings.Contains(s, "✓ octocat") {
		t.Errorf("approved by an outsider:\n%s", s)
	}

	// Stacked on the pending review; a request for changes keeps the approval from the title.
	m = approvedPR(t, 120, 60)
	m.ov.Rounds[1].Pending = true
	m.ov.PR.ReviewDecision = "CHANGES_REQUESTED"
	s = screenOf(m)
	hasAll(t, "pending", s, "✓ 積んだ 3 分前", "ラウンド 3 ・ 前に送ったのは 3 分前")
	if strings.Contains(s, "✓ octocat") {
		t.Errorf("approved with changes requested:\n%s", s)
	}
}

// Before the first answer the overview is as it was, and the progress of an answer not all
// sent keeps its own part.
func TestOverviewBeforeAnAnswer(t *testing.T) {
	t.Parallel()
	m := answered(t, 120, 60)
	m.ov.Rounds = nil
	for i := range m.ov.Outbox {
		m.ov.Outbox[i].Approval = "publish_pr"
	}
	s := screenOf(m)
	hasAll(t, "published", s, "PR #42 を出した")
	for _, no := range []string{"ラウンド 1", "送った   ", "この PR のやりとり"} {
		if strings.Contains(s, no) {
			t.Errorf("published only, but %q in\n%s", no, s)
		}
	}
	m = answered(t, 120, 60)
	m.ov.Outbox = append([]readmodel.PublishOp{}, m.ov.Outbox...)
	m.ov.Outbox[3].State = "failed"
	hasAll(t, "failed", screenOf(m), "─ 返信を送る", "✗ 失敗", "送った   push ✓")
}

// Nothing past the edges at any width, in both languages, with what GitHub gives hostile.
func TestFollowupScreensAtEveryWidth(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{20, 40, 60, 80, 100, 120, 200} {
			for name, mk := range map[string]func(*testing.T, int, int) *Model{"answered": answered, "approved": approvedPR, "sent": sentRange} {
				m := mk(t, w, 60)
				m.lang = lang
				for i := range 12 {
					m.ov.Rounds = append(m.ov.Rounds, readmodel.Round{N: i + 3, SentAt: canvasNow, Comments: 9, Talk: 9, Fixes: []string{"1111111", "2222222", "3333333"}, MoreFixes: 4, Replies: 9})
				}
				m.ov.PR.Reviewers[0].Login = termsafe.TextOf(strings.Repeat("o", 39) + "\x1b[2J")
				for _, l := range strings.Split(ansi.Strip(m.render()), "\n") {
					if cellWidth(l) > w || strings.ContainsAny(l, "\x1b\x07") {
						t.Errorf("%s %v %d: %q", name, lang, w, l)
					}
				}
				for _, l := range m.roundLines(w) {
					// (narrower than 40, a label's words keep their least width and the frame cuts them)
					if l = ansi.Strip(l); w >= 40 && cellWidth(l) > w {
						t.Errorf("%s %v %d: rounds: %q", name, lang, w, l)
					}
				}
			}
		}
	}
	m := answered(t, 120, 60)
	for i := range 12 {
		m.ov.Rounds = append(m.ov.Rounds, readmodel.Round{N: i + 2, SentAt: canvasNow})
	}
	if s := ansi.Strip(strings.Join(m.roundLines(120), "\n")); !strings.Contains(s, "前のラウンド 5") || strings.Contains(s, "ラウンド 5 ") || !strings.Contains(s, "ラウンド 13   ほかの操作だけ") {
		t.Errorf("many rounds:\n%s", s)
	}
}

// R goes round the ranges the change has.
func TestCycleRangeWithASending(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ reviewed, sent, want string }{
		{"a", "b", "since_review sent all since_review"},
		{"a", "", "since_review all since_review all"},
		{"", "b", "sent all sent all"},
		{"", "", "all all all all"},
	} {
		m := answered(t, 120, 40)
		press(m, "3")
		m.ov.ReviewedOID, m.ov.SentOID = tc.reviewed, tc.sent
		var got []string
		for range 4 {
			next := m.nextRange()
			m.cycleRange()
			mode := m.dview.rng.mode
			if mode == "" {
				mode = app.RangeAll
			}
			if mode != next {
				t.Errorf("%+v: went to %s, said %s", tc, mode, next)
			}
			got = append(got, mode)
		}
		if s := strings.Join(got, " "); s != tc.want {
			t.Errorf("%q/%q: %s, want %s", tc.reviewed, tc.sent, s, tc.want)
		}
	}
	// A new sending is another range to read.
	m := sentRange(t, 120, 40)
	k := m.rangeKey()
	m.ov.SentOID = strings.Repeat("7", 40)
	if m.rangeKey() == k {
		t.Error("the range is not read again after a sending")
	}
}

func TestDiffSinceTheLastSending(t *testing.T) {
	t.Parallel()
	m := sentRange(t, 120, 40)
	s := screenOf(m)
	hasAll(t, "sent", s, "範囲: [前回の送信から] 5555555…9999999 ・ 未 push 1", "前回の送信から変わっていま", "  main.go", "変わっていないファイル 1", "R 全体に")
	if got := m.rangeTitle(10); got != "範囲: [前回の送信から]" {
		t.Errorf("the shortest title: %q", got)
	}
	// The head sent is gone from the history: the whole change is shown, so nothing is
	// said to be unchanged.
	m.dview.rng.diff.BaseOID = m.ov.BaseOID
	if s := screenOf(m); strings.Contains(s, "前回の送信から変わっていま") || strings.Contains(s, "変わっていないファイル") {
		t.Errorf("the whole change, but files unchanged since the sending:\n%s", s)
	}
	m = sentRange(t, 120, 40)
	m.dview.rng.diff.Files = nil
	hasAll(t, "nothing changed", screenOf(m), "前回の送信から変わったところはありません (R で全体に)")
}

func TestCIWordsCountThePassed(t *testing.T) {
	t.Parallel()
	for want, c := range map[string]readmodel.PRChecks{
		"✓ 成功":                {State: "SUCCESS"},
		"✓ 成功 3":              {State: "SUCCESS", Passed: 3},
		"✗ 失敗 1: lint ・ 成功 2": {State: "FAILURE", Failing: termsafe.TextsOf([]string{"lint"}), Passed: 2},
		"… 実行中 ・ 成功 1":        {State: "PENDING", Passed: 1},
	} {
		if got := ciWords(i18n.Ja, c); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
