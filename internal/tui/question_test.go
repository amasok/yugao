package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The question only threads (openspec/changes/chrome-ask design.md 3.5): said in the headings,
// answered in the talk, with who asked in Chrome told.

// questionThread is one asked in Chrome on a.go:3.
func questionThread(id, state string) readmodel.Thread {
	th := talkThread(id, state)
	th.Question = true
	th.Talk.Says = 1
	th.Talk.First = &readmodel.Message{ID: "msg_q", Author: "user:chrome", AuthorKind: "user", Kind: "say", Body: "ここは nil で良い?", Thread: id}
	return th
}

func TestQuestionHeadings(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, state := range []review.TalkState{review.TalkAwaitingAgent, review.TalkOpen, review.TalkResolved} {
			th := questionThread("th_q", string(state))
			whole := threadHead(l, th, 1000)
			wantOrder(t, whole, short(th.ID), cardWhere(l, th), threadState(l, th), tQuestionOnly.In(l), tCardCount.N(l, 1, 1))
			// The mark stays, in short at last, whatever the room.
			least := short(th.ID) + tSep.In(l) + headStateShort(l, th) + tSep.In(l) + tQuestionOnlyShort.In(l)
			for w := cellWidth(least); w <= cellWidth(whole); w++ {
				if s := threadHead(l, th, w); cellWidth(s) > w || !strings.Contains(s, tQuestionOnlyShort.In(l)) {
					t.Fatalf("%d cells: %q", w, s)
				}
			}
			folded := cardFolded(l, th, 120)
			wantOrder(t, folded, tQuestionOnly.In(l), tRoleYouChrome.In(l), "ここは nil で良い?", threadState(l, th))
			if s := cardFolded(l, th, 76); !strings.Contains(s, tQuestionOnlyShort.In(l)) || !strings.Contains(s, threadState(l, th)) {
				t.Errorf("folded in 76: %q", s)
			}
			// Without the mark on a local thread of one's own change.
			th.Question = false
			for _, s := range []string{threadHead(l, th, 1000), cardFolded(l, th, 120), threadHeadShort(l, th)} {
				if strings.Contains(s, tQuestionOnlyShort.In(l)) {
					t.Errorf("not a question: %q", s)
				}
			}
		}
	}
}

// On the thread's screen its mark and its state are both on the line, whatever the width, and
// folded in the diff its state is not cut away.
func TestQuestionHeadingsFit(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, state := range []review.TalkState{review.TalkAwaitingAgent, review.TalkOpen, review.TalkResolved} {
			th := questionThread("th_q0000000001", string(state))
			th.Talk.First.Body = "ここは nil で良い? もし nil なら呼ぶ側で落ちるのでは"
			m, _ := talkModel(th)
			m.lang = l
			for _, w := range []int{60, 80, 100, 150} {
				m.width = w
				s := ansi.Strip(m.threadHeader(th))
				if cellWidth(s) >= w || !strings.Contains(s, tQuestionOnlyShort.In(l)) || !strings.HasSuffix(strings.TrimRight(s, " "), threadState(l, th)) {
					t.Errorf("the thread's screen in %d: %q", w, s)
				}
			}
			for w := 70; w <= 120; w++ {
				if s := cardFolded(l, th, w); cellWidth(s) > w || !strings.HasSuffix(s, threadState(l, th)) || !strings.Contains(s, tQuestionOnlyShort.In(l)) {
					t.Fatalf("folded in %d: %d cells %q", w, cellWidth(s), s)
				}
			}
		}
	}
}

func TestQuestionKeysTalk(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"r", "i"} {
		m, rec := talkModel(questionThread("th_q0000000001", string(review.TalkOpen)))
		m.ov.Role = "theirs"
		onHeading(t, m, "th_q0000000001")
		keyCmd(m, k)
		if m.confirm != nil || m.input == nil || m.input.kind != inSay {
			t.Fatalf("%s: confirm %v, input %+v", k, m.confirm, m.input)
		}
		saveInput(t, m, "もう 1 つ")
		if len(rec.says) != 1 || rec.says[0].Thread != "th_q0000000001" || rec.says[0].Show {
			t.Fatalf("%s: says = %+v", k, rec.says)
		}
	}
}

