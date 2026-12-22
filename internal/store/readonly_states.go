package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// maxDashRows bounds the rows (a thread's comment each) one reading of dashCounts reads:
// past it, the counts are not made (多数), as past review.MaxDashThreads threads.
const maxDashRows = 200_000

// dashCounts counts the threads of changes ids by their state as the user sees them
// (review.ThreadStatus, openspec/changes/archive/2026-12-17-tui-redesign design-review.md 3 章), with their
// drafts and the agent's proposals (review.DashCount, design-dashboard.md 6 章: reply
// proposals and plans waiting, openspec/changes/archive/2026-12-22-review-layout design-thread.md 4 章), for the
// cross-repo reading and the dashboard: of the store alone (no git, no GitHub), in one
// query, reading only what the counts need, cut in the SQL (no bodies: only whether one
// is empty). many: there are more than review.MaxDashThreads threads (or maxDashRows
// rows) and nothing is counted. The values are not trusted: one out of its table counts
// as none, and a row read twice (a store whose unique index was dropped) once.
func dashCounts(ctx context.Context, tx *sql.Tx, ids []string) (out map[string]review.DashCount, many bool, err error) {
	if len(ids) == 0 {
		return nil, false, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, false, err
	}
	rows, err := tx.QueryContext(ctx, `WITH ids(id) AS (SELECT DISTINCT CAST(value AS TEXT) FROM json_each(?1)),
th AS (SELECT t.rowid AS r, t.id, t.change_id, t.state, t.origin, t.gh_subject, t.gh_gone, t.created_by, t.updated_at
  FROM threads t WHERE t.change_id IN (SELECT id FROM ids) ORDER BY t.rowid LIMIT ?2)
SELECT `+txt("th.change_id", "64")+`, `+txt("c.role", "16")+`, `+txt("s.viewer_login", "64")+`,
  CASE WHEN json_valid(s.author) THEN `+txt("json_extract(s.author, '$.login')", "64")+` ELSE '' END,
  `+txt("th.id", "64")+`, `+txt("th.state", "16")+`, `+txt("th.origin", "16")+`, `+txt("th.gh_subject", "16")+`,
  ifnull(th.gh_gone = 1, 0), `+txt("th.created_by", "128")+`, `+txt("th.updated_at", "64")+`,
  CAST(m.seen_at AS TEXT), CAST(m.touched_oid AS TEXT),
  CASE WHEN typeof(m.touched_seen) = 'integer' AND m.touched_seen = 1 THEN 1 ELSE 0 END, CAST(m.checked_oid AS TEXT),
  (SELECT count(*) FROM gh_replies g WHERE g.thread_id = th.id AND g.state = 'draft' AND ifnull(g.memo = 1, 0) = 0
    AND (substr(CAST(g.written_by AS TEXT), 1, 5) = 'user:' OR ifnull(g.picked = 1, 0) = 1 OR g.accepted_at IS NOT NULL)),
  (SELECT count(*) FROM gh_replies g WHERE g.thread_id = th.id AND g.state = 'draft' AND ifnull(g.memo = 1, 0) = 0
    AND ifnull(substr(CAST(g.written_by AS TEXT), 1, 5), '') <> 'user:' AND ifnull(g.picked = 1, 0) = 0
    AND g.accepted_at IS NULL)
    + (SELECT count(*) FROM thread_plans p WHERE p.thread_id = th.id AND p.change_id = th.change_id AND p.state = 'waiting'),
  cm.rowid IS NOT NULL, `+txt("cm.id", "64")+`, `+txt("cm.author", "128")+`, `+txt("cm.origin", "16")+`,
  `+txt("cm.state", "16")+`, `+txt("cm.gh_kind", "32")+`, `+txt("cm.gh_review_state", "32")+`, `+txt("cm.gh_author_type", "32")+`,
  ifnull(cm.seen = 1, 0), `+txt("cm.imported_at", "64")+`, `+txt("cm.created_at", "64")+`, `+txt("cm.updated_at", "64")+`,
  ifnull(length(trim(CAST(cm.body AS TEXT), ' '||char(9,10,11,12,13))) = 0, 1)
FROM th JOIN changes c ON c.id = th.change_id LEFT JOIN pr_snapshots s ON s.change_id = th.change_id
  LEFT JOIN thread_marks m ON m.thread_id = th.id LEFT JOIN comments cm ON cm.thread_id = th.id
ORDER BY th.r, cm.rowid LIMIT ?3`, string(list), review.MaxDashThreads+1, maxDashRows+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	type thread struct {
		th                review.Thread
		mark              review.ThreadMark
		cms               []review.Comment
		cmIDs             map[string]bool
		drafts, proposals int64
	}
	type change struct {
		viewer, prAuthor string
		theirs           bool
		order            []string
		threads          map[string]*thread
	}
	changes := map[string]*change{}
	var order []string
	threads, read := map[string]bool{}, 0
	for rows.Next() {
		read++
		var cid, role, viewer, prAuthor, tid, state, origin, subject, by, thUpdated string
		var gone, touchedSeen, hasComment, seen, blank bool
		var seenAt, touched, checked sql.NullString
		var drafts, proposals int64
		var cmID, author, cOrigin, cState, kind, reviewState, authorType, imported, created, updated string
		if err := rows.Scan(&cid, &role, &viewer, &prAuthor, &tid, &state, &origin, &subject, &gone, &by, &thUpdated,
			&seenAt, &touched, &touchedSeen, &checked, &drafts, &proposals,
			&hasComment, &cmID, &author, &cOrigin, &cState, &kind, &reviewState, &authorType, &seen, &imported, &created, &updated,
			&blank); err != nil {
			return nil, false, err
		}
		threads[tid] = true
		if len(threads) > review.MaxDashThreads || read > maxDashRows {
			return nil, true, nil
		}
		if _, err := changeID(cid); err != nil {
			continue // not of a change's id: none of its threads is read as one
		}
		ch := changes[cid]
		if ch == nil {
			if !review.ValidLogin(viewer) {
				viewer = ""
			}
			if role != string(review.RoleTheirs) {
				prAuthor = viewer
			} else if !review.ValidLogin(prAuthor) {
				prAuthor = ""
			}
			ch = &change{viewer: viewer, prAuthor: prAuthor, threads: map[string]*thread{}, theirs: role == string(review.RoleTheirs)}
			changes[cid] = ch
			order = append(order, cid)
		}
		t := ch.threads[tid]
		if t == nil {
			id, err := threadID(tid)
			if err != nil {
				continue // a row not of a thread's: not counted
			}
			t = &thread{th: review.Thread{ID: id, State: review.ThreadState(state), Origin: review.Origin(origin),
				CreatedBy: actor.Actor(by), UpdatedAt: parseTime(thUpdated)}, cmIDs: map[string]bool{}, drafts: drafts, proposals: proposals}
			t.th.GH.Subject, t.th.GH.Gone = review.GHSubject(subject), gone
			t.mark = review.ThreadMark{ThreadID: id}
			if seenAt.Valid {
				t.mark.SeenAt = parseTime(seenAt.String)
			}
			if review.ValidOID(touched.String) {
				t.mark.TouchedOID, t.mark.TouchedSeen = touched.String, touchedSeen
			}
			if review.ValidOID(checked.String) {
				t.mark.CheckedOID = checked.String
			}
			ch.threads[tid] = t
			ch.order = append(ch.order, tid)
		}
		if !hasComment || t.cmIDs[cmID] {
			continue
		}
		t.cmIDs[cmID] = true
		c := review.Comment{Author: actor.Actor(author), Origin: review.Origin(cOrigin), State: review.CommentState(cState), Seen: seen,
			CreatedAt: parseTime(created), UpdatedAt: parseTime(updated)}
		c.GH.Kind, c.GH.ReviewState, c.GH.AuthorType = kind, reviewState, authorType
		if imported != "" {
			c.ImportedAt = parseTime(imported)
		}
		if !blank {
			c.Body = "-" // not empty: the review body counts as a word (only that is read)
		}
		if c.State == review.Draft && c.Author.IsUser() {
			t.drafts++ // a local comment of the user's not handed off yet
		}
		t.cms = append(t.cms, c)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	rows.Close()
	// The local threads of one's own changes take their state from their talk with the agent
	// (openspec/changes/archive/2026-12-22-review-layout design-local.md 6.1), as the screens do.
	talks, err := threadTalks(ctx, tx, order)
	if err != nil {
		return nil, false, err
	}
	out = make(map[string]review.DashCount, len(order))
	for _, cid := range order {
		ch := changes[cid]
		var n review.DashCount
		for _, tid := range ch.order {
			t := ch.threads[tid]
			talk := talks[t.th.ID]
			talk.Local = !ch.theirs && !t.th.IsGitHub()
			n.States.Add(review.StatusWithTalk(t.th, t.cms, t.mark, ch.viewer, ch.prAuthor, talk))
			n.Drafts += t.drafts
			n.Proposals += t.proposals
		}
		out[cid] = n
	}
	return out, false, nil
}
