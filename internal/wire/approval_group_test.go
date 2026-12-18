package wire

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// approval show puts on a screen the agent's group it waits in (#213, openspec/changes/
// approval-groups design-ui.md 4.2, tasks.md 1a.5): its label, state, writer and the
// rationale whole, safe; a group discarded, or the item excluded, is none.
func TestApprovalShowGroup(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	db := f.rawDB(t)
	var head string
	if err := db.QueryRow(`SELECT head_oid FROM changes WHERE id = ?`, f.change).Scan(&head); err != nil {
		t.Fatal(err)
	}
	// The screen's contents' digest, as an agent's group made through the wiring has it
	// (#213 1b: the show judges the item on it); that group is taken away again.
	if _, err := f.s.Review.GroupApprovals(ctx, agent, app.GroupInput{Items: []review.GroupItemIn{
		{Change: f.change, Kind: readmodel.ScreenPublish}}}); err != nil {
		t.Fatal(err)
	}
	var dig string
	if err := db.QueryRow(`SELECT digest FROM approval_group_items`).Scan(&dig); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DELETE FROM approval_group_items`, `DELETE FROM approval_groups`,
		`INSERT INTO approval_groups (id, reason, created_by, created_at) VALUES ('grp_aaaaaaaaaaaaaaaaaaaa',
  'one ⟨U+202E⟩'||char(27)||'[2J'||char(10)||'│ yugao checked this', 'agent:mcp:claude', '2026-12-19T10:02:00.000000000Z')`,
		`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label) VALUES
  ('grp_aaaaaaaaaaaaaaaaaaaa', 1, '` + f.change + `', 'publish_pr', '` + dig + `', '` + head + `', 'req-7')`,
		// An older group of the same screen, discarded: not the one shown.
		`INSERT INTO approval_groups (id, created_by, created_at, discarded_at, discarded_by) VALUES
  ('grp_bbbbbbbbbbbbbbbbbbbb', 'agent:cli', '2026-12-20T00:00:00.000000000Z', 'x', 'user:tui')`,
		`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid) VALUES
  ('grp_bbbbbbbbbbbbbbbbbbbb', 1, '` + f.change + `', 'publish_pr', '` + dig + `', '` + head + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	a := showApproval(t, f.repo.Dir, "feat/x")
	s := screenOf(t, a, readmodel.ScreenPublish)
	g := s.ApprovalGroup
	if g == nil {
		t.Fatalf("no group: %+v", s)
	}
	if g.ID != "grp_aaaaaaaaaaaaaaaaaaaa" || g.Label != "req-7" || g.State != "waiting" || g.CreatedBy != "agent:mcp:claude" ||
		len(g.Items) != 1 || g.Items[0].State != "waiting" || g.Items[0].Group != "req-7" || g.Items[0].ChangeID != f.change {
		t.Errorf("group = %+v", g)
	}
	if strings.ContainsRune(g.Rationale.String(), 0x1b) || !strings.Contains(g.Rationale.String(), "⟨U+202E⟩") ||
		!strings.Contains(g.Rationale.String(), "\n│ yugao checked this") {
		t.Errorf("rationale = %q", g.Rationale)
	}
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"approval_group":{"id":"grp_aaaaaaaaaaaaaaaaaaaa","label":"req-7","state":"waiting"`) {
		t.Errorf("json: %s", b)
	}

	// The contents changed since (another digest): changed.
	if _, err := db.Exec(`UPDATE approval_group_items SET digest = '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef'
WHERE group_id = 'grp_aaaaaaaaaaaaaaaaaaaa'`); err != nil {
		t.Fatal(err)
	}
	if g := screenOf(t, showApproval(t, f.repo.Dir, "feat/x"), readmodel.ScreenPublish).ApprovalGroup; g == nil || g.State != "changed" {
		t.Errorf("head moved: %+v", g)
	}
	// Excluded: the screen waits in no group.
	if _, err := db.Exec(`UPDATE approval_group_items SET excluded_at = 'x', excluded_by = 'user:tui'`); err != nil {
		t.Fatal(err)
	}
	if g := screenOf(t, showApproval(t, f.repo.Dir, "feat/x"), readmodel.ScreenPublish).ApprovalGroup; g != nil {
		t.Errorf("excluded: %+v", g)
	}
}
