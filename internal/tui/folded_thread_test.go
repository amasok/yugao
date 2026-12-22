package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// a, e and x on the heading of a folded thread only open it: a proposal whose text is not
// shown is never acted on. Pressed again, they act.
func TestFoldedThreadOpensFirst(t *testing.T) {
	t.Parallel()
	const id = "th_plan0000001"
	for _, k := range []string{"a", "e", "x"} {
		m, w := planModel(t, planThread(id, planOf("waiting", 2, "直します")))
		m.dview.setOpen(m, id, false)
		m.dview.build(m)
		onHeading(t, m, id)
		runCmd(m, keyCmd(m, k))
		if got := w.got(); got != "" || m.input != nil || m.confirm != nil {
			t.Fatalf("%s on a folded thread: wrote %q, input %v, confirm %v", k, got, m.input != nil, m.confirm != nil)
		}
		if !m.dview.threadOpen(m, *m.findThread(id)) || m.status != tThreadUnfolded.In(m.lang) || !strings.Contains(screenOf(m), "直します") {
			t.Fatalf("%s did not open it (%q):\n%s", k, m.status, screenOf(m))
		}
		runCmd(m, keyCmd(m, k))
		if w.got() == "" && m.input == nil {
			t.Errorf("%s again did nothing (%q)", k, m.status)
		}
	}
}

// The same from the conversation's pane, whose keys act on a thread the cursor is not on.
func TestPaneOpensFoldedThreadFirst(t *testing.T) {
	t.Parallel()
	const id = "th_plan0000001"
	th := planThread(id, planOf("waiting", 2, "直します"))
	th.Stage = "plan_waiting"
	m, w := planModel(t, th)
	m.convPane = true
	m.conv = convState{key: "k", change: m.changeID, drafts: []readmodel.DraftItem{{Thread: id, Kind: "plan", Path: "a.go", Line: 3,
		Body: "直します", AuthorKind: "agent", Proposal: "waiting", Version: 2}}}
	m.dview.setOpen(m, id, false)
	m.dview.build(m)
	onLine(t, m, "three")
	if _, ok := m.paneProposal(); !ok {
		t.Fatal("the pane lists no proposal")
	}
	runCmd(m, keyCmd(m, "x"))
	if got := w.got(); got != "" || !m.dview.threadOpen(m, *m.findThread(id)) {
		t.Fatalf("x wrote %q (%q)", got, m.status)
	}
	if r := m.dview.rows[m.dview.cursor]; r.kind != rowThread || r.thread != id {
		t.Errorf("cursor on %+v", r)
	}
	runCmd(m, keyCmd(m, "x"))
	if got := w.got(); got != "discard-plan user:tui "+id+" v2" {
		t.Errorf("x again wrote %q (%q)", got, m.status)
	}
}
