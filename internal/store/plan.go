package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The threads' plans and the proposals' versions (thread_plans, proposal_versions;
// migration 27, openspec/changes/archive/2026-12-22-review-layout design-thread.md 3・4・6 章). The rows are not
// trusted: a plan of no known state, or whose ids do not read, is none; a version that is no
// positive integer is 1.

const planCols = `ifnull(CAST(thread_id AS TEXT), ''), ifnull(CAST(change_id AS TEXT), ''), ifnull(CAST(body AS TEXT), ''),
  ifnull(CAST(written_by AS TEXT), ''),
  CASE WHEN typeof(version) = 'integer' AND version BETWEEN 1 AND 1000000000 THEN version ELSE 1 END,
  ifnull(CAST(state AS TEXT), ''), ifnull(CAST(request_id AS TEXT), ''), ifnull(CAST(created_at AS TEXT), ''),
  ifnull(CAST(updated_at AS TEXT), ''), ifnull(CAST(accepted_at AS TEXT), ''), ifnull(CAST(accepted_by AS TEXT), ''),
  CAST(new_title AS TEXT), CAST(new_body AS TEXT), ifnull(CAST(base_digest AS TEXT), '')`

// scanPlan reads a row of planCols: false when it is of no plan's form.
func scanPlan(sc interface{ Scan(...any) error }) (review.ThreadPlan, bool, error) {
	var p review.ThreadPlan
	var th, chg, by, state, req, created, updated, accepted, acceptedBy, base string
	var title, body sql.NullString
	if err := sc.Scan(&th, &chg, &p.Body, &by, &p.Version, &state, &req, &created, &updated, &accepted, &acceptedBy,
		&title, &body, &base); err != nil {
		return p, false, err
	}
	p.Rewrite = rewriteOf(title, body, base)
	var err error
	if p.ThreadID, err = threadID(th); err != nil {
		return review.ThreadPlan{}, false, nil
	}
	if p.ChangeID, err = changeID(chg); err != nil {
		return review.ThreadPlan{}, false, nil
	}
	p.State = review.PlanState(state)
	if p.State != review.PlanWaiting && p.State != review.PlanAccepted {
		return review.ThreadPlan{}, false, nil
	}
	p.WrittenBy, p.AcceptedBy = actor.Actor(by), actor.Actor(acceptedBy)
	if review.ValidID(review.PrefixRequest, req) {
		p.RequestID = req
	}
	p.CreatedAt, p.UpdatedAt = parseTime(created), parseTime(updated)
	if accepted != "" {
		p.AcceptedAt = parseTime(accepted)
	}
	return p, true, nil
}

// rewriteOf is the rewrite of a title and body (#253) a row holds: none when it has neither
// a text nor what it was made on.
func rewriteOf(title, body sql.NullString, base string) *review.Rewrite {
	if !title.Valid && !body.Valid && base == "" {
		return nil
	}
	rw := &review.Rewrite{Base: base}
	if title.Valid {
		rw.Title = &title.String
	}
	if body.Valid {
		rw.Body = &body.String
	}
	return rw
}

// rewriteCols are rw's new_title, new_body and base_digest, NULL for what it has not.
func rewriteCols(rw *review.Rewrite) (title, body, base any) {
	if rw == nil {
		return nil, nil, nil
	}
	if rw.Title != nil {
		title = *rw.Title
	}
	if rw.Body != nil {
		body = *rw.Body
	}
	return title, body, nullString(rw.Base)
}

// Plan is thread threadID's plan, if it has one.
func (t *ReadTx) Plan(threadID review.ThreadID) (review.ThreadPlan, bool, error) {
	p, ok, err := scanPlan(t.tx.QueryRowContext(t.ctx, `SELECT `+planCols+` FROM thread_plans WHERE thread_id = ?`, threadID))
	if errors.Is(err, sql.ErrNoRows) {
		return review.ThreadPlan{}, false, nil
	}
	if err != nil || !ok || p.ThreadID != threadID {
		return review.ThreadPlan{}, false, err
	}
	return p, true, nil
}

// PlansOfChange are change changeID's plans, by thread.
func (t *ReadTx) PlansOfChange(changeID review.ChangeID) (map[review.ThreadID]review.ThreadPlan, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+planCols+` FROM thread_plans WHERE change_id = ? ORDER BY rowid`, changeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[review.ThreadID]review.ThreadPlan{}
	for rows.Next() {
		p, ok, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		if ok && p.ChangeID == changeID {
			out[p.ThreadID] = p
		}
	}
	return out, rows.Err()
}

// InsertPlan adds a thread's plan (a thread with one already makes it fail).
func (t *Tx) InsertPlan(p review.ThreadPlan) error {
	title, body, base := rewriteCols(p.Rewrite)
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO thread_plans (thread_id, change_id, body, written_by, version, state, request_id,
  created_at, updated_at, accepted_at, accepted_by, new_title, new_body, base_digest) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ThreadID, p.ChangeID, p.Body, string(p.WrittenBy), p.Version, string(p.State), nullString(p.RequestID),
		fmtTime(p.CreatedAt), fmtTime(p.UpdatedAt), nullTime(p.AcceptedAt), nullString(string(p.AcceptedBy)), title, body, base)
	if err != nil {
		return err
	}
	return t.planProposed(p)
}