func TestChromeWriterAndLeftLine(t *testing.T) {
	t.Parallel()
	m, _ := talkModel()
	msg := readmodel.Message{Author: "user:chrome", AuthorKind: "user", Kind: "say", Body: "x", Path: "a.go", Line: 3, Side: "LEFT"}
	if a, b := msgWriter(i18n.Ja, msg), sayWriter(i18n.Ja, msg); a != "あなた (Chrome)" || b != a {
		t.Errorf("writers = %q %q", a, b)
	}
	if s := strings.Join(m.messageLines(msg, 80), "\n"); !strings.Contains(s, "あなた (Chrome)") || !strings.Contains(s, "a.go:3 (LEFT) を指す") {
		t.Errorf("message = %q", s)
	}
	msg.Side, msg.Author = "", "user:tui"
	if s := strings.Join(m.messageLines(msg, 80), "\n"); strings.Contains(s, "Chrome") || !strings.Contains(s, "a.go:3 を指す") {
		t.Errorf("message = %q", s)
	}
	// An agent's answer about a line deleted does not mark the head's line of that number.
	msg.Author, msg.AuthorKind = "agent:mcp:claude", "agent"
	for side, want := range map[string]bool{"LEFT": false, "": true} {
		msg.Side = side
		m.conv = convState{key: "k", change: m.changeID, msgs: []readmodel.Message{msg}}
		if got := m.agentPointed("a.go")[3]; got != want {
			t.Errorf("side %q pointed = %v", side, got)
		}
	}
}

