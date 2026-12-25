package wire

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// [github] artifacts = false (#387, openspec/changes/archive/2026-12-25-pr-artifacts design.md 2 章) reaches
// every reader of the approvals: the CLI's in and outside the repository, the MCP server's
// of its own repository and of another, and the cross-repository web's.
func TestApprovalReadersWithoutArtifacts(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	// The pull request read once: the screen opens, with the proposal's body.
	lf.f.reviewed(t)
	if _, err := lf.f.openMCP(t).Sync.SyncPR(ctx, mcp, lf.f.change, app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	webKeyReady(t)
	writeMCPConfig(t, `"octo/hello"`)
	db, err := sql.Open("sqlite", "file:"+store.Path(filepath.Join(lf.f.repo.Dir, ".git"))+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO artifact_drafts (change_id, name, body, proposed_by, created_at, updated_at)
  SELECT id, 'report', '# DRAFT-BODY', 'agent:cli', '2026-12-25T01:00:00Z', '2026-12-25T01:00:00Z' FROM changes WHERE state = 'published'`); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		lf.f.opts = []Option{WithArtifacts(on)}
		mcpHome := lf.f.openMCP(t)

		shows := map[string]*app.ApprovalShow{"the MCP server": mcpHome.Approval}
		if shows["the CLI"], err = OpenApproval(ctx, lf.f.repo.Dir, WithEnv(tenv(t)), WithArtifacts(on)); err != nil {
			t.Fatal(err)
		}
		for name, show := range shows {
			a, err := show.Show(ctx, lf.f.change)
			if err != nil {
				t.Fatal(err)
			}
			js, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			if a.Status != readmodel.ApprovalOK || strings.Contains(string(js), "DRAFT-BODY") != on || strings.Contains(string(js), readmodel.ScreenArtifact) != on {
				t.Errorf("%s, artifacts %v: %s", name, on, js)
			}
		}

		lists := map[string]*app.ApprovalList{"the MCP server": mcpHome.ApprovalList}
		if lists["the CLI inside"], err = OpenApprovalList(ctx, lf.f.repo.Dir, WithEnv(tenv(t)), WithArtifacts(on)); err != nil {
			t.Fatal(err)
		}
		if lists["the CLI outside"], err = OpenApprovalList(ctx, lf.outside, WithEnv(tenv(t)), WithArtifacts(on)); err != nil {
			t.Fatal(err)
		}
		m := NewMCPRepos(ctx, nil, WithEnv(tenv(t)), WithArtifacts(on))
		t.Cleanup(m.Close)
		if _, lists["the MCP server of another"], err = m.ReadOnly(ctx, "octo/hello"); err != nil {
			t.Fatal(err)
		}
		for name, list := range lists {
			l, err := list.List(ctx, "")
			if err != nil {
				t.Fatal(err)
			}
			got := false
			for _, it := range l.Approvals {
				got = got || it.Kind == readmodel.ScreenArtifact
			}
			if got != on || len(l.Repos) == 0 {
				t.Errorf("%s, artifacts %v: %+v", name, on, l.Approvals)
			}
		}

		// The dashboard's rows (there is nothing to open them on when they are off).
		cs, err := OpenCross(ctx, lf.outside, WithEnv(tenv(t)), WithArtifacts(on))
		if err != nil {
			t.Fatal(err)
		}
		reg, err := cs.Cross.Registration(ctx)
		if err != nil {
			t.Fatal(err)
		}
		waits, rows := false, 0
		for _, repo := range reg.Repos {
			for _, r := range cs.Cross.Peek(ctx, repo.RepoKey()).Rows {
				rows, waits = rows+1, waits || r.Artifacts.NeedYou()
			}
		}
		if waits != on || rows == 0 {
			t.Errorf("the dashboard, artifacts %v: an artifact waits %v, of %d rows", on, waits, rows)
		}

		// The web's version lists none, and counts it only when they are on.
		cw, err := OpenCrossWeb(ctx, WithEnv(tenv(t)), WithArtifacts(on))
		if err != nil {
			t.Fatal(err)
		}
		web, err := cw.Repos(ctx)
		cw.Close()
		if err != nil || (web.Hidden > 0) != on {
			t.Errorf("the web, artifacts %v: hidden %d, %v", on, web.Hidden, err)
		}
	}
}
