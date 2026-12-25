package mcpserver

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// A change that waits for an artifact only (artifact_pr, #387) does not wait in the
// browser, which approves none: open_in_tui with web does not open its page.
func TestAttackOpenInWebIgnoresArtifactOnly(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	w := &webFix{id: f.start(t), spy: &pageSpy{}, srv: f.srv, now: time.Now()}
	reg := workspace.NewRegistry(xdg.ConfigDir(f.env), env.Get(f.env, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/api", Path: f.repo.Dir}, false); err != nil {
		t.Fatal(err)
	}
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.ApprovalList = s.ApprovalList
	f.srv.OpenPage = w.spy.open
	w.cs = connect(t, f.srv, "claude-code")

	db, err := sql.Open("sqlite", "file:"+store.Path(filepath.Join(f.repo.Dir, ".git"))+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`UPDATE changes SET state = 'published', pr_number = 1, turn = 'agent' WHERE id = '` + w.id + `'`,
		`INSERT INTO artifact_drafts (change_id, name, body, proposed_by, created_at, updated_at) VALUES ('` + w.id +
			`', 'report', '# Report', 'agent:cli', '2026-12-25T01:00:00Z', '2026-12-25T01:00:00Z')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// The list the TUI reads has it: what is refused below is refused for its kind.
	l, err := s.ApprovalList.List(t.Context(), "")
	if err != nil || len(l.Approvals) != 1 || l.Approvals[0].Kind != "artifact_pr" {
		t.Fatalf("the list = %+v, %v", l.Approvals, err)
	}
	res, _ := w.open(t, "acme/api:"+w.id, nil)
	if !res.IsError || !strings.Contains(text(res), "承認を待っていません") {
		t.Errorf("answer: %s", text(res))
	}
	if got := w.spy.got(); len(got) != 0 {
		t.Errorf("asked %q", got)
	}
}
