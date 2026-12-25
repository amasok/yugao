package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// Attacks on following GitHub with no one asked (#419): what is open when it would start,
// and a result that comes late.

// The list of keys and N's choice hold it back too.
func TestAttackFollowWaitsUnderOverlays(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ on, off func(m *Model) }{
		"the keys":    {func(m *Model) { m.help = true }, func(m *Model) { m.help = false }},
		"N's choice":  {func(m *Model) { m.gh.pick = &pickState{} }, func(m *Model) { m.gh.pick = nil }},
		"a reading":   {func(m *Model) { m.peeking = true }, func(m *Model) { m.peeking = false }},
		"two screens": {func(m *Model) { m.pushView(&mergeView{pv: mergePreview("chg_1")}); m.input = &inputState{} }, func(m *Model) { m.input = nil; m.pop() }},
	} {
		t.Run(name, func(t *testing.T) {
			m, h := followModel(t)
			tc.on(m)
			m.followDueFor("chg_1", toMain, true)
			if got := asks(m, h); got != nil {
				t.Fatalf("started: %v", got)
			}
			tc.off(m)
			if got := asks(m, h); !slices.Equal(got, []string{"chg_1"}) {
				t.Errorf("after it: %v", got)
			}
		})
	}
}

// A result that comes once another change is open and a screen is up names its pull
// request, and closes nothing.
func TestAttackFollowResultLate(t *testing.T) {
	t.Parallel()
	m, _ := followModel(t)
	m.changeID = "chg_other"
	ms := &mergeView{pv: mergePreview("chg_other")}
	m.pushView(ms)
	m.gh.follow.busy = true
	m.gotFollowed(followedMsg{got: []app.AutoFollowed{{ChangeID: "chg_1", Number: 41, From: "feat/a", To: "main", Aligned: true}}})
	if m.top() != view(ms) || m.changeID != "chg_other" || m.gh.follow.busy {
		t.Errorf("top %T, change %s, busy %v", m.top(), m.changeID, m.gh.follow.busy)
	}
	if !strings.Contains(m.status, "PR #41") || strings.Contains(m.status, "\n") {
		t.Errorf("status = %q", m.status)
	}
}
