package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/charmbracelet/x/ansi"
)

// The agent tab as the list of threads (openspec/changes/archive/2026-12-22-review-layout design-agent.md 7 章).

// agentThreadsModel is the fake change's agent tab with threads in each section:
//
//	th_plan  a GitHub thread whose reply proposal waits (written 4 minutes ago)
//	th_old   a GitHub thread whose reply proposal waits (written 1 hour ago)
//	th_open  a GitHub thread the agent answered after the user's question
//	th_wait  a GitHub thread the user asked on after the agent's answer
//	th_res   a resolved GitHub thread whose proposal was accepted
//	th_loc   a local thread of one's own change, awaiting the agent
//	th_none  a thread with no proposal and no talk (not listed)
//
// and a review body's proposal waiting, and two words on no thread.
func agentThreadsModel(t *testing.T) (*Model, *fakeChange, *convWrites) {
	t.Helper()
	w := &convWrites{}
	m, c := viewModel(t, func(o *Options) { o.Review = w })
	now := time.Now()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	gh := func(id string, line int, body string) readmodel.Thread {
		th := lineThread(id, "RIGHT", line, line, false, readmodel.Comment{ID: "c_" + id, Author: "alice", AuthorKind: "github",
			Body: termsafe.TextOf(body), At: ago(2 * time.Hour)})
		th.Origin = "github"
		th.GitHub = &readmodel.ThreadGitHub{CanReply: true}
		th.Role = "reviewer"
		th.Reached = true
		return th
	}
	plan := gh("th_plan", 3, "止める側に倒すべきでは?")
	plan.ReplyDraft = &readmodel.ReplyDraft{ID: "r_plan", Body: "止める側に倒しました。", WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
		Proposal: "waiting", State: "draft", At: ago(4 * time.Minute)}
	old := gh("th_old", 4, "古い指摘")
	old.ReplyDraft = &readmodel.ReplyDraft{ID: "r_old", Body: "古い案", WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
		Proposal: "waiting", State: "draft", At: ago(time.Hour)}
	open := gh("th_open", 1, "ここの nil は?")
	wait := gh("th_wait", 2, "ErrLimit にすると?")
	res := gh("th_res", 5, "ここは良い?")
	res.State = "resolved"
	res.GitHub.Resolved = true
	res.ReplyDraft = &readmodel.ReplyDraft{ID: "r_res", Body: "良いです", WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
		Proposal: "accepted", State: "draft", At: ago(time.Hour), AcceptedAt: ago(30 * time.Minute)}
	loc := lineThread("th_loc", "RIGHT", 3, 3, false)
	loc.Talk = &readmodel.ThreadTalk{State: "awaiting_agent", Says: 1,
		First: &readmodel.Message{ID: "msg_l", AuthorKind: "user", Kind: "say", Body: "ローカルの問い", Thread: "th_loc", CreatedAt: ago(time.Minute)}}
	none := gh("th_none", 4, "誰も話していない")
	m.ov.Threads = append(m.ov.Threads, plan, old, open, wait, res, loc, none)
	say := func(id, th, kind, by string, at time.Time, body string) readmodel.Message {
		k := "user"
		if by != "user:tui" {
			k = "agent"
		}
		return readmodel.Message{ID: id, Author: termsafe.TextOf(by), AuthorKind: k, Kind: kind, Thread: th, Body: termsafe.TextOf(body), CreatedAt: at}
	}
	c.msgs = []readmodel.Message{
		say("msg_w1", "", "say", "user:tui", ago(20*time.Minute), "PR 全体を見て"),
		say("msg_o1", "th_open", "say", "user:tui", ago(10*time.Minute), "nil を返すと?"),
		say("msg_w2", "", "say", "agent:mcp:claude", ago(10*time.Minute), "4 点を見ました"),
		say("msg_t1", "th_wait", "say", "agent:mcp:claude", ago(8*time.Minute), "呼ぶ側は 2 か所です"),
		say("msg_o2", "th_open", "say", "agent:mcp:claude", ago(3*time.Minute), "nil だと止まりません"),
		say("msg_t2", "th_wait", "say", "user:tui", ago(time.Minute), "ほかにも?"),
		say("msg_l", "th_loc", "say", "user:tui", ago(time.Minute), "ローカルの問い"),
	}
	c.drafts = []readmodel.DraftItem{
		{Thread: "th_plan", ReplyID: "r_plan", Kind: "thread_reply", Body: "止める側に倒しました。", AuthorKind: "agent", Proposal: "waiting"},
		{Thread: "th_old", ReplyID: "r_old", Kind: "thread_reply", Body: "古い案", AuthorKind: "agent", Proposal: "waiting"},
		{Thread: "th_res", Kind: "thread_reply", Body: "良いです", AuthorKind: "agent", Proposal: "accepted"},
		{Thread: "th_body", Kind: "review_body", Body: "全体として良い", AuthorKind: "agent", Proposal: "waiting"},
	}
	setStages(m, c)
	m.stack[len(m.stack)-1] = m.newTabs(tabAgent)
	navPump(m, m.loadConv())
	navPump(m, m.loadGit(false))
	m.width, m.height = 140, 40
	return m, c, w
}

