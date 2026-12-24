package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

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
th AS (SELECT t.rowid AS r, t.id, t.change_id, t.state, t.origin, t.gh_subject, t.gh_gone, t.created_by, t.updated_at, t.question
  FROM threads t WHERE t.change_id IN (SELECT id FROM ids) ORDER BY t.rowid LIMIT ?2)
SELECT `+txt("th.change_id", "64")+`, `+txt("c.role", "16")+`, `+txt("s.viewer_login", "64")+`,
  CASE WHEN json_valid(s.author) THEN `+txt("json_extract(s.author, '$.login')", "64")+` ELSE '' END,
  `+txt("th.id", "64")+`, `+txt("th.state", "16")+`, `+txt("th.origin", "16")+`, `+txt("th.gh_subject", "16")+`,
  ifnull(th.gh_gone = 1, 0), ifnull(th.question = 1, 0), `+txt("th.created_by", "128")+`, `+txt("th.updated_at", "64")+`,
  CAST(m.seen_at AS TEXT), CAST(m.touched_oid AS TEXT),
  CASE WHEN typeof(m.touched_seen) = 'integer' AND m.touched_seen = 1 THEN 1 ELSE 0 END, CAST(m.checked_oid AS TEXT),
  (SELECT count(*) FROM gh_replies g WHERE g.thread_id = th.id AND g.state = 'draft' AND ifnull(g.memo = 1, 0) = 0
    AND (substr(CAST(g.written_by AS TEXT), 1, 5) = 'user:' OR ifnull(g.picked = 1, 0) = 1 OR g.accepted_at IS NOT NULL)),
  (SELECT count(*) FROM gh_replies g WHERE g.thread_id = th.id AND g.state = 'draft' AND ifnull(g.memo = 1, 0) = 0
    AND ifnull(substr(CAST(g.written_by AS TEXT), 1, 5), '') <> 'user:' AND ifnull(g.picked = 1, 0) = 0
    AND g.accepted_at IS NULL),
  (SELECT count(*) FROM thread_plans p WHERE p.thread_id = th.id AND p.change_id = th.change_id AND p.state = 'waiting'),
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
		plans             int64 // of proposals
	}
	type change struct {
		viewer, prAuthor string
		of               review.Change // its id and role, for the threads' kinds
		order            []string
		threads          map[string]*thread
	}
	changes := map[string]*change{}
	var order []string
	threads, read := map[string]bool{}, 0
	for rows.Next() {
		read++
		var cid, role, viewer, prAuthor, tid, state, origin, subject, by, thUpdated string
		var gone, question, touchedSeen, hasComment, seen, blank bool
		var seenAt, touched, checked sql.NullString
		var drafts, replies, plans int64
		var cmID, author, cOrigin, cState, kind, reviewState, authorType, imported, created, updated string
		if err := rows.Scan(&cid, &role, &viewer, &prAuthor, &tid, &state, &origin, &subject, &gone, &question, &by, &thUpdated,
			&seenAt, &touched, &touchedSeen, &checked, &drafts, &replies, &plans,
			&hasComment, &cmID, &author, &cOrigin, &cState, &kind, &reviewState, &authorType, &seen, &imported, &created, &updated,
			&blank); err != nil {
			return nil, false, err
		}
		threads[tid] = true
		if len(threads) > review.MaxDashThreads || read > maxDashRows {
			return nil, true, nil
		}
		chg, err := changeID(cid)
		if err != nil {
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
			ch = &change{viewer: viewer, prAuthor: prAuthor, threads: map[string]*thread{},
				of: review.Change{ID: chg, Role: review.Role(role)}}
			changes[cid] = ch
			order = append(order, cid)
		}
		t := ch.threads[tid]
		if t == nil {
			id, err := threadID(tid)
			if err != nil {
				continue // a row not of a thread's: not counted
			}
			t = &thread{th: review.Thread{ID: id, ChangeID: chg, State: review.ThreadState(state), Origin: review.Origin(origin),
				CreatedBy: actor.Actor(by), UpdatedAt: parseTime(thUpdated)}, cmIDs: map[string]bool{}, drafts: drafts, proposals: replies + plans, plans: plans}
			t.th.GH.Subject, t.th.GH.Gone = review.GHSubject(subject), gone
			if t.th.Question = question && !t.th.IsGitHub(); t.th.Question { // (as scanThread)
				// Neither takes a draft nor a plan: what an older yugao wrote is not
				// shown (app's loadView) nor counted.
				t.drafts, t.proposals, t.plans = 0, 0, 0
			}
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
	// The local threads of one's own changes, and the question only ones of another person's,
	// take their state from their talk with the agent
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
			// (The threads' places are not read: a line draft's thread reads as a note, no talk
			// either.)
			talk := talks[t.th.ID].OfKind(t.th.Kind(ch.of))
			n.States.Add(review.StatusWithTalk(t.th, t.cms, t.mark, ch.viewer, ch.prAuthor, talk))
			if c, ok := review.NewestNew(t.th, t.cms, t.mark, ch.viewer); ok && c.CreatedAt.After(n.NewAt) {
				n.NewBy, n.NewAt = "", c.CreatedAt
				if by := review.LoginOf(c.Author); review.ValidLogin(by) {
					n.NewBy = by
				}
			}
			n.Drafts += t.drafts
			n.Proposals += t.proposals
			n.Plans += t.plans
			if !talk.Local || t.th.State == review.ThreadResolved {
				continue
			}
			if t.th.CreatedBy.IsAgent() && t.mark.SeenAt.IsZero() && anySent(t.cms) {
				// What an agent started and the user has not opened (the threads are read in
				// the order made: the last is the newest).
				n.AgentThreads++
				n.AgentThread = t.th.ID
			}
			if at := review.TalkWaitingSince(t.th, t.cms, talk); at.After(n.WaitingAt) {
				n.WaitingAt, n.WaitingThread = at, t.th.ID
			}
		}
		out[cid] = n
	}
	if err := openRequests(ctx, tx, string(list), out); err != nil {
		return nil, false, err
	}
	return out, false, nil
}

