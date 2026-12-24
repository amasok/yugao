//go:build !windows

package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The lane of an approval waiting (#221, openspec/changes/archive/2026-12-19-approval-lane design.md 4 章):
// changes.lane and approval_groups.lane, written only through SetChangeLane and
// InsertGroup, read as no lane when not of its form.

// The migration keeps every change and group, their lane ” (design.md 9 章 の 5).
func TestMigration24AddsTheLanes(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 24 {
		t.Fatalf("%d migrations: this test knows 24", len(all))
	}
	all = all[:24]
	o := under(all[:23])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(change + `('` + chg1 + `','mine','main','feat/a','o','o','o','user',1,'open','T','agent:cli','x','x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO approval_groups (id, created_by, created_at) VALUES ('` + string(grp1) + `', 'agent:cli', 'x')`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := rowsDump(t, s, `SELECT id, lane FROM changes`); got != "id="+chg1+"|lane=|\n" {
		t.Errorf("changes: %q", got)
	}
	if got := rowsDump(t, s, `SELECT id, lane FROM approval_groups`); got != "id="+string(grp1)+"|lane=|\n" {
		t.Errorf("groups: %q", got)
	}
}

// SetChangeLane writes a lane of its form and clears it with ""; any other is refused
// before the store is asked, and the CHECK refuses one written directly.
func TestSetChangeLane(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	set := func(l review.Lane) error {
		return s.Update(ctx, func(tx *Tx) error { return tx.SetChangeLane(review.ChangeID(chg1), l) })
	}
	if err := set("prj-a.b_c"); err != nil {
		t.Fatal(err)
	}
	if c, err := readChange(s, chg1); err != nil || c.Lane != "prj-a.b_c" {
		t.Fatalf("lane = %q, %v", c.Lane, err)
	}
	for _, bad := range []review.Lane{"-x", "a b", ".", "a/b", review.Lane(strings.Repeat("a", 65)), "\x1b[2J"} {
		if err := set(bad); !errors.Is(err, review.ErrBadLane) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if c, _ := readChange(s, chg1); c.Lane != "prj-a.b_c" {
		t.Errorf("after the refusals: %q", c.Lane)
	}
	for _, bad := range []string{"-x", "a b", "a/b", strings.Repeat("a", 65), "é"} {
		if _, err := s.db.Exec(`UPDATE changes SET lane = ? WHERE id = ?`, bad, chg1); err == nil {
			t.Errorf("the CHECK let %q in", bad)
		}
	}
	if err := set(""); err != nil {
		t.Fatal(err)
	}
	if c, _ := readChange(s, chg1); c.Lane != "" {
		t.Errorf("cleared: %q", c.Lane)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetChangeLane("chg_01J00000000000000000000NO1", "a") }); err == nil {
		t.Error("a change that is not there")
	}
}

// UpdateChange never writes the lane (only SetChangeLane does).
func TestUpdateChangeKeepsTheLane(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetChangeLane(review.ChangeID(chg1), "prj-a") }); err != nil {
		t.Fatal(err)
	}
	c, err := readChange(s, chg1)
	if err != nil {
		t.Fatal(err)
	}
	c.Lane = "prj-b"
	c.Turn = review.TurnAgent
	if err := s.Update(ctx, func(tx *Tx) error { return tx.UpdateChange(c) }); err != nil {
		t.Fatal(err)
	}
	if got, _ := readChange(s, chg1); got.Lane != "prj-a" || got.Turn != review.TurnAgent {
		t.Errorf("lane %q turn %s", got.Lane, got.Turn)
	}
}

// A group keeps its lane; one not of its form is refused and nothing is written.
func TestInsertGroupLane(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	g := review.Group{ID: grp1, CreatedBy: actor.AgentMCP("claude"), CreatedAt: t0, Lane: "-x"}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertGroup(g, groupItems2()) }); !errors.Is(err, review.ErrBadLane) {
		t.Fatalf("bad lane: %v", err)
	}
	g.Lane = "prj-a"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertGroup(g, groupItems2()) }); err != nil {
		t.Fatal(err)
	}
	var got review.Group
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, _, err = tx.Group(grp1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got.Lane != "prj-a" {
		t.Errorf("lane = %q", got.Lane)
	}
}

// A lane written past the CHECK (the file swapped) is read as none, in every reading
// (design.md 9 章 の 6).
func TestForgedLanesAreReadAsNone(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := fmtTime(time.Now().UTC())
	ins := func(id, head, lane string) []string {
		return []string{change + `('` + id + `','mine','main','` + head + `','o','o','h','user',1,'published','T','agent:cli','` + now + `','` + now + `')`,
			`UPDATE changes SET lane = ` + lane + ` WHERE id = '` + id + `'`}
	}
	var stmts []string
	stmts = append(stmts, `PRAGMA ignore_check_constraints = ON`)
	stmts = append(stmts, ins(apC1, "feat/a", `'prj-a'`)...)
	stmts = append(stmts, ins(apC2, "feat/b", `'-x'`)...)
	stmts = append(stmts, ins(apC3, "feat/c", `'prj' || char(27) || '[2J'`)...)
	stmts = append(stmts, ins(apC4, "feat/d", `'`+strings.Repeat("a", 65)+`'`)...)
	stmts = append(stmts,
		`INSERT INTO approval_groups (id, created_by, created_at, lane) VALUES ('grp_gggggggggggggggggggg', 'agent:mcp:claude', '`+now+`', 'a b'),
  ('grp_hhhhhhhhhhhhhhhhhhhh', 'agent:mcp:claude', '`+now+`', 'prj-g')`,
		`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid) VALUES
  ('grp_gggggggggggggggggggg', 1, '`+apC1+`', 'respond_pr', '`+dig1+`', 'h'),
  ('grp_hhhhhhhhhhhhhhhhhhhh', 1, '`+apC2+`', 'respond_pr', '`+dig1+`', 'h')`,
		`PRAGMA ignore_check_constraints = OFF`)
	rawExecOne(t, c, stmts...)
	want := map[string]review.Lane{apC1: "prj-a", apC2: "", apC3: "", apC4: ""}

	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cands, err := r.ApprovalCandidates(bg, 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, cd := range cands.Changes {
		if cd.Lane != want[cd.ID] {
			t.Errorf("candidate %s: lane %q", cd.ID, cd.Lane)
		}
	}
	groups := map[string]review.Lane{}
	for _, g := range cands.Groups {
		groups[g.ID] = g.Lane
	}
	if groups["grp_gggggggggggggggggggg"] != "" || groups["grp_hhhhhhhhhhhhhhhhhhhh"] != "prj-g" {
		t.Errorf("groups = %v", groups)
	}
	sum, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Changes) != 4 {
		t.Fatalf("cross: %d changes", len(sum.Changes))
	}
	for _, ch := range sum.Changes {
		if ch.Lane != want[ch.ID] {
			t.Errorf("cross %s: lane %q", ch.ID, ch.Lane)
		}
	}

	s, err := OpenInRepo(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id, w := range want {
		if got, err := readChange(s, id); err != nil || got.Lane != w {
			t.Errorf("change %s: lane %q, %v", id, got.Lane, err)
		}
	}
	if err := s.View(bg, func(tx *Tx) error {
		g, ok, err := tx.Group("grp_gggggggggggggggggggg")
		if err == nil && (!ok || g.Lane != "") {
			t.Errorf("group: %+v %v", g, ok)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
