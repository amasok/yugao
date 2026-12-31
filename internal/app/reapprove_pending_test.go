package app

import "testing"

// A merge that failed leaves the deletion of GitHub's branch pending behind it. Approving
// again takes the place of both: nothing of the approval before is left unfinished, and one
// merge and one deletion are sent.
func TestMergeApprovedAgainDropsTheWaitingDeletion(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	f.approveClean(t)
	f.hub.edit(1, func(p *hubPR) { p.mergeRefusal = "no" })
	f.send(t)
	if got := f.opStates(t); got != "merge_pr:failed delete_branch:pending" {
		t.Fatalf("after the refusal: %s", got)
	}
	f.hub.edit(1, func(p *hubPR) { p.mergeRefusal = "" })
	f.approveClean(t)
	if got := f.opStates(t); got != "merge_pr:discarded delete_branch:discarded merge_pr:pending delete_branch:pending" {
		t.Errorf("approved again: %s", got)
	}
	f.send(t)
	if got := f.opStates(t); got != "merge_pr:discarded delete_branch:discarded merge_pr:done delete_branch:done" {
		t.Errorf("sent: %s", got)
	}
	if n := f.hub.wrote("DeleteBranch"); n != 1 {
		t.Errorf("the branch deleted %d times", n)
	}
}
