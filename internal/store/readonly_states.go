package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// threadStates counts change id's threads by their state as the user sees them
// (review.ThreadStatus, openspec/changes/tui-redesign design-review.md 3 章) for the
// cross-repo reading: of the store alone (no git, no GitHub), reading only what the state
// needs, cut in the SQL (no bodies: only whether one is empty). The values are not
// trusted: one out of its table counts as none.
func threadStates(ctx context.Context, tx *sql.Tx, id string) (review.StatusCounts, error) {
	var n review.StatusCounts
	var viewer, prAuthor string
	var role string
	err := tx.QueryRowContext(ctx, `SELECT `+txt("c.role", "16")+`, `+txt("s.viewer_login", "64")+`,
  CASE WHEN json_valid(s.author) THEN `+txt("json_extract(s.author, '$.login')", "64")+` ELSE '' END
FROM changes c JOIN pr_snapshots s ON s.change_id = c.id WHERE c.id = ?`, id).Scan(&role, &viewer, &prAuthor)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return n, err
	}
	if !review.ValidLogin(viewer) {
		viewer = ""
	}
	if role != string(review.RoleTheirs) {
		prAuthor = viewer
	} else if !review.ValidLogin(prAuthor) {
		prAuthor = ""
	}
	type thread struct {
		th  review.Thread
		cms []review.Comment
	}
	var order []string
	byID := map[string]*thread{}
	rows, err := tx.QueryContext(ctx, `SELECT `+txt("id", "64")+`, `+txt("state", "16")+`, `+txt("origin", "16")+`,
  `+txt("gh_subject", "16")+`, ifnull(gh_gone = 1, 0),`+txt("created_by", "128")+`
FROM threads WHERE change_id = ? ORDER BY rowid LIMIT ?`, id, review.MaxThreadsPerChange)
	if err != nil {
		return n, err
	}
	for rows.Next() {
		var tid, state, origin, subject, by string
		var gone bool
		if err := rows.Scan(&tid, &state, &origin, &subject, &gone, &by); err != nil {
			rows.Close()
			return n, err
		}
		id, err := threadID(tid)
		if _, twice := byID[tid]; twice || err != nil {
			continue // a row not of a thread's: not counted
		}
		t := &thread{th: review.Thread{ID: id, State: review.ThreadState(state), Origin: review.Origin(origin),
			CreatedBy: actor.Actor(by)}}
		t.th.GH.Subject, t.th.GH.Gone = review.GHSubject(subject), gone
		byID[tid] = t
		order = append(order, tid)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return n, err
	}
	rows.Close()
	if len(order) == 0 {
		return n, nil
	}
	crows, err := tx.QueryContext(ctx, `SELECT `+txt("c.thread_id", "64")+`, `+txt("c.author", "128")+`, `+txt("c.origin", "16")+`,
  `+txt("c.state", "16")+`, `+txt("c.gh_kind", "32")+`, `+txt("c.gh_review_state", "32")+`, `+txt("c.gh_author_type", "32")+`,
  ifnull(c.seen = 1, 0), `+txt("c.imported_at", "64")+`, `+txt("c.created_at", "64")+`, `+txt("c.updated_at", "64")+`,
  ifnull(length(trim(CAST(c.body AS TEXT), ' '||char(9,10,11,12,13))) = 0, 1)
FROM comments c JOIN threads t ON t.id = c.thread_id WHERE t.change_id = ? ORDER BY c.rowid LIMIT ?`,
		id, review.MaxThreadsPerChange*review.MaxCommentsPerThread)
	if err != nil {
		return n, err
	}
	for crows.Next() {
		var tid, author, origin, state, kind, reviewState, authorType, imported, created, updated string
		var seen, blank bool
		if err := crows.Scan(&tid, &author, &origin, &state, &kind, &reviewState, &authorType, &seen, &imported, &created,
			&updated, &blank); err != nil {
			crows.Close()
			return n, err
		}
		t := byID[tid]
		if t == nil {
			continue
		}
		c := review.Comment{Author: actor.Actor(author), Origin: review.Origin(origin), State: review.CommentState(state), Seen: seen,
			CreatedAt: parseTime(created), UpdatedAt: parseTime(updated)}
		c.GH.Kind, c.GH.ReviewState, c.GH.AuthorType = kind, reviewState, authorType
		if imported != "" {
			c.ImportedAt = parseTime(imported)
		}
		if !blank {
			c.Body = "-" // not empty: the review body counts as a word (only that is read)
		}
		t.cms = append(t.cms, c)
	}
	if err := crows.Err(); err != nil {
		crows.Close()
		return n, err
	}
	crows.Close()
	cid, err := changeID(id)
	if err != nil {
		return n, nil // not of a change's id: none of its threads is read as one
	}
	marks, err := (&ReadTx{ctx: ctx, tx: tx}).ThreadMarks(cid)
	if err != nil {
		return n, err
	}
	for _, tid := range order {
		t := byID[tid]
		n.Add(review.ThreadStatus(t.th, t.cms, marks[t.th.ID], viewer, prAuthor))
	}
	return n, nil
}
