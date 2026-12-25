package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The artifacts of a change's pull request (openspec/changes/archive/2026-12-25-pr-artifacts design.md 3 章):
// the copies the sync writes, the mark of those the user handed to the agent, and how the
// last reading ended. Only the sync writes the copies; a row not of its form (written from
// outside) is left out when read.

const artifactCols = `change_id, gh_id, number, name, type, body, body_bytes, body_sha, body_exact, creator, creator_id,
  updater, updater_id, commit_oid, created_at, updated_at, handed_mark, handed_at`

// Artifacts are the artifacts copied for change id, in the order of their numbers.
func (t *ReadTx) Artifacts(id review.ChangeID) ([]review.Artifact, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+artifactCols+` FROM pr_artifacts WHERE change_id = ? ORDER BY number, gh_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.Artifact
	for rows.Next() {
		var a review.Artifact
		var chg string
		var updater, commit, created, updated, mark, handedAt sql.NullString
		var updaterID sql.NullInt64
		if err := rows.Scan(&chg, &a.GHID, &a.Number, &a.Name, &a.Type, &a.Body, &a.BodyBytes, &a.BodySHA, &a.BodyExact,
			&a.Creator, &a.CreatorID, &updater, &updaterID, &commit, &created, &updated, &mark, &handedAt); err != nil {
			return nil, err
		}
		if a.ChangeID, err = changeID(chg); err != nil {
			return nil, err
		}
		a.Updater, a.UpdaterID, a.CommitOID, a.HandedMark = updater.String, updaterID.Int64, commit.String, mark.String
		if created.Valid {
			a.CreatedAt = parseTime(created.String)
		}
		if updated.Valid {
			a.UpdatedAt = parseTime(updated.String)
		}
		if handedAt.Valid {
			a.HandedAt = parseTime(handedAt.String)
		}
		if !artifactOK(a) {
			continue
		}
		// The driver made the texts terminal-safe: a body that lost characters there is not
		// GitHub's body any more, whatever the row says.
		if a.BodyExact && len(a.Body) != a.BodyBytes {
			a.BodyExact = false
		}
		out = append(out, a)
		if len(out) >= review.MaxArtifacts {
			break
		}
	}
	return out, rows.Err()
}

// ArtifactCounts counts the artifacts copied for change id without reading their bodies
// (the overview reads them with every look): all of those Artifacts would give, and of
// them the ones that are not the viewer's own (the account's database id; 0: not known)
// and were never handed to the agent.
func (t *ReadTx) ArtifactCounts(id review.ChangeID, viewer int64) (total, notHanded int, err error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT gh_id, number, name, type, body_bytes, body_sha, creator_id,
  updater, updater_id, commit_oid, created_at, updated_at, handed_mark
  FROM pr_artifacts WHERE change_id = ? ORDER BY number, gh_id`, id)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() && total < review.MaxArtifacts {
		var a review.Artifact
		var updater, commit, created, updated, mark sql.NullString
		var updaterID sql.NullInt64
		if err := rows.Scan(&a.GHID, &a.Number, &a.Name, &a.Type, &a.BodyBytes, &a.BodySHA, &a.CreatorID,
			&updater, &updaterID, &commit, &created, &updated, &mark); err != nil {
			return 0, 0, err
		}
		a.Updater, a.UpdaterID, a.CommitOID, a.HandedMark = updater.String, updaterID.Int64, commit.String, mark.String
		if created.Valid {
			a.CreatedAt = parseTime(created.String)
		}
		if updated.Valid {
			a.UpdatedAt = parseTime(updated.String)
		}
		if !artifactOK(a) {
			continue
		}
		total++
		if !a.Mine(viewer) && a.HandedMark == "" {
			notHanded++
		}
	}
	return total, notHanded, rows.Err()
}

