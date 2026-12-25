package tui

import (
	"image/color"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The colours of the marks, the counts and the names (#363): they go by what is meant.

// inkOf is the colour of the dark table that text is drawn in on the first line of lines
// that has it ("-": none; "?": not there, or in more than one colour).
func inkOf(lines []string, text string) string {
	p := darkPalette
	names := map[color.Color]string{nil: "-", p.Accent: "accent", p.Mark: "new", p.Add: "you", p.Del: "del", p.Warn: "turn",
		p.Hunk: "hunk", p.Author: "other", p.Agent: "agent"}
	for _, l := range lines {
		if !strings.Contains(ansi.Strip(l), text) {
			continue
		}
		for _, r := range inkRuns(l) {
			if strings.Contains(r.text, text) {
				return names[r.ink]
			}
		}
		return "?"
	}
	return "?"
}

// wantInks are the colours of texts of a screen, each {text, colour}.
func wantInks(t *testing.T, name string, lines []string, want ...[2]string) {
	t.Helper()
	for _, w := range want {
		if got := inkOf(lines, w[0]); got != w[1] {
			t.Errorf("%s: %q is in %q, want %q\n%s", name, w[0], got, w[1], ansi.Strip(strings.Join(lines, "\n")))
		}
	}
}

// The line under the cursor keeps the theme's text colours and nothing else of a line: not
// its grounds and weights, not a colour or a sequence that is not yugao's.
func TestSelLineKeepsTheThemesColours(t *testing.T) {
	t.Parallel()
	got := selLine("  #31 "+stNew.Render("●2")+" "+stThread.Bold(true).Render("!2")+stDim.Render(" 昨日"), 30, true)
	on := func(st lipgloss.Style, s string) string { return stRowSelHead.Inherit(st).Render(s) }
	if want := stRowBar.Render("▌") + stRowSelHead.Render(" #31 ") + on(stNew, "●2") + stRowSelHead.Render(" ") + on(stThread, "!2") +
		stRowSelHead.Render(" 昨日"+strings.Repeat(" ", 14)); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	const mark = "38;2;244;143;201"
	for name, line := range map[string]string{
		"another colour":      "  \x1b[38;2;1;2;3mred\x1b[0m x",
		"the terminal's":      "  \x1b[31mred\x1b[92mgreen\x1b[0m x",
		"a ground":            "  \x1b[48;2;244;143;201mred\x1b[m x",
		"256 colours":         "  \x1b[38;5;201mred\x1b[m x",
		"cut short":           "  \x1b[38;2;244mred\x1b[m x",
		"blink":               "  \x1b[5;8mred\x1b[m x",
		"cursor":              "  \x1b[2Jred\x1b[10;10H x",
		"title":               "  \x1b]0;pwned\x07red x",
		"a link":              "  \x1b]8;;https://example.com\x1b\\red\x1b]8;;\x1b\\ x",
		"C1":                  "  \u009b31mred x",
		"colour inside a DCS": "  \x1bP\x1b[" + mark + "mred\x1b\\ x",
		"colour inside OSC":   "  \x1b]0;a\x1b[" + mark + "mb\x07red x",
	} {
		got, plain := selLine(line, 24, false), selLine(ansi.Strip(line), 24, false)
		if ansi.Strip(got) != ansi.Strip(plain) {
			t.Errorf("%s: the text is %q, want %q", name, ansi.Strip(got), ansi.Strip(plain))
		}
		// No sequence but selLine's own: the bar's, the ground's with or without a colour of
		// the theme, the reset.
		const ground = "48;2;43;39;65m"
		own := strings.NewReplacer("\x1b[1;"+mark+"m", "", "\x1b["+ground, "", "\x1b["+mark+";"+ground, "", "\x1b[m", "")
		if bare := own.Replace(got); strings.Contains(bare, "\x1b") {
			t.Errorf("%s: %q in %q", name, bare, got)
		}
	}
	// Cut anywhere, the line is as wide as asked and its text is the plain one's.
	line := " 期限 " + stNew.Render("●あ") + stProposal.Render("◆…い") + " x"
	for w := range 24 {
		got := selLine(line, w, false)
		if want := selLine(ansi.Strip(line), w, false); ansi.Strip(got) != ansi.Strip(want) {
			t.Errorf("%d cells: %q, want %q", w, ansi.Strip(got), ansi.Strip(want))
		}
	}
}

// The text colours are read on the panel, on every second item's ground and on the cursor's,
// in both tables.
func TestTextColoursContrast(t *testing.T) {
	t.Parallel()
	lum := func(c color.Color) float64 {
		r, g, b, _ := c.RGBA()
		f := func(v uint32) float64 {
			x := float64(v) / 0xffff
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*f(r) + 0.7152*f(g) + 0.0722*f(b)
	}
	for name, p := range map[string]palette{"dark": darkPalette, "light": lightPalette} {
		for ink, c := range map[string]color.Color{"mark": p.Mark, "warn": p.Warn, "add": p.Add, "agent": p.Agent, "author": p.Author, "hunk": p.Hunk, "del": p.Del} {
			for _, ground := range []color.Color{p.Panel, p.Stripe, p.Select} {
				a, b := lum(c), lum(ground)
				if r := (max(a, b) + 0.05) / (min(a, b) + 0.05); r < 4.5 {
					t.Errorf("%s %s on %v: a contrast of %.2f", name, ink, ground, r)
				}
			}
		}
	}
}

func TestDashColours(t *testing.T) {
	t.Parallel()
	off := false
	c := autoModel(t, 120, 34, &off)
	lines := strings.Split(c.render(), "\n")
	row := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(ansi.Strip(l), "▌ #31") })
	if row < 0 {
		t.Fatal("no row under the cursor")
	}
	// (the cursor's row, then the preview)
	wantInks(t, "the row", lines[row:row+1], [2]string{"●2", "new"}, [2]string{"!2", "turn"}, [2]string{"◆3", "agent"}, [2]string{"◉", "-"})
	wantInks(t, "the preview", lines, [2]string{"◆ 返信案 2 ・ 対応案 1", "agent"}, [2]string{"自動で頼む: 切", "-"},
		[2]string{"下書き 0", "-"}, [2]string{"提案 3", "agent"}, [2]string{"● 2 件", "new"})
	c.width = 200 // (the legend whole)
	lines = strings.Split(c.render(), "\n")
	wantInks(t, "the legend", lines[len(lines)-6:], [2]string{"✎", "you"}, [2]string{"下書き", "-"}, [2]string{"◆", "agent"},
		[2]string{"!", "turn"}, [2]string{"…", "-"}, [2]string{"✓", "-"}, [2]string{"●", "new"})

	lines = strings.Split(localModel(t, 120, 30).render(), "\n")
	wantInks(t, "local", lines, [2]string{"◆2", "agent"}, [2]string{"●1", "new"}, [2]string{"…3分", "-"}, [2]string{"✓ 済み", "-"},
		[2]string{"あなたの番", "turn"}, [2]string{"◆ 受け入れ待ち 2 (対応案)", "agent"}, [2]string{"● 1", "new"}, [2]string{"sort.go:41", "-"},
		[2]string{"✎ 1", "you"})
}

func TestOverviewColours(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 140, 40)
	lines := strings.Split(m.render(), "\n")
	wantInks(t, "the heading", lines[:1], [2]string{"✎ 下書き 1", "you"}, [2]string{"あなたの番", "turn"}, [2]string{"(ラウンド 2)", "-"})
	// The heading stays bold after a colour in it.
	if !strings.Contains(lines[0], stHeader.Render(" ・ ")) {
		t.Errorf("the heading: %q", lines[0])
	}
	wantInks(t, "the overview", lines[1:], [2]string{"● あなたが始めた", "you"}, [2]string{"✎ 下書き 1", "you"}, [2]string{"◆ 案 2", "agent"},
		[2]string{"返事待ち 1", "-"}, [2]string{"未解決 1", "turn"}, [2]string{"✓ 解決 2", "-"}, [2]string{"未読 1", "new"}, [2]string{"(sort.go:41)", "-"},
		[2]string{"案が受け入れ待ち", "agent"}, [2]string{"agent の返事待ち", "-"})
	threads := m.filesAndThreads(100)
	for id, want := range map[string]string{"th_9F2A": "agent", "th_3333": "-", "th_4444": "turn"} {
		wantInks(t, id, []string{styledLineWith(threads, id)}, [2]string{"●", want})
	}
}

