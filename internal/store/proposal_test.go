package store

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 15 (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 2・3.4 章):
// review_proposals.

func TestMigration15AddsReviewProposals(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 15 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:14])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`SELECT 1 FROM review_proposals`); err == nil {
		t.Fatal("review_proposals before 15")
	}
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if userVersion(t, s) != len(all) {
		t.Fatalf("user_version = %d", userVersion(t, s))
	}
	if got := rowsDump(t, s, `SELECT id FROM changes`); got != "id="+chg1+"|\n" {
		t.Errorf("changes: %q", got)
	}
	p := sampleReviewProposal(t, chg1)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(p) }); err != nil {
		t.Fatal(err)
	}
	if got, ok := readReviewProposal(t, s, chg1); !ok || got != p {
		t.Errorf("%v %+v", ok, got)
	}
}

// A store of an older version (12, before link_proposals and review_proposals) is moved
// through 13 and 14 to the last in one Open, and review_proposals is there to use (#168 low).
func TestMigrationFrom12AddsReviewProposals(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 15 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:12])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if userVersion(t, s) != 12 {
		t.Fatalf("user_version = %d", userVersion(t, s))
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(theirsRow(chg1)) }); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"link_proposals", "review_proposals"} {
		if _, err := s.db.Exec(`SELECT 1 FROM ` + table); err == nil {
			t.Fatalf("%s before its migration", table)
		}
	}
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if userVersion(t, s) != len(all) {
		t.Fatalf("user_version = %d", userVersion(t, s))
	}
	if got := rowsDump(t, s, `SELECT id FROM changes`); got != "id="+chg1+"|\n" {
		t.Errorf("changes: %q", got)
	}
	p := sampleReviewProposal(t, chg1)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(p) }); err != nil {
		t.Fatal(err)
	}
	if got, ok := readReviewProposal(t, s, chg1); !ok || got != p {
		t.Errorf("%v %+v", ok, got)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DeleteReviewProposal(review.ChangeID(chg1)) }); err != nil {
		t.Fatal(err)
	}
	if _, ok := readReviewProposal(t, s, chg1); ok {
		t.Error("kept after delete")
	}
}

func theirsRow(id string) review.Change {
	c := sampleChange(id, "")
	c.Role, c.HeadBranch, c.PRNumber = review.RoleTheirs, "", 42
	return c
}

