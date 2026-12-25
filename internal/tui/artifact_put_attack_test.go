package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// An artifact's contents on a narrow terminal, and the artifacts of a closed change (#387,
// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4・7 章).

// On a narrow terminal no line of the contents, able to go or not, is wider than it, and a
// long body is not put in before its end was on show.
func TestArtifactAttackNarrow(t *testing.T) {
	t.Parallel()
	for _, w := range []int{24, 40} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			for _, blocked := range []bool{false, true} {
				m, c, p := putFixture(t, w, 16, l)
				settleWrite(m, c, func(c *fakeChange) {
					c.arts.Drafts[0].Body = termsafe.TextOf(strings.Repeat("長い一行", 200) + "\n" + strings.Repeat("x\n", 40) + "THE END\n")
				})
				p.earlier = []termsafe.Text{termsafe.TextOf("earlier " + strings.Repeat("理由", 60))}
				if blocked {
					p.blocked = []string{strings.Repeat("unbroken", 30), strings.Repeat("わけ", 60)}
				}
				artKeys(m, "a", "enter", "enter")
				ended := false
				for range 80 {
					s := screenOf(m)
					for _, line := range strings.Split(s, "\n") {
						if cellWidth(line) > w {
							t.Fatalf("%d cells (%s, blocked %v): a line of %d: %q", w, l, blocked, cellWidth(line), line)
						}
					}
					ended = ended || strings.Contains(s, "THE END")
					if len(p.called("mark")) > 0 && !ended {
						t.Fatalf("%d (%s): put in before the end was on show", w, l)
					}
					pastSecond(m)
					artKeys(m, "space")
				}
				if want := !blocked; (len(p.called("mark")) == 1) != want {
					t.Errorf("%d (%s, blocked %v): %q", w, l, blocked, p.calls)
				}
			}
		}
	}
}

// A closed change still lists what was left of its artifacts, x throws it away, and the
// overview's r sends nothing.
func TestArtifactAttackClosedChange(t *testing.T) {
	t.Parallel()
	m, c, p := opFixture(t, "failed", "404")
	artKeys(m, "r")
	if slices.ContainsFunc(p.hand.calls, func(s string) bool { return strings.HasPrefix(s, "retry") }) {
		t.Errorf("the overview's r: %q", p.hand.calls)
	}
	p.hand.calls = nil
	settleWrite(m, c, func(c *fakeChange) { c.ov.State, c.arts.CanPropose = "closed", false })
	if m.artifactsDue() {
		t.Error("a closed change's artifacts wait to be sent")
	}
	artKeys(m, "a")
	wantOnScreen(t, screenOf(m), "test-report", "gone")
	artKeys(m, "c")
	if m.input != nil {
		t.Error("a proposal is written on a closed change")
	}
	artKeys(m, "x", "y")
	if want := []string{"discard user:tui test-report m1"}; !slices.Equal(p.hand.calls, want) {
		t.Errorf("x: calls %q, status %q", p.hand.calls, m.status)
	}
}