// restage reads the threads' states again, as the overview read again after a write has
// them (fakeChange.stage).
func restage(m *Model, c *fakeChange) {
	for i := range m.ov.Threads {
		m.ov.Threads[i].Stage = ""
	}
	setStages(m, c)
}

// setStages gives the threads of m's overview (made by the test, not read from the fake)
// their state in the agent tab as app does (fakeChange.stage), when they have none.
func setStages(m *Model, c *fakeChange) {
	for i := range m.ov.Threads {
		if m.ov.Threads[i].Stage == "" {
			m.ov.Threads[i].Stage = c.stage(m.ov.Threads[i])
		}
	}
}

// entryIDs are the agent tab's rows by section: "plan:th_plan" and so on.
func entryIDs(m *Model) []string {
	names := map[agentStage]string{stagePlan: "plan", stageOpen: "open", stageAwaiting: "await", stageResolved: "res", stageWhole: "whole"}
	var out []string
	for _, e := range agentEntries(m, false) {
		out = append(out, names[e.stage]+":"+e.id)
	}
	return out
}

// The sections (1.2): a proposal waiting first (newest first, the review's body by its
// own row), then awaiting the agent (a local thread by its talk's state), open, resolved,
// and the change's whole talk last; a thread with no proposal nor talk is not listed.
func TestAgentTabSections(t *testing.T) {
	t.Parallel()
	m, _, _ := agentThreadsModel(t)
	got := strings.Join(entryIDs(m), " ")
	// (th_body has no time: after the others of its section)
	want := "plan:th_plan plan:th_old plan:th_body await:th_wait await:th_loc open:th_open res:th_res whole:-"
	if got != want {
		t.Fatalf("rows:\n got %s\nwant %s", got, want)
	}
	out := screenOf(m)
	for _, s := range []string{"スレッド (7)", "案が受け入れ待ち 3", "未解決 1", "agent の返事待ち 2", "解決 1", "変更全体",
		"返信案", "答え 3 分前", "書いて 1 分前", "返信案を受け入れた", "変更全体の会話", "(2) ・ 最後 10 分前", "@alice「止める側に倒すべきでは?」", "ローカル"} {
		if !strings.Contains(out, s) {
			t.Errorf("no %q:\n%s", s, out)
		}
	}
	for _, s := range []string{"誰も話していない", "あなたの番", "ラウンド"} {
		if strings.Contains(out, s) {
			t.Errorf("%q is shown:\n%s", s, out)
		}
	}
	// An empty section has no heading.
	m.conv.drafts = nil
	for i := range m.ov.Threads {
		m.ov.Threads[i].ReplyDraft = nil
	}
	if out := screenOf(m); strings.Contains(out, "案が受け入れ待ち") {
		t.Errorf("the empty section's heading:\n%s", out)
	}
}