// Asked in Chrome, on the real store: the diff, the thread's screen and the agent tab show it,
// and r there says on it with no draft made.
func TestQuestionOnScreens(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFixture(t)
	id := theirsEmpty(t, f)
	th, _, err := f.tui.Review.StartThread(ctx, actor.UserChrome, app.CommentInput{Change: id, Path: "a.go", Line: 3, Body: "ここは nil で良い?"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.tui.Review.Say(ctx, agent, app.SayInput{Thread: string(th.ID), Body: "呼ぶ側が見ています"}); err != nil {
		t.Fatal(err)
	}
	r := start(t, f.syncOptions())
	r.waitFor("Fix parser")
	r.key("j")
	r.key("enter")
	r.waitFor("PR #2  作った人 octocat")
	r.key("d")
	r.waitFor("質問だけ (送りません)")
	r.waitFor("あなた (Chrome)")
	r.waitFor("呼ぶ側が見ています")
	r.key("1")
	r.waitFor("t コメント")
	r.key("5") // the agent tab
	r.waitFor("質問だけ (送りません)")
	r.waitFor("ここは nil で良い?")
	r.key("1")
	r.waitFor("t コメント")
	r.key("t")
	r.waitFor("あなた (Chrome) ・ 質問だけ")
	r.waitFor("r 書く")
	r.key("enter")
	r.waitFor("質問だけ (送りません)")
	r.key("r")
	r.waitFor("agent と話す")
	r.typeText("わかった")
	r.key("ctrl+s")
	r.waitUntil("the word said", 10*time.Second, func(string) bool {
		ms, err := f.tui.Query.Messages(ctx, actor.UserTUI, id, "")
		return err == nil && len(ms.Messages) == 3 && ms.Messages[2].Thread == string(th.ID)
	})
	if ds, err := f.tui.Query.Drafts(ctx, actor.UserTUI, id); err != nil || len(ds.Drafts) != 0 {
		t.Errorf("drafts = %+v, %v", ds, err)
	}
}

// i on a line of another person's pull request makes a question only thread
// (openspec/changes/archive/2026-12-25-tui-ask-thread design.md 2・3 章).

// askRec records the writes of the diff of another person's pull request.
type askRec struct {
	talkRec
	drafted []app.DraftAtInput
}

func (r *askRec) DraftReplyAt(_ context.Context, _ actor.Actor, in app.DraftAtInput) (review.Thread, review.GHReply, error) {
	r.drafted = append(r.drafted, in)
	return review.Thread{}, review.GHReply{}, nil
}

// theirsDiff is the diff of another person's open pull request (mine: one's own change), in l
// at width w.
func theirsDiff(l i18n.Lang, w int, mine bool, threads ...readmodel.Thread) (*Model, *askRec) {
	m := diffModel([]readmodel.DiffFile{sampleFile()}, threads...)
	rec := &askRec{}
	m.opt.Review = rec
	m.lang, m.width = l, w
	m.ov.ReviewedOID = fakeHeadOID
	m.ov.HeadOID, m.diff.HeadOID = fakeHeadOID, fakeHeadOID
	if !mine {
		m.ov.Role = "theirs"
	}
	m.dview.built = ""
	return m, rec
}

// lineQuestion is a question only thread on lines start..line of a.go's side, first said at.
func lineQuestion(id, side string, start, line int, state review.TalkState, at time.Time) readmodel.Thread {
	th := fakeLineThread(id, "a.go", side, start, line)
	th.Question = true
	th.Talk = &readmodel.ThreadTalk{State: string(state), Says: 1,
		First: &readmodel.Message{ID: "msg_" + id, Author: "user:tui", AuthorKind: "user", Kind: "say", Body: "なぜ?", Thread: id, CreatedAt: at}}
	return th
}

func TestAskOnLineMakesQuestionThread(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		on          string // the line's text
		more        []string
		pane        bool
		side        string
		start, line int
		place       string
	}{
		{"an added line", "three", nil, false, "RIGHT", 3, 3, "a.go:3"},
		{"a removed line", "3", nil, false, "LEFT", 3, 3, "a.go:3"},
		{"a range", "three", []string{"V", "j"}, false, "RIGHT", 3, 4, "a.go:3-4"},
		{"with the pane", "three", nil, true, "RIGHT", 3, 3, "a.go:3"},
		{"a removed line, with the pane", "4", nil, true, "LEFT", 4, 4, "a.go:4"},
	} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			for _, w := range []int{80, 120} {
				m, rec := theirsDiff(l, w, false)
				m.convPane = tc.pane
				onLine(t, m, tc.on)
				for _, k := range tc.more {
					keyCmd(m, k)
				}
				keyCmd(m, "i")
				if m.input == nil || m.input.kind != inQuestion {
					t.Fatalf("%s: input %+v, status %q", tc.name, m.input, m.status)
				}
				lines := strings.Split(screenOf(m), "\n")
				head := tQuestionOnly.In(l) + tSep.In(l) + tc.place + tSep.In(l)
				if !strings.Contains(lines[0], tConvSayHead.In(l)) || !strings.Contains(strings.Join(lines, "\n"), "╭─ "+head) {
					t.Errorf("%s %v %d: the input's headings:\n%s", tc.name, l, w, strings.Join(lines, "\n"))
				}
				if s := strings.Join(lines, "\n"); strings.Contains(s, "✎") || strings.Contains(s, tInputDraftHead.In(l)) {
					t.Errorf("%s: it looks like a draft to send:\n%s", tc.name, s)
				}
				if last := lines[len(lines)-1]; !strings.Contains(last, tInputKeySay.F(l, "ctrl+s")) {
					t.Errorf("%s: keys %q", tc.name, last)
				}
				for i, s := range lines {
					if cellWidth(s) > w {
						t.Errorf("%s %v %d: line %d is %d cells: %q", tc.name, l, w, i, cellWidth(s), s)
					}
				}
				saveInput(t, m, "呼ぶ側はどう扱いますか")
				want := app.CommentInput{Change: "chg_x", Path: "a.go", Side: tc.side, StartLine: tc.start, Line: tc.line,
					HeadOID: fakeHeadOID, Body: "呼ぶ側はどう扱いますか"}
				if len(rec.started) != 1 || rec.started[0] != want {
					t.Fatalf("%s: started %+v, want %+v", tc.name, rec.started, want)
				}
				if len(rec.says) != 0 || len(rec.drafted) != 0 {
					t.Errorf("%s: says %+v, drafted %+v", tc.name, rec.says, rec.drafted)
				}
				if m.input != nil || m.status != tConvSaid.In(l) {
					t.Errorf("%s: input %v, status %q", tc.name, m.input, m.status)
				}
				// Read again, the cursor is on the heading of the thread made.
				ov := *m.ov
				ov.Threads = []readmodel.Thread{lineQuestion("th_new", tc.side, tc.start, tc.line, review.TalkAwaitingAgent, time.Time{})}
				m.ov = &ov
				m.ovGen++
				m.dview.placeMade(m)
				if r := m.dview.rows[m.dview.cursor]; r.kind != rowThread || r.thread != "th_new" || m.dview.made != "" {
					t.Errorf("%s: the cursor on %+v, made %q", tc.name, r, m.dview.made)
				}
			}
		}
	}
}