// A thread's mark has the colour of its state's words: what the agent marked addressed is
// still the user's to look at.
func TestThreadStyleGoesByTheTalk(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"open", "addressed"} {
		for talk, want := range map[string]string{"open": "turn", "plan_waiting": "agent", "awaiting_agent": "-", "resolved": "-", "": "turn"} {
			th := readmodel.Thread{State: state, Talk: &readmodel.ThreadTalk{State: talk}}
			if talk == "" {
				if th.Talk = nil; state == "addressed" {
					want = "-"
				}
			}
			if got := inkOf([]string{threadStyle(th).Render("x")}, "x"); got != want {
				t.Errorf("%s, talk %q: %q, want %q", state, talk, got, want)
			}
		}
	}
}

// The ASCII marks have the colours of what they stand for.
func TestASCIIMarksColours(t *testing.T) {
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	r := readmodel.DashRow{Kind: readmodel.DashTheirs, ChangeID: "chg_x", States: readmodel.ThreadStateCounts{New: 1, Unreplied: 2}}
	wantInks(t, "the row", []string{dashTalk(i18n.Ja, r)}, [2]string{gl().New + "1", "new"}, [2]string{"!2", "turn"})
	m := canvasModel(t, 120, 30)
	wantInks(t, "the tree", []string{m.fileMarks(m.diff.Files[0])}, [2]string{gl().New + "1", "-"}, [2]string{own("◆") + "1", "agent"})
}

