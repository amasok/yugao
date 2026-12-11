package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The overview's line of the outbox says "Web で承認" for an approval made in the browser,
// and only then; the fingerprint stays.
func TestAttackOverviewMarksTheBrowsersApproval(t *testing.T) {
	t.Parallel()
	fp := "a81f04c3e29b" + strings.Repeat("0", 52)
	for _, byWeb := range []bool{true, false} {
		m := &Model{ov: &readmodel.Overview{Outbox: []readmodel.PublishOp{{Kind: "merge_pr", State: "pending"}},
			OutboxFingerprint: fp, OutboxByWeb: byWeb}}
		s := strings.Join(m.overviewOutbox(200), "\n")
		if got := strings.Contains(s, "Web で承認"); got != byWeb {
			t.Errorf("byWeb=%v: mark=%v:\n%s", byWeb, got, s)
		}
		if !strings.Contains(s, "指紋 a81f04c3e29b") {
			t.Errorf("fingerprint lost:\n%s", s)
		}
	}
	// Without operations nothing is drawn, the mark included.
	m := &Model{ov: &readmodel.Overview{OutboxByWeb: true}}
	if s := strings.Join(m.overviewOutbox(200), "\n"); strings.Contains(s, "Web で承認") {
		t.Errorf("mark without an approval:\n%s", s)
	}
}