// artifactOK reports whether a row read is of the form the sync writes.
func artifactOK(a review.Artifact) bool {
	return a.GHID > 0 && review.ValidArtifactNumber(a.Number) && review.ValidArtifactName(a.Name) &&
		review.ArtifactTypeOf(a.Type) == a.Type && len(a.BodySHA) == 64 && a.BodyBytes >= 0 && a.CreatorID > 0 &&
		(a.CommitOID == "" || review.ValidArtifactCommit(a.CommitOID))
}

// ArtifactRead is how the last reading of change id's artifacts ended (false: never read).
func (t *ReadTx) ArtifactRead(id review.ChangeID) (review.ArtifactReadState, bool, error) {
	var r review.ArtifactReadState
	var chg, readAt, outcome string
	var http sql.NullInt64
	var reason, okAt sql.NullString
	err := t.tx.QueryRowContext(t.ctx, `SELECT change_id, read_at, ok_at, outcome, http, reason, skipped, more, viewer_id
  FROM pr_artifact_reads WHERE change_id = ?`, id).Scan(&chg, &readAt, &okAt, &outcome, &http, &reason, &r.Skipped, &r.More, &r.ViewerID)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	if r.ChangeID, err = changeID(chg); err != nil {
		return review.ArtifactReadState{}, false, err
	}
	r.ReadAt, r.Outcome, r.HTTP, r.Reason = parseTime(readAt), review.ArtifactOutcome(outcome), int(http.Int64), reason.String
	if !review.ValidArtifactOutcome(r.Outcome) || r.ReadAt.IsZero() {
		return review.ArtifactReadState{}, false, nil
	}
	if okAt.Valid {
		r.OKAt = parseTime(okAt.String)
	}
	r.Skipped = max(r.Skipped, 0)
	r.ViewerID = max(r.ViewerID, 0)
	return r, true, nil
}

