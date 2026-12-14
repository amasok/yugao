package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/amasok/yugao/internal/domain/review"
)

// approvalColumns are the tables and columns ApprovalCandidates reads.
var approvalColumns = map[string][]string{
	"repo_meta":    {"id", "owner", "name"},
	"changes":      {"id", "role", "state", "turn", "head_oid", "title", "body", "created_by", "created_at"},
	"rounds":       {"change_id", "number", "handed_off_at", "closed_by"},
	"outbox":       {"change_id", "approval_id", "approval_kind", "seq", "state", "created_at"},
	"pr_snapshots": {"change_id", "state", "head_oid", "synced_at"},
}

// ApprovalCandidates reads what the list of approvals needs of the store
// (openspec/changes/approval-list design.md 3 章), in one read transaction of at most
// CrossTimeout, checked as CrossSummary checks it (the version, no views or triggers, the
// tables and columns read): the live changes, one's own and other people's, the longest
// waiting first (the open round's hand-off, else when the change was made), at most max
// of them, and how many more there are; with each, the values its screens are judged on
// (approval show's store stage) and nothing else. No body is read whole (the first line
// stands in for an empty title, cut in the SQL), no thread, no comment. A change whose id
// is not of the form of one is ErrShape.
func (r *ReadOnly) ApprovalCandidates(ctx context.Context, max int) (review.ApprovalCandidates, error) {
	if max < 1 || max > review.MaxApprovalCandidates {
		max = review.MaxApprovalCandidates
	}
	ctx, cancel := r.o.withDeadline(ctx, CrossTimeout)
	defer cancel()
	out, err := r.approvalCandidates(ctx, max)
	if err != nil && ctx.Err() != nil {
		return review.ApprovalCandidates{}, ErrTimeout
	}
	var ve *VersionError
	if err != nil && !errors.As(err, &ve) && !errors.Is(err, ErrShape) {
		err = openErr(err)
	}
	if err != nil {
		return review.ApprovalCandidates{}, err
	}
	return out, nil
}

