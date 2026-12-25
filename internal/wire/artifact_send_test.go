package wire

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Putting an artifact end to end (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4〜7 章):
// proposed by the agent, approved by the user, with a fake GitHub behind the real client
// and store.

func TestArtifactSentOnce(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	// Another person's of the same name is left alone.
	f.pulls.AddArtifact(1, fakegithub.Artifact{Name: "test report", Body: "theirs", Creator: "rev", CreatorID: 7})
	if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	m := f.openMCP(t)
	if _, err := m.Agent().Review.ProposeArtifact(ctx, mcp, app.ArtifactInput{Change: f.change, Name: "test report", Body: "# ok\n"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.PrepareArtifact(ctx, mcp, f.change, "test report"); !errors.Is(err, actor.ErrUserOnly) {
		t.Fatalf("the agent's prepare: %v", err)
	}
	pv, err := f.s.Publish.PrepareArtifact(ctx, user, f.change, "test report")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(f.pulls.ArtifactPuts()); n != 0 {
		t.Fatalf("%d puts before the approval", n)
	}
	if _, err := f.s.Publish.ApproveArtifact(ctx, mcp, pv); !errors.Is(err, actor.ErrUserOnly) {
		t.Fatalf("the agent's approval: %v", err)
	}
	if _, err := f.s.Publish.ApproveArtifact(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		res, err := f.s.Publish.Send(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if want := 1 - i; len(res.Artifacts) != want {
			t.Fatalf("send %d = %+v", i+1, res)
		}
	}
	puts := f.pulls.ArtifactPuts()
	if len(puts) != 1 || puts[0].Name != "test report" {
		t.Fatalf("puts = %+v", puts)
	}
	all := f.pulls.Artifacts(1)
	if len(all) != 2 || all[0].Body != "theirs" || all[1].Body != "# ok\n" || all[1].CommitOID != f.repo.OID("feat/x") {
		t.Errorf("GitHub has %+v", all)
	}
	list, err := f.s.Query.Artifacts(ctx, user, f.change)
	if err != nil || len(list.Drafts) != 0 || len(list.Left) != 0 {
		t.Errorf("the list after = %+v, %v", list, err)
	}
}

// Turned off after the approval, nothing is sent; the approval is kept, held.
func TestArtifactNotSentWhenTurnedOff(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.ProposeArtifact(ctx, user, app.ArtifactInput{Change: f.change, Name: "notes", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	pv, err := f.s.Publish.PrepareArtifact(ctx, user, f.change, "notes")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.ApproveArtifact(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.s.Publish.WithoutArtifacts()
	if _, err := f.s.Publish.PrepareArtifact(ctx, user, f.change, "notes"); !errors.Is(err, app.ErrArtifactsOff) {
		t.Errorf("prepare: %v", err)
	}
	if _, err := f.s.Publish.Send(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(f.pulls.ArtifactPuts()); n != 0 {
		t.Errorf("%d puts", n)
	}
	var state string
	if err := f.db(t).QueryRow(`SELECT state FROM outbox WHERE kind = 'put_artifact'`).Scan(&state); err != nil || state != "held" {
		t.Errorf("state = %q, %v", state, err)
	}
}
