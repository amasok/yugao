//go:build !windows

package store

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// A group written past the CHECKs in another writer's name is no group, in the list and on
// the screen alike (design.md 3 章: the name is an agent's), and an item not of its form is
// left out of the Tx's readings.
func TestForgedGroupsAreLeftOut(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := fmtTime(time.Now().UTC())
	rawExecOne(t, c,
		change+`('`+apC1+`','mine','main','feat/a','o','o','h1','user',1,'published','A','agent:cli','`+now+`','`+now+`')`,
		change+`('`+apC2+`','mine','main','feat/b','o','o','h2','user',1,'published','B','agent:cli','`+now+`','`+now+`')`,
		`PRAGMA ignore_check_constraints = ON`,
		`INSERT INTO approval_groups (id, created_by, created_at) VALUES
  ('grp_uuuuuuuuuuuuuuuuuuuu', 'user:tui', '`+now+`'),
  ('grp_wwwwwwwwwwwwwwwwwwww', 'user:web', '`+now+`'),
  ('grp_hhhhhhhhhhhhhhhhhhhh', 'github:octo', '`+now+`'),
  ('grp_xxxxxxxxxxxxxxxxxxxx', 'agent:', '`+now+`'),
  ('grp_mmmmmmmmmmmmmmmmmmmm', 'agent:mcp:a b', '`+now+`'),
  ('grp_gggggggggggggggggggg', 'agent:mcp:claude', '`+now+`')`,
		`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label) VALUES
  ('grp_uuuuuuuuuuuuuuuuuuuu', 1, '`+apC1+`', 'respond_pr', '`+dig1+`', 'h1', NULL),
  ('grp_wwwwwwwwwwwwwwwwwwww', 1, '`+apC1+`', 'respond_pr', '`+dig1+`', 'h1', NULL),
  ('grp_hhhhhhhhhhhhhhhhhhhh', 1, '`+apC1+`', 'respond_pr', '`+dig1+`', 'h1', NULL),
  ('grp_xxxxxxxxxxxxxxxxxxxx', 1, '`+apC1+`', 'respond_pr', '`+dig1+`', 'h1', NULL),
  ('grp_mmmmmmmmmmmmmmmmmmmm', 1, '`+apC1+`', 'respond_pr', '`+dig1+`', 'h1', NULL),
  ('grp_gggggggggggggggggggg', 1, '`+apC1+`', 'respond_pr', '`+dig1+`', 'h1', 'ok'),
  ('grp_gggggggggggggggggggg', 2, '`+apC2+`', 'push_branch', '`+dig1+`', 'h2', NULL),
  ('grp_gggggggggggggggggggg', 3, 'chg_01J00000000000000000000AP5', 'merge_pr', '`+dig1+`', 'h', 'a b'),
  ('grp_gggggggggggggggggggg', 12, 'chg_01J00000000000000000000AP6', 'merge_pr', '`+dig1+`', 'h', NULL),
  ('grp_gggggggggggggggggggg', 4, 'not a change', 'merge_pr', '`+dig1+`', 'h', NULL),
  ('grp_gggggggggggggggggggg', 0, 'chg_01J00000000000000000000AP7', 'merge_pr', '`+dig1+`', 'h', NULL)`,
		`PRAGMA ignore_check_constraints = OFF`,
	)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.ApprovalCandidates(bg, 200)
	r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 1 || got.Groups[0].ID != "grp_gggggggggggggggggggg" || len(got.Groups[0].Items) != 1 {
		t.Fatalf("groups = %+v", got.Groups)
	}

	s, err := OpenInRepo(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.View(bg, func(tx *Tx) error {
		for _, id := range []review.GroupID{"grp_uuuuuuuuuuuuuuuuuuuu", "grp_wwwwwwwwwwwwwwwwwwww", "grp_hhhhhhhhhhhhhhhhhhhh",
			"grp_xxxxxxxxxxxxxxxxxxxx", "grp_mmmmmmmmmmmmmmmmmmmm"} {
			if g, ok, err := tx.Group(id); err != nil || ok {
				t.Errorf("Group(%s) = %+v, %v, %v", id, g, ok, err)
			}
		}
		g, ok, err := tx.Group("grp_gggggggggggggggggggg")
		if err != nil || !ok || g.CreatedBy != actor.AgentMCP("claude") {
			t.Errorf("the agent's group = %+v, %v, %v", g, ok, err)
		}
		items, err := tx.GroupItems("grp_gggggggggggggggggggg")
		if err != nil {
			return err
		}
		if len(items) != 1 || items[0].N != 1 || items[0].Label != "ok" {
			t.Errorf("items = %+v", items)
		}
		for _, id := range []review.ChangeID{apC2, "chg_01J00000000000000000000AP5", "chg_01J00000000000000000000AP6",
			"chg_01J00000000000000000000AP7"} {
			if live, err := tx.LiveGroupItemsFor(id); err != nil || len(live) != 0 {
				t.Errorf("live of %s = %+v, %v", id, live, err)
			}
		}
		live, err := tx.LiveGroupItemsFor(apC1)
		if err != nil {
			return err
		}
		// The forged groups' items are read here (the screen drops their group: Tx.Group).
		found := false
		for _, it := range live {
			if it.GroupID == "grp_gggggggggggggggggggg" {
				found = true
			}
		}
		if !found {
			t.Errorf("live of c1 = %+v", live)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
