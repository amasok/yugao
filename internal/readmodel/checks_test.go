package readmodel

import (
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// checks.failing lists the checks that failed, not those still running (#37: GitHub's
// merge state is UNSTABLE while a check not required runs).
func TestChecksFailingLeavesRunningOut(t *testing.T) {
	s := review.PRSnapshot{Checks: review.Checks{State: "PENDING", Items: []review.CheckItem{
		{Name: "lint", State: "FAILURE"}, {Name: "e2e", State: "IN_PROGRESS"}, {Name: "ci/status", State: "PENDING"},
		{Name: "old", State: "ERROR"}}}}
	got := FromSnapshot(s, "", 0).Checks.Failing
	if !slices.Equal(got, []termsafe.Text{"lint", "old"}) {
		t.Fatalf("failing = %v", got)
	}
	s.Checks.Items = []review.CheckItem{{Name: "e2e", State: "QUEUED"}}
	if got := FromSnapshot(s, "", 0).Checks.Failing; got == nil || len(got) != 0 {
		t.Fatalf("failing = %#v", got)
	}
}