// A reading begun before the thread was made keeps it waited for.
func TestAskMadeWaitsForItsThread(t *testing.T) {
	t.Parallel()
	m, _ := theirsDiff(i18n.Ja, 100, false)
	onLine(t, m, "three")
	keyCmd(m, "i")
	saveInput(t, m, "なぜ?")
	at := m.dview.cursor
	m.dview.placeMade(m)
	if m.dview.made != "th_new" || m.dview.cursor != at {
		t.Fatalf("made %q, cursor %d (was %d)", m.dview.made, m.dview.cursor, at)
	}
}

// With a question only thread not resolved on the same lines, i goes on with the newest of
// them; a resolved one, a thread of drafts and another range's start a new one.
func TestAskOnLineGoesOnWithItsQuestion(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	draft := hintGHThread("th_gh", true, false)
	local := fakeLineThread("th_draft", "a.go", "RIGHT", 3, 3, fakeComment("cm_d", me, "下書き"))
	for _, tc := range []struct {
		name    string
		threads []readmodel.Thread
		more    []string
		fold    string
		on      string // the thread gone on with ("": a new one)
	}{
		{"one open", []readmodel.Thread{lineQuestion("th_a", "RIGHT", 3, 3, review.TalkOpen, t0)}, nil, "", "th_a"},
		{"awaiting the agent", []readmodel.Thread{lineQuestion("th_a", "RIGHT", 3, 3, review.TalkAwaitingAgent, t0)}, nil, "", "th_a"},
		{"folded", []readmodel.Thread{lineQuestion("th_a", "RIGHT", 3, 3, review.TalkOpen, t0)}, nil, "th_a", "th_a"},
		{"the newest of two", []readmodel.Thread{lineQuestion("th_new2", "RIGHT", 3, 3, review.TalkOpen, t0.Add(time.Hour)),
			lineQuestion("th_old", "RIGHT", 3, 3, review.TalkOpen, t0)}, nil, "", "th_new2"},
		{"the newest of two, the other way", []readmodel.Thread{lineQuestion("th_old", "RIGHT", 3, 3, review.TalkOpen, t0),
			lineQuestion("th_new2", "RIGHT", 3, 3, review.TalkOpen, t0.Add(time.Hour))}, nil, "", "th_new2"},
		{"resolved only", []readmodel.Thread{lineQuestion("th_a", "RIGHT", 3, 3, review.TalkResolved, t0)}, nil, "", ""},
		{"resolved and open", []readmodel.Thread{lineQuestion("th_r", "RIGHT", 3, 3, review.TalkResolved, t0.Add(time.Hour)),
			lineQuestion("th_a", "RIGHT", 3, 3, review.TalkOpen, t0)}, nil, "", "th_a"},
		{"a draft to send and a GitHub thread only", []readmodel.Thread{draft, local}, nil, "", ""},
		{"the other side", []readmodel.Thread{lineQuestion("th_a", "LEFT", 3, 3, review.TalkOpen, t0)}, nil, "", ""},
		{"another line", []readmodel.Thread{lineQuestion("th_a", "RIGHT", 4, 4, review.TalkOpen, t0)}, nil, "", ""},
		{"a range's from its last line", []readmodel.Thread{lineQuestion("th_a", "RIGHT", 3, 4, review.TalkOpen, t0)}, []string{"j"}, "", ""},
		{"a line's from a range", []readmodel.Thread{lineQuestion("th_a", "RIGHT", 4, 4, review.TalkOpen, t0)}, []string{"V", "j"}, "", ""},
		{"the same range", []readmodel.Thread{lineQuestion("th_a", "RIGHT", 3, 4, review.TalkOpen, t0)}, []string{"V", "j"}, "", "th_a"},
	} {
		m, rec := theirsDiff(i18n.Ja, 100, false, tc.threads...)
		if tc.fold != "" {
			m.dview.setOpen(m, tc.fold, false)
		}
		onLine(t, m, "three")
		for _, k := range tc.more {
			keyCmd(m, k)
		}
		keyCmd(m, "i")
		if m.input == nil || m.confirm != nil {
			t.Fatalf("%s: input %v, confirm %v, status %q", tc.name, m.input, m.confirm, m.status)
		}
		if tc.on == "" {
			if m.input.kind != inQuestion {
				t.Errorf("%s: input kind %v", tc.name, m.input.kind)
			}
			saveInput(t, m, "もう 1 つ")
			if len(rec.started) != 1 || len(rec.says) != 0 {
				t.Errorf("%s: started %+v, says %+v", tc.name, rec.started, rec.says)
			}
			continue
		}
		if th := m.findThread(tc.on); m.input.kind != inSay || m.input.thread != tc.on || !m.dview.threadOpen(m, *th) {
			t.Fatalf("%s: input %+v", tc.name, m.input)
		}
		// Under its frames, whose heading says it is a question only.
		s := screenOf(m)
		wantOrder(t, s, short(tc.on), tQuestionOnly.In(i18n.Ja), tConvTalkTitle.F(i18n.Ja, short(tc.on)))
		saveInput(t, m, "もう 1 つ")
		if len(rec.started) != 0 || len(rec.says) != 1 || rec.says[0].Thread != tc.on || rec.says[0].Show {
			t.Errorf("%s: started %+v, says %+v", tc.name, rec.started, rec.says)
		}
	}
}

