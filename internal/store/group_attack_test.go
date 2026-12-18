//go:build !windows

package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The groups of approvals pushed at: the CHECKs written by hand, the boundaries of the
// pruning, what an approved item keeps, and rows written in another form (#213, 1a).

func execStmt(s *Store, q string, args ...any) error {
	return s.Update(ctx, func(tx *Tx) error {
		_, err := tx.tx.ExecContext(ctx, q, args...)
		return err
	})
}

// rewrite runs stmts on one connection with the CHECKs off (a sandbox writing .git).
func rewrite(t *testing.T, s *Store, stmts ...string) {
	t.Helper()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = ON`); err != nil {
		t.Fatal(err)
	}
	defer conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = OFF`)
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatal(err)
	}
	defer conn.ExecContext(ctx, `PRAGMA foreign_keys = ON`)
	for _, q := range stmts {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func TestAttackGroupColumnChecks(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	const okID = "grp_aaaaaaaaaaaaaaaaaaaa"
	const insG = `INSERT INTO approval_groups (id, reason, created_by, created_at, rev, discarded_at, discarded_by) VALUES (?,?,?,?,?,?,?)`
	for name, a := range map[string][]any{
		"id 23 characters":     {"grp_aaaaaaaaaaaaaaaaaaa", nil, "agent:cli", "x", 0, nil, nil},
		"id 25 characters":     {"grp_aaaaaaaaaaaaaaaaaaaaa", nil, "agent:cli", "x", 0, nil, nil},
		"id with 1":            {"grp_1aaaaaaaaaaaaaaaaaaa", nil, "agent:cli", "x", 0, nil, nil},
		"id with 8":            {"grp_8aaaaaaaaaaaaaaaaaaa", nil, "agent:cli", "x", 0, nil, nil},
		"id upper case":        {"grp_Aaaaaaaaaaaaaaaaaaaa", nil, "agent:cli", "x", 0, nil, nil},
		"id other prefix":      {"chg_aaaaaaaaaaaaaaaaaaaa", nil, "agent:cli", "x", 0, nil, nil},
		"id with a newline":    {"grp_aaaaaaaaaaaaaaaaaaa\n", nil, "agent:cli", "x", 0, nil, nil},
		"empty reason":         {okID, "", "agent:cli", "x", 0, nil, nil},
		"6001 reason":          {okID, strings.Repeat("a", 6001), "agent:cli", "x", 0, nil, nil},
		"user writer":          {okID, nil, "user:tui", "x", 0, nil, nil},
		"web writer":           {okID, nil, "user:web", "x", 0, nil, nil},
		"agent: alone":         {okID, nil, "agent:", "x", 0, nil, nil},
		"Agent upper":          {okID, nil, "Agent:cli", "x", 0, nil, nil},
		"129 writer":           {okID, nil, "agent:" + strings.Repeat("a", 123), "x", 0, nil, nil},
		"null writer":          {okID, nil, nil, "x", 0, nil, nil},
		"negative rev":         {okID, nil, "agent:cli", "x", -1, nil, nil},
		"rev past the bound":   {okID, nil, "agent:cli", "x", 1000001, nil, nil},
		"agent discards":       {okID, nil, "agent:cli", "x", 0, "x", "agent:cli"},
		"discarded by nobody":  {okID, nil, "agent:cli", "x", 0, "x", "user:other"},
		"discarded by user:":   {okID, nil, "agent:cli", "x", 0, "x", "user:"},
		"discarded_by no time": {okID, nil, "agent:cli", "x", 0, nil, "agent:cli"},
	} {
		if err := execStmt(s, insG, a...); err == nil {
			t.Errorf("%s: written", name)
		}
	}
	// The edges that are valid.
	for name, a := range map[string][]any{
		"reason 1":         {"grp_aaaaaaaaaaaaaaaaaaaa", "a", "agent:x", "x", 0, nil, nil},
		"reason 6000":      {"grp_bbbbbbbbbbbbbbbbbbbb", strings.Repeat("a", 6000), "agent:" + strings.Repeat("a", 122), "x", 1000000, nil, nil},
		"discarded by web": {"grp_cccccccccccccccccccc", nil, "agent:cli", "x", 0, "x", "user:web"},
		"id of 2 and 7":    {"grp_234567abcdefghijklmn", nil, "agent:cli", "x", 0, nil, nil},
	} {
		if err := execStmt(s, insG, a...); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAttackGroupItemColumnChecks(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.InsertGroup(review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}, groupItems2()[:1])
	}); err != nil {
		t.Fatal(err)
	}
	const ins = `INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label, excluded_by) VALUES (?,?,?,?,?,?,?,?)`
	d := func(s string) string { return strings.Repeat(s, 64/len(s)) }
	for name, a := range map[string][]any{
		"n 0":                   {grp1, 0, chg2, "merge_pr", dig1, "h", nil, nil},
		"n 11":                  {grp1, 11, chg2, "merge_pr", dig1, "h", nil, nil},
		"n -1":                  {grp1, -1, chg2, "merge_pr", dig1, "h", nil, nil},
		"n duplicated":          {grp1, 1, chg2, "merge_pr", dig1, "h", nil, nil},
		"the change twice":      {grp1, 2, chg1, "merge_pr", dig1, "h", nil, nil},
		"no group":              {grp2, 1, chg2, "merge_pr", dig1, "h", nil, nil},
		"no change":             {grp1, 2, "chg_01J0000000000000000000ZZZZ", "merge_pr", dig1, "h", nil, nil},
		"kind of another case":  {grp1, 2, chg2, "Merge_PR", dig1, "h", nil, nil},
		"kind empty":            {grp1, 2, chg2, "", dig1, "h", nil, nil},
		"kind of the outbox":    {grp1, 2, chg2, "update_pr", dig1, "h", nil, nil},
		"digest 63":             {grp1, 2, chg2, "merge_pr", d("a")[:63], "h", nil, nil},
		"digest 65":             {grp1, 2, chg2, "merge_pr", d("a") + "a", "h", nil, nil},
		"digest upper":          {grp1, 2, chg2, "merge_pr", d("A"), "h", nil, nil},
		"digest with g":         {grp1, 2, chg2, "merge_pr", d("g"), "h", nil, nil},
		"digest with a newline": {grp1, 2, chg2, "merge_pr", d("a")[:63] + "\n", "h", nil, nil},
		"label empty":           {grp1, 2, chg2, "merge_pr", dig1, "h", "", nil},
		"label 65":              {grp1, 2, chg2, "merge_pr", dig1, "h", strings.Repeat("a", 65), nil},
		"label with a space":    {grp1, 2, chg2, "merge_pr", dig1, "h", "a b", nil},
		"label with a newline":  {grp1, 2, chg2, "merge_pr", dig1, "h", "a\nb", nil},
		"label with a slash":    {grp1, 2, chg2, "merge_pr", dig1, "h", "a/b", nil},
		"label with a colon":    {grp1, 2, chg2, "merge_pr", dig1, "h", "a:b", nil},
		"label of Japanese":     {grp1, 2, chg2, "merge_pr", dig1, "h", "あ", nil},
		"excluded by an agent":  {grp1, 2, chg2, "merge_pr", dig1, "h", nil, "agent:cli"},
		"no head":               {grp1, 2, chg2, "merge_pr", dig1, nil, nil, nil},
	} {
		if err := execStmt(s, ins, a...); err == nil {
			t.Errorf("%s: written", name)
		}
	}
	for name, a := range map[string][]any{
		"n 10, label 64":    {grp1, 10, chg2, "link_pr", d("f"), "", strings.Repeat("A", 64), nil},
		"label of . _ - 9":  {grp1, 9, "chg_01J0000000000000000000CCCC", "edit_pr", d("0"), "h", ".-_9", "user:web"},
		"every kind is one": {grp1, 8, "chg_01J0000000000000000000DDDD", "review_pr", dig1, "h", nil, nil},
	} {
		if a[2] != chg2 {
			if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(a[2].(string), "feat/"+a[2].(string))) }); err != nil {
				t.Fatal(err)
			}
		}
		if err := execStmt(s, ins, a...); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := rowsDump(t, s, `PRAGMA foreign_key_check`); got != "" {
		t.Errorf("foreign_key_check: %q", got)
	}
}

