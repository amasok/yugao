package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The overview's line of the latest approval shows the first 12 digits of its fingerprint,
// the one approval show prints (openspec/changes/archive/2026-12-07-approval-show design-output.md 3 章).
func TestOutboxShowsTheFingerprint(t *testing.T) {
	t.Parallel()
	fp := "a81f04c3e29b" + strings.Repeat("0", 52)
	m := &Model{ov: &readmodel.Overview{Outbox: []readmodel.PublishOp{{Kind: "reply_thread", State: "held"}},
		OutboxFingerprint: fp}}
	s := strings.Join(m.overviewOutbox(200), "\n")
	if !strings.Contains(s, "指紋 a81f04c3e29b") || strings.Contains(s, fp[:13]) {
		t.Errorf("outbox:\n%s", s)
	}
	m.ov.OutboxFingerprint = ""
	if s := strings.Join(m.overviewOutbox(200), "\n"); strings.Contains(s, "指紋") {
		t.Errorf("no fingerprint, yet:\n%s", s)
	}
}
