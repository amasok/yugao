package cli

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// A question only thread waiting for the agent says both in its line: how to answer it (no
// draft) and that it waits. Another thread says nothing of a question.
func TestAttackQuestionThreadLine(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, question := range []bool{true, false} {
			var b strings.Builder
			writeThread(&b, l, readmodel.Thread{ID: "th_1", State: "open", Question: question, NeedsAgent: true})
			first, _, _ := strings.Cut(b.String(), "\n")
			if got := strings.Contains(first, "agent say --thread"); got != question {
				t.Errorf("%s question %v: %q", l, question, first)
			}
			if !strings.Contains(first, tNeedsAgentMark.In(l)) {
				t.Errorf("%s question %v: %q", l, question, first)
			}
		}
	}
}
