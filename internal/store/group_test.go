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

// The groups of approvals (#213, openspec/changes/archive/2026-12-19-approval-groups design-store.md 1 章,
// tasks.md 1a.2・1a.3・1a.6).

const (
	grp1 = review.GroupID("grp_aaaaaaaaaaaaaaaaaaaa")
	grp2 = review.GroupID("grp_bbbbbbbbbbbbbbbbbbbb")
	dig1 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func groupItems2() []review.GroupItem {
	return []review.GroupItem{
		{N: 1, Change: chg1, Kind: "respond_pr", Digest: dig1, HeadOID: oid("a"), Label: "req-7"},
		{N: 2, Change: chg2, Kind: "edit_pr", Digest: dig1, HeadOID: oid("a")},
	}
}

func groupStore(t *testing.T) *Store {
	t.Helper()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		return tx.InsertChange(sampleChange(chg2, "feat/b"))
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGroupRoundTrip(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	g := review.Group{ID: grp1, Reason: "依頼 #7 の返事。⟨U+202E⟩", CreatedBy: actor.AgentMCP("claude"), CreatedAt: t0}
	update := func(fn func(tx *Tx) error) {
		t.Helper()
		if err := s.Update(ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	update(func(tx *Tx) error { return tx.InsertGroup(g, groupItems2()) })
	var got review.Group
	var items, live []review.GroupItem
	var n int
	read := func() {
		t.Helper()
		if err := s.View(ctx, func(tx *Tx) error {
			var ok bool
			var err error
			if got, ok, err = tx.Group(grp1); err != nil || !ok {
				t.Fatalf("Group = %v, %v", ok, err)
			}
			if items, err = tx.GroupItems(grp1); err != nil {
				return err
			}
			if live, err = tx.LiveGroupItemsFor(chg1); err != nil {
				return err
			}
			n, err = tx.CountLiveGroups()
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if got.Reason != g.Reason || got.CreatedBy != g.CreatedBy || !got.CreatedAt.Equal(t0) || got.Rev != 0 || got.Discarded() {
		t.Errorf("group = %+v", got)
	}
	if len(items) != 2 || items[0].Label != "req-7" || items[1].Label != "" || items[0].Kind != "respond_pr" ||
		items[0].Change != chg1 || items[0].Digest != dig1 || !items[0].Waits() {
		t.Errorf("items = %+v", items)
	}
	if len(live) != 1 || live[0].GroupID != grp1 || live[0].N != 1 || n != 1 {
		t.Errorf("live = %+v, count %d", live, n)
	}
	// Excluded: no more live for chg1; rev up.
	update(func(tx *Tx) error {
		if err := tx.SetGroupItemsExcluded(grp1, []int{1}, actor.UserTUI, t0, true); err != nil {
			return err
		}
		return tx.BumpGroupRev(grp1)
	})
	read()
	if !items[0].Excluded() || items[0].ExcludedBy != actor.UserTUI || len(live) != 0 || got.Rev != 1 || n != 1 {
		t.Errorf("excluded: %+v live %+v rev %d count %d", items[0], live, got.Rev, n)
	}
	// Restored, then approved.
	update(func(tx *Tx) error {
		if err := tx.SetGroupItemsExcluded(grp1, []int{1}, actor.UserTUI, t0, false); err != nil {
			return err
		}
		return tx.MarkGroupItemsApproved(grp1, []int{1, 2}, []string{"apr1", ""}, t0)
	})
	read()
	if items[0].Excluded() || !items[0].Approved() || items[0].ApprovalID != "apr1" || items[1].ApprovalID != "" ||
		!items[1].Approved() || len(live) != 0 || n != 0 {
		t.Errorf("approved: %+v live %+v count %d", items, live, n)
	}
	// An approved item is neither excluded nor approved again.
	update(func(tx *Tx) error { return tx.SetGroupItemsExcluded(grp1, []int{1}, actor.UserTUI, t0, true) })
	read()
	if items[0].Excluded() {
		t.Error("an approved item was excluded")
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.MarkGroupItemsApproved(grp1, []int{1}, []string{"x"}, t0) }); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("approved twice: %v", err)
	}
	// Approved again alone: the item follows the new approval.
	update(func(tx *Tx) error { return tx.ReapproveGroupItem(chg1, "respond_pr", "apr2") })
	read()
	if items[0].ApprovalID != "apr2" || items[1].ApprovalID != "" {
		t.Errorf("reapproved: %+v", items)
	}
	update(func(tx *Tx) error { return tx.DiscardGroup(grp1, actor.UserWeb, t0) })
	read()
	if !got.Discarded() || got.DiscardedBy != actor.UserWeb {
		t.Errorf("discarded: %+v", got)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.BumpGroupRev(grp2) }); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("bump of none: %v", err)
	}
}

func TestGroupChecks(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	ins := func(g review.Group, items []review.GroupItem) error {
		return s.Update(ctx, func(tx *Tx) error { return tx.InsertGroup(g, items) })
	}
	ok := review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}
	for name, c := range map[string]struct {
		g     review.Group
		items []review.GroupItem
	}{
		"the user writes":  {review.Group{ID: grp1, CreatedBy: actor.UserTUI, CreatedAt: t0}, groupItems2()},
		"an empty writer":  {review.Group{ID: grp1, CreatedBy: "agent:", CreatedAt: t0}, groupItems2()},
		"a bad id":         {review.Group{ID: "grp_AAAAAAAAAAAAAAAAAAAA", CreatedBy: actor.AgentCLI, CreatedAt: t0}, groupItems2()},
		"the change twice": {ok, []review.GroupItem{groupItems2()[0], {N: 2, Change: chg1, Kind: "merge_pr", Digest: dig1, HeadOID: "h"}}},
		"a bad label":      {ok, []review.GroupItem{{N: 1, Change: chg1, Kind: "merge_pr", Digest: dig1, HeadOID: "h", Label: "a b"}}},
		"a bad kind":       {ok, []review.GroupItem{{N: 1, Change: chg1, Kind: "push_branch", Digest: dig1, HeadOID: "h"}}},
		"a bad digest":     {ok, []review.GroupItem{{N: 1, Change: chg1, Kind: "merge_pr", Digest: "x", HeadOID: "h"}}},
		"item 11":          {ok, []review.GroupItem{{N: 11, Change: chg1, Kind: "merge_pr", Digest: dig1, HeadOID: "h"}}},
		"no change":        {ok, []review.GroupItem{{N: 1, Change: "chg_01J0000000000000000000ZZZZ", Kind: "merge_pr", Digest: dig1, HeadOID: "h"}}},
		"no items":         {ok, nil},
		"a long reason":    {review.Group{ID: grp1, Reason: strings.Repeat("a", 6001), CreatedBy: actor.AgentCLI, CreatedAt: t0}, groupItems2()},
	} {
		if err := ins(c.g, c.items); err == nil {
			t.Errorf("%s: written", name)
		}
	}
	// Nothing was left of the refused ones.
	if got := rowsDump(t, s, `SELECT id FROM approval_groups`); got != "" {
		t.Errorf("groups left: %q", got)
	}
	if err := ins(ok, groupItems2()); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DiscardGroup(grp1, actor.AgentCLI, t0) }); err == nil {
		t.Error("an agent discarded")
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.SetGroupItemsExcluded(grp1, []int{1}, actor.AgentMCP("x"), t0, true)
	}); err == nil {
		t.Error("an agent excluded")
	}
}