// Where i asks nothing: no input opens and the line says why.
func TestAskOnLineRefused(t *testing.T) {
	t.Parallel()
	hunk := func(r row) bool { return r.kind == rowHunk }
	line := func(r row) bool { return r.kind == rowLine && r.line.Text.String() == "three" }
	for _, tc := range []struct {
		name string
		on   func(r row) bool
		mod  func(m *Model)
		want i18n.Text
	}{
		{"a hunk's heading", hunk, nil, tDiffIOnLine},
		{"closed", line, func(m *Model) { m.ov.State = "closed" }, tInputNotOpen},
		{"closed, a hunk's heading", hunk, func(m *Model) { m.ov.State = "closed" }, tInputNotOpen},
		{"closed, with the pane", line, func(m *Model) { m.ov.State, m.convPane = "closed", true }, tInputNotOpen},
		{"the diff of another head", line, func(m *Model) { m.diff.HeadOID = fakeBaseOID }, tPrevWait},
		{"another head, with the pane", line, func(m *Model) { m.diff.HeadOID, m.convPane = fakeBaseOID, true }, tPrevWait},
		{"a name not shown as it is", line, func(m *Model) { m.diff.Files[0].PathAltered = true }, tDiffNoCommentName},
		{"the fix commits' diff", line, func(m *Model) { m.dview.rng.mode, m.dview.rng.diff = app.RangeThread, m.diff }, tDiffNoCommentFix},
		{"a range ended off the lines", line, func(m *Model) {
			m.dview.anchor = m.dview.cursor
			onRow(t, m, hunk)
		}, tDiffIOnLine},
	} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, rec := theirsDiff(l, 100, false)
			onRow(t, m, tc.on)
			if tc.mod != nil {
				tc.mod(m)
			}
			keyCmd(m, "i")
			if m.input != nil || m.status != tc.want.In(l) {
				t.Errorf("%s %v: input %v, status %q, want %q", tc.name, l, m.input, m.status, tc.want.In(l))
			}
			if len(rec.started)+len(rec.says) != 0 {
				t.Errorf("%s: wrote %+v %+v", tc.name, rec.started, rec.says)
			}
		}
	}
}