// A change with an item cannot be deleted, and a group with items cannot be deleted
// while they stay.
func TestAttackGroupForeignKeys(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.InsertGroup(review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}, groupItems2())
	}); err != nil {
		t.Fatal(err)
	}
	if err := execStmt(s, `DELETE FROM changes WHERE id = ?`, chg1); err == nil {
		t.Error("a change with an item was deleted")
	}
	if err := execStmt(s, `DELETE FROM approval_groups WHERE id = ?`, string(grp1)); err == nil {
		t.Error("a group with items was deleted")
	}
	if got := rowsDump(t, s, `PRAGMA foreign_key_check`); got != "" {
		t.Errorf("foreign_key_check: %q", got)
	}
}

func TestAttackInsertGroupBounds(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	g := review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}
	// 11 items: refused (the domain's bound) before anything is written.
	var many []review.GroupItem
	for i := 1; i <= 11; i++ {
		many = append(many, review.GroupItem{N: i, Change: chg1, Kind: "merge_pr", Digest: dig1, HeadOID: "h"})
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertGroup(g, many) }); !errors.Is(err, review.ErrGroupTooMany) {
		t.Errorf("11 items: %v", err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertGroup(g, nil) }); !errors.Is(err, review.ErrGroupTooMany) {
		t.Errorf("no items: %v", err)
	}
	g.ID = "grp_AAAA"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertGroup(g, groupItems2()) }); !errors.Is(err, review.ErrBadGroupID) {
		t.Errorf("bad id: %v", err)
	}
	// The same group twice.
	g.ID = grp1
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertGroup(g, groupItems2()) }); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertGroup(g, groupItems2()) }); err == nil {
		t.Error("the same id twice")
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM approval_group_items`); got != "n=2|\n" {
		t.Errorf("items: %q", got)
	}
	// Exactly 10 items of 10 changes.
	s2 := groupStore(t)
	var ten []review.GroupItem
	if err := s2.Update(ctx, func(tx *Tx) error {
		for i := 1; i <= 10; i++ {
			id := "chg_01J00000000000000000" + string(rune('0'+i/10)) + string(rune('0'+i%10)) + "ZZZZ"
			if err := tx.InsertChange(sampleChange(id, "feat/z"+id)); err != nil {
				return err
			}
			ten = append(ten, review.GroupItem{N: i, Change: review.ChangeID(id), Kind: "merge_pr", Digest: dig1, HeadOID: "h"})
		}
		return tx.InsertGroup(review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}, ten)
	}); err != nil {
		t.Fatal(err)
	}
	var got []review.GroupItem
	if err := s2.View(ctx, func(tx *Tx) (err error) { got, err = tx.GroupItems(grp1); return }); err != nil || len(got) != 10 {
		t.Errorf("%d items, %v", len(got), err)
	}
}

// PruneGroups: the edges are exact (created before, not at), and what is left is whole.
func TestAttackPruneGroupsEdges(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	now := t0.Add(90 * 24 * time.Hour)
	day := 24 * time.Hour
	type c struct {
		name     string
		age      time.Duration
		done     bool // its item approved: not live
		discard  bool
		excluded bool
		pruned   bool
	}
	cases := []c{
		{"not live, 7d exactly", 7 * day, true, false, false, false},
		{"not live, 7d and 1 ns", 7*day + 1, true, false, false, true},
		{"not live, 7d less 1 ns", 7*day - 1, true, false, false, false},
		{"discarded, 7d and 1 ns", 7*day + 1, false, true, false, true},
		{"discarded, 7d exactly", 7 * day, false, true, false, false},
		{"discarded, 1d", day, false, true, false, false},
		{"excluded all, 7d and 1 ns", 7*day + 1, false, false, true, true},
		{"excluded all, 6d", 6 * day, false, false, true, false},
		{"live, 30d exactly", 30 * day, false, false, false, false},
		{"live, 30d and 1 ns", 30*day + 1, false, false, false, true},
		{"live, 29d", 29 * day, false, false, false, false},
		{"live, 8d", 8 * day, false, false, false, false},
		{"approved and discarded, 40d", 40 * day, true, true, false, true},
		{"discarded, 400d", 400 * day, false, true, false, true},
	}
	var ids []review.GroupID
	if err := s.Update(ctx, func(tx *Tx) error {
		for i, k := range cases {
			var seed [16]byte
			seed[0] = byte(i + 1)
			id := review.NewGroupID(seed)
			ids = append(ids, id)
			if err := tx.InsertGroup(review.Group{ID: id, CreatedBy: actor.AgentCLI, CreatedAt: now.Add(-k.age)},
				groupItems2()[:1]); err != nil {
				return err
			}
			if k.done {
				if err := tx.MarkGroupItemsApproved(id, []int{1}, []string{"a"}, now); err != nil {
					return err
				}
			}
			if k.excluded {
				if err := tx.SetGroupItemsExcluded(id, []int{1}, actor.UserTUI, now, true); err != nil {
					return err
				}
			}
			if k.discard {
				if err := tx.DiscardGroup(id, actor.UserWeb, now); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, k := range cases {
		if k.pruned {
			want++
		}
	}
	var n int
	if err := s.Update(ctx, func(tx *Tx) (err error) { n, err = tx.PruneGroups(now); return }); err != nil {
		t.Fatal(err)
	}
	if n != want {
		t.Errorf("pruned %d, want %d", n, want)
	}
	for i, k := range cases {
		left := rowsDump(t, s, `SELECT id FROM approval_groups WHERE id = ?`, string(ids[i])) != ""
		items := rowsDump(t, s, `SELECT group_id FROM approval_group_items WHERE group_id = ?`, string(ids[i])) != ""
		if left == k.pruned || items != left {
			t.Errorf("%s: group left %v, items left %v, want pruned %v", k.name, left, items, k.pruned)
		}
	}
	// Again: nothing more.
	if err := s.Update(ctx, func(tx *Tx) (err error) { n, err = tx.PruneGroups(now); return }); err != nil || n != 0 {
		t.Errorf("second prune = %d, %v", n, err)
	}
	// Far in the future everything goes, with the items, and the foreign keys hold.
	if err := s.Update(ctx, func(tx *Tx) (err error) { n, err = tx.PruneGroups(now.Add(1000 * day)); return }); err != nil || n != len(cases)-want {
		t.Errorf("last prune = %d, %v", n, err)
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM approval_group_items`); got != "n=0|\n" {
		t.Errorf("items left: %q", got)
	}
	if got := rowsDump(t, s, `PRAGMA foreign_key_check`); got != "" {
		t.Errorf("foreign_key_check: %q", got)
	}
}

