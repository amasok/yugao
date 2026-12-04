package github

import (
	"context"
	"testing"
)

// After the repository is renamed GitHub answers with its new name: the pull request made
// is still read, and a look says the repository's node id, which tells it is the same one.
func TestRenamedRepository(t *testing.T) {
	ctx := context.Background()
	f, _, c := fakePulls(t)
	f.Answer("CreatePullRequest", `{"createPullRequest":{"pullRequest":{"id":"PR_1","number":1,"url":"https://github.com/octo/renamed/pull/1"}}}`)
	got, err := c.CreatePullRequest(ctx, newPR())
	if err != nil || got.URL != "https://github.com/octo/renamed/pull/1" {
		t.Fatalf("create = %+v, %v", got, err)
	}
	f.Clear("CreatePullRequest")
	found, err := c.FindPullRequests(ctx, "octo", "hello", "feat/x", "main")
	if err != nil || found.RepositoryID != "R_1" {
		t.Fatalf("find = %+v, %v", found, err)
	}
}