// Since the last review a question goes on a line the whole diff has too, where the draft
// to send is refused.
func TestAskOnLineInNarrowedRange(t *testing.T) {
	t.Parallel()
	m, rec := theirsDiff(i18n.Ja, 100, false)
	since := *m.diff
	since.BaseOID = fakeHeadOID // (the head last reviewed)
	m.ov.BaseOID = fakeBaseOID
	m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, &since
	m.dview.built = ""
	onLine(t, m, "three")
	keyCmd(m, "c")
	if m.input != nil || m.status != tInputDraftWhole.In(m.lang) {
		t.Fatalf("c: input %v, status %q", m.input, m.status)
	}
	keyCmd(m, "i")
	if m.input == nil || m.input.kind != inQuestion {
		t.Fatalf("i: input %v, status %q", m.input, m.status)
	}
	saveInput(t, m, "なぜ?")
	if len(rec.started) != 1 || rec.started[0].Line != 3 || rec.started[0].Side != "RIGHT" {
		t.Errorf("started %+v", rec.started)
	}
	// A removed line there is of the head last reviewed, not of the pull request's diff.
	onLine(t, m, "3")
	keyCmd(m, "i")
	if m.input != nil || m.status != tDiffNoCommentRemoved.In(m.lang) {
		t.Errorf("a removed line: input %v, status %q", m.input, m.status)
	}
}

// With the pane, a row that is no line keeps the change's whole talk.
func TestAskOffLinesWithPane(t *testing.T) {
	t.Parallel()
	m, rec := theirsDiff(i18n.Ja, 100, false)
	m.convPane = true
	onRow(t, m, func(r row) bool { return r.kind == rowHunk })
	keyCmd(m, "i")
	if m.input == nil || m.input.kind != inSay {
		t.Fatalf("input %+v, status %q", m.input, m.status)
	}
	saveInput(t, m, "全体について")
	if len(rec.started) != 0 || len(rec.says) != 1 || rec.says[0].Thread != "" || rec.says[0].Path != "" {
		t.Errorf("started %+v, says %+v", rec.started, rec.says)
	}
}

// One's own change keeps its keys: i off the threads is refused (with the pane, said on the
// line), and c is what it was on both.
func TestAskLeavesOwnChangeAndC(t *testing.T) {
	t.Parallel()
	m, rec := theirsDiff(i18n.Ja, 100, true)
	onLine(t, m, "three")
	keyCmd(m, "i")
	if m.input != nil || m.status != tThreadKeysOn.In(m.lang) {
		t.Errorf("i on one's own: input %v, status %q", m.input, m.status)
	}
	m.convPane = true
	keyCmd(m, "i")
	if m.input == nil || m.input.kind != inSay {
		t.Fatalf("i with the pane: input %+v", m.input)
	}
	saveInput(t, m, "ここ")
	if len(rec.started) != 0 || len(rec.says) != 1 || rec.says[0].Path != "a.go" || rec.says[0].Line != 3 || rec.says[0].Thread != "" {
		t.Errorf("started %+v, says %+v", rec.started, rec.says)
	}
	if s := strings.Join(m.paneLines(100, 10), "\n"); !strings.Contains(s, tConvPaneKeys.In(m.lang)) {
		t.Errorf("the pane's heading: %q", s)
	}
	m.convPane = false
	keyCmd(m, "c")
	if m.input == nil || m.input.kind != inLine {
		t.Fatalf("c on one's own: input %+v", m.input)
	}
	saveInput(t, m, "見て")
	if len(rec.started) != 1 || len(rec.drafted) != 0 {
		t.Errorf("c on one's own: started %+v, drafted %+v", rec.started, rec.drafted)
	}

	// Another person's: c is the draft to send, as before.
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		m, rec = theirsDiff(l, 100, false)
		onLine(t, m, "three")
		keyCmd(m, "c")
		if m.input == nil || m.input.kind != inLineDraft {
			t.Fatalf("c on another's: input %+v", m.input)
		}
		s := screenOf(m)
		if !strings.Contains(s, tInputDraftHead.In(l)) || !strings.Contains(s, tInputDraft.F(l, tKindLine.In(l), "a.go:3")) ||
			!strings.Contains(s, tInputKeySave.F(l, "ctrl+s")) || strings.Contains(s, tQuestionOnlyShort.In(l)) {
			t.Errorf("c on another's:\n%s", s)
		}
		saveInput(t, m, "直してください")
		if len(rec.drafted) != 1 || len(rec.started) != 0 || m.status != tLineDraftSave.In(l) {
			t.Errorf("c on another's: drafted %+v, started %+v, status %q", rec.drafted, rec.started, m.status)
		}
		m.convPane = true
		if s := strings.Join(m.paneLines(100, 10), "\n"); !strings.Contains(s, tConvPaneKeysAsk.In(l)) || strings.Contains(s, tConvPaneKeys.In(l)) {
			t.Errorf("the pane's heading: %q", s)
		}
	}
}