// PutArtifacts writes a reading of change id's artifacts, made at at with the account
// viewer (0: not known). The result is always written. The copies are written only when
// the reading succeeded: each item is put in place of the row of its id, keeping that
// row's handing. The rows the reading would have had, were they still on GitHub, are
// deleted: all the others when it saw every artifact (read.Complete), those below the
// largest number read when it stopped at the bound; never one the reading names as left
// out (read.Kept), and, when it took pages, only one the reading before had not either.
// A reading that failed leaves every copy, and the time of the last that succeeded.
func (t *Tx) PutArtifacts(id review.ChangeID, read review.ArtifactsRead, viewer int64, at time.Time) error {
	if !review.ValidArtifactOutcome(read.Outcome) {
		return errors.New("store: an artifacts' reading without its outcome")
	}
	var http, reason any
	if read.HTTP != 0 {
		http = read.HTTP
	}
	if read.Reason != "" {
		reason = read.Reason
	}
	// The time of the copies moves only with a reading that succeeded.
	var okAt any
	if read.Outcome == review.ArtifactsOK {
		okAt = fmtTime(at)
	}
	if _, err := t.tx.ExecContext(t.ctx, `INSERT INTO pr_artifact_reads (change_id, read_at, ok_at, outcome, http, reason, skipped, more, viewer_id)
  VALUES (?,?,?,?,?,?,?,?,?)
  ON CONFLICT (change_id) DO UPDATE SET read_at = excluded.read_at, ok_at = coalesce(excluded.ok_at, ok_at),
    outcome = excluded.outcome, http = excluded.http,
    reason = excluded.reason, skipped = excluded.skipped, more = excluded.more, viewer_id = excluded.viewer_id`,
		id, fmtTime(at), okAt, string(read.Outcome), http, reason, read.Skipped, read.More, max(viewer, 0)); err != nil {
		return err
	}
	if read.Outcome != review.ArtifactsOK {
		return nil
	}
	if len(read.Items) > review.MaxArtifacts {
		return errors.New("store: more artifacts than are kept")
	}
	kept := map[int64]bool{}
	top := 0 // the largest number read: the list is in the order of the numbers
	for _, a := range read.Items {
		if err := t.putArtifact(id, a); err != nil {
			return err
		}
		kept[a.GHID] = true
		top = max(top, a.Number)
	}
	for _, gh := range read.Kept {
		kept[gh] = true
	}
	// Which rows the reading would have had, were they still on GitHub: all of them when it
	// saw every artifact; those below the largest number read when it stopped at the bound
	// (the list is in the order of the numbers); none when it could not tell which of
	// GitHub's it left out.
	switch {
	case read.Complete():
		top = 0
	case read.More && read.Unknown == 0 && top > 0:
	default:
		return nil
	}
	rows, err := t.tx.QueryContext(t.ctx, `SELECT gh_id, number, missing FROM pr_artifacts WHERE change_id = ?`, id)
	if err != nil {
		return err
	}
	var gone, once []int64
	for rows.Next() {
		var gh int64
		var number int
		var missing bool
		if err := rows.Scan(&gh, &number, &missing); err != nil {
			rows.Close()
			return err
		}
		switch {
		case kept[gh] || (top > 0 && number >= top):
		case read.Paged && !missing:
			// One deleted between two pages may have hidden this one: gone only when
			// the next reading has it not either.
			once = append(once, gh)
		default:
			gone = append(gone, gh)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, gh := range gone {
		if _, err := t.tx.ExecContext(t.ctx, `DELETE FROM pr_artifacts WHERE change_id = ? AND gh_id = ?`, id, gh); err != nil {
			return err
		}
	}
	for _, gh := range once {
		if _, err := t.tx.ExecContext(t.ctx, `UPDATE pr_artifacts SET missing = 1 WHERE change_id = ? AND gh_id = ?`, id, gh); err != nil {
			return err
		}
	}
	return nil
}

// putArtifact writes the copy a in place of the row of its id, keeping that row's handing.
func (t *Tx) putArtifact(id review.ChangeID, a review.Artifact) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO pr_artifacts (`+artifactCols+`)
  VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,NULL,NULL)
  ON CONFLICT (change_id, gh_id) DO UPDATE SET number = excluded.number, name = excluded.name, type = excluded.type,
    body = excluded.body, body_bytes = excluded.body_bytes, body_sha = excluded.body_sha, body_exact = excluded.body_exact,
    creator = excluded.creator, creator_id = excluded.creator_id, updater = excluded.updater, updater_id = excluded.updater_id,
    commit_oid = excluded.commit_oid, created_at = excluded.created_at, updated_at = excluded.updated_at, missing = 0`,
		id, a.GHID, a.Number, a.Name, a.Type, a.Body, a.BodyBytes, a.BodySHA, a.BodyExact, a.Creator, a.CreatorID,
		nullStr(a.Updater), nullInt64(a.UpdaterID), nullStr(a.CommitOID), nullTime(a.CreatedAt), nullTime(a.UpdatedAt))
	return err
}

// PutArtifactCopy writes the copy of one artifact of change id, as GitHub answered the
// user's putting it (design-write.md 6 章): the other copies, and how the last reading of
// them ended, stay.
func (t *Tx) PutArtifactCopy(id review.ChangeID, a review.Artifact) error {
	if !artifactOK(a) {
		return errors.New("store: an artifact not of its form")
	}
	return t.putArtifact(id, a)
}

// SetArtifactHanded records that the user handed the artifact ghID of change id to the
// agent as it is now (mark: review.Artifact.HandMark), or, with mark "", takes the handing
// away. No such artifact is review.ErrNotFound.
func (t *Tx) SetArtifactHanded(id review.ChangeID, ghID int64, mark string, at time.Time) error {
	var m, when any
	if mark != "" {
		m, when = mark, fmtTime(at)
	}
	res, err := t.tx.ExecContext(t.ctx, `UPDATE pr_artifacts SET handed_mark = ?, handed_at = ? WHERE change_id = ? AND gh_id = ?`,
		m, when, id, ghID)
	return affectedOne(res, err)
}

func nullInt64(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}
