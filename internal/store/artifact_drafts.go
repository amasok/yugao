package store

import (
	"database/sql"
	"errors"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// The artifacts a change proposes to put on its own pull request (openspec/changes/archive/
// 2026-12-25-pr-artifacts design-write.md 3 章): one row for a name. Only the use case writes them
// (app.Review.ProposeArtifact), after the domain's checks; a row not of its form (written
// from outside) is left out when read, so that nothing the checks would refuse is shown
// or, later, sent.

// ArtifactDrafts are the proposals of change id, in the order of their names.
func (t *ReadTx) ArtifactDrafts(id review.ChangeID) ([]review.ArtifactDraft, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT change_id, name, body, proposed_by, seen_number, seen_sha, created_at, updated_at
  FROM artifact_drafts WHERE change_id = ? ORDER BY name`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.ArtifactDraft
	for rows.Next() {
		var d review.ArtifactDraft
		var chg, by, created, updated string
		var seenNumber sql.NullInt64
		var seenSHA sql.NullString
		if err := rows.Scan(&chg, &d.Name, &d.Body, &by, &seenNumber, &seenSHA, &created, &updated); err != nil {
			return nil, err
		}
		if d.ChangeID, err = changeID(chg); err != nil {
			return nil, err
		}
		d.ProposedBy = actor.Actor(by)
		d.SeenNumber, d.SeenSHA = int(seenNumber.Int64), seenSHA.String
		d.CreatedAt, d.UpdatedAt = parseTime(created), parseTime(updated)
		if !artifactDraftOK(d) {
			continue
		}
		out = append(out, d)
		if len(out) >= review.MaxArtifactDrafts {
			break
		}
	}
	return out, rows.Err()
}

// artifactDraftOK reports whether a row read is of the form the use case writes.
func artifactDraftOK(d review.ArtifactDraft) bool {
	if review.ValidArtifactDraftName(d.Name, termsafe.Safe, textfit.Fold) != nil {
		return false
	}
	if body, err := review.CheckArtifactDraftBody(d.Body, termsafe.Safe); err != nil || body != d.Body {
		return false
	}
	return (d.ProposedBy.IsUser() || d.ProposedBy.IsAgent()) && (d.SeenNumber == 0) == (d.SeenSHA == "") &&
		(d.SeenNumber == 0 || review.ValidArtifactNumber(d.SeenNumber))
}

// CountArtifactDrafts is how many rows of proposals change id has (those not of their form
// too: a count for the overview, which reads no body).
func (t *ReadTx) CountArtifactDrafts(id review.ChangeID) (int, error) {
	var n int
	err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM artifact_drafts WHERE change_id = ?`, id).Scan(&n)
	return min(n, review.MaxArtifactDrafts), err
}

// PutArtifactDraft writes d in the place of its change's proposal of the same name.
func (t *Tx) PutArtifactDraft(d review.ArtifactDraft) error {
	if !artifactDraftOK(d) {
		return errors.New("store: an artifact's proposal not of its form")
	}
	var seenNumber, seenSHA any
	if d.SeenNumber != 0 {
		seenNumber, seenSHA = d.SeenNumber, d.SeenSHA
	}
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO artifact_drafts (change_id, name, body, proposed_by, seen_number, seen_sha, created_at, updated_at)
  VALUES (?,?,?,?,?,?,?,?)
  ON CONFLICT (change_id, name) DO UPDATE SET body = excluded.body, proposed_by = excluded.proposed_by,
    seen_number = excluded.seen_number, seen_sha = excluded.seen_sha, updated_at = excluded.updated_at`,
		d.ChangeID, d.Name, d.Body, string(d.ProposedBy), seenNumber, seenSHA, fmtTime(d.CreatedAt), fmtTime(d.UpdatedAt))
	return err
}

// DeleteArtifactDraft takes away change id's proposal named name (none: review.ErrNotFound).
func (t *Tx) DeleteArtifactDraft(id review.ChangeID, name string) error {
	res, err := t.tx.ExecContext(t.ctx, `DELETE FROM artifact_drafts WHERE change_id = ? AND name = ?`, id, name)
	return affectedOne(res, err)
}
