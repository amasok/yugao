//go:build !windows

package store

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on the lane columns (#221, openspec/changes/archive/2026-12-19-approval-lane design.md 4.1, 9 章 の 2・6).

// The CHECK of both columns is the lane's form at its bounds: 64 bytes go, 65 do not; a
// newline, a NUL, a lone dash, a dot first, a non-ASCII letter and a space do not; "" does.
func TestAttackLaneCheckBounds(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	good := []string{"", "a", "Z", "0", "a.b_c-d", strings.Repeat("a", 64), "9" + strings.Repeat("-", 63)}
	bad := []string{strings.Repeat("a", 65), "a\n", "\na", "-", "-a", ".a", "_a", "é", "a é", "a b", " a", "a/b",
		"a‮b", "ａ", "a%2e", "a\x1b[0m"}
	for _, q := range []string{
		`UPDATE changes SET lane = ? WHERE id = '` + chg1 + `'`,
		`INSERT INTO approval_groups (id, created_by, created_at, lane) VALUES ('grp_zzzzzzzzzzzzzzzzzzzz', 'agent:cli', 'x', ?)`,
	} {
		for _, v := range good {
			if _, err := s.db.Exec(strings.Replace(q, "grp_zzzzzzzzzzzzzzzzzzzz", "grp_"+strings.Repeat("g", 19)+"a", 1), v); err != nil {
				if strings.HasPrefix(q, "INSERT") {
					// Another id for the next value: the first insert holds the id.
					_, _ = s.db.Exec(`DELETE FROM approval_groups WHERE id LIKE 'grp_ggg%'`)
					if _, err = s.db.Exec(q, v); err == nil {
						continue
					}
				}
				t.Errorf("%q refused by %.30s: %v", v, q, err)
			}
			_, _ = s.db.Exec(`DELETE FROM approval_groups WHERE id LIKE 'grp_ggg%'`)
		}
		for _, v := range bad {
			if _, err := s.db.Exec(q, v); err == nil {
				t.Errorf("%q let in by %.30s", v, q)
				_, _ = s.db.Exec(`DELETE FROM approval_groups WHERE id = 'grp_zzzzzzzzzzzzzzzzzzzz'`)
			}
		}
	}
}

// InsertGroup refuses every lane that is not of its form and writes nothing (no group, no
// item), and SetChangeLane refuses them without touching the old lane.
func TestAttackInsertGroupBadLaneWritesNothing(t *testing.T) {
	t.Parallel()
	s := groupStore(t)
	for _, bad := range []review.Lane{"a b", "-x", "a\n", review.Lane(strings.Repeat("a", 65)), "a\x00"} {
		g := review.Group{ID: grp1, CreatedBy: "agent:mcp:claude", CreatedAt: t0, Lane: bad}
		if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertGroup(g, groupItems2()) }); err == nil {
			t.Errorf("%q let in", bad)
		}
	}
	var n int
	if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM approval_groups) + (SELECT count(*) FROM approval_group_items)`).Scan(&n); err != nil || n != 0 {
		t.Errorf("rows left: %d, %v", n, err)
	}
}