// The sections do not move as the talk is read (the unread marks go), only when the user
// moves on the thread: a word written moves an open thread to awaiting the agent, and so
// does a proposal accepted.
func TestAgentTabSectionsMoveOnTheUsersMove(t *testing.T) {
	t.Parallel()
	m, c, _ := agentThreadsModel(t)
	stageOf := func(id string) agentStage {
		for _, e := range agentEntries(m, false) {
			if e.id == id {
				return e.stage
			}
		}
		t.Fatalf("%s is not listed", id)
		return -1
	}
	if s := stageOf("th_open"); s != stageOpen {
		t.Fatalf("th_open: %d", s)
	}
	m.ov.Unread, m.ov.AwaitingSince = 0, nil // (read: the tab was shown)
	screenOf(m)
	if s := stageOf("th_open"); s != stageOpen {
		t.Fatalf("read, th_open moved to %d", s)
	}
	c.msgs = append(c.msgs, readmodel.Message{ID: "msg_o3", AuthorKind: "user", Author: "user:tui", Kind: "say", Thread: "th_open",
		Body: "了解、もう一つ", CreatedAt: time.Now()})
	m.ovGen++
	restage(m, c)
	navPump(m, m.loadConv())
	if s := stageOf("th_open"); s != stageAwaiting {
		t.Fatalf("written on, th_open is %d", s)
	}
	// A proposal accepted (a): the user's move, after the agent's. The app writes no word
	// then: the draft's time of acceptance tells it.
	for i := range m.ov.Threads {
		if m.ov.Threads[i].ID == "th_plan" {
			m.ov.Threads[i].ReplyDraft.Proposal = "accepted"
			m.ov.Threads[i].ReplyDraft.AcceptedAt = time.Now()
		}
	}
	c.drafts[0].Proposal = "accepted"
	m.ovGen++
	restage(m, c)
	navPump(m, m.loadConv())
	if s := stageOf("th_plan"); s != stageAwaiting {
		t.Fatalf("accepted, th_plan is %d", s)
	}
	if out := screenOf(m); !strings.Contains(out, "受け入れて たった今") {
		t.Errorf("accepted: no words of it:\n%s", out)
	}
	// Edited and accepted (e): the agent's text is kept as a word by the agent, kind edited,
	// and its proposal accepted then; the user's move all the same, after the agent's say.
	c.msgs = append(c.msgs, readmodel.Message{ID: "msg_o4", AuthorKind: "agent", Author: "agent:mcp:claude", Kind: "say", Thread: "th_open",
		Body: "答えます", CreatedAt: time.Now()})
	c.msgs = append(c.msgs, readmodel.Message{ID: "msg_e1", AuthorKind: "agent", Author: "agent:mcp:claude", Kind: "edited", Thread: "th_open",
		Body: "直す前の文", CreatedAt: time.Now().Add(time.Second)})
	for i := range m.ov.Threads {
		if m.ov.Threads[i].ID == "th_open" {
			m.ov.Threads[i].ReplyDraft = &readmodel.ReplyDraft{ID: "r_open", Body: "直した文", WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
				Proposal: "accepted", State: "draft", At: time.Now(), AcceptedAt: time.Now().Add(time.Second)}
		}
	}
	m.ovGen++
	restage(m, c)
	navPump(m, m.loadConv())
	if s := stageOf("th_open"); s != stageAwaiting {
		t.Fatalf("edited and accepted, th_open is %d", s)
	}
	// A proposal thrown away (its text kept by its agent) is not a move: the thread is open.
	c.msgs = append(c.msgs, readmodel.Message{ID: "msg_x", AuthorKind: "agent", Author: "agent:mcp:claude", Kind: "discarded", Thread: "th_old",
		Body: "古い案", CreatedAt: time.Now()})
	for i := range m.ov.Threads {
		if m.ov.Threads[i].ID == "th_old" {
			m.ov.Threads[i].ReplyDraft = nil
		}
	}
	c.drafts = c.drafts[2:]
	m.ovGen++
	restage(m, c)
	navPump(m, m.loadConv())
	if s := stageOf("th_old"); s != stageOpen {
		t.Fatalf("thrown away, th_old is %d", s)
	}
	// An open request on a thread: awaiting the agent.
	c.reqs = []readmodel.Request{{ID: "req_1", Kind: "reply", State: "queued", Threads: []string{"th_old"}}}
	m.ovGen++
	restage(m, c)
	navPump(m, m.loadConv())
	if s := stageOf("th_old"); s != stageAwaiting {
		t.Fatalf("requested, th_old is %d", s)
	}
}

// The right shows the thread picked: its heading, the lines it points at, its flow with the
// proposal last; an outdated thread's lines where it was made; under a width of 100, the
// list above the flow.
func TestAgentTabFlow(t *testing.T) {
	t.Parallel()
	m, _, _ := agentThreadsModel(t)
	out := screenOf(m)
	for _, s := range []string{"th_plan", "レビュアー", "three", "止める側に倒すべきでは?", "止める側に倒しました。"} {
		if !strings.Contains(out, s) {
			t.Errorf("no %q:\n%s", s, out)
		}
	}
	if strings.Index(out, "止める側に倒しました。") < strings.Index(out, "止める側に倒すべきでは?") {
		t.Errorf("the proposal is not last:\n%s", out)
	}
	// Narrow: the list above, a rule, the flow below.
	m.width = 99
	out = screenOf(m)
	list, flow := strings.Index(out, "スレッド (7)"), strings.Index(out, "止める側に倒しました。")
	if list < 0 || flow < 0 || flow < list || !strings.Contains(out[list:flow], strings.Repeat(gl().Rule, 20)) {
		t.Errorf("narrow:\n%s", out)
	}
	// An outdated thread: its lines where it was made.
	m.width = 140
	for i := range m.ov.Threads {
		if m.ov.Threads[i].ID == "th_plan" {
			a := m.ov.Threads[i].Anchor
			a.Outdated, a.Current, a.CommitOID = true, nil, "5246227aaaa"
		}
	}
	m.opt.Query.(*fakeQuery).setCode("origin/th_plan", originOf(codeLine(3, "return nil // 元の行", true)))
	screenOf(m)
	navPump(m, m.diffCodeCmd())
	if out := screenOf(m); !strings.Contains(out, "元の行") || !strings.Contains(out, "5246227") {
		t.Errorf("outdated:\n%s", out)
	}
}

