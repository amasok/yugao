package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A local thread of one's own change shows its state of four (openspec/changes/archive/2026-12-22-review-layout
// design-local.md 6.1) and never the user's turn (!), whatever its status says; a thread made
// by a say takes its head, writer, time and count from the say (6.1 の 見出しと畳んだ行).
func TestTalkMarksAndHead(t *testing.T) {
	t.Parallel()
	l := i18n.Ja
	at := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	say := &readmodel.Message{ID: "msg_1", Author: termsafe.TextOf("user:tui"), AuthorKind: "user", Kind: "say",
		Body: termsafe.TextOf("ここは nil で良い?\n二行目"), CreatedAt: at}
	th := readmodel.Thread{ID: "th_01J0000000000000000000000A", State: "open", Comments: []readmodel.Comment{},
		Status: []string{"unreplied"}, Talk: &readmodel.ThreadTalk{State: "awaiting_agent", First: say, Says: 3}}
	for state, want := range map[string][2]string{
		"resolved":       {"✓", tStateResolved.In(l)},
		"awaiting_agent": {gl().Waiting, tTalkAwaiting.In(l)},
		"plan_waiting":   {gl().Agent, tTalkPlan.In(l)},
		"open":           {gl().New, tTalkOpen.In(l)},
	} {
		x := th
		x.Talk = &readmodel.ThreadTalk{State: state, First: say, Says: 3}
		if got := statusMarks(x); got != want[0] {
			t.Errorf("%s: marks %q, want %q", state, got, want[0])
		}
		if got := stateWord(l, x); got != want[1] {
			t.Errorf("%s: word %q, want %q", state, got, want[1])
		}
	}
	if got := firstLine(th); got != "ここは nil で良い?" {
		t.Errorf("first line = %q", got)
	}
	if got := firstTime(th); !got.Equal(at) {
		t.Errorf("first time = %v", got)
	}
	if got := wordCount(th); got != 3 {
		t.Errorf("count = %d", got)
	}
	folded := cardFolded(l, th, 120)
	for _, want := range []string{tRoleYou.In(l), "ここは nil で良い?", tCardCount.N(l, 3, 3), tTalkAwaiting.In(l)} {
		if !strings.Contains(folded, want) {
			t.Errorf("folded %q lacks %q", folded, want)
		}
	}
	if strings.Contains(folded, "!") {
		t.Errorf("folded shows the user's turn: %q", folded)
	}
	if got := threadHead(l, th, 120); !strings.Contains(got, tCardCount.N(l, 3, 3)) || strings.Contains(got, "!") {
		t.Errorf("head = %q", got)
	}
}