// A group with one item waiting and one approved is live (not pruned at 8 days).
func TestAttackPruneKeepsAGroupWithAWaitingItem(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	now := t0.Add(60 * 24 * time.Hour)
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertGroup(review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: now.Add(-10 * 24 * time.Hour)}, groupItems2()); err != nil {
			return err
		}
		if err := tx.MarkGroupItemsApproved(grp1, []int{1}, []string{"a"}, now); err != nil {
			return err
		}
		n, err := tx.PruneGroups(now)
		if n != 0 {
			t.Errorf("pruned %d", n)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAttackMarkGroupItemsApproved(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.InsertGroup(review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}, groupItems2())
	}); err != nil {
		t.Fatal(err)
	}
	approved := func() string {
		return rowsDump(t, s, `SELECT n, ifnull(approval_id, '-') AS a, approved_at IS NOT NULL AS done FROM approval_group_items ORDER BY n`)
	}
	empty := approved()
	// More items than approvals: refused, written nothing.
	if err := s.Update(ctx, func(tx *Tx) error { return tx.MarkGroupItemsApproved(grp1, []int{1, 2}, []string{"a"}, t0) }); err == nil {
		t.Error("2 items, 1 approval")
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.MarkGroupItemsApproved(grp1, []int{1}, []string{"a", "b"}, t0) }); err == nil {
		t.Error("1 item, 2 approvals")
	}
	// An item that does not exist: ErrGroupChanged, and the first is not written either.
	err := s.Update(ctx, func(tx *Tx) error { return tx.MarkGroupItemsApproved(grp1, []int{1, 7}, []string{"a", "b"}, t0) })
	if !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("no item 7: %v", err)
	}
	// The same number twice.
	err = s.Update(ctx, func(tx *Tx) error { return tx.MarkGroupItemsApproved(grp1, []int{1, 1}, []string{"a", "b"}, t0) })
	if !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("1 twice: %v", err)
	}
	// An excluded item.
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.SetGroupItemsExcluded(grp1, []int{2}, actor.UserTUI, t0, true)
	}); err != nil {
		t.Fatal(err)
	}
	err = s.Update(ctx, func(tx *Tx) error { return tx.MarkGroupItemsApproved(grp1, []int{1, 2}, []string{"a", "b"}, t0) })
	if !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("excluded 2: %v", err)
	}
	if got := approved(); got != strings.Replace(empty, "n=2|", "n=2|", 1) {
		t.Errorf("a refused approval wrote:\n%s\nwas\n%s", got, empty)
	}
	// Another group's number.
	err = s.Update(ctx, func(tx *Tx) error { return tx.MarkGroupItemsApproved(grp2, []int{1}, []string{"a"}, t0) })
	if !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("no group: %v", err)
	}
	// None at all is nothing.
	if err := s.Update(ctx, func(tx *Tx) error { return tx.MarkGroupItemsApproved(grp1, nil, nil, t0) }); err != nil {
		t.Errorf("nothing: %v", err)
	}
	// An empty approval id is NULL (link_pr), and approved twice is refused.
	if err := s.Update(ctx, func(tx *Tx) error { return tx.MarkGroupItemsApproved(grp1, []int{1}, []string{""}, t0) }); err != nil {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT approval_id IS NULL AS n FROM approval_group_items WHERE n = 1`); got != "n=1|\n" {
		t.Errorf("approval id of link_pr: %q", got)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.MarkGroupItemsApproved(grp1, []int{1}, []string{"b"}, t0) }); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("approved twice: %v", err)
	}
}

func TestAttackSetGroupItemsExcluded(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertGroup(review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}, groupItems2()); err != nil {
			return err
		}
		return tx.InsertGroup(review.Group{ID: grp2, CreatedBy: actor.AgentCLI, CreatedAt: t0}, []review.GroupItem{
			{N: 1, Change: chg1, Kind: "merge_pr", Digest: dig1, HeadOID: "h"}})
	}); err != nil {
		t.Fatal(err)
	}
	state := func() string {
		return rowsDump(t, s, `SELECT group_id, n, excluded_at IS NOT NULL AS ex, ifnull(excluded_by, '-') AS by, approved_at IS NOT NULL AS ap
FROM approval_group_items ORDER BY group_id, n`)
	}
	before := state()
	do := func(ns []int, on bool, by actor.Actor) error {
		return s.Update(ctx, func(tx *Tx) error { return tx.SetGroupItemsExcluded(grp1, ns, by, t0, on) })
	}
	// None, and numbers that are not there: nothing happens.
	for _, ns := range [][]int{nil, {}, {0}, {11}, {-1}, {99, 100}} {
		if err := do(ns, true, actor.UserTUI); err != nil {
			t.Errorf("%v: %v", ns, err)
		}
	}
	if got := state(); got != before {
		t.Errorf("a number not there changed rows:\n%s", got)
	}
	// Only the group named, and the numbers named; a number twice is once.
	if err := do([]int{1, 1}, true, actor.UserWeb); err != nil {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT group_id, n, ifnull(excluded_by, '-') AS by FROM approval_group_items WHERE excluded_at IS NOT NULL`); got !=
		"group_id="+string(grp1)+"|n=1|by=user:web|\n" {
		t.Errorf("excluded:\n%s", got)
	}
	// Restored: the writer is gone too.
	if err := do([]int{1}, false, actor.UserTUI); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != before {
		t.Errorf("restored:\n%s\nwas\n%s", got, before)
	}
	// Approved: neither excluded nor restored.
	if err := s.Update(ctx, func(tx *Tx) error { return tx.MarkGroupItemsApproved(grp1, []int{2}, []string{"a"}, t0) }); err != nil {
		t.Fatal(err)
	}
	mid := state()
	if err := do([]int{2}, true, actor.UserTUI); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != mid {
		t.Errorf("an approved item was excluded:\n%s\nwas\n%s", got, mid)
	}
	if err := do([]int{2}, false, actor.UserTUI); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != mid {
		t.Errorf("an approved item moved:\n%s\nwas\n%s", got, mid)
	}
	// An excluded item stays excluded when it is excluded again (the first writer kept or
	// the second: it is excluded by a user either way).
	if err := do([]int{1}, true, actor.UserTUI); err != nil {
		t.Fatal(err)
	}
	if err := do([]int{1}, true, actor.UserWeb); err != nil {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM approval_group_items WHERE excluded_by LIKE 'user:%'`); got != "n=1|\n" {
		t.Errorf("excluded: %q", got)
	}
	// The other group's item of the same change is not touched.
	if got := rowsDump(t, s, `SELECT excluded_at IS NOT NULL AS ex FROM approval_group_items WHERE group_id = ?`, string(grp2)); got != "ex=0|\n" {
		t.Errorf("group 2: %q", got)
	}
}

func TestAttackReapproveGroupItem(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	if err := s.Update(ctx, func(tx *Tx) error {
		items := []review.GroupItem{
			{N: 1, Change: chg1, Kind: "merge_pr", Digest: dig1, HeadOID: "h"},
			{N: 2, Change: chg2, Kind: "merge_pr", Digest: dig1, HeadOID: "h"},
		}
		if err := tx.InsertGroup(review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}, items); err != nil {
			return err
		}
		if err := tx.InsertGroup(review.Group{ID: grp2, CreatedBy: actor.AgentCLI, CreatedAt: t0}, []review.GroupItem{
			{N: 1, Change: chg1, Kind: "respond_pr", Digest: dig1, HeadOID: "h"}}); err != nil {
			return err
		}
		return tx.MarkGroupItemsApproved(grp1, []int{1, 2}, []string{"old1", "old2"}, t0)
	}); err != nil {
		t.Fatal(err)
	}
	ids := func() string {
		return rowsDump(t, s, `SELECT group_id, n, ifnull(approval_id, '-') AS a FROM approval_group_items ORDER BY group_id, n`)
	}
	re := func(c review.ChangeID, kind, id string) {
		t.Helper()
		if err := s.Update(ctx, func(tx *Tx) error { return tx.ReapproveGroupItem(c, kind, id) }); err != nil {
			t.Fatal(err)
		}
	}
	// Another kind, or a change not in a group: no row.
	re(chg1, "edit_pr", "new")
	re("chg_01J0000000000000000000ZZZZ", "merge_pr", "new")
	// Not approved yet (group 2's item waits): not touched.
	re(chg1, "respond_pr", "new")
	if got := ids(); !strings.Contains(got, "a=old1|") || !strings.Contains(got, "a=old2|") || strings.Contains(got, "new") {
		t.Errorf("touched what it should not:\n%s", got)
	}
	// The item of that change and kind.
	re(chg1, "merge_pr", "new1")
	if got := ids(); !strings.Contains(got, "n=1|a=new1|") || !strings.Contains(got, "a=old2|") {
		t.Errorf("reapproved:\n%s", got)
	}
	// Excluded: not touched (an item approved cannot be excluded by the store, so a
	// rewritten row), and in a discarded group.
	rewrite(t, s, `UPDATE approval_group_items SET excluded_at = 'x', excluded_by = 'user:tui' WHERE group_id = '`+string(grp1)+`' AND n = 2`)
	re(chg2, "merge_pr", "new2")
	if got := ids(); !strings.Contains(got, "a=old2|") {
		t.Errorf("an excluded item was pointed at a new approval:\n%s", got)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DiscardGroup(grp1, actor.UserTUI, t0) }); err != nil {
		t.Fatal(err)
	}
	re(chg1, "merge_pr", "new3")
	if got := ids(); !strings.Contains(got, "a=new1|") || strings.Contains(got, "new3") {
		t.Errorf("a discarded group's item was pointed at a new approval:\n%s", got)
	}
}

// DiscardGroup keeps the first discard; BumpGroupRev of nothing is not found.
func TestAttackDiscardAndBump(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.InsertGroup(review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}, groupItems2())
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DiscardGroup(grp1, actor.UserTUI, t0) }); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DiscardGroup(grp1, actor.UserWeb, t0.Add(time.Hour)) }); err != nil {
		t.Fatal(err)
	}
	var g review.Group
	if err := s.View(ctx, func(tx *Tx) (err error) { g, _, err = tx.Group(grp1); return }); err != nil {
		t.Fatal(err)
	}
	if !g.Discarded() || g.DiscardedBy != actor.UserTUI || !g.DiscardedAt.Equal(t0) {
		t.Errorf("group = %+v", g)
	}
	// Discarding what is not there is nothing; bumping it is not found.
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DiscardGroup(grp2, actor.UserTUI, t0) }); err != nil {
		t.Errorf("discard nothing: %v", err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.BumpGroupRev(grp2) }); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("bump nothing: %v", err)
	}
	// A discarded group is not live, and its items are not live for the change.
	var n int
	var live []review.GroupItem
	if err := s.View(ctx, func(tx *Tx) (err error) {
		if n, err = tx.CountLiveGroups(); err != nil {
			return err
		}
		live, err = tx.LiveGroupItemsFor(chg1)
		return err
	}); err != nil || n != 0 || len(live) != 0 {
		t.Errorf("live = %d %v, %v", n, live, err)
	}
	// rev stops at the bound the CHECK holds.
	if err := execStmt(s, `UPDATE approval_groups SET rev = 1000000`); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.BumpGroupRev(grp1) }); err == nil {
		t.Error("rev past its bound")
	}
}

// LiveGroupItemsFor: the newest group's first, the same change in two groups, a closed
// group left out.
func TestAttackLiveGroupItemsOrder(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	one := func(n int) []review.GroupItem {
		return []review.GroupItem{{N: n, Change: chg1, Kind: "merge_pr", Digest: dig1, HeadOID: "h"}}
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertGroup(review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}, one(1)); err != nil {
			return err
		}
		if err := tx.InsertGroup(review.Group{ID: grp2, CreatedBy: actor.AgentCLI, CreatedAt: t0.Add(time.Minute)}, one(3)); err != nil {
			return err
		}
		return tx.InsertGroup(review.Group{ID: "grp_cccccccccccccccccccc", CreatedBy: actor.AgentCLI, CreatedAt: t0.Add(2 * time.Minute)}, one(2))
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DiscardGroup("grp_cccccccccccccccccccc", actor.UserTUI, t0) }); err != nil {
		t.Fatal(err)
	}
	var live []review.GroupItem
	var n int
	if err := s.View(ctx, func(tx *Tx) (err error) {
		if live, err = tx.LiveGroupItemsFor(chg1); err != nil {
			return err
		}
		n, err = tx.CountLiveGroups()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(live) != 2 || live[0].GroupID != grp2 || live[1].GroupID != grp1 || n != 2 {
		t.Errorf("live = %+v, count %d", live, n)
	}
}

// Rows written in another form (the CHECKs off, a sandbox writing .git) are read without
// breaking and are left out, and what is read has no escape.
func TestAttackReadingRewrittenGroups(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertGroup(review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}, groupItems2()); err != nil {
			return err
		}
		return tx.InsertGroup(review.Group{ID: grp2, CreatedBy: actor.AgentCLI, CreatedAt: t0}, []review.GroupItem{
			{N: 1, Change: chg1, Kind: "link_pr", Digest: dig1, HeadOID: "h"}})
	}); err != nil {
		t.Fatal(err)
	}
	rewrite(t, s,
		`UPDATE approval_groups SET reason = 'a'||char(27)||'[2J'||char(13)||'b'||char(8238)||'c' WHERE id = '`+string(grp1)+`'`,
		`UPDATE approval_groups SET created_by = 'user:tui' WHERE id = '`+string(grp2)+`'`,
		`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label) VALUES
  ('`+string(grp1)+`', 3, 'chg_01J0000000000000000000A001', 'push_branch', 'x', 'h', NULL),
  ('`+string(grp1)+`', 4, 'not an id', 'merge_pr', 'x', 'h', NULL),
  ('`+string(grp1)+`', 5, 'chg_01J0000000000000000000A002', 'merge_pr', 'x', 'h', 'a b'),
  ('`+string(grp1)+`', 0, 'chg_01J0000000000000000000A003', 'merge_pr', 'x', 'h', NULL),
  ('`+string(grp1)+`', 11, 'chg_01J0000000000000000000A004', 'merge_pr', 'x', 'h', NULL),
  ('`+string(grp1)+`', 6, 'chg_01J0000000000000000000A005', 'merge_pr', 'x', 'h', char(27)||'[31m')`,
		`INSERT INTO approval_groups (id, created_by, created_at) VALUES ('GRP_x', 'agent:cli', 'x')`,
		`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid) VALUES ('GRP_x', 1, 'chg_01J0000000000000000000A006', 'merge_pr', 'x', 'h')`,
		`UPDATE approval_group_items SET excluded_at = 'not a time', approved_at = 'nor this' WHERE group_id = '`+string(grp1)+`' AND n = 2`,
		`UPDATE approval_groups SET discarded_at = 'garbage' WHERE id = '`+string(grp2)+`'`,
	)
	var g review.Group
	var ok bool
	var items []review.GroupItem
	var live []review.GroupItem
	if err := s.View(ctx, func(tx *Tx) (err error) {
		if g, ok, err = tx.Group(grp1); err != nil {
			return err
		}
		if items, err = tx.GroupItems(grp1); err != nil {
			return err
		}
		live, err = tx.LiveGroupItemsFor(chg1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !ok || strings.ContainsRune(g.Reason, 0x1b) || strings.ContainsRune(g.Reason, '\r') || strings.ContainsRune(g.Reason, 0x202e) {
		t.Errorf("reason = %q", g.Reason)
	}
	if len(items) != 2 || items[0].N != 1 || items[1].N != 2 {
		t.Errorf("items = %+v", items)
	}
	// An item with a time that is not one is excluded and approved, not waiting.
	if len(items) == 2 && (!items[1].Excluded() || !items[1].Approved() || items[1].Waits()) {
		t.Errorf("item 2 = %+v", items[1])
	}
	for _, it := range live {
		if it.N != 1 {
			t.Errorf("live = %+v", live)
		}
	}
	// A group written by a user is not read as an agent's; one of a bad id is none.
	if err := s.View(ctx, func(tx *Tx) error {
		if _, ok, err := tx.Group(grp2); err != nil || ok {
			t.Errorf("a user's group: %v, %v", ok, err)
		}
		if _, ok, err := tx.Group("GRP_x"); err != nil || ok {
			t.Errorf("bad id: %v, %v", ok, err)
		}
		if _, ok, err := tx.Group("grp_zzzzzzzzzzzzzzzzzzzz"); err != nil || ok {
			t.Errorf("none: %v, %v", ok, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// ReadOnly.ApprovalCandidates over rewritten groups: nothing breaks, and nothing of a form
// not an agent's group is listed.
func TestAttackApprovalCandidatesRewrittenGroups(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := time.Now().UTC()
	at := fmtTime(now)
	rawExecOne(t, c,
		change+`('`+apC1+`','mine','main','feat/a','o','o','h1','user',1,'published','A','agent:cli','`+at+`','`+at+`')`,
		`INSERT INTO approval_groups (id, reason, created_by, created_at) VALUES
  ('grp_aaaaaaaaaaaaaaaaaaaa', 'a'||char(27)||'[2J'||char(13)||'b'||char(8238), 'agent:cli', '`+at+`')`,
		`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid) VALUES
  ('grp_aaaaaaaaaaaaaaaaaaaa', 1, '`+apC1+`', 'merge_pr', '`+dig1+`', 'h1')`,
		`PRAGMA ignore_check_constraints = ON`,
		// A user's group and one whose writer is not text, a time that is not one, a
		// reason of 20000 characters, an item whose number is text, a group of no valid item.
		`INSERT INTO approval_groups (id, reason, created_by, created_at) VALUES
  ('grp_bbbbbbbbbbbbbbbbbbbb', NULL, 'user:tui', '`+at+`'),
  ('grp_cccccccccccccccccccc', replace(hex(zeroblob(10000)), '0', 'あ'), 'agent:cli', 'not a time'),
  ('grp_dddddddddddddddddddd', NULL, 'agent:cli', '`+at+`')`,
		`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid) VALUES
  ('grp_bbbbbbbbbbbbbbbbbbbb', 1, '`+apC1+`', 'merge_pr', 'x', 'h1'),
  ('grp_cccccccccccccccccccc', 1, '`+apC1+`', 'merge_pr', 'x', 'h1'),
  ('grp_cccccccccccccccccccc', '2', 'chg_01J00000000000000000000AP7', 'edit_pr', 'x', 'h1'),
  ('grp_cccccccccccccccccccc', 'x', 'chg_01J00000000000000000000AP8', 'edit_pr', 'x', 'h1'),
  ('grp_dddddddddddddddddddd', 1, 'bad', 'merge_pr', 'x', 'h1'),
  ('grp_dddddddddddddddddddd', 2, '`+apC1+`', 'bad', 'x', 'h1')`,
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
	for _, g := range got.Groups {
		if !strings.HasPrefix(g.CreatedBy, "agent:") {
			t.Errorf("a group written by %q is listed", g.CreatedBy)
		}
		if g.ID == "grp_dddddddddddddddddddd" && len(g.Items) != 0 {
			t.Errorf("items of no valid form: %+v", g.Items)
		}
		if len([]rune(g.Reason)) > review.MaxStoredReason || strings.ContainsAny(g.Reason, "\x1b\r‮") {
			t.Errorf("reason of %d characters: %q", len([]rune(g.Reason)), g.Reason[:min(len(g.Reason), 20)])
		}
		for _, it := range g.Items {
			if it.N < 1 || it.N > review.MaxGroupItems {
				t.Errorf("item %+v", it)
			}
		}
	}
}