// Keys: j/k pass over the sections' headings, another thread's flow shows from its end,
// ctrl+d/ctrl+u move the flow, enter goes to the thread in the diff (opened when folded),
// i on the whole talk writes in the change's talk.
func TestAgentTabThreadKeys(t *testing.T) {
	t.Parallel()
	m, _, _ := agentThreadsModel(t)
	tabs := m.top().(*tabsView)
	screenOf(m)
	steps := []struct{ key, want string }{
		{"j", "th_old"}, {"j", "th_body"}, {"j", "th_wait"}, {"j", "th_loc"}, {"k", "th_wait"}, {"]p", "th_loc"}, {"[p", "th_wait"},
	}
	for _, s := range steps {
		if s.key == "]p" || s.key == "[p" {
			typ(m, s.key[:1], s.key[1:])
		} else {
			typ(m, s.key)
		}
		if tabs.agent.sel != s.want {
			t.Fatalf("%s: %q, want %q", s.key, tabs.agent.sel, s.want)
		}
	}
	m.height = 14 // (a flow taller than its room)
	screenOf(m)
	typ(m, "ctrl+u")
	screenOf(m)
	if tabs.agent.back <= 0 {
		t.Fatalf("ctrl+u did not move the flow: %d", tabs.agent.back)
	}
	typ(m, "j")
	if tabs.agent.back != 0 {
		t.Errorf("another thread: back %d", tabs.agent.back)
	}
	// enter: the diff's tab, the cursor on the thread's heading, a folded thread opened.
	tabs.agent.sel = "th_open"
	m.dview.setOpen(m, "th_open", false)
	typ(m, "enter")
	if tabs.cur != tabDiff {
		t.Fatalf("enter: tab %d", tabs.cur)
	}
	d := m.dview
	if d.cursor >= len(d.rows) || d.rows[d.cursor].kind != rowThread || d.rows[d.cursor].thread != "th_open" {
		t.Fatalf("enter: cursor on %+v", d.rows[min(d.cursor, len(d.rows)-1)])
	}
	if !d.threadOpen(m, *m.findThread("th_open")) {
		t.Error("enter did not open the folded thread")
	}
	// The whole talk: i writes in the change's talk; enter does nothing.
	typ(m, "5", "G")
	tabs.agent.sel = agentWholeID
	typ(m, "enter")
	if tabs.cur != tabAgent {
		t.Fatalf("enter on the whole talk: tab %d", tabs.cur)
	}
	keyCmd(m, "i")
	if m.input == nil || m.input.kind != inSay || m.input.say.Thread != "" {
		t.Fatalf("i on the whole talk: %#v", m.input)
	}
	m.input = nil
	// The whole talk's flow: the words on no thread.
	if out := screenOf(m); !strings.Contains(out, "4 点を見ました") || strings.Contains(out, "nil だと止まりません") {
		t.Errorf("the whole talk:\n%s", out)
	}
}

// The keys' line by the row (key-hints design-screens.md 1.8 after stage 5).
func TestAgentTabThreadKeysLine(t *testing.T) {
	t.Parallel()
	m, _, _ := agentThreadsModel(t)
	tabs := m.top().(*tabsView)
	for _, tc := range []struct {
		sel  string
		want string
	}{
		{"th_plan", "a 受け入れる  e 直す  x 案を捨てる  i 質問  enter 差分へ"},
		{"th_open", "i 質問  r 返事  enter 差分へ"},
		{"th_loc", "r 書く  X 解決  enter 差分へ"},
		{agentWholeID, "i 書く"},
	} {
		tabs.agent.sel = tc.sel
		if got := tabs.agent.keys(m); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.sel, got, tc.want)
		}
	}
}

