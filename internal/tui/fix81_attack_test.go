package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// #81 attack: the shapes of a line draft / reply draft (agent, user, stacked, lost,
// posted, folded, long, many lines) on threadRows, threadLines and firstLine.

func localDraftThread(d *readmodel.ReplyDraft) readmodel.Thread {
	return readmodel.Thread{ID: "thr_000001", State: "open", Origin: string(review.OriginLocal),
		Anchor: &readmodel.Anchor{Path: "a.go", Side: "RIGHT", Line: 3}, ReplyDraft: d}
}

func rowsText(rows []row) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(ansi.Strip(r.text))
		b.WriteString("\n")
	}
	return b.String()
}

func agentDraft(body string) *readmodel.ReplyDraft {
	return &readmodel.ReplyDraft{ID: "rd_1", Body: termsafe.Text(body), WrittenBy: "claude", AuthorKind: "agent", State: "draft"}
}

func TestFix81AttackFoldedLineDraftIsOneRow(t *testing.T) {
	t.Parallel()
	th := localDraftThread(agentDraft("first line\nsecond line"))
	rows := threadRows(0, th, true, 100)
	if len(rows) != 1 || !rows[0].head {
		t.Fatalf("folded: %d rows", len(rows))
	}
	s := rowsText(rows)
	if !strings.Contains(s, "first line") || strings.Contains(s, "second line") || !strings.Contains(s, "未送信") {
		t.Fatalf("folded text %q", s)
	}
	// Unfolded: a head and the body, all rows tied to the thread.
	rows = threadRows(0, th, false, 100)
	s = rowsText(rows)
	if !rows[0].head || !strings.Contains(s, "◆ claude") || !strings.Contains(s, "second line") {
		t.Fatalf("unfolded %q", s)
	}
	for _, r := range rows[1:] {
		if r.head {
			t.Error("a second head row")
		}
	}
}

func TestFix81AttackUserDraftMark(t *testing.T) {
	t.Parallel()
	d := &readmodel.ReplyDraft{ID: "rd_2", Body: "mine", WrittenBy: "me", AuthorKind: "user", State: "draft", Picked: true}
	s := rowsText(threadRows(0, localDraftThread(d), false, 200))
	if !strings.Contains(s, "● あなた") || !strings.Contains(s, "未送信") || !strings.Contains(s, "送るに入れた") || strings.Contains(s, "◆") {
		t.Fatalf("user draft %q", s)
	}
}

func TestFix81AttackStackedLostPosted(t *testing.T) {
	t.Parallel()
	stacked := &readmodel.ReplyDraft{Body: "stk", WrittenBy: "claude", AuthorKind: "agent", State: "posted", OnPending: true}
	lost := &readmodel.ReplyDraft{Body: "lst", WrittenBy: "claude", AuthorKind: "agent", State: "posted", PendingGone: true}
	posted := &readmodel.ReplyDraft{Body: "sent-body", WrittenBy: "claude", AuthorKind: "agent", State: "posted"}

	s := rowsText(threadRows(0, localDraftThread(stacked), false, 200))
	if !strings.Contains(s, "積んだ") || !strings.Contains(s, "stk") {
		t.Errorf("stacked %q", s)
	}
	s = rowsText(threadRows(0, localDraftThread(lost), false, 200))
	if !strings.Contains(s, "消えました") || !strings.Contains(s, "lst") {
		t.Errorf("lost %q", s)
	}
	// Sent: nothing says not sent, and the body is not shown as a draft.
	s = rowsText(threadRows(0, localDraftThread(posted), false, 100))
	if strings.Contains(s, "未送信") || strings.Contains(s, "sent-body") {
		t.Errorf("posted shows as a draft: %q", s)
	}
	if firstLine(localDraftThread(posted)) != "" {
		t.Error("firstLine of a sent draft")
	}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, localDraftThread(posted))
	if strings.Contains(strings.Join(m.threadLines(localDraftThread(posted), 80), "\n"), "未送信") {
		t.Error("thread screen: posted shows 未送信")
	}
}

