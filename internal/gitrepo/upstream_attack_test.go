package gitrepo

import (
	"context"
	"strings"
	"testing"
)

// SetUpstream on a commit the repository does not have fails and leaves no half of its
// settings behind.
func TestAttackSetUpstreamBadOIDLeavesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	if err := SetUpstream(ctx, osEnv, work, "origin", "feat/x", strings.Repeat("a", 40)); err == nil {
		t.Fatal("no error for a missing commit")
	}
	if out, _, err := netGit(ctx, osEnv, work, "config", "--get", "branch.feat/x.remote"); err == nil {
		t.Errorf("branch.feat/x.remote left behind: %q", out)
	}
}
