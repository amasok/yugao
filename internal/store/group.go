package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// An agent's groups of approvals (approval_groups, approval_group_items: #213,
// openspec/changes/archive/2026-12-19-approval-groups design-store.md 1 章). Anyone who can write the .git
// directory can write them: a row read is checked (its id, number, change, kind and label
// of their form) and one not of its form is left out, never trusted. What is approved is
// still what the user approves on the screens, each bound to its contents' digest.

// The ages past which PruneGroups deletes a group (design-store.md 1 章).
const (
	groupPruneDead = 7 * 24 * time.Hour  // discarded, or no item waits
	groupPruneLive = 30 * 24 * time.Hour // any
)

// groupItemCols are the columns of an item read, in groupItemOf's order.
const groupItemCols = `i.group_id, i.n, i.change_id, i.kind, i.digest, i.head_oid, ifnull(i.label, ''),
  ifnull(i.excluded_at, ''), ifnull(i.excluded_by, ''), ifnull(i.approved_at, ''), ifnull(i.approval_id, '')`

// liveItem is an item that waits in its group (neither excluded nor approved).
const liveItem = `i.excluded_at IS NULL AND i.approved_at IS NULL`

// groupItemOf scans an item; ok false for a row not of its form.
func groupItemOf(rows *sql.Rows) (review.GroupItem, bool, error) {
	var it review.GroupItem
	var gid, chg, excludedAt, excludedBy, approvedAt string
	var n int64
	if err := rows.Scan(&gid, &n, &chg, &it.Kind, &it.Digest, &it.HeadOID, &it.Label, &excludedAt, &excludedBy,
		&approvedAt, &it.ApprovalID); err != nil {
		return it, false, err
	}
	id, err := review.ParseGroupID(gid)
	if err != nil || n < 1 || n > review.MaxGroupItems || !review.ValidGroupKind(it.Kind) || !review.ValidGroupLabel(it.Label) {
		return it, false, nil
	}
	if it.Change, err = review.ParseChangeID(chg); err != nil {
		return it, false, nil
	}
	it.GroupID, it.N = id, int(n)
	it.ExcludedBy = actor.Actor(excludedBy)
	if excludedAt != "" {
		it.ExcludedAt = parseTime(excludedAt)
		if it.ExcludedAt.IsZero() {
			it.ExcludedAt = time.Unix(0, 0).UTC() // excluded, its time not read
		}
	}
	if approvedAt != "" {
		it.ApprovedAt = parseTime(approvedAt)
		if it.ApprovedAt.IsZero() {
			it.ApprovedAt = time.Unix(0, 0).UTC()
		}
	}
	return it, true, nil
}

// groupItems reads the items of query q (selecting groupItemCols), those not of their
// form left out.
func (t *ReadTx) groupItems(q string, args ...any) ([]review.GroupItem, error) {
	rows, err := t.tx.QueryContext(t.ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.GroupItem
	for rows.Next() {
		it, ok, err := groupItemOf(rows)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, it)
		}
	}
	return out, rows.Err()
}

// Group is group id (false when there is none, or its row is not of its form).
func (t *ReadTx) Group(id review.GroupID) (review.Group, bool, error) {
	var g review.Group
	var gid, by, createdAt, discardedAt, discardedBy, lane string
	var reason sql.NullString
	var rev int64
	err := t.tx.QueryRowContext(t.ctx, `SELECT id, reason, created_by, created_at, rev, ifnull(discarded_at, ''),
  ifnull(discarded_by, ''), lane FROM approval_groups WHERE id = ?`, string(id)).
		Scan(&gid, &reason, &by, &createdAt, &rev, &discardedAt, &discardedBy, &lane)
	if errors.Is(err, sql.ErrNoRows) {
		return g, false, nil
	}
	if err != nil {
		return g, false, err
	}
	if g.ID, err = review.ParseGroupID(gid); err != nil || !actor.Actor(by).IsAgent() {
		return review.Group{}, false, nil
	}
	g.Reason, g.CreatedBy, g.CreatedAt, g.Rev = reason.String, actor.Actor(by), parseTime(createdAt), int(rev)
	g.Lane = review.LaneOf(lane)
	if discardedAt != "" {
		g.DiscardedAt, g.DiscardedBy = parseTime(discardedAt), actor.Actor(discardedBy)
		if g.DiscardedAt.IsZero() {
			g.DiscardedAt = time.Unix(0, 0).UTC()
		}
	}
	return g, true, nil
}

