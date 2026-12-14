package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A review request GitHub dropped (#40) is a failed operation: the overview shows the
// failure and the reason, never the done mark on it, and the keys to try again.
func TestAttackDroppedRequestShowsFailureNotCheck(t *testing.T) {
	t.Parallel()
	msg := "@bob は協力者でないため、GitHub が依頼を受け付けませんでした (@alice には頼みました)"
	for _, approval := range []string{"publish_pr", "respond_pr"} {
		m := &Model{ov: &readmodel.Overview{Outbox: []readmodel.PublishOp{
			{Approval: approval, Kind: "create_pr", State: "done", PRNumber: 1, PRURL: "https://github.com/o/r/pull/1"},
			{Approval: approval, Kind: "request_reviews", State: "failed", Message: termsafe.Text(msg)},
		}}}
		lines := m.overviewOutbox(300)
		s := strings.Join(lines, "\n")
		if !strings.Contains(s, "協力者でないため、GitHub が依頼を受け付けませんでした") || !strings.Contains(s, "✗ 失敗") {
			t.Errorf("%s: failure or reason missing:\n%s", approval, s)
		}
		// The progress line: the request's part has no check.
		progress := lines[1]
		i := strings.Index(progress, "✗ 失敗")
		if i < 0 || strings.Contains(progress[i:], "✓") {
			t.Errorf("%s: progress line = %q", approval, progress)
		}
		if !m.stuck() || !m.failed() {
			t.Errorf("%s: not stuck", approval)
		}
	}
}
