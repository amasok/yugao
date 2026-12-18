package wire

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// approval show with groups written by hand, in forms the CHECKs refuse (the store
// rewritten): nothing breaks, nothing of a form not an agent's group is shown, and no
// escape reaches the output (#213, 1a.5).
func TestAttackApprovalShowRewrittenGroups(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	db := f.rawDB(t)
	var head string
	if err := db.QueryRow(`SELECT head_oid FROM changes WHERE id = ?`, f.change).Scan(&head); err != nil {
		t.Fatal(err)
	}
	const dig = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	exec := func(q string) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`PRAGMA ignore_check_constraints = ON`)
	item := func(g, kind string, n int, label string) string {
		return `INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label) VALUES
  ('` + g + `', ` + strconv.Itoa(n) + `, '` + f.change + `', '` + kind + `', '` + dig + `', '` + head + `', ` + label + `)`
	}
	// The newest group is a user's: not an agent's, so it is not shown, and the screen is in none.
	exec(`INSERT INTO approval_groups (id, reason, created_by, created_at) VALUES
  ('grp_cccccccccccccccccccc', 'from a user', 'user:tui', '2026-12-30T00:00:00.000000000Z')`)
	exec(item("grp_cccccccccccccccccccc", "publish_pr", 1, "NULL"))
	exec(`PRAGMA ignore_check_constraints = OFF`)
	if g := screenOf(t, showApproval(t, f.repo.Dir, "feat/x"), readmodel.ScreenPublish).ApprovalGroup; g != nil && g.CreatedBy.String() != "" &&
		strings.HasPrefix(g.CreatedBy.String(), "user:") {
		t.Errorf("a group written by a user is shown as one: %+v", g)
	}

	// An agent's group beneath it, its reason carrying escapes and a long run of lines.
	exec(`INSERT INTO approval_groups (id, reason, created_by, created_at) VALUES
  ('grp_aaaaaaaaaaaaaaaaaaaa', 'x'||char(27)||'[2J'||char(13)||'y'||char(10)||replace(hex(zeroblob(2000)), '0', 'あ'),
   'agent:mcp:claude', '2026-12-19T10:00:00.000000000Z')`)
	exec(item("grp_aaaaaaaaaaaaaaaaaaaa", "publish_pr", 1, "'ok-1'"))
	// A group of a bad id with the same screen, newer: left out.
	exec(`PRAGMA ignore_check_constraints = ON`)
	exec(`INSERT INTO approval_groups (id, created_by, created_at) VALUES ('GRP_bad', 'agent:cli', '2026-12-31T00:00:00.000000000Z')`)
	exec(`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid) VALUES
  ('GRP_bad', 1, '` + f.change + `', 'respond_pr', 'x', 'y')`)
	// Items of the group not of their form: a kind, a label, a number, a time.
	exec(`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label, excluded_at) VALUES
  ('grp_aaaaaaaaaaaaaaaaaaaa', 2, 'chg_01J0000000000000000000A001', 'push_branch', 'x', 'h', NULL, NULL),
  ('grp_aaaaaaaaaaaaaaaaaaaa', 3, 'chg_01J0000000000000000000A002', 'merge_pr', 'x', 'h', 'a b' || char(27), NULL),
  ('grp_aaaaaaaaaaaaaaaaaaaa', 0, 'chg_01J0000000000000000000A003', 'merge_pr', 'x', 'h', NULL, NULL),
  ('grp_aaaaaaaaaaaaaaaaaaaa', 4, 'chg_01J0000000000000000000A004', 'merge_pr', 'x', 'h', NULL, 'not a time')`)
	exec(`PRAGMA ignore_check_constraints = OFF`)

	a := showApproval(t, f.repo.Dir, "feat/x")
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `\u001b`) || strings.Contains(string(b), "\x1b") || strings.Contains(string(b), `\r`) {
		t.Errorf("an escape in the output: %.400s", b)
	}
	g := screenOf(t, a, readmodel.ScreenPublish).ApprovalGroup
	if g == nil {
		t.Fatal("the agent's group is not shown")
	}
	if g.ID != "grp_aaaaaaaaaaaaaaaaaaaa" || g.Label != "ok-1" {
		t.Errorf("group = %+v", g)
	}
	if n := len([]rune(g.Rationale.String())); n > 6000 {
		t.Errorf("the rationale is %d characters", n)
	}
	for _, it := range g.Items {
		if it.N < 1 || it.N > 10 || it.Kind == "push_branch" || strings.ContainsRune(it.Group, 0x1b) {
			t.Errorf("item = %+v", it)
		}
	}
	// The other screens are in no group.
	for _, s := range a.Screens {
		if s.Kind != readmodel.ScreenPublish && s.ApprovalGroup != nil {
			t.Errorf("%s is in %+v", s.Kind, s.ApprovalGroup)
		}
	}
}

// Without a group the output has no approval_group, as it was.
func TestAttackApprovalShowWithoutGroup(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	b, err := json.Marshal(showApproval(t, f.repo.Dir, "feat/x"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "approval_group") {
		t.Errorf("%s", b)
	}
}
