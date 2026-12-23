package tui

import (
	"context"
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