// anySent reports whether one of cms was sent: a thread with an agent's draft only is not
// shown to the user.
func anySent(cms []review.Comment) bool {
	return slices.ContainsFunc(cms, func(c review.Comment) bool { return c.State == review.SentLocal })
}

// openRequests puts in counts when the newest open request (queued or taken) of each of the
// changes ids (a JSON array) was made: all of them, not only the newest requests of the
// store that crossRequests lists.
func openRequests(ctx context.Context, tx *sql.Tx, ids string, counts map[string]review.DashCount) error {
	rows, err := tx.QueryContext(ctx, `SELECT `+txt("r.change_id", "64")+`, max(`+txt("r.created_at", "64")+`) FROM agent_requests r
WHERE r.change_id IN (SELECT DISTINCT CAST(value AS TEXT) FROM json_each(?1)) AND r.state IN ('queued', 'taken') GROUP BY r.change_id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, at string
		if err := rows.Scan(&cid, &at); err != nil {
			return err
		}
		n := counts[cid]
		n.OpenRequestAt = parseTime(at)
		counts[cid] = n
	}
	return rows.Err()
}

// wholeTalks puts in the marks of cs the time of the last say on no thread, the user's or
// an agent's (of the same time, the agent's): the first met from the end of each change on
// the index agent_messages(change_id, created_at), so that only a change with none on no
// thread has every message looked at (no body read). One query for all of cs: preparing one
// for each change took longer than reading the changes with no message.
func wholeTalks(ctx context.Context, tx *sql.Tx, cs []review.CrossChange) error {
	at := make(map[string]int, len(cs))
	ids := make([]string, len(cs))
	for i, c := range cs {
		at[c.ID], ids[i] = i, c.ID
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT CAST(j.value AS TEXT), ifnull((SELECT
    iif(substr(CAST(m.author AS TEXT), 1, 6) = 'agent:', 'a', 'u') || substr(m.created_at, 1, 64) FROM agent_messages m
    WHERE m.change_id = CAST(j.value AS TEXT) AND typeof(m.created_at) = 'text' AND m.kind = 'say'
    AND (substr(CAST(m.author AS TEXT), 1, 6) = 'agent:' OR substr(CAST(m.author AS TEXT), 1, 5) = 'user:')
    AND ifnull(CAST(m.thread_id AS TEXT), '') = ''
    ORDER BY m.created_at DESC, substr(CAST(m.author AS TEXT), 1, 6) = 'agent:' DESC LIMIT 1), '')
FROM json_each(?1) j`, string(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, last string
		if err := rows.Scan(&id, &last); err != nil {
			return err
		}
		i, ok := at[id]
		if !ok || last == "" {
			continue
		}
		if t := parseTime(last[1:]); last[0] == 'a' {
			cs[i].Marks.WholeAgentAt = t
		} else {
			cs[i].Marks.WholeUserAt = t
		}
	}
	return rows.Err()
}

// threadPlaces are where the threads ids of changes are now (cur_path, cur_line; where they
// were made when they were not placed again), read by their primary key, each with its
// change (local-canvas design-dash.md 4.1). A thread not in it is gone.
func threadPlaces(ctx context.Context, tx *sql.Tx, ids []review.ThreadID) (map[review.ThreadID]placeOf, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+txt("t.id", "64")+`, `+txt("t.change_id", "64")+`,
  CASE WHEN ifnull(t.cur_path, '') <> '' THEN `+txt("t.cur_path", "?2")+` ELSE `+txt("t.path", "?2")+` END,
  CASE WHEN ifnull(t.cur_path, '') <> '' THEN iif(typeof(t.cur_line) = 'integer', t.cur_line, 0)
    ELSE iif(typeof(t.line) = 'integer', t.line, 0) END
FROM threads t WHERE t.id IN (SELECT DISTINCT CAST(value AS TEXT) FROM json_each(?1))`, string(list), maxCrossText)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[review.ThreadID]placeOf, len(ids))
	for rows.Next() {
		var tid, cid, path string
		var line int64
		if err := rows.Scan(&tid, &cid, &path, &line); err != nil {
			return nil, err
		}
		id, err := threadID(tid)
		if err != nil {
			continue
		}
		p := placeOf{change: cid, at: review.ThreadPlace{Kind: review.PlaceWhole}} // on no file
		if path != "" {
			p.at = review.ThreadPlace{Kind: review.PlaceLine, Path: cutRunes(path, maxCrossText), Line: max(line, 0)}
		}
		out[id] = p
	}
	return out, rows.Err()
}