// styledLineWith is the first of lines whose text has s.
func styledLineWith(lines []string, s string) string {
	if i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(ansi.Strip(l), s) }); i >= 0 {
		return lines[i]
	}
	return ""
}

func TestGitHubThreadLineColours(t *testing.T) {
	t.Parallel()
	by := func(login, kind string, mine bool) readmodel.Thread {
		th := ghThread("th_x", 3, "直して")
		th.Comments = []readmodel.Comment{ghComment("c1", login, "直して", time.Now(), readmodel.CommentGitHub{AuthorType: kind, Mine: mine})}
		return th
	}
	draft := func(kind string) *readmodel.ReplyDraft {
		return &readmodel.ReplyDraft{ID: "r", Body: "x", AuthorKind: kind, State: "draft"}
	}
	agent := by("octocat", "User", false)
	agent.ReplyDraft, agent.Plan = draft("agent"), &readmodel.Plan{State: "waiting"}
	agent.Comments[0].New = true
	yours := by("you", "User", true)
	yours.ReplyDraft = draft("user")
	needs := by("hubot", "Bot", false)
	needs.State, needs.NeedsAgent = "open", true
	asked := needs
	asked.AskedAt = time.Now()
	for name, tc := range map[string]struct {
		th   readmodel.Thread
		want [][2]string
	}{
		"an agent's draft": {agent, [][2]string{{"○", "other"}, {"octocat", "other"}, {"◆ 返信の下書き", "agent"}, {"◆ 対応案", "agent"}, {"新", "new"}}},
		"one's own":        {yours, [][2]string{{"○", "you"}, {"you", "you"}, {"● あなたの下書き", "you"}}},
		"not answered":     {needs, [][2]string{{"○", "-"}, {"hubot", "-"}, {"未対応", "turn"}}},
		"an agent asked":   {asked, [][2]string{{"未対応", "-"}, {"agent の返事待ち", "-"}}},
	} {
		wantInks(t, name, []string{ghThreadLine(i18n.Ja, tc.th, 140)}, tc.want...)
	}
}

func TestCommentsColours(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-time.Hour)
	th := ghThread("th_people00001", 3, "x")
	th.Comments = []readmodel.Comment{
		ghComment("c1", "you", "小文字に", at, readmodel.CommentGitHub{AuthorType: "User", Mine: true}),
		ghComment("c3", "hubot", "ok", at, readmodel.CommentGitHub{AuthorType: "Bot"}),
		ghComment("c2", "octocat", "直しました", at, readmodel.CommentGitHub{AuthorType: "User"}),
	}
	th.Role, th.Status = "you", []string{"new", "unreplied"}
	m, _, _ := comModel(t, 130, 40, th)
	m.ov.Role = "theirs"
	m.ov.PR = &readmodel.PRState{Number: 42, State: "OPEN", ViewerLogin: "you", Author: &readmodel.PRAuthor{Login: "octocat"}}
	c := &commentsTab{}
	wantInks(t, "the filter", c.filterBar(m, 129), [2]string{"●新しい返事 1", "new"}, [2]string{"!自分の返事待ち 1", "turn"},
		[2]string{"…相手の返事待ち 0", "-"}, [2]string{"✓解決 0", "-"})
	wantInks(t, "the group", c.lines(m, 129, 30)[1:], [2]string{"!自分の返事待ち (1)", "turn"})
	row := c.tallRow(m, th, 90)
	wantInks(t, "the row", row, [2]string{"●", "new"}, [2]string{"!", "turn"}, [2]string{"あなた", "you"}, [2]string{"octocat", "other"}, [2]string{"件", "-"})
	if !strings.Contains(row[1], stDim.Render(" → ")) {
		t.Errorf("what goes with the names is not dim: %q", row[1])
	}
	wantInks(t, "the people", c.sideLines(m, &th, comSide+1), [2]string{"you ", "you"}, [2]string{"octocat", "other"}, [2]string{"hubot", "-"},
		[2]string{"●新しい返事", "new"}, [2]string{"!自分の返事待ち", "turn"})
	th.Status = []string{"resolved"}
	m.ov.Threads = []readmodel.Thread{th}
	wantInks(t, "a count of 0", c.filterBar(m, 129), [2]string{"●新しい返事 0", "-"}, [2]string{"!自分の返事待ち 0", "-"})
}