// hintCasesAsk are the keys' lines of the diff of another person's pull request
// (openspec/changes/archive/2026-12-25-tui-ask-thread design.md 2.1).
func hintCasesAsk() []hintCase {
	sample := []readmodel.DiffFile{sampleFile()}
	theirs := func(mods ...func(m *Model)) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, sample, func(m *Model) {
				m.ov.Role = "theirs"
				for _, mod := range mods {
					mod(m)
				}
			})
			onLine(t, m, "three")
			return m
		}
	}
	since := func(m *Model) { m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, m.diff }
	pane := func(drafts ...readmodel.DraftItem) func(m *Model) {
		return func(m *Model) {
			m.convPane = true
			m.conv = convState{key: "k", change: m.changeID, drafts: drafts}
		}
	}
	selecting := func(mods ...func(m *Model)) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := theirs(mods...)(t, l, w, h)
			m.dview.anchor = m.dview.cursor
			return m
		}
	}
	waiting := readmodel.DraftItem{Thread: "th_w", Kind: "line", Path: "a.go", Line: 3, Body: "案", AuthorKind: "agent", Proposal: "waiting"}
	closed := func(m *Model) { m.ov.State = "closed" }
	md := readmodel.DiffFile{Path: "docs/a.md", Status: "modified", Hunks: sampleFile().Hunks}
	both := []i18n.Text{tKeyDraftToSend, tKeyAskOnly}
	return []hintCase{
		{"theirs, line", theirs(), []string{"c", "i", "V", "}/{", "R", "?"}, append([]i18n.Text{tKeySince}, both...)},
		{"theirs, line, no last review", theirs(func(m *Model) { m.ov.ReviewedOID = "" }), []string{"c", "i", "V", "}/{", "n/N", "?"}, both},
		{"theirs, line, since the last review", theirs(since), []string{"i", "V", "}/{", "n/N", "R", "?"}, []i18n.Text{tKeyAskOnly, tKeyWholeRange}},
		{"theirs, Markdown, no last review", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, []readmodel.DiffFile{md}, func(m *Model) { m.ov.Role, m.ov.ReviewedOID = "theirs", "" })
			onLine(t, m, "three")
			return m
		}, []string{"c", "i", "V", "}/{", "p", "?"}, both},
		{"theirs, pane, none", theirs(pane()), []string{"i", "c", "V", "}/{", "n/N", "?"}, both},
		{"theirs, pane, a proposal waiting", theirs(pane(waiting)), []string{"i", "a", "e", "x", "c", "?"}, both},
		{"theirs, pane, since the last review", theirs(pane(), since), []string{"i", "V", "}/{", "n/N", "?"}, []i18n.Text{tKeyAskOnly}},
		{"theirs, range", selecting(), []string{"j/k", "c", "i", "esc", "?"}, both},
		{"theirs, range, since the last review", selecting(since), []string{"j/k", "i", "esc", "?"}, []i18n.Text{tKeyAskOnly}},
		{"theirs, closed", theirs(closed), []string{"}/{", "n/N", "R", "?"}, nil},
		{"theirs, closed, range", selecting(closed), []string{"j/k", "esc", "?"}, nil},
		{"theirs, closed, pane", theirs(closed, pane()), []string{"}/{", "n/N", "?"}, nil},
		{"theirs, hunk's heading", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := theirs()(t, l, w, h)
			onRow(t, m, func(r row) bool { return r.kind == rowHunk })
			return m
		}, []string{"}/{", "n/N", "R", "?"}, nil},
	}
}

