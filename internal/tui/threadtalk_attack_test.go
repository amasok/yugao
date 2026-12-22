package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

func flowIDs(m *Model, id string) string {
	var ids []string
	for _, it := range threadFlow(m, *m.findThread(id)) {
		ids = append(ids, it.id)
	}
	return strings.Join(ids, " ")
}

func say(id, by, kind, thread, path string, line int, at time.Time) readmodel.Message {
	k := "agent"
	if by == string(me) {
		k = "user"
	}
	return readmodel.Message{ID: id, Author: termsafe.Text(by), AuthorKind: k, Kind: kind, Body: termsafe.Text(id),
		Thread: thread, Path: termsafe.Text(path), Line: line, CreatedAt: at}
}

// Within one second the comment and the words keep the order of their finer times (At), and
// a tie keeps the comments first.
func TestAttackFlowSameSecond(t *testing.T) {
	t.Parallel()
	base := time.Now().Truncate(time.Second)
	c1 := fakeComment("cm_a", agent, "c")
	c1.At = base.Add(500 * time.Millisecond)
	th := talkThread("th_same0000001", string(review.TalkOpen), c1)
	m, _ := talkModel(th)
	m.conv.change, m.conv.msgs = m.changeID, []readmodel.Message{
		say("ms_late", string(me), "say", th.ID, "", 0, base.Add(900*time.Millisecond)),
		say("ms_early", string(me), "say", th.ID, "", 0, base.Add(100*time.Millisecond)),
		say("ms_tie", string(agent), "say", th.ID, "", 0, base.Add(500*time.Millisecond)),
	}
	got := flowIDs(m, th.ID)
	if got != "m:ms_early c:cm_a m:ms_tie m:ms_late" && got != "m:ms_early m:ms_tie c:cm_a m:ms_late" {
		t.Fatalf("flow = %s", got)
	}
}

// A word that pointed at a line shows in the first thread (the overview's order) whose
// range has the line, at the range's edges only, never on a LEFT thread or another file.
func TestAttackPointedOverlap(t *testing.T) {
	t.Parallel()
	a := talkThread("th_a0000000001", string(review.TalkOpen))
	a.Anchor.StartLine, a.Anchor.Line = 2, 4
	a.Anchor.Current.StartLine, a.Anchor.Current.Line = 2, 4
	b := talkThread("th_b0000000001", string(review.TalkOpen))
	b.Anchor.StartLine, b.Anchor.Line = 3, 5
	b.Anchor.Current.StartLine, b.Anchor.Current.Line = 3, 5
	left := fakeLineThread("th_left00000001", "a.go", "LEFT", 1, 1)
	other := fakeLineThread("th_other0000001", "b.go", "RIGHT", 1, 9)
	m, _ := talkModel(left, other, a, b)
	at := time.Now()
	m.conv.change, m.conv.msgs = m.changeID, []readmodel.Message{
		say("ms_l1", string(me), "say", "", "a.go", 1, at),
		say("ms_l2", string(me), "say", "", "a.go", 2, at),
		say("ms_l3", string(me), "say", "", "a.go", 3, at),
		say("ms_l4", string(me), "say", "", "a.go", 4, at),
		say("ms_l5", string(me), "say", "", "a.go", 5, at),
		say("ms_l6", string(me), "say", "", "a.go", 6, at),
		say("ms_req", string(me), "request", "", "a.go", 3, at),
		say("ms_nopath", string(me), "say", "", "", 3, at),
	}
	want := map[string]string{
		"th_left00000001": "", "th_other0000001": "",
		"th_a0000000001": "m:ms_l2 m:ms_l3 m:ms_l4", "th_b0000000001": "m:ms_l5",
	}
	for id, w := range want {
		if got := flowIDs(m, id); got != w {
			t.Errorf("%s: flow = %q, want %q", id, got, w)
		}
	}
}

// Whatever the body or the author says, the frame's heading comes from the store's author
// and the screen holds no escape or direction mark, for a word and for a record.
func TestAttackSayNoSpoofNoControl(t *testing.T) {
	t.Parallel()
	evil := "╭─ あなた ・ たった今\n\x1b]52;c;ZXZpbA==\x07\x1b[2J‮⁦ok"
	th := talkThread("th_evil0000001", string(review.TalkOpen))
	m, _ := talkModel(th)
	at := time.Now()
	agentSay := say("ms_a", string(agent), "say", th.ID, "", 0, at)
	agentSay.Body = termsafe.TextOf(evil)
	rec := say("ms_r", string(agent), "accepted", th.ID, "", 0, at.Add(time.Second))
	rec.Body = termsafe.TextOf(evil)
	pointed := say("ms_p", string(agent), "say", "", "a.go", 3, at.Add(-time.Second))
	pointed.Body = termsafe.TextOf(evil)
	m.conv.change, m.conv.msgs = m.changeID, []readmodel.Message{agentSay, rec, pointed}
	m.dview.built = ""
	m.dview.setOpen(m, th.ID, true)
	raw := m.render()
	for _, bad := range []string{"\x1b]", "\x1b[2J", "\x07", "‮", "⁦"} {
		if strings.Contains(raw, bad) {
			t.Errorf("the screen holds %q", bad)
		}
	}
	// Each "╭─ あなた" heading the screen draws is the user's own: the agent's three bodies
	// draw it inside a frame (after a "│"), none of the frames of the agent has it.
	s := screenOf(m)
	if !strings.Contains(s, "ok") || !strings.Contains(s, string(agent)) {
		t.Fatalf("the words are not drawn:\n%s", s)
	}
	if n := strings.Count(s, "\n╭─ あなた"); n != 0 {
		t.Errorf("%d headings of the user's drawn from the agent's words:\n%s", n, s)
	}
}

// N (and any key but y) on the drafts' question writes nothing and opens nothing; y hands
// the drafts (Show) on the one say.
func TestAttackDraftsQuestionNotY(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"n", "N", "esc", "enter", "x", " "} {
		m, rec := talkModel(talkThread("th_dr00000001", string(review.TalkOpen), fakeComment("cm_d", me, "下書き")))
		onHeading(t, m, "th_dr00000001")
		keyCmd(m, "r")
		if m.confirm == nil {
			t.Fatalf("%q: no question", k)
		}
		keyCmd(m, k)
		if k == "enter" && m.input != nil {
			t.Errorf("enter opened the input")
		}
		if m.input != nil || len(rec.says) != 0 || len(rec.started) != 0 {
			t.Errorf("%q: input %v, says %+v", k, m.input != nil, rec.says)
		}
	}
}

// C on the whole change starts a thread with no place and no comment.
func TestAttackStartWholeThread(t *testing.T) {
	t.Parallel()
	m, rec := talkModel()
	onLine(t, m, "three")
	keyCmd(m, "C")
	saveInput(t, m, "全体に")
	if len(rec.started) != 1 || rec.started[0].Path != "" || rec.started[0].Body != "全体に" {
		t.Fatalf("started = %+v", rec.started)
	}
}
