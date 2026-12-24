package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The details of the diff's threads as the user's design has them (#248).

// saidThread is a local thread of one's own change on line 3 with one comment said.
func saidThread(id, state string) readmodel.Thread {
	th := talkThread(id, state, fakeComment(id+"_c", me, "見て"))
	th.Comments[0].Draft = false
	if state == "resolved" {
		th.State = state
	}
	return th
}

// The file tree counts the local threads not resolved in ● and the plans waiting in ◆, a
// thread in one of the two; those of drafts alone stay ✎.
func TestTreeMarksLocalThreads(t *testing.T) {
	t.Parallel()
	waiting := planThread("th_wait", planOf("waiting", 1, "案"))
	drafts := talkThread("th_drafts", "open", fakeComment("cm_d", me, "下書き"))
	accepted := saidThread("th_acc", "awaiting_agent")
	accepted.Plan = planOf("accepted", 1, "案")
	sayOnly := talkThread("th_say", "awaiting_agent")
	sayOnly.Talk.Says = 1
	gh := hintGHThread("th_gh", false, false)
	ghPlan := hintGHThread("th_ghp", false, false)
	ghPlan.Plan = planOf("waiting", 1, "案")
	for _, tc := range []struct {
		name string
		ths  []readmodel.Thread
		want string
	}{
		{"the design's file", []readmodel.Thread{waiting, saidThread("th_open", "open"), saidThread("th_done", "resolved")}, "●1 ◆1"},
		{"resolved", []readmodel.Thread{saidThread("th_done", "resolved")}, ""},
		{"drafts alone", []readmodel.Thread{drafts}, "✎1"},
		{"accepted", []readmodel.Thread{accepted}, "●1"},
		{"said without a comment", []readmodel.Thread{sayOnly}, "●1"},
		{"GitHub's", []readmodel.Thread{gh, ghPlan}, "●2 ◆1"},
	} {
		m := diffModel([]readmodel.DiffFile{sampleFile()}, tc.ths...)
		if got := ansi.Strip(m.fileMarks(m.diff.Files[0])); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A local thread not resolved with a fix commit linked says so after its state, open and
// folded; not with the fix lost, nor resolved.
func TestHeadSaysFixed(t *testing.T) {
	t.Parallel()
	fix := readmodel.FixCommit{OID: strings.Repeat("a", 40)}
	lost := readmodel.FixCommit{OID: strings.Repeat("b", 40), Lost: true}
	for _, tc := range []struct {
		name, state string
		fixes       []readmodel.FixCommit
		want        bool
	}{
		{"fixed", "open", []readmodel.FixCommit{lost, fix}, true},
		{"lost", "open", []readmodel.FixCommit{lost}, false},
		{"none", "open", nil, false},
		{"resolved", "resolved", []readmodel.FixCommit{fix}, false},
	} {
		th := saidThread("th_x", tc.state)
		th.FixCommits = tc.fixes
		for _, s := range []string{threadHead(i18n.Ja, th, 120), cardFolded(i18n.Ja, th, 120)} {
			if got := strings.Contains(s, "● 未解決 ・ + 修正が入った"); got != tc.want {
				t.Errorf("%s: %q", tc.name, s)
			}
			if !tc.want && strings.Contains(s, "修正が入った") {
				t.Errorf("%s: says fixed: %q", tc.name, s)
			}
		}
	}
}

// Open in little room, its line goes first (it is right under it), then the words of the
// fix, then the count: the state and the fix's mark stay (#260).
func TestOpenHeadFits(t *testing.T) {
	t.Parallel()
	th := saidThread("th_x", string(review.TalkAwaitingAgent))
	th.FixCommits = []readmodel.FixCommit{{OID: strings.Repeat("a", 40)}}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		n := wordCount(th)
		state, count := threadState(l, th), tCardCount.N(l, n, n)
		whole := threadHead(l, th, 1000)
		wantOrder(t, whole, short(th.ID), cardWhere(l, th), state, tCardFixed.In(l), count)
		at := cellWidth(whole)
		noLine := threadHead(l, th, at-1)
		if strings.Contains(noLine, cardWhere(l, th)) || !strings.Contains(noLine, tCardFixed.In(l)) || !strings.HasSuffix(noLine, count) {
			t.Errorf("a cell short: %q", noLine)
		}
		brief := threadHead(l, th, cellWidth(noLine)-1)
		if strings.Contains(brief, tCardFixed.In(l)) || !strings.Contains(brief, state+tSep.In(l)+"+"+tSep.In(l)+count) {
			t.Errorf("no room for the fix's words: %q", brief)
		}
		if s := threadHead(l, th, cellWidth(brief)-1); !strings.HasSuffix(s, state+tSep.In(l)+"+") {
			t.Errorf("no room for the count: %q", s)
		}
	}
}

// At a width of 100, with the file tree beside it, a thread awaiting the agent with a fix
// linked keeps its state, its fix and its count on the screen.
func TestOpenHeadOnNarrowDiff(t *testing.T) {
	t.Parallel()
	th := saidThread("th_talk0000001", string(review.TalkAwaitingAgent))
	th.FixCommits = []readmodel.FixCommit{{OID: strings.Repeat("a", 40)}}
	m, _ := talkModel(th)
	m.width, m.height = 100, 60
	n := wordCount(th)
	for _, l := range strings.Split(screenOf(m), "\n") {
		if strings.Contains(l, gl().Unfold+" "+short(th.ID)) {
			wantOrder(t, l, threadState(m.lang, th), "+", tCardCount.N(m.lang, n, n))
			return
		}
	}
	t.Fatalf("no heading:\n%s", screenOf(m))
}

// Folded in little room, the words of the first comment give way to the state and the fix.
func TestFoldedFixedNotCut(t *testing.T) {
	t.Parallel()
	th := saidThread("th_x", "open")
	th.Comments[0].Body = "期限のないタスクが先頭に来てしまいます"
	th.FixCommits = []readmodel.FixCommit{{OID: strings.Repeat("a", 40)}}
	for _, w := range []int{70, 80, 120} {
		s := cardFolded(i18n.Ja, th, w)
		if cellWidth(s) > w || !strings.Contains(s, "+ 修正が入った") {
			t.Errorf("width %d: %d cells: %q", w, cellWidth(s), s)
		}
	}
	// Too little room for the words of the fix too: its mark, before the comment's words.
	if s := cardFolded(i18n.Ja, th, 40); !strings.Contains(s, " ・ + ・ あなた「期限") || strings.Contains(s, "修正が") {
		t.Errorf("width 40: %q", s)
	}
}

// The record that the plan of now was accepted is not drawn beside its frame; those of an
// older version, thrown away or edited are, and it is again once the plan is gone.
func TestAcceptedPlanOnce(t *testing.T) {
	t.Parallel()
	th := planThread("th_plan0000001", planOf("accepted", 3, "今の案"))
	m, _ := planModel(t, th)
	rec := func(id, kind, proposal string, v int) readmodel.Message {
		return readmodel.Message{ID: id, Author: "agent:mcp:claude", AuthorKind: "agent", Kind: kind, Body: "文", Thread: th.ID,
			ProposalKind: proposal, ProposalVersion: v, CreatedAt: time.Now().Add(-10 * time.Minute)}
	}
	m.conv.change, m.conv.msgs = m.changeID, []readmodel.Message{rec("old", "accepted", "plan", 1), rec("gone", "discarded", "plan", 2),
		rec("reply", "accepted", "reply", 3), rec("edited", "edited", "plan", 3), rec("now", "accepted", "plan", 3)}
	ids := func() string {
		var out []string
		for _, it := range threadFlow(m, m.ov.Threads[0]) {
			out = append(out, it.id)
		}
		return strings.Join(out, " ")
	}
	if got := ids(); strings.Contains(got, "m:now") || !strings.Contains(got, "m:old m:gone m:reply m:edited plan") {
		t.Errorf("flow = %s", got)
	}
	m.ov.Threads[0].Plan = nil
	if got := ids(); !strings.Contains(got, "m:now") {
		t.Errorf("the plan gone, flow = %s", got)
	}
}

// Accepting a plan does not talk of sending; accepting a reply proposal does as before.
func TestAcceptPlanStatus(t *testing.T) {
	t.Parallel()
	m, _ := planModel(t, planThread("th_plan0000001", planOf("waiting", 2, "直します")))
	for _, msg := range msgsOf(keyCmd(m, "a")) {
		m.update(msg)
	}
	if !strings.Contains(m.status, "対応案を受け入れました") || strings.Contains(m.status, "送る") {
		t.Errorf("a plan: %q", m.status)
	}
	gh := hintGHThread("th_gh00000001", true, false)
	gh.ReplyDraft.Proposal, gh.ReplyDraft.State = "waiting", "draft"
	m, _ = planModel(t, gh)
	for _, msg := range msgsOf(keyCmd(m, "a")) {
		m.update(msg)
	}
	if m.status != tConvAcceptedOK.In(m.lang) {
		t.Errorf("a reply: %q", m.status)
	}
}

// While an agent writes its answer, the last line of each thread awaiting it says so, with
// how long ago it took the word; the clock draws it again without making the rows again,
// and the cursor stays near when the line goes.
func TestReplyingLine(t *testing.T) {
	t.Parallel()
	th := saidThread("th_talk0000001", string(review.TalkAwaitingAgent))
	th.Plan = planOf("waiting", 1, "案")
	th.FixCommits = []readmodel.FixCommit{{OID: strings.Repeat("a", 40)}} // (its line is before the last)
	m, _ := talkModel(th, saidThread("th_talk0000002", "open"))
	m.width, m.height = 120, 60
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	m.opt.Now = func() time.Time { return now }
	ended := now.Add(-4 * time.Second)
	by := func(writer string) readmodel.ChangeWatchers {
		return readmodel.ChangeWatchers{Watchers: []readmodel.Watcher{{Writer: "agent:cli", State: readmodel.WatchStateWatching, Since: now},
			{Writer: writer, State: readmodel.WatchStateReplying, Ended: &ended}}}
	}
	if strings.Contains(screenOf(m), "返事を書いています") {
		t.Fatal("said before the watchers were read")
	}
	watchAt(m, by("agent:mcp:claude-code"))
	out := screenOf(m)
	if n := strings.Count(out, "◆ claude-code が返事を書いています ・ 4 秒前に受け取った"); n != 1 {
		t.Fatalf("on %d lines:\n%s", n, out)
	}
	last := m.dview.rows[m.dview.lastCard(th.ID)]
	if last.block != noteReplying {
		t.Errorf("the last row is %+v", last)
	}
	onRow(t, m, func(r row) bool { return r.block == noteReplying })
	built, cursor := m.dview.built, m.dview.cursor
	now = now.Add(3 * time.Second)
	watchAt(m, by("agent:mcp:claude-code"))
	if out := screenOf(m); !strings.Contains(out, "7 秒前に受け取った") {
		t.Errorf("the clock does not move:\n%s", out)
	}
	if m.dview.built != built || m.dview.cursor != cursor {
		t.Error("the clock made the rows again, or moved the cursor")
	}
	// The thread's own screen has it too.
	m.pushView(&threadView{thread: th.ID})
	if out := screenOf(m); !strings.Contains(out, "claude-code が返事を書いています") {
		t.Errorf("the thread's screen:\n%s", out)
	}
	m.pop()
	// Written after the wait ended: that is not what the agent took.
	m.conv.change, m.conv.msgs = m.changeID, []readmodel.Message{{ID: "ms", AuthorKind: "user", Kind: "say", Thread: th.ID, CreatedAt: ended.Add(time.Second)}}
	if s := m.replyingLine(th, 80); s != "" {
		t.Errorf("a word written since: %q", s)
	}
	m.conv.msgs[0].CreatedAt = ended.Add(-time.Second)
	if s := m.replyingLine(th, 80); s == "" {
		t.Error("the word it took: no line")
	}
	m.conv.msgs = nil
	// A wait that ended with nothing given to the agent: it writes no answer (#260).
	idle := by("agent:mcp:claude-code")
	idle.Watchers[1].Idle = true
	watchAt(m, idle)
	if s := m.replyingLine(th, 80); s != "" {
		t.Errorf("an agent given nothing: %q", s)
	}
	// A name with an escape and a line break is cleaned to one line.
	watchAt(m, by("agent:mcp:x\x1b[2J\ny"))
	if s := m.replyingLine(th, 80); strings.Contains(s, "\x1b[2J") || strings.Contains(s, "\n") {
		t.Errorf("not cleaned: %q", s)
	}
	watchAt(m, readmodel.ChangeWatchers{})
	if strings.Contains(screenOf(m), "返事を書いています") {
		t.Error("said with no agent replying")
	}
	if m.dview.cursor != cursor-1 {
		t.Errorf("the line gone, the cursor went from %d to %d", cursor, m.dview.cursor)
	}
}

// The fix commits' diff says that it takes no comments.
func TestFixDiffSaysNoComments(t *testing.T) {
	t.Parallel()
	th := saidThread("th_fix0000001", "open")
	th.FixCommits = []readmodel.FixCommit{{OID: strings.Repeat("a", 40)}}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	if strings.Contains(screenOf(m), "この差分にはコメントを付けられません") {
		t.Fatal("said on the whole change's diff")
	}
	m.dview.rng = rangeState{mode: app.RangeThread, thread: th.ID, diff: &readmodel.Diff{Range: app.RangeThread, HeadOID: th.FixCommits[0].OID,
		Files: []readmodel.DiffFile{{Path: termsafe.Text("a.go"), Status: "modified", Hunks: sampleFile().Hunks}}}}
	if out := screenOf(m); !strings.Contains(out, "この差分にはコメントを付けられません") {
		t.Errorf("not said:\n%s", out)
	}
}