// a on a thread's waiting proposal accepts it; X resolves a local thread only.
func TestAgentTabThreadActs(t *testing.T) {
	t.Parallel()
	m, _, w := agentThreadsModel(t)
	screenOf(m) // (a accepts what was drawn whole)
	typ(m, "a")
	if got := w.got(); got != "accept user:tui th_plan" {
		t.Fatalf("a: %q", got)
	}
	tabs := m.top().(*tabsView)
	tabs.agent.sel = "th_open"
	typ(m, "X")
	if m.status != tAgentXLocal.In(m.lang) {
		t.Errorf("X on a GitHub thread: %q", m.status)
	}
}

// The dashboard's preview filters on a request: only the threads with its words or its
// drafts, and the whole talk's words of it.
func TestAgentTabRequestFilter(t *testing.T) {
	t.Parallel()
	m, c, _ := agentThreadsModel(t)
	c.msgs[4].Request = "req_9" // th_open's answer
	c.drafts[3].Request = "req_9"
	m.ovGen++
	restage(m, c)
	navPump(m, m.loadConv())
	m.reqFilter = "req_9"
	if got := strings.Join(entryIDs(m), " "); got != "plan:th_body open:th_open whole:-" {
		t.Errorf("filtered: %s", got)
	}
	// ]p/[p pick in it, as on the preview.
	tabs := m.top().(*tabsView)
	screenOf(m)
	tabs.agent.key(m, "]p")
	if tabs.agent.sel != "th_open" {
		t.Errorf("]p: %q", tabs.agent.sel)
	}
}

// The pane beside the diff acts only on what it lists: a proposal waiting on another file
// is not accepted from it (design-agent.md 5 章); the file's is, marked.
func TestDiffPaneActsOnItsRowsOnly(t *testing.T) {
	t.Parallel()
	w := &convWrites{}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, talkThread("th_a", "plan_waiting", fakeComment("c_a", me, "見て")))
	m.opt.Review = w
	m.width, m.height = 160, 30
	m.conv = convState{key: "k", change: m.changeID, drafts: []readmodel.DraftItem{
		{Thread: "th_b", Kind: "line", Path: "b.go", Line: 3, Body: "別のファイルの案", AuthorKind: "agent", Proposal: "waiting"}}}
	typ(m, "A")
	if cmd := keyCmd(m, "a"); cmd != nil {
		cmd()
	}
	if got := w.got(); got != "" || m.status != tConvNoneHere.In(m.lang) {
		t.Fatalf("a with no proposal of the file: %q status %q", got, m.status)
	}
	m.conv.drafts = append(m.conv.drafts, readmodel.DraftItem{Thread: "th_a", Kind: "line", Path: "a.go", Line: 3, Body: "この案",
		AuthorKind: "agent", Proposal: "waiting"})
	if keyCmd(m, "a") != nil || m.status != tConvNotShown.In(m.lang) {
		t.Errorf("a on a proposal its thread does not show yet: %q", m.status)
	}
	m.ov.Threads[0].ReplyDraft = &readmodel.ReplyDraft{ID: "r_a", Body: "この案", WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
		Proposal: "waiting", State: "draft"}
	m.ov.Threads[0].Stage = "plan_waiting"
	m.ovGen++
	if s := ansi.Strip(strings.Join(m.paneLines(60, 20), "\n")); !strings.Contains(s, gl().Here+gl().Agent+" a.go:3") || strings.Contains(s, "b.go:3") {
		t.Errorf("the pane's rows:\n%s", s)
	}
	if cmd := keyCmd(m, "a"); cmd != nil {
		cmd()
	}
	if got := w.got(); got != "accept user:tui th_a" {
		t.Errorf("a: %q", got)
	}
}

// The watch's lines above the list move it down by as many lines, no more.
func TestAgentTabListUnderWatchLines(t *testing.T) {
	t.Parallel()
	m, _, _ := agentThreadsModel(t)
	tabs := m.top().(*tabsView)
	at := func() int {
		for i, l := range tabs.agent.lines(m, 140, 30) {
			if strings.Contains(ansi.Strip(l), "スレッド (7)") {
				return i
			}
		}
		return -1
	}
	m.ov.Unread, m.ov.AwaitingSince = 0, nil
	without := at()
	m.ov.Unread = 2
	with := at()
	if without != 0 || with != 1 {
		t.Errorf("the list starts at %d, and %d under the unread line", without, with)
	}
}
