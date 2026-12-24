package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The progress of a review of another person's pull request says what it sends (#42): not
// "PR を出す" and "push".
func TestOutboxProgressOfReview(t *testing.T) {
	t.Parallel()
	m := &Model{ov: &readmodel.Overview{Outbox: []readmodel.PublishOp{
		{Approval: "review_pr", Kind: "submit_review", State: "done"},
		{Approval: "review_pr", Kind: "reply_thread", State: "held"},
	}}}
	s := strings.Join(m.overviewOutbox(200), "\n")
	if !strings.Contains(s, "レビューを送る") || !strings.Contains(s, "レビュー ✓") || strings.Contains(s, "PR を出す") ||
		strings.Contains(s, "push") {
		t.Errorf("outbox:\n%s", s)
	}
	m.ov.Outbox = []readmodel.PublishOp{
		{Approval: "review_pr", Kind: "pending_review", State: "done"},
		{Approval: "review_pr", Kind: "review_thread", State: "done"},
		{Approval: "review_pr", Kind: "review_thread", State: "pending"},
	}
	s = strings.Join(m.overviewOutbox(200), "\n")
	if !strings.Contains(s, "行のコメント 1/2 ✓") || !strings.Contains(s, "行のコメント 2/2 …") || strings.Contains(s, "push") {
		t.Errorf("outbox:\n%s", s)
	}
}

// The thread list tells the old side and an answer to the viewer's thread (#42).
func TestThreadListSideAndAnswered(t *testing.T) {
	t.Parallel()
	left := readmodel.Thread{ID: "th_left", State: "open",
		Anchor: &readmodel.Anchor{Path: "calc/calc.go", Side: "LEFT", StartLine: 7, Line: 7}}
	right := readmodel.Thread{ID: "th_right", State: "open",
		Anchor: &readmodel.Anchor{Path: "calc/calc.go", Side: "RIGHT", StartLine: 27, Line: 29}}
	if got := where(i18n.Ja, left); got != "calc.go:7 (LEFT)" {
		t.Errorf("where(left) = %q", got)
	}
	if got := where(i18n.Ja, right); got != "calc.go:27-29" {
		t.Errorf("where(right) = %q", got)
	}
	answered := right
	answered.ID = "th_answered"
	answered.GitHub = &readmodel.ThreadGitHub{Subject: "line", Theirs: true, Awaiting: true}
	answered.Status = []string{"unreplied"}
	m := &Model{width: 120, height: 20, opt: Options{Now: time.Now}, ov: &readmodel.Overview{Threads: []readmodel.Thread{left, answered}}}
	if s := m.renderView(&commentsTab{}); !strings.Contains(s, "!自分の返事待ち (1)") || !strings.Contains(s, "calc.go:7 (LEFT)") {
		t.Errorf("threads:\n%s", s)
	}
}

// The viewer's own comment is not an outsider's (#42).
func TestWriterKindOfOwnComment(t *testing.T) {
	t.Parallel()
	c := readmodel.Comment{GitHub: &readmodel.CommentGitHub{AuthorType: "User", Mine: true}}
	if got := writerKind(i18n.Ja, c); got != "あなた" {
		t.Errorf("writerKind = %q", got)
	}
	c.GitHub.Mine = false
	if got := writerKind(i18n.Ja, c); got != "外部の人" {
		t.Errorf("writerKind = %q", got)
	}
}

// Replies and resolves alone, sent with an approval to review, are told as replies (#42).
func TestSendOfRepliesOnlyIsNotAReview(t *testing.T) {
	t.Parallel()
	m := &Model{}
	m.gotSend(sendMsg{res: readmodel.SendResult{Sent: 2, Responded: []string{"c1"}}})
	if m.status != "返信を送りました" {
		t.Errorf("status = %q", m.status)
	}
	m.gotSend(sendMsg{res: readmodel.SendResult{Sent: 1, Reviewed: []string{"c1"}}})
	if m.status != "レビューを送りました" {
		t.Errorf("status = %q", m.status)
	}
}

// An approval that only pushed says so; with a reply sent too, the replies are told (#329).
func TestSendOfThePushOnlyTellsThePush(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		lang i18n.Lang
		only []string
		want string
	}{
		{i18n.Ja, []string{"c1", "c2"}, "push しました"},
		{i18n.En, []string{"c1", "c2"}, "pushed the commits"},
		{i18n.Ja, []string{"c1"}, "返信を送りました"},
		{i18n.En, nil, "sent the replies"},
	} {
		m := &Model{lang: tc.lang}
		m.gotSend(sendMsg{res: readmodel.SendResult{Sent: 3, Responded: []string{"c1", "c2"}, PushOnly: tc.only}})
		if m.status != tc.want || m.isErr {
			t.Errorf("push only %v: status = %q, want %q", tc.only, m.status, tc.want)
		}
	}
}

// The approvals done whose revocation could not be recorded are told on the send's line
// (#237 の 2): after what was sent, or alone as an error.
func TestSendTellsRevokeFailed(t *testing.T) {
	t.Parallel()
	m := &Model{}
	m.gotSend(sendMsg{res: readmodel.SendResult{Sent: 2, Responded: []string{"c1"}, RevokeFailed: 3}})
	if m.status != "返信を送りました。済んだ承認 3 件の取り消しを記録できませんでした。次に送るときに記録し直します" || m.isErr {
		t.Errorf("status = %q (err %v)", m.status, m.isErr)
	}
	m = &Model{lang: i18n.En}
	m.gotSend(sendMsg{res: readmodel.SendResult{RevokeFailed: 1}})
	if m.status != "could not record the revocation of 1 approval done; it is recorded again at the next send" || !m.isErr {
		t.Errorf("status = %q (err %v)", m.status, m.isErr)
	}
	// The list of the revoked near its limit (#239), told in the same place.
	m = &Model{}
	m.gotSend(sendMsg{res: readmodel.SendResult{Sent: 2, Responded: []string{"c1"}, RevokesNearFull: true}})
	if m.status != "返信を送りました。取り消しの一覧 (revoked-approvals) が上限に近づいています。docs/troubleshooting.md を見てください" || m.isErr {
		t.Errorf("status = %q (err %v)", m.status, m.isErr)
	}
	m = &Model{lang: i18n.En}
	m.gotSend(sendMsg{res: readmodel.SendResult{RevokesNearFull: true}})
	if m.status != "the list of revocations (revoked-approvals) nears its limit; see docs/en/troubleshooting.md" || !m.isErr {
		t.Errorf("status = %q (err %v)", m.status, m.isErr)
	}
	m = &Model{}
	m.gotSend(sendMsg{res: readmodel.SendResult{Sent: 1, Reviewed: []string{"c1"}}})
	if strings.Contains(m.status, "取り消し") {
		t.Errorf("status = %q", m.status)
	}
}
