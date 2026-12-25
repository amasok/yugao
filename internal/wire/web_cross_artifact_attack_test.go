package wire

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// The cross-repository `yugao web` approves no artifact_pr (#387): its sections list none,
// though `approval list` does.
func TestAttackCrossWebListsNoArtifact(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	webKeyReady(t)
	db, err := sql.Open("sqlite", "file:"+store.Path(filepath.Join(lf.f.repo.Dir, ".git"))+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO artifact_drafts (change_id, name, body, proposed_by, created_at, updated_at)
  SELECT id, 'report', '# Report', 'agent:cli', '2026-12-25T01:00:00Z', '2026-12-25T01:00:00Z' FROM changes WHERE state = 'published'`); err != nil {
		t.Fatal(err)
	}
	artifacts := func(l readmodel.ApprovalList) (n int) {
		for _, it := range l.Approvals {
			if it.Kind == readmodel.ScreenArtifact {
				n++
			}
		}
		return n
	}
	all, err := listAt(t, lf.outside, "")
	if err != nil || artifacts(all) != 1 {
		t.Fatalf("approval list = %+v, %v", all.Approvals, err)
	}
	cw := openCrossWeb(t)
	web, err := cw.Repos(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if artifacts(web) != 0 || web.SchemaVersion != readmodel.WebSchemaVersion {
		t.Errorf("the web's list = %+v", web.Approvals)
	}
}