// GroupItems are group id's items in their order (those not of their form left out).
func (t *ReadTx) GroupItems(id review.GroupID) ([]review.GroupItem, error) {
	return t.groupItems(`SELECT `+groupItemCols+` FROM approval_group_items i WHERE i.group_id = ? ORDER BY i.n LIMIT ?`,
		string(id), review.MaxGroupItems)
}

// LiveGroupItemsFor are the items of change id that wait in a group not discarded
// (neither excluded nor approved), the newest group's first.
func (t *ReadTx) LiveGroupItemsFor(id review.ChangeID) ([]review.GroupItem, error) {
	return t.groupItems(`SELECT `+groupItemCols+` FROM approval_group_items i JOIN approval_groups g ON g.id = i.group_id
WHERE i.change_id = ? AND g.discarded_at IS NULL AND `+liveItem+`
ORDER BY g.created_at DESC, g.id DESC, i.n LIMIT ?`, string(id), review.MaxLiveGroups*review.MaxGroupItems)
}

// ListedGroups are the groups the list of approvals shows (listedGroup: not discarded,
// with an item that waits or that was approved and is not finished), the newest first, at
// most review.MaxLiveGroups. Those whose id is not of its form are left out.
func (t *ReadTx) ListedGroups() ([]review.GroupID, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT g.id FROM approval_groups g WHERE `+listedGroup+`
ORDER BY g.created_at DESC, g.id DESC LIMIT ?`, review.MaxLiveGroups)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.GroupID
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if gid, err := review.ParseGroupID(id); err == nil {
			out = append(out, gid)
		}
	}
	return out, rows.Err()
}

// liveGroup is a group that is live (design-store.md 1 章): not discarded, with an item
// neither excluded nor approved.
const liveGroup = `g.discarded_at IS NULL AND EXISTS (SELECT 1 FROM approval_group_items i
  WHERE i.group_id = g.id AND ` + liveItem + `)`

// CountLiveGroups is how many groups are live.
func (t *ReadTx) CountLiveGroups() (int, error) {
	var n int
	err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM approval_groups g WHERE `+liveGroup).Scan(&n)
	return n, err
}

// InsertGroup writes group g and its items (a new group: rev 0, none excluded nor
// approved).
func (t *Tx) InsertGroup(g review.Group, items []review.GroupItem) error {
	if !review.ValidGroupID(string(g.ID)) {
		return review.ErrBadGroupID
	}
	if len(items) == 0 || len(items) > review.MaxGroupItems {
		return review.ErrGroupTooMany
	}
	if g.Lane != "" && !review.ValidLane(string(g.Lane)) {
		return review.ErrBadLane
	}
	if _, err := t.tx.ExecContext(t.ctx, `INSERT INTO approval_groups (id, reason, created_by, created_at, lane) VALUES (?,?,?,?,?)`,
		string(g.ID), nullStr(g.Reason), string(g.CreatedBy), fmtTime(g.CreatedAt), string(g.Lane)); err != nil {
		return err
	}
	for _, it := range items {
		if _, err := t.tx.ExecContext(t.ctx, `INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label)
  VALUES (?,?,?,?,?,?,?)`, string(g.ID), it.N, string(it.Change), it.Kind, it.Digest, it.HeadOID, nullStr(it.Label)); err != nil {
			return err
		}
	}
	return nil
}

// marks is "?, ?, …" of n.
func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?, ", n), ", ") }