func sampleReviewProposal(t *testing.T, id string) review.ReviewProposal {
	t.Helper()
	p, err := review.NewReviewProposal(review.Change{ID: review.ChangeID(id), HeadOID: oid("a")}, actor.AgentMCP("claude"),
		review.EventRequestChanges, review.SendModePending, "境界の値で落ちる", t0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func readReviewProposal(t *testing.T, s *Store, id string) (review.ReviewProposal, bool) {
	t.Helper()
	var got review.ReviewProposal
	var ok bool
	err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, ok, err = tx.ReviewProposal(review.ChangeID(id))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got, ok
}

func TestReviewProposalPutReplaceDelete(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	if _, ok := readReviewProposal(t, s, chg1); ok {
		t.Fatal("a proposal before any is put")
	}
	p := sampleReviewProposal(t, chg1)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(p) }); err != nil {
		t.Fatal(err)
	}
	if got, ok := readReviewProposal(t, s, chg1); !ok || got != p {
		t.Fatalf("%v %+v", ok, got)
	}
	// Put again: the whole row is replaced (the way of sending not given is not kept).
	q := p
	q.Event, q.SendMode, q.Reason, q.ProposedBy, q.ProposedAt, q.HeadOID = review.EventApprove, "", "", actor.AgentCLI, t0.Add(1), oid("c")
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(q) }); err != nil {
		t.Fatal(err)
	}
	if got, ok := readReviewProposal(t, s, chg1); !ok || got != q {
		t.Errorf("replaced: %v %+v", ok, got)
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM review_proposals`); got != "n=1|\n" {
		t.Errorf("rows: %q", got)
	}
	for i := 0; i < 2; i++ { // deleting none is nothing
		if err := s.Update(ctx, func(tx *Tx) error { return tx.DeleteReviewProposal(chg1) }); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := readReviewProposal(t, s, chg1); ok {
		t.Error("kept after delete")
	}
	// The store does not write a row not of a proposal's form.
	bad := p
	bad.ProposedBy = actor.UserTUI
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(bad) }); err == nil {
		t.Error("a user's proposal written")
	}
}

// The table's CHECKs back the use case: no user's row, no value out of the table, not both
// empty, a reason of at most 1,024 bytes, a change that is there.
func TestReviewProposalTableChecks(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(theirsRow(chg1)) }); err != nil {
		t.Fatal(err)
	}
	type row struct{ change, event, mode, reason, head, by string }
	ok := row{chg1, "COMMENT", "pending", "x", oid("a"), "agent:cli"}
	ins := func(r row) error {
		_, err := s.db.Exec(`INSERT INTO review_proposals (change_id, event, send_mode, reason, head_oid, proposed_by, proposed_at)
  VALUES (?,?,?,?,?,?,?)`, r.change, r.event, r.mode, r.reason, r.head, r.by, fmtTime(t0))
		if err == nil {
			_, _ = s.db.Exec(`DELETE FROM review_proposals`)
		}
		return err
	}
	if err := ins(ok); err != nil {
		t.Fatal(err)
	}
	if err := ins(row{chg1, "", "submit", strings.Repeat("あ", 341) + "x", oid("a"), "agent:mcp:x"}); err != nil {
		t.Errorf("1,024 bytes: %v", err)
	}
	edit := func(f func(*row)) row { r := ok; f(&r); return r }
	for name, r := range map[string]row{
		"no change":     edit(func(r *row) { r.change = "chg_none" }),
		"user:tui":      edit(func(r *row) { r.by = "user:tui" }),
		"user:web":      edit(func(r *row) { r.by = "user:web" }),
		"AGENT:x":       edit(func(r *row) { r.by = "AGENT:x" }),
		"github":        edit(func(r *row) { r.by = "github:octocat" }),
		"empty writer":  edit(func(r *row) { r.by = "" }),
		"lower event":   edit(func(r *row) { r.event = "comment" }),
		"dismiss":       edit(func(r *row) { r.event = "DISMISS" }),
		"bad mode":      edit(func(r *row) { r.mode = "later" }),
		"both empty":    edit(func(r *row) { r.event, r.mode = "", "" }),
		"reason 1025":   edit(func(r *row) { r.reason = strings.Repeat("x", 1025) }),
		"reason 1025 j": edit(func(r *row) { r.reason = strings.Repeat("あ", 341) + "xy" }),
	} {
		if err := ins(r); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// A row written in the DB directly that is not of a proposal's form is read as none.
func TestReviewProposalBrokenRowIsNone(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(theirsRow(chg1)) }); err != nil {
		t.Fatal(err)
	}
	for name, q := range map[string]string{
		"bad time":       `UPDATE review_proposals SET proposed_at = 'yesterday'`,
		"bad head":       `UPDATE review_proposals SET head_oid = 'HEAD'`,
		"empty head":     `UPDATE review_proposals SET head_oid = ''`,
		"agent: only":    `UPDATE review_proposals SET proposed_by = 'agent:'`,
		"agent:mcp:":     `UPDATE review_proposals SET proposed_by = 'agent:mcp:'`,
		"agent:tui":      `UPDATE review_proposals SET proposed_by = 'agent:tui'`,
		"agent:mcp:a:b":  `UPDATE review_proposals SET proposed_by = 'agent:mcp:a:b'`,
		"bad UTF-8 time": `UPDATE review_proposals SET proposed_at = CAST(x'ff' AS TEXT)`,
	} {
		p := sampleReviewProposal(t, chg1)
		if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(p) }); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, ok := readReviewProposal(t, s, chg1); ok {
			t.Errorf("%s: read %+v", name, got)
		}
	}
}

// The reason is read through the store's termsafe driver: no terminal control comes back.
func TestReviewProposalReasonReadSafe(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(theirsRow(chg1)) }); err != nil {
		t.Fatal(err)
	}
	p := sampleReviewProposal(t, chg1)
	p.Reason = "ok\x1b[2J‮\x07done"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(p) }); err != nil {
		t.Fatal(err)
	}
	got, ok := readReviewProposal(t, s, chg1)
	if !ok || strings.ContainsAny(got.Reason, "\x1b\x07‮") || !strings.HasPrefix(got.Reason, "ok") {
		t.Errorf("%v %q", ok, got.Reason)
	}
}
