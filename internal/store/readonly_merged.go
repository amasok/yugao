package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// maxMergePayload bounds the payload of a merge read for the dashboard: it has a few names
// and paths.
const maxMergePayload = "65536"

// leftMerged is the SQL of a change c whose merge left something the user may have to do.
const leftMerged = `(EXISTS (SELECT 1 FROM merge_cleanups m WHERE m.change_id = c.id AND m.step IN ('fix','worktree','branch') AND m.state <> 'done')
  OR EXISTS (SELECT 1 FROM outbox o WHERE o.change_id = c.id AND o.kind = 'delete_branch' AND o.state IN ('failed','held')))`

// crossMerged reads one's own changes closed with their pull request merged, for the
// dashboard (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 5 章): the newest, then the
// older ones whose cleanup left something.
func crossMerged(ctx context.Context, tx *sql.Tx) ([]review.CrossMerged, error) {
	const from = `FROM changes c JOIN pr_snapshots s ON s.change_id = c.id WHERE c.role = 'mine' AND c.state = 'closed' AND s.state = 'MERGED'`
	var out []review.CrossMerged
	seen := map[string]bool{}
	for _, q := range []string{from, from + ` AND ` + leftMerged} {
		rows, err := tx.QueryContext(ctx, `SELECT `+txt("c.id", "64")+`, `+txt("c.head_branch", "?1")+`, `+txt("c.base_branch", "?1")+`,
  `+txt("c.title", "?1")+`, CASE WHEN typeof(c.round) = 'integer' THEN c.round ELSE -1 END,
  CASE WHEN typeof(c.pr_number) = 'integer' THEN c.pr_number ELSE 0 END, `+txt("c.updated_at", "64")+`, `+layerCols("c.")+`
`+q+` ORDER BY c.updated_at DESC, c.id LIMIT ?2`, maxCrossText, review.MaxCrossMerged)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			m := review.CrossMerged{CrossChange: review.CrossChange{State: "closed", PRState: review.PRMerged}}
			var updated string
			var l layerScan
			if err := rows.Scan(append([]any{&m.ID, &m.Head, &m.Base, &m.Title, &m.Round, &m.PRNumber, &updated}, l.dest()...)...); err != nil {
				rows.Close()
				return nil, err
			}
			m.Layer = l.layer()
			if seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			m.UpdatedAt = parseTime(updated)
			m.MergedAt = m.UpdatedAt
			m.Head, m.Base, m.Title = cutRunes(m.Head, maxCrossText), cutRunes(m.Base, maxCrossText), cutRunes(m.Title, maxCrossText)
			out = append(out, m)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	for i := range out {
		if err := mergedCleanup(ctx, tx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// mergedCleanup reads how m's merge and its cleanup went, and what the merge's payload
// names. One that does not read as such names nothing.
func mergedCleanup(ctx context.Context, tx *sql.Tx, m *review.CrossMerged) error {
	id, err := changeID(m.ID)
	if err != nil {
		return nil
	}
	t := &ReadTx{ctx: ctx, tx: tx}
	if m.Steps, err = t.Cleanups(id); err != nil {
		return err
	}
	var of, at, approval, payload string
	// Its own merge, or a stack's it was a layer of (outbox_layers; the payload says which
	// layer it was, or none: outbox.MergeOf).
	err = tx.QueryRowContext(ctx, `SELECT `+txt("change_id", "64")+`, `+txt("updated_at", "64")+`, `+txt("approval_id", "65")+`,
  CASE WHEN length(CAST(payload AS BLOB)) <= `+maxMergePayload+` THEN CAST(payload AS TEXT) ELSE '' END
FROM outbox o WHERE kind = 'merge_pr' AND state = 'done' AND (change_id = ?1
  OR id IN (SELECT l.op_id FROM outbox_layers l WHERE l.change_id = ?1) AND EXISTS (SELECT 1 FROM outbox_layers l WHERE l.op_id = o.id AND l.change_id = ?1 AND `+ofLayer+`))
ORDER BY created_at DESC, id DESC LIMIT 1`, m.ID).Scan(&of, &at, &approval, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if v := parseTime(at); !v.IsZero() {
		m.MergedAt = v
	}
	if err := tx.QueryRowContext(ctx, `SELECT ifnull((SELECT `+txt("state", "16")+` FROM outbox
  WHERE change_id = ? AND approval_id = ? AND kind = 'delete_branch' AND state IN ('failed','held') LIMIT 1), '')`, m.ID, approval).Scan(&m.GHBranch); err != nil {
		return err
	}
	var p outbox.MergePayload
	if payload == "" || termsafe.Unmarshal([]byte(payload), &p) != nil || !p.CleanupsValid() {
		return nil
	}
	p, ok := outbox.MergeOf(outbox.Op{ChangeID: of, Merge: &p}, m.ID)
	if !ok || p.Cleanup == nil {
		return nil
	}
	// Only the steps of this very approval are of what it names.
	for _, r := range m.Steps {
		if r.ApprovalID != approval {
			return nil
		}
	}
	m.Named.Branch = p.Cleanup.Branch
	if w := p.Cleanup.Worktree; w != nil {
		m.Named.Worktree = w.Path
	}
	if f := p.Cleanup.Fix; f != nil {
		m.Named.FixWorktree = f.Path
	}
	return nil
}