// The lines of another person's pull request say which of c and i goes to GitHub, and one's
// own change's say neither word.
func TestAskHintWords(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		m, _ := theirsDiff(l, 80, false)
		onLine(t, m, "three")
		want := hintJoin(l, tKeyDraftToSend, tKeyAskOnly, tKeyRange, tKeyThreads, tKeySince)
		if got := m.top().keys(m); got != want {
			t.Errorf("%v: keys %q, want %q", l, got, want)
		}
		m, _ = theirsDiff(l, 80, true)
		onLine(t, m, "three")
		if got := m.top().keys(m); strings.Contains(got, tKeyDraftToSend.In(l)) || strings.Contains(got, tKeyAskOnly.In(l)) || !strings.Contains(got, tKeyComment.In(l)) {
			t.Errorf("%v: one's own keys %q", l, got)
		}
		help := strings.Join(m.dview.help(m), "\n")
		for _, s := range map[i18n.Lang][]string{
			i18n.Ja: {"c コメント (ほかの人の PR では GitHub に送る行の下書き)", "i ほかの人の PR の行で: 質問だけ (GitHub に送らない) のスレッドを作って agent に聞く",
				"i 自分の変更で: 会話の欄 A を出しているときに、今の行について書く"},
			i18n.En: {"c comment (another's PR: line draft to send to GitHub)", "i on a line of another's PR: ask the agent in a question only thread (never sent)",
				"i on your own change: write on this line (pane A shown)"},
		}[l] {
			if !strings.Contains(help, s) {
				t.Errorf("%v: the key list has no %q", l, s)
			}
		}
	}
}

// From i to the agent's reading, on the real store: the thread is a question only, no
// draft is made of it, and GitHub got nothing.
func TestAskOnLineThroughStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFixture(t)
	id := theirsEmpty(t, f)
	r := start(t, f.syncOptions())
	r.waitFor("Fix parser")
	r.key("j")
	r.key("enter")
	r.waitFor("PR #2  作った人 octocat")
	r.key("d")
	r.waitFor("three")
	r.key("/")
	r.typeText("three")
	r.key("enter")
	r.waitFor("i 質問だけ")
	r.key("esc")
	r.waitFor("c 送る下書き")
	r.key("i")
	r.waitFor("質問だけ (送りません) ・ a.go:3 ・ あなた")
	r.waitFor("ctrl+s 会話に置く (すぐ見えます)")
	r.typeText("why")
	r.key("ctrl+s")
	r.waitFor("会話に置きました")
	// The cursor is on the heading of the thread made: its keys are the thread's.
	r.waitFor("r 書く")
	// (the pull request's own GitHub thread is the other one)
	questions := func() []readmodel.Thread {
		ths, err := f.tui.Query.Threads(ctx, actor.UserTUI, id, app.ThreadFilter{State: "all"})
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(ths, func(th readmodel.Thread) bool { return !th.Question })
	}
	ths := questions()
	if len(ths) != 1 || ths[0].Origin != "local" || ths[0].Anchor == nil || ths[0].Anchor.Line != 3 || ths[0].Anchor.Side != "RIGHT" {
		t.Fatalf("threads = %+v", ths)
	}
	th := ths[0]
	ms, err := f.tui.Query.Messages(ctx, agent, id, "")
	if err != nil || len(ms.Messages) != 1 || ms.Messages[0].Thread != th.ID || ms.Messages[0].Body != "why" || ms.Messages[0].Author != "user:tui" {
		t.Fatalf("the agent reads %+v, %v", ms, err)
	}
	if ds, err := f.tui.Query.Drafts(ctx, actor.UserTUI, id); err != nil || len(ds.Drafts) != 0 {
		t.Errorf("drafts = %+v, %v", ds, err)
	}
	// i on the same line goes on with it.
	r.key("k")
	r.key("i")
	r.waitFor("agent と話す")
	r.typeText("more")
	r.key("ctrl+s")
	r.waitUntil("the second word", 10*time.Second, func(string) bool {
		ms, err := f.tui.Query.Messages(ctx, actor.UserTUI, id, "")
		return err == nil && len(ms.Messages) == 2 && ms.Messages[1].Thread == th.ID
	})
	if ths := questions(); len(ths) != 1 {
		t.Errorf("threads = %+v", ths)
	}
	if w := f.pulls.Writes(); len(w) != 0 {
		t.Errorf("GitHub got %+v", w)
	}
}