func (r *ReadOnly) approvalCandidates(ctx context.Context, max int) (review.ApprovalCandidates, error) {
	var out review.ApprovalCandidates
	tx, err := r.conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var v int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return out, err
	}
	if err := noViewsOrTriggers(ctx, tx); err != nil {
		return out, err
	}
	if v != len(migrations) {
		return out, &VersionError{Have: v, Want: len(migrations)}
	}
	for table, cols := range approvalColumns {
		if err := hasColumns(ctx, tx, table, cols); err != nil {
			return out, err
		}
	}
	err = tx.QueryRowContext(ctx, `SELECT `+txt("owner", "256")+`, `+txt("name", "256")+` FROM repo_meta WHERE id = 1`).
		Scan(&out.Owner, &out.Name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}

	// The title, else the first line of the body: the body is cut before it is looked at.
	const body = `substr(CAST(c.body AS TEXT), 1, 1024)`
	title := `ifnull(substr(CASE WHEN ifnull(CAST(c.title AS TEXT), '') <> '' THEN CAST(c.title AS TEXT)
  ELSE substr(` + body + `, 1, CASE WHEN instr(` + body + `, char(10)) > 0 THEN instr(` + body + `, char(10)) - 1 ELSE 1024 END) END, 1, ?1), '')`
	rows, err := tx.QueryContext(ctx, `SELECT `+txt("c.id", "64")+`, `+txt("c.role", "16")+`, `+txt("c.state", "16")+`, `+txt("c.turn", "16")+`,
  `+txt("c.head_oid", "64")+`, `+title+`, `+txt("c.created_by", "256")+`, `+txt("c.created_at", "64")+`,
  ifnull((SELECT substr(CAST(r.handed_off_at AS TEXT), 1, 64) FROM rounds r
    WHERE r.change_id = c.id AND r.closed_by IS NULL ORDER BY r.number DESC LIMIT 1), '') AS handed
FROM changes c WHERE c.role IN ('mine', 'theirs') AND c.state IN ('open', 'published')
ORDER BY CASE WHEN handed <> '' THEN handed ELSE `+txt("c.created_at", "64")+` END, c.id LIMIT ?2`, maxCrossText, max+1)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var c review.ApprovalCandidate
		var created, handed string
		if err := rows.Scan(&c.ID, &c.Role, &c.State, &c.Turn, &c.HeadOID, &c.Title, &c.CreatedBy, &created, &handed); err != nil {
			rows.Close()
			return out, err
		}
		if !review.ValidID(review.PrefixChange, c.ID) {
			rows.Close()
			return out, ErrShape
		}
		c.CreatedAt = parseTime(created)
		if handed != "" {
			c.HandedOffAt = parseTime(handed)
		}
		out.Changes = append(out.Changes, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	if len(out.Changes) > max {
		out.Changes = out.Changes[:max]
		var n int64
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM changes WHERE role IN ('mine', 'theirs') AND state IN ('open', 'published')`).
			Scan(&n); err != nil {
			return out, err
		}
		out.More = n - int64(max)
		if out.More < 0 {
			out.More = 0
		}
	}
	for i := range out.Changes {
		if err := approvalOps(ctx, tx, &out.Changes[i]); err != nil {
			return out, err
		}
		if err := approvalPR(ctx, tx, &out.Changes[i]); err != nil {
			return out, err
		}
	}
	return out, nil
}

// approvalOps reads change c's operations as approval show's readOps judges them: the
// latest approval's kind, counts and states, and of every approval whether an operation
// is unfinished or blocks (one sending, or a pending one first among the unfinished of its
// approval: outbox.Next).
func approvalOps(ctx context.Context, tx *sql.Tx, c *review.ApprovalCandidate) error {
	var approval string
	err := tx.QueryRowContext(ctx, `SELECT `+txt("o.approval_id", "64")+`, `+txt("o.approval_kind", "32")+`,
  (SELECT count(*) FROM outbox p WHERE p.approval_id = o.approval_id AND p.change_id = o.change_id AND p.state IN ('pending', 'sending')),
  (SELECT count(*) FROM outbox p WHERE p.approval_id = o.approval_id AND p.change_id = o.change_id AND p.state = 'held'),
  (SELECT count(*) FROM outbox p WHERE p.approval_id = o.approval_id AND p.change_id = o.change_id AND p.state = 'failed')
FROM outbox o WHERE o.change_id = ? ORDER BY o.created_at DESC, o.approval_id DESC LIMIT 1`, c.ID).
		Scan(&approval, &c.ApprovalKind, &c.OpsPending, &c.OpsHeld, &c.OpsFailed)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+txt("state", "16")+` FROM outbox WHERE change_id = ? AND approval_id = ? ORDER BY seq LIMIT ?`,
		c.ID, approval, review.MaxApprovalLatestOps)
	if err != nil {
		return err
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return err
		}
		c.LatestStates = append(c.LatestStates, s)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	return tx.QueryRowContext(ctx, `SELECT
  (SELECT count(*) FROM outbox WHERE change_id = ?1 AND state IN ('pending', 'sending', 'held', 'failed')),
  EXISTS (SELECT 1 FROM outbox WHERE change_id = ?1 AND state = 'sending')
  OR EXISTS (SELECT 1 FROM outbox o WHERE o.change_id = ?1 AND o.state = 'pending' AND NOT EXISTS (
    SELECT 1 FROM outbox p WHERE p.change_id = o.change_id AND p.approval_id = o.approval_id
      AND p.state NOT IN ('done', 'discarded') AND p.seq < o.seq))`, c.ID).Scan(&c.Unfinished, &c.Blocking)
}

// approvalPR reads the pull request of change c as the last sync wrote it: its state,
// head and when it was synced (nothing else of it).
func approvalPR(ctx context.Context, tx *sql.Tx, c *review.ApprovalCandidate) error {
	var synced string
	err := tx.QueryRowContext(ctx, `SELECT `+txt("state", "16")+`, `+txt("head_oid", "64")+`, `+txt("synced_at", "64")+`
FROM pr_snapshots WHERE change_id = ?`, c.ID).Scan(&c.PRState, &c.PRHeadOID, &synced)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	}
	c.PRSynced, c.PRSyncedAt = true, parseTime(synced)
	return nil
}