// UpdatePlan writes a thread's plan over the one there is.
func (t *Tx) UpdatePlan(p review.ThreadPlan) error {
	title, body, base := rewriteCols(p.Rewrite)
	res, err := t.tx.ExecContext(t.ctx, `UPDATE thread_plans SET body = ?, written_by = ?, version = ?, state = ?, request_id = ?,
  updated_at = ?, accepted_at = ?, accepted_by = ?, new_title = ?, new_body = ?, base_digest = ? WHERE thread_id = ?`,
		p.Body, string(p.WrittenBy), p.Version, string(p.State), nullString(p.RequestID), fmtTime(p.UpdatedAt),
		nullTime(p.AcceptedAt), nullString(string(p.AcceptedBy)), title, body, base, p.ThreadID)
	if err := affectedOne(res, err); err != nil {
		return err
	}
	return t.planProposed(p)
}

// DeletePlan removes thread threadID's plan.
func (t *Tx) DeletePlan(threadID review.ThreadID) error {
	res, err := t.tx.ExecContext(t.ctx, `DELETE FROM thread_plans WHERE thread_id = ?`, threadID)
	return affectedOne(res, err)
}

// LastVersion is the largest version thread threadID had of proposal kind (0: none): of
// those it keeps and, of a reply, of those sent too (their rows stay in gh_replies), so that
// a draft after a sent one never has its number again.
func (t *ReadTx) LastVersion(threadID review.ThreadID, kind review.ProposalKind) (int, error) {
	var n int
	err := t.tx.QueryRowContext(t.ctx, `SELECT ifnull(max(CASE WHEN typeof(version) = 'integer' AND version BETWEEN 1 AND 1000000000
  THEN version ELSE 0 END), 0) FROM (
  SELECT version FROM proposal_versions WHERE thread_id = ?1 AND kind = ?2
  UNION ALL SELECT version FROM gh_replies WHERE thread_id = ?1 AND state = 'posted' AND ?2 = ?3)`,
		threadID, string(kind), string(review.ProposalReply)).Scan(&n)
	return n, err
}

// KeepVersion keeps v, a version of a proposal rewritten or thrown away, and takes away
// the oldest of the thread's of its kind past review.MaxProposalVersions. A version kept
// already (the same number) is kept as it was.
func (t *Tx) KeepVersion(v review.ProposalVersion) error {
	title, body, _ := rewriteCols(v.Rewrite)
	if _, err := t.tx.ExecContext(t.ctx, `INSERT OR IGNORE INTO proposal_versions (thread_id, kind, version, body, written_by, created_at,
  new_title, new_body) VALUES (?,?,?,?,?,?,?,?)`, v.ThreadID, string(v.Kind), v.Version, v.Body, string(v.WrittenBy),
		fmtTime(v.CreatedAt), title, body); err != nil {
		return err
	}
	_, err := t.tx.ExecContext(t.ctx, `DELETE FROM proposal_versions WHERE thread_id = ?1 AND kind = ?2 AND version NOT IN (
  SELECT version FROM proposal_versions WHERE thread_id = ?1 AND kind = ?2 ORDER BY version DESC LIMIT ?3)`,
		v.ThreadID, string(v.Kind), review.MaxProposalVersions)
	return err
}

// ProposalVersions are the versions thread threadID keeps of proposal kind, the oldest
// first.
func (t *ReadTx) ProposalVersions(threadID review.ThreadID, kind review.ProposalKind) ([]review.ProposalVersion, error) {
	return proposalVersions(t.ctx, t.tx, threadID, kind)
}

func proposalVersions(ctx context.Context, q querier, threadID review.ThreadID, kind review.ProposalKind) ([]review.ProposalVersion, error) {
	rows, err := q.QueryContext(ctx, `SELECT ifnull(CAST(body AS TEXT), ''), ifnull(CAST(written_by AS TEXT), ''),
  CASE WHEN typeof(version) = 'integer' AND version BETWEEN 1 AND 1000000000 THEN version ELSE 0 END,
  ifnull(CAST(created_at AS TEXT), ''), CAST(new_title AS TEXT), CAST(new_body AS TEXT) FROM proposal_versions WHERE thread_id = ? AND kind = ? ORDER BY version`, threadID, string(kind))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.ProposalVersion
	for rows.Next() {
		v := review.ProposalVersion{ThreadID: threadID, Kind: kind}
		var by, created string
		var title, body sql.NullString
		if err := rows.Scan(&v.Body, &by, &v.Version, &created, &title, &body); err != nil {
			return nil, err
		}
		v.Rewrite = rewriteOf(title, body, "")
		if v.Version == 0 {
			continue
		}
		v.WrittenBy, v.CreatedAt = actor.Actor(by), parseTime(created)
		out = append(out, v)
	}
	return out, rows.Err()
}