// A draft's frame and its thread's heading are in its writer's colour; one GitHub no longer
// has is in the warning's.
func TestDraftColours(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 30)
	for name, tc := range map[string]struct {
		r    readmodel.ReplyDraft
		tone lipgloss.Style
		head lipgloss.Style
	}{
		"the user's":  {readmodel.ReplyDraft{State: "draft", AuthorKind: "user"}, toneYou, stYou},
		"the agent's": {readmodel.ReplyDraft{State: "draft", AuthorKind: "agent", Proposal: "waiting"}, toneAgent, stProposal},
		"taken":       {readmodel.ReplyDraft{State: "draft", AuthorKind: "agent", Proposal: "accepted"}, toneAgent, stProposal},
		"gone":        {readmodel.ReplyDraft{State: "posted", AuthorKind: "user", PendingGone: true}, toneWarn, stThread},
	} {
		tc.r.Body, tc.r.WrittenBy = "x", "agent:cli"
		th := readmodel.Thread{ID: "th_d", Origin: "local", State: "open", ReplyDraft: &tc.r}
		bs := m.commentBlocks(th)
		if len(bs) != 1 || bs[0].tone.Render("x") != tc.tone.Render("x") {
			t.Errorf("%s: the frame: %d blocks", name, len(bs))
		}
		if got := threadShape(th).style(); got.Render("x") != tc.head.Render("x") {
			t.Errorf("%s: the heading: %q", name, got.Render("x"))
		}
		if got := threadStyle(th); got.Render("x") != tc.head.Render("x") {
			t.Errorf("%s: the row: %q", name, got.Render("x"))
		}
	}
	other := readmodel.Comment{Author: "github:rev", AuthorKind: "github", GitHub: &readmodel.CommentGitHub{AuthorType: "User"}}
	if got := m.boxTone(other); got.Render("x") != toneOther.Render("x") || inkOf([]string{got.Render("x")}, "x") != "other" {
		t.Errorf("another person's frame: %q", got.Render("x"))
	}
	if got := m.boxTone(readmodel.Comment{Draft: true, AuthorKind: "user"}); got.Render("x") != toneYou.Render("x") {
		t.Errorf("the user's draft comment: %q", got.Render("x"))
	}
}

func TestAgentTabAndTreeColours(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 40)
	open := func(id string, unread int) agentEntry {
		return agentEntry{th: &readmodel.Thread{ID: id, State: "open", Unread: unread, Anchor: &readmodel.Anchor{Path: termsafe.PathText(id + ".go"), Line: 1}}, id: id, stage: stageOpen}
	}
	plan := open("plan", 0)
	plan.stage = stagePlan
	wait := open("wait", 0)
	wait.stage = stageAwaiting
	lines := (&agentTab{}).threadListLines(m, []agentEntry{plan, open("open", 2), wait}, 0, 60, 30)
	wantInks(t, "the list", []string{styledLineWith(lines, "open.go")}, [2]string{"●", "turn"}, [2]string{"未読 2", "new"})
	wantInks(t, "the list", []string{styledLineWith(lines, "plan.go")}, [2]string{"◆", "agent"})
	wantInks(t, "the list", []string{styledLineWith(lines, "wait.go")}, [2]string{"…", "-"})

	th := func(r *readmodel.ReplyDraft, origin string) readmodel.Thread {
		return readmodel.Thread{ID: "th", Origin: origin, State: "open", ReplyDraft: r, Anchor: &readmodel.Anchor{Path: "a.go", Line: 1, StartLine: 1, Side: "RIGHT"}}
	}
	m.ov.Threads = []readmodel.Thread{th(&readmodel.ReplyDraft{State: "draft", AuthorKind: "user"}, "github"),
		th(&readmodel.ReplyDraft{State: "draft", AuthorKind: "agent", Proposal: string(review.ProposalWaiting)}, "github")}
	marks := m.fileMarks(readmodel.DiffFile{Path: "a.go"})
	wantInks(t, "the tree", []string{marks}, [2]string{"✎1", "you"}, [2]string{"●2", "-"}, [2]string{"◆1", "agent"})
}

func TestResponseHeadingColours(t *testing.T) {
	t.Parallel()
	m, _, rv := respPropModel(t, 120, nil, nil, nil)
	wantInks(t, "one's own", []string{rv.title(m)}, [2]string{"octocat", "other"}, [2]string{"未対応", "turn"}, [2]string{"GitHub 1/2", "-"})
	m.findThread(rv.thread).AskedAt = m.opt.Now()
	wantInks(t, "the agent asked", []string{rv.title(m)}, [2]string{"未対応", "-"})
	m.ov.Role = "theirs"
	wantInks(t, "another's", []string{rv.title(m)}, [2]string{"○ octocat", "other"})
}
