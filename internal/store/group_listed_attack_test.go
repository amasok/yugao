//go:build !windows

package store

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// ReadTx.ListedGroups pushed at (#213 stage 4): which groups the page's list shows.

func listedIDs(t *testing.T, s *Store) []review.GroupID {
	t.Helper()
	var ids []review.GroupID
	if err := s.View(ctx, func(tx *Tx) (err error) {
		ids, err = tx.ListedGroups()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestAttackListedGroups(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	if got := listedIDs(t, s); len(got) != 0 {
		t.Fatalf("empty store lists %v", got)
	}
	const grp3, grp4 = review.GroupID("grp_cccccccccccccccccccc"), review.GroupID("grp_dddddddddddddddddddd")
	one := func(kind string) []review.GroupItem {
		return []review.GroupItem{{N: 1, Change: chg1, Kind: kind, Digest: dig1, HeadOID: "h"}}
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		// Same created_at: the larger id first.
		for i, g := range []review.GroupID{grp1, grp2, grp3, grp4} {
			if err := tx.InsertGroup(review.Group{ID: g, CreatedBy: actor.AgentCLI, CreatedAt: t0.Add(time.Duration(i/2) * time.Minute)}, one("respond_pr")); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := listedIDs(t, s), []review.GroupID{grp4, grp3, grp2, grp1}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	// Discarded: gone. All items excluded: gone. A link_pr item approved: gone.
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.DiscardGroup(grp4, actor.UserTUI, t0); err != nil {
			return err
		}
		if err := tx.SetGroupItemsExcluded(grp3, []int{1}, actor.UserTUI, t0, true); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := listedIDs(t, s), []review.GroupID{grp2, grp1}; !slices.Equal(got, want) {
		t.Fatalf("after discard/exclude = %v, want %v", got, want)
	}
	// Restored: back.
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.SetGroupItemsExcluded(grp3, []int{1}, actor.UserTUI, t0, false)
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := listedIDs(t, s), []review.GroupID{grp3, grp2, grp1}; !slices.Equal(got, want) {
		t.Fatalf("after restore = %v, want %v", got, want)
	}
	// An approved item with no operation left to send (approved, no outbox row): the group
	// of it alone is not listed; with a waiting one beside it, it is.
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.MarkGroupItemsApproved(grp1, []int{1}, []string{"a"}, t0)
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := listedIDs(t, s), []review.GroupID{grp3, grp2}; !slices.Equal(got, want) {
		t.Fatalf("after approval = %v, want %v", got, want)
	}
}

func TestAttackListedGroupsCapAndWaitingBeside(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	// A group of 2 items, one approved (no ops), one waiting: listed.
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.InsertGroup(review.Group{ID: grp1, CreatedBy: actor.AgentCLI, CreatedAt: t0}, groupItems2())
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.MarkGroupItemsApproved(grp1, []int{1}, []string{"a"}, t0)
	}); err != nil {
		t.Fatal(err)
	}
	if got := listedIDs(t, s); !slices.Equal(got, []review.GroupID{grp1}) {
		t.Fatalf("one waiting beside an approved = %v", got)
	}
	// Many more than the bound: at most MaxLiveGroups, the newest.
	rows := []string{}
	for i := 0; i < review.MaxLiveGroups+20; i++ {
		rows = append(rows, fmt.Sprintf(`INSERT INTO approval_groups (id, reason, created_by, created_at, rev) VALUES ('grp_%s', NULL, 'agent:cli', '2026-12-%02dT00:00:00Z', 0)`, pad20(i), 2+i%20))
		rows = append(rows, fmt.Sprintf(`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid) VALUES ('grp_%s', 1, '%s', 'respond_pr', '%s', 'h')`, pad20(i), chg1, dig1))
	}
	rewrite(t, s, rows...)
	got := listedIDs(t, s)
	if len(got) != review.MaxLiveGroups {
		t.Fatalf("listed %d, want %d", len(got), review.MaxLiveGroups)
	}
}

// pad20 is i as 20 characters of the group id's alphabet.
func pad20(i int) string {
	b := []byte("aaaaaaaaaaaaaaaaaaaa")
	b[17] = 'b' // not the id of grp1
	b[18] = "abcdefghij"[(i/10)%10]
	b[19] = "abcdefghij"[i%10]
	return string(b)
}