// placeOf is where a thread is, and its change.
type placeOf struct {
	change string
	at     review.ThreadPlace
}

// fillLocal puts in one's own changes cs what the dashboard's table of the local changes
// shows of the talk with the agent (local-canvas design-dash.md 2.1, 4.1), from their counts.
func fillLocal(ctx context.Context, tx *sql.Tx, cs []review.CrossChange, counts map[string]review.DashCount) error {
	if len(cs) == 0 {
		return nil
	}
	if err := wholeTalks(ctx, tx, cs); err != nil {
		return err
	}
	unread := make([]review.ThreadID, len(cs))
	var ids []review.ThreadID // the threads whose place is shown
	for i := range cs {
		c := &cs[i]
		n := counts[c.ID]
		c.Plans, c.AgentThreads, c.Wait = n.Plans, n.AgentThreads, review.LocalAwaiting(n, c.Marks)
		if unread[i] = c.Marks.UnreadThread; c.Marks.Unread == 0 {
			unread[i] = n.AgentThread // none said: what an agent started and was not opened
		}
		for _, id := range []review.ThreadID{unread[i], c.Wait.Thread} {
			if id != "" {
				ids = append(ids, id)
			}
		}
	}
	places, err := threadPlaces(ctx, tx, ids)
	if err != nil {
		return err
	}
	for i := range cs {
		c := &cs[i]
		// A thread gone, or that a message names though it is another change's, has no place.
		at := func(id review.ThreadID) review.ThreadPlace {
			if p := places[id]; p.change == c.ID {
				return p.at
			}
			return review.ThreadPlace{}
		}
		switch {
		case unread[i] != "":
			c.UnreadAt = at(unread[i])
		case c.Marks.Unread > 0 && !c.Marks.UnreadLost:
			c.UnreadAt = review.ThreadPlace{Kind: review.PlaceWhole}
		}
		if c.Wait.On == review.PlaceLine {
			c.AwaitingAt = at(c.Wait.Thread)
		} else {
			c.AwaitingAt = review.ThreadPlace{Kind: c.Wait.On}
		}
	}
	return nil
}