func TestPruneGroups(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	now := t0.Add(60 * 24 * time.Hour)
	day := 24 * time.Hour
	mk := func(id review.GroupID, age time.Duration) review.Group {
		return review.Group{ID: id, CreatedBy: actor.AgentCLI, CreatedAt: now.Add(-age)}
	}
	ids := []review.GroupID{"grp_aaaaaaaaaaaaaaaaaaaa", "grp_bbbbbbbbbbbbbbbbbbbb", "grp_cccccccccccccccccccc",
		"grp_dddddddddddddddddddd", "grp_eeeeeeeeeeeeeeeeeeee", "grp_ffffffffffffffffffff"}
	if err := s.Update(ctx, func(tx *Tx) error {
		for i, c := range []struct {
			age  time.Duration
			done bool // its items approved (not live)
			disc bool
		}{
			{6 * day, true, false},   // 0: not live, young: kept
			{8 * day, true, false},   // 1: not live, old: pruned
			{8 * day, false, true},   // 2: discarded, old: pruned
			{8 * day, false, false},  // 3: live, 8 days: kept
			{31 * day, false, false}, // 4: live, 31 days: pruned
			{29 * day, false, false}, // 5: live, 29 days: kept
		} {
			if err := tx.InsertGroup(mk(ids[i], c.age), groupItems2()[:1]); err != nil {
				return err
			}
			if c.done {
				if err := tx.MarkGroupItemsApproved(ids[i], []int{1}, []string{"a"}, now); err != nil {
					return err
				}
			}
			if c.disc {
				if err := tx.DiscardGroup(ids[i], actor.UserTUI, now); err != nil {
					return err
				}
			}
		}
		n, err := tx.PruneGroups(now)
		if n != 3 {
			t.Errorf("pruned %d", n)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got := rowsDump(t, s, `SELECT id FROM approval_groups ORDER BY id`)
	want := "id=" + string(ids[0]) + "|\nid=" + string(ids[3]) + "|\nid=" + string(ids[5]) + "|\n"
	if got != want {
		t.Errorf("left:\n%s", got)
	}
	if got := rowsDump(t, s, `SELECT DISTINCT group_id FROM approval_group_items ORDER BY group_id`); strings.Count(got, "\n") != 3 {
		t.Errorf("items left:\n%s", got)
	}
}

func TestMigration23AddsGroups(t *testing.T) {
	all := migrations
	if len(all) < 23 {
		t.Fatalf("%d migrations: this test knows 23", len(all))
	}
	withMigrations(t, all[:22])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	before := rowsDump(t, s, `SELECT * FROM changes`)
	s.Close()
	migrations = all[:23]
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if userVersion(t, s) != 23 {
		t.Fatalf("user_version = %d", userVersion(t, s))
	}
	if got := rowsDump(t, s, `SELECT * FROM changes`); got != before {
		t.Errorf("the row changed:\n%s\nwas\n%s", got, before)
	}
	if got := rowsDump(t, s, `PRAGMA foreign_key_check`); got != "" {
		t.Errorf("foreign_key_check: %q", got)
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM approval_groups`); got != "n=0|\n" {
		t.Errorf("groups: %q", got)
	}
}

// A store of the version before is older to the list of approvals, as it was.
func TestApprovalCandidatesRefusesTheStoreBeforeGroups(t *testing.T) {
	c := gitDirAt(t, 22) // not in parallel: it sets the migrations for a moment
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		var ve *VersionError
		if !errors.As(err, &ve) {
			t.Fatal(err)
		}
		return
	}
	defer r.Close()
	_, err = r.ApprovalCandidates(bg, 200)
	var ve *VersionError
	if !errors.As(err, &ve) || ve.Have != 22 {
		t.Errorf("err = %v", err)
	}
}

// The list reads the groups listed with their items, their changes and the operations of
// their approvals; a row written in another form, or with escapes in its reason, does not
// break it (design.md 3 章: the store rewritten).
func TestApprovalCandidatesReadsGroups(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := time.Now().UTC()
	at := func(d time.Duration) string { return fmtTime(now.Add(d)) }
	grp := func(id, reason, created, extra string) string {
		return `INSERT INTO approval_groups (id, reason, created_by, created_at` + extra + `) VALUES ('` + id + `',` + reason +
			`,'agent:mcp:claude','` + created + `'`
	}
	item := func(g string, n int, chg, kind, head, label, extra string) string {
		return `INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label` + extra + `) VALUES ('` +
			g + `',` + itoa(n) + `,'` + chg + `','` + kind + `','` + dig1 + `','` + head + `',` + label
	}
	rawExecOne(t, c,
		change+`('`+apC1+`','mine','main','feat/a','o','o','h1','user',1,'published','A','agent:cli','`+at(-time.Hour)+`','`+at(0)+`')`,
		change+`('`+apC2+`','mine','main','feat/b','o','o','h2','user',1,'published','B','agent:cli','`+at(-time.Hour)+`','`+at(0)+`')`,
		change+`('`+apC3+`','mine','main','feat/c','o','o','h3','user',1,'closed','C','agent:cli','`+at(-time.Hour)+`','`+at(0)+`')`,
		`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES
  ('o1','`+apC2+`','a1','merge_pr',1,'merge_pr','{}','d','user:tui','x','U','me','held','1','1')`,
		// g1 (newer): waiting on c1 (head the same), c2 approved and held, c3 closed.
		grp("grp_aaaaaaaaaaaaaaaaaaaa", "'a'||char(27)||'[31mb'||char(10)||'second'", at(-time.Minute), "")+`)`,
		item("grp_aaaaaaaaaaaaaaaaaaaa", 1, apC1, "respond_pr", "h1", "'req-7'", "")+`)`,
		item("grp_aaaaaaaaaaaaaaaaaaaa", 2, apC2, "merge_pr", "h2", "NULL", ", approved_at, approval_id")+`,'x','a1')`,
		item("grp_aaaaaaaaaaaaaaaaaaaa", 3, apC3, "publish_pr", "h3", "NULL", "")+`)`,
		// g2 (older): all excluded: not listed.
		grp("grp_bbbbbbbbbbbbbbbbbbbb", "NULL", at(-2*time.Minute), "")+`)`,
		item("grp_bbbbbbbbbbbbbbbbbbbb", 1, apC1, "respond_pr", "h1", "NULL", ", excluded_at, excluded_by")+`,'x','user:tui')`,
		// g3: discarded: not listed.
		grp("grp_cccccccccccccccccccc", "NULL", at(-3*time.Minute), ", discarded_at, discarded_by")+`,'x','user:web')`,
		item("grp_cccccccccccccccccccc", 1, apC1, "respond_pr", "h1", "NULL", "")+`)`,
		// Rows of another form, past the CHECKs: an item of a bad kind and one of a bad label
		// in g1, a group of a bad id.
		`PRAGMA ignore_check_constraints = ON`,
		`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label) VALUES
  ('grp_aaaaaaaaaaaaaaaaaaaa', 4, 'chg_01J00000000000000000000AP5', 'push_branch', 'x', 'h', NULL),
  ('grp_aaaaaaaaaaaaaaaaaaaa', 5, '`+apC4+`', 'merge_pr', 'x', 'h', 'a b'),
  ('grp_aaaaaaaaaaaaaaaaaaaa', 11, 'chg_01J00000000000000000000AP6', 'merge_pr', 'x', 'h', NULL),
  ('grp_aaaaaaaaaaaaaaaaaaaa', 6, 'bad id', 'merge_pr', 'x', 'h', NULL)`,
		grp("GRP_bad", "NULL", at(0), "")+`)`,
		item("GRP_bad", 1, apC1, "respond_pr", "h1", "NULL", "")+`)`,
		`PRAGMA ignore_check_constraints = OFF`,
	)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := r.ApprovalCandidates(bg, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 1 || got.GroupsMore != 0 {
		t.Fatalf("groups = %+v", got.Groups)
	}
	g := got.Groups[0]
	if g.ID != "grp_aaaaaaaaaaaaaaaaaaaa" || g.CreatedBy != "agent:mcp:claude" || strings.ContainsRune(g.Reason, 0x1b) ||
		!strings.Contains(g.Reason, "second") {
		t.Errorf("group = %+v", g)
	}
	if len(g.Items) != 3 {
		t.Fatalf("items = %+v", g.Items)
	}
	a, b, d := g.Items[0], g.Items[1], g.Items[2]
	if a.N != 1 || a.ChangeID != apC1 || a.Label != "req-7" || a.HeadOID != "h1" || a.ChangeHeadOID != "h1" ||
		a.ChangeState != "published" || a.ChangeRole != "mine" || a.Excluded || a.Approved {
		t.Errorf("item 1 = %+v", a)
	}
	if !b.Approved || b.Ops != 1 || b.OpsHeld != 1 || b.OpsDone != 0 {
		t.Errorf("item 2 = %+v", b)
	}
	if d.ChangeState != "closed" {
		t.Errorf("item 3 = %+v", d)
	}
}

// Past MaxLiveGroups groups listed, the rest are counted.
func TestApprovalCandidatesCountsGroupsMore(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := time.Now().UTC()
	stmts := []string{change + `('` + apC1 + `','mine','main','feat/a','o','o','h1','user',1,'published','A','agent:cli','` +
		fmtTime(now) + `','` + fmtTime(now) + `')`}
	for i := range review.MaxLiveGroups + 3 {
		var seed [16]byte
		seed[0], seed[1] = byte(i), byte(i>>8)
		id := string(review.NewGroupID(seed))
		stmts = append(stmts,
			`INSERT INTO approval_groups (id, created_by, created_at) VALUES ('`+id+`','agent:cli','`+fmtTime(now.Add(time.Duration(i)*time.Second))+`')`,
			`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid) VALUES ('`+id+`',1,'`+apC1+`','merge_pr','`+dig1+`','h1')`)
	}
	rawExec(t, c, stmts...)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := r.ApprovalCandidates(bg, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != review.MaxLiveGroups || got.GroupsMore != 3 {
		t.Errorf("%d groups, %d more", len(got.Groups), got.GroupsMore)
	}
	if !got.Groups[0].CreatedAt.After(got.Groups[1].CreatedAt) {
		t.Error("not the newest first")
	}
}
