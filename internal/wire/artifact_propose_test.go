package wire

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The proposals of artifacts end to end (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md
// 3 章, tasks.md 3.6): put by the agent through the MCP server's services and by the user,
// with a fake GitHub that is never asked nor written.

func TestProposeArtifactWritesNothingToGitHub(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.pulls.AddArtifact(1, fakegithub.Artifact{Name: "test-report", Body: "# old\n", CommitOID: f.repo.OID("feat/x")})
	if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	asked, written := len(f.fake.Requests()), len(f.pulls.Writes())

	m := f.openMCP(t)
	got, err := m.Agent().Review.ProposeArtifact(ctx, mcp, app.ArtifactInput{Change: f.change, Name: "test-report", Body: "# new\n"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Draft == nil || got.Draft.Replaces != 1 || got.Draft.ProposedBy != string(mcp) {
		t.Fatalf("proposed = %+v", got.Draft)
	}
	// The user sees it, and that one may be written here; so does the agent.
	list, err := f.s.Query.Artifacts(ctx, user, f.change)
	if err != nil || len(list.Drafts) != 1 || list.Drafts[0].Name != "test-report" || !list.CanPropose || len(list.Items) != 1 {
		t.Fatalf("the user's list = %+v, %v", list, err)
	}
	one, err := m.Agent().Query.ArtifactDraft(ctx, mcp, f.change, "test-report")
	if err != nil || one.Body != "# new\n" {
		t.Fatalf("the agent's reading = %+v, %v", one, err)
	}
	// The user edits it: it is the agent's no more, to replace or to withdraw.
	if _, err := f.s.Review.ProposeArtifact(ctx, user, app.ArtifactInput{Change: f.change, Name: "test-report", Body: "# the user's\n"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Agent().Review.ProposeArtifact(ctx, mcp, app.ArtifactInput{Change: f.change, Name: "test-report", Body: "# again\n"}); !errors.Is(err, review.ErrArtifactDraftByUser) {
		t.Errorf("the agent over the user's: %v", err)
	}
	if _, err := m.Agent().Review.WithdrawArtifact(ctx, mcp, f.change, "test-report"); !errors.Is(err, review.ErrArtifactDraftByUser) {
		t.Errorf("the agent withdrawing the user's: %v", err)
	}
	// The user's own artifact written again starts from its copy.
	if name, body, err := f.s.Query.ArtifactRedraft(ctx, user, f.change, 1); err != nil || name != "test-report" || body != "# old\n" {
		t.Errorf("redraft = %q %q %v", name, body, err)
	}
	if _, err := f.s.Review.WithdrawArtifact(ctx, user, f.change, "test-report"); err != nil {
		t.Fatal(err)
	}
	// Nothing of this reached GitHub: no request, no write; and nothing waits to be sent.
	if n := len(f.fake.Requests()) - asked; n != 0 {
		t.Errorf("GitHub was asked %d times: %v", n, f.fake.Requests()[asked:])
	}
	if n := len(f.pulls.Writes()) - written; n != 0 {
		t.Errorf("GitHub was written %d times", n)
	}
	var queued int
	if err := f.db(t).QueryRow(`SELECT count(*) FROM outbox WHERE state NOT IN ('done', 'sent')`).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 0 {
		t.Errorf("%d operations wait in the outbox", queued)
	}
}

// [github] artifacts = false: no proposal is put or read.
func TestProposeArtifactOff(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.opts = append(f.opts, WithArtifacts(false))
	m := f.openMCP(t)
	if _, err := m.Agent().Review.ProposeArtifact(ctx, mcp, app.ArtifactInput{Change: f.change, Name: "notes", Body: "b"}); !errors.Is(err, app.ErrArtifactsOff) {
		t.Errorf("propose: %v", err)
	}
	if _, err := m.Agent().Query.ArtifactDraft(ctx, mcp, f.change, "notes"); !errors.Is(err, app.ErrArtifactsOff) {
		t.Errorf("read: %v", err)
	}
}
