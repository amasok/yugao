package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// A newer group written past the CHECKs in the user's name is not shown on the screen, and
// does not hide the agent's group behind it (design.md 3 章).
func TestApprovalShowForgedGroup(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	db := f.rawDB(t)
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var head string
	if err := conn.QueryRowContext(ctx, `SELECT head_oid FROM changes WHERE id = ?`, f.change).Scan(&head); err != nil {
		t.Fatal(err)
	}
	const dig = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, q := range []string{
		`INSERT INTO approval_groups (id, created_by, created_at) VALUES
  ('grp_aaaaaaaaaaaaaaaaaaaa', 'agent:cli', '2026-12-19T10:00:00.000000000Z')`,
		`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid) VALUES
  ('grp_aaaaaaaaaaaaaaaaaaaa', 1, '` + f.change + `', 'publish_pr', '` + dig + `', '` + head + `')`,
		`PRAGMA ignore_check_constraints = ON`,
		`INSERT INTO approval_groups (id, reason, created_by, created_at) VALUES
  ('grp_uuuuuuuuuuuuuuuuuuuu', 'approved by you', 'user:tui', '2026-12-20T10:00:00.000000000Z')`,
		`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid) VALUES
  ('grp_uuuuuuuuuuuuuuuuuuuu', 1, '` + f.change + `', 'publish_pr', '` + dig + `', '` + head + `')`,
		`PRAGMA ignore_check_constraints = OFF`,
	} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	g := screenOf(t, showApproval(t, f.repo.Dir, "feat/x"), readmodel.ScreenPublish).ApprovalGroup
	if g == nil || g.ID != "grp_aaaaaaaaaaaaaaaaaaaa" || g.CreatedBy != "agent:cli" {
		t.Errorf("group = %+v", g)
	}
}
