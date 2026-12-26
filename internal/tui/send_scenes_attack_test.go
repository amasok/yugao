package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What changes under the list while it is open (openspec/changes/archive/2026-12-26-send-all design.md 3 章,
// specs/pr-publish: 取り下げの提案がある行は初めは外す).

// suggestOnA is the agent suggesting to withdraw the line comment on th_a.
func suggestOnA(f *fakeSend) {
	f.edit(func(l *readmodel.SendList) {
		s := &readmodel.WithdrawSuggestion{ID: "rep_a", ThreadID: "th_a", Version: 1, Reason: "もう直っています",
			SuggestedBy: termsafe.TextOf(string(agent)), Request: "req_1"}
		pv := *l.Review
		pv.Lines = slices.Clone(pv.Lines)
		pv.Lines[0].Suggested = s
		l.Review = &pv
		l.Rows = slices.Clone(l.Rows)
		l.Rows[1].Suggested = s
	})
}

// A line comment the user had put in (by +, or by space) before the agent suggested
// withdrawing it: the choice was made on contents without the suggestion, so the row is out
// again once the list is read, as a new thread on a title puts that row out.
func TestToSendSuggestionPutsOutAPickMadeBefore(t *testing.T) {
	t.Parallel()
	for name, keys := range map[string][]string{"all in": {"+"}, "out and in": {"space", "space"}} {
		m, f, clock := sceneOpened(t, 120, 34, i18n.Ja, theirsScene, seenAll)
		v := sendTop(t, m)
		onSendRow(t, m, "thread:th_a")
		typ(m, keys...)
		if !rowOn(v, "thread:th_a").Picked {
			t.Fatalf("%s: not in before the suggestion: %v", name, pickedKeys(v))
		}
		suggestOnA(f)
		typ(m, "ctrl+r")
		clock.add(2 * time.Second)
		if rowOn(v, "thread:th_a").Picked {
			t.Errorf("%s: the suggested row is still in: %v", name, pickedKeys(v))
		}
		typ(m, "y")
		if got := f.called("approve"); len(got) != 1 || strings.Contains(got[0], "line:th_a") {
			t.Errorf("%s: approved %q", name, got)
		}
	}
}
