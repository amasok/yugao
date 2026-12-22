package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// An English mark too long for its line is folded between its words, never inside one.
func TestReviewOpFoldsBetweenWords(t *testing.T) {
	t.Parallel()
	for w := 40; w <= 200; w++ {
		m := theirsModel(w, 40, "")
		m.lang = i18n.En
		m.ov.Outbox = []readmodel.PublishOp{{Kind: "submit_review", State: "pending", Verify: true,
			Approval: "review_pr", Event: "REQUEST_CHANGES", HasBody: true, Lines: 50}}
		m.ov.OutboxFingerprint = strings.Repeat("3f9a", 16)
		out := ansi.Strip(strings.Join(m.overviewLines(m.oview, w), "\n"))
		for _, word := range strings.Fields(tOutboxVerifyM.In(i18n.En)) {
			if !strings.Contains(out, word) {
				t.Fatalf("%d columns: %q is cut:\n%s", w, word, out)
			}
		}
	}
}

// The review's operation with the replies and the resolve after it (openspec/changes/archive/
// 2026-12-23-review-parity design.md 3.4), in every state and at every width: the counts are not
// broken inside, the mark stays with them, and no line is wider than the screen.
func TestReviewOpWithFollowers(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		marks := map[string]string{"done": " ✓", "pending": " …", "verify": tOutboxVerifyM.In(lang),
			"sending": tOutboxSending.In(lang), "held": tOutboxHeld.In(lang), "failed": tOutboxFailed.In(lang),
			"discarded": tOutboxDropped.In(lang)}
		for name, mark := range marks {
			state, verify := name, false
			if name == "verify" {
				state, verify = "pending", true
			}
			for w := 40; w <= 200; w++ {
				m := theirsModel(w, 40, "")
				m.lang = lang
				op := func(kind string) readmodel.PublishOp {
					return readmodel.PublishOp{Kind: kind, State: state, Verify: verify, Approval: "review_pr"}
				}
				sub := op("submit_review")
				sub.Event, sub.HasBody, sub.Lines = "REQUEST_CHANGES", true, 50
				m.ov.Outbox = []readmodel.PublishOp{sub, op("reply_thread"), op("reply_thread"), op("resolve_thread")}
				m.ov.OutboxFingerprint = strings.Repeat("3f9a", 16)
				lines := m.overviewLines(m.oview, w)
				out := ansi.Strip(strings.Join(lines, "\n"))
				if strings.Contains(out, nbsp) {
					t.Fatalf("%s %s %d: nbsp left:\n%s", lang, name, w, out)
				}
				// The long mark of a send being checked need not fit a line with its count
				// (TestReviewOpFoldsBetweenWords is about it).
				last := tSentLines.N(lang, 50, 50) + ")" + strings.TrimRight(mark, " ")
				if verify {
					last = tSentLines.N(lang, 50, 50) + ")"
				}
				for _, s := range []string{"(" + tSentRequest.In(lang), tSentBodyN.F(lang, 1), last} {
					if !strings.Contains(out, s) {
						t.Fatalf("%s %s %d: %q is broken:\n%s", lang, name, w, s, out)
					}
				}
				for _, l := range lines {
					// (Only the operations' lines: other parts of the overview are not looked at.)
					if (strings.Contains(l, "→") || strings.Contains(l, "("+tSentRequest.In(lang))) &&
						cellWidth(strings.TrimRight(ansi.Strip(l), " ")) > w {
						t.Fatalf("%s %s %d: wider than the screen: %q", lang, name, w, ansi.Strip(l))
					}
				}
			}
		}
	}
}