// SetGroupItemsExcluded excludes (on) or restores (not on) group id's items ns that are not
// approved, by by at at.
func (t *Tx) SetGroupItemsExcluded(id review.GroupID, ns []int, by actor.Actor, at time.Time, on bool) error {
	if len(ns) == 0 {
		return nil
	}
	args := []any{nil, nil, string(id)}
	if on {
		args[0], args[1] = fmtTime(at), string(by)
	}
	for _, n := range ns {
		args = append(args, n)
	}
	_, err := t.tx.ExecContext(t.ctx, `UPDATE approval_group_items SET excluded_at = ?, excluded_by = ?
WHERE group_id = ? AND approved_at IS NULL AND n IN (`+marks(len(ns))+`)`, args...)
	return err
}

// DiscardGroup marks group id discarded by by at at (nothing when it was already).
func (t *Tx) DiscardGroup(id review.GroupID, by actor.Actor, at time.Time) error {
	_, err := t.tx.ExecContext(t.ctx, `UPDATE approval_groups SET discarded_at = ?, discarded_by = ?
WHERE id = ? AND discarded_at IS NULL`, fmtTime(at), string(by), string(id))
	return err
}

// BumpGroupRev adds one to group id's rev; review.ErrNotFound when there is no group id.
func (t *Tx) BumpGroupRev(id review.GroupID) error {
	r, err := t.tx.ExecContext(t.ctx, `UPDATE approval_groups SET rev = rev + 1 WHERE id = ?`, string(id))
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return review.ErrNotFound
	}
	return nil
}

// MarkGroupItemsApproved writes that group id's items ns were approved at at, each by the
// approval of the same place in approvalIDs ("" for none: link_pr).
func (t *Tx) MarkGroupItemsApproved(id review.GroupID, ns []int, approvalIDs []string, at time.Time) error {
	if len(ns) != len(approvalIDs) {
		return fmt.Errorf("store: %d items and %d approvals", len(ns), len(approvalIDs))
	}
	for i, n := range ns {
		r, err := t.tx.ExecContext(t.ctx, `UPDATE approval_group_items SET approved_at = ?, approval_id = ?
WHERE group_id = ? AND n = ? AND excluded_at IS NULL AND approved_at IS NULL`, fmtTime(at), nullStr(approvalIDs[i]), string(id), n)
		if err != nil {
			return err
		}
		if c, err := r.RowsAffected(); err != nil {
			return err
		} else if c != 1 {
			return review.ErrGroupChanged
		}
	}
	return nil
}

// ReapproveGroupItem points the approved items of change id and kind (not excluded, in a
// group not discarded) at approval approvalID: the screen approved again alone
// (design-approve.md 4 章).
func (t *Tx) ReapproveGroupItem(id review.ChangeID, kind, approvalID string) error {
	_, err := t.tx.ExecContext(t.ctx, `UPDATE approval_group_items SET approval_id = ?
WHERE change_id = ? AND kind = ? AND approved_at IS NOT NULL AND excluded_at IS NULL
  AND group_id IN (SELECT id FROM approval_groups WHERE discarded_at IS NULL)`, nullStr(approvalID), string(id), kind)
	return err
}

// PruneGroups deletes, with their items, the groups discarded or not live made more than 7
// days before now, and any made more than 30 days before (design-store.md 1 章); how many.
func (t *Tx) PruneGroups(now time.Time) (int, error) {
	dead, old := fmtTime(now.Add(-groupPruneDead)), fmtTime(now.Add(-groupPruneLive))
	const which = `SELECT g.id FROM approval_groups g WHERE g.created_at < ?2 OR (g.created_at < ?1 AND NOT (` + liveGroup + `))`
	if _, err := t.tx.ExecContext(t.ctx, `DELETE FROM approval_group_items WHERE group_id IN (`+which+`)`, dead, old); err != nil {
		return 0, err
	}
	r, err := t.tx.ExecContext(t.ctx, `DELETE FROM approval_groups WHERE id IN (`+which+`)`, dead, old)
	if err != nil {
		return 0, err
	}
	n, err := r.RowsAffected()
	return int(n), err
}