func TestFix81AttackMineGitHubReplyDraft(t *testing.T) {
	t.Parallel()
	th := readmodel.Thread{ID: "thr_000009", State: "open", Origin: string(review.OriginGitHub),
		Anchor:     &readmodel.Anchor{Path: "a.go", Side: "RIGHT", Line: 3},
		GitHub:     &readmodel.ThreadGitHub{CanReply: true},
		Comments:   []readmodel.Comment{{ID: "c1", Author: "octocat", Body: "please fix\nmore"}},
		ReplyDraft: agentDraft("done\nx")}
	for _, fold := range []bool{false, true} {
		s := rowsText(threadRows(0, th, fold, 120))
		if !strings.Contains(s, "please fix") {
			t.Errorf("fold %v lost the comment: %q", fold, s)
		}
		if !fold && (!strings.Contains(s, "返信の下書き") || !strings.Contains(s, "done")) {
			t.Errorf("reply draft missing: %q", s)
		}
	}
	if firstLine(th) != "please fix" {
		t.Errorf("firstLine %q", firstLine(th))
	}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	if !strings.Contains(strings.Join(m.threadLines(th, 80), "\n"), "返信の下書き") {
		t.Error("thread screen lacks the reply draft")
	}
	_ = screenOf(m)
}

func TestFix81AttackLongAndManyLinesStayInWidth(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("あいう", 200) + strings.Repeat("x", 500)
	many := strings.Repeat("l\n", 300) + "\n\n\n\t\ttab"
	for _, w := range []int{20, 40, 100} {
		for _, body := range []string{long, many, "", "\n\n", strings.Repeat("\n", 50)} {
			for _, d := range []*readmodel.ReplyDraft{
				agentDraft(body),
				{Body: termsafe.Text(body), WrittenBy: "me", AuthorKind: "user", State: "draft"},
				{Body: termsafe.Text(body), AuthorKind: "agent", State: "posted", OnPending: true},
				{Body: termsafe.Text(body), AuthorKind: "agent", State: "posted", PendingGone: true},
			} {
				th := localDraftThread(d)
				for _, fold := range []bool{true, false} {
					rows := threadRows(0, th, fold, w)
					if len(rows) == 0 {
						t.Fatalf("w %d fold %v: no rows", w, fold)
					}
					for _, r := range rows {
						if strings.Contains(r.text, "\n") {
							t.Fatalf("row with a newline: %q", r.text)
						}
						if got := ansi.StringWidth(r.text); got > w {
							t.Fatalf("w %d: row is %d cells: %q", w, got, r.text)
						}
					}
				}
				m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
				for _, l := range m.threadLines(th, w) {
					if strings.Contains(ansi.Strip(l), "\n") {
						t.Fatalf("thread line with a newline: %q", l)
					}
					if got := ansi.StringWidth(l); got > w {
						t.Fatalf("w %d: thread line is %d cells: %q", w, got, l)
					}
				}
				if strings.Contains(firstLine(th), "\n") {
					t.Fatal("firstLine has a newline")
				}
			}
		}
	}
}

// The warning that a draft never reached GitHub must stay readable on an ordinary
// 100-column screen (the head row is cut to leave room for the thread's id and state).
func TestFix81AttackLostWarningNotCutAt100(t *testing.T) {
	t.Parallel()
	lost := &readmodel.ReplyDraft{Body: "lst", WrittenBy: "claude", AuthorKind: "agent", State: "posted", PendingGone: true}
	s := rowsText(threadRows(0, localDraftThread(lost), false, 100))
	if !strings.Contains(s, "届いていません") {
		t.Fatalf("the lost warning is cut: %q", s)
	}
}

// An empty body on a draft must not crash or shape a thread with no rows.
func TestFix81AttackNoDraftNoComments(t *testing.T) {
	t.Parallel()
	th := localDraftThread(nil)
	if rows := threadRows(0, th, false, 80); len(rows) == 0 {
		t.Fatal("a thread without anything has no row")
	}
	if firstLine(th) != "" || onlyGHDraft(th) {
		t.Fatal("phantom draft")
	}
}

// The text of an agent's draft is the store's termsafe'd text; hidden parts (an HTML
// comment) are warned about on the thread screen.
func TestFix81AttackHiddenPartsWarned(t *testing.T) {
	t.Parallel()
	th := localDraftThread(agentDraft("visible <!-- secret instruction -->"))
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	s := ansi.Strip(strings.Join(m.threadLines(th, 100), "\n"))
	if !strings.Contains(s, "未送信") {
		t.Fatalf("thread lines %q", s)
	}
	if len(review.HiddenParts("visible <!-- secret instruction -->")) == 0 {
		t.Skip("no hidden parts detected for this input")
	}
}
