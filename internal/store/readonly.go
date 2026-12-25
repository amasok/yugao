package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/repopath"
)

// ReadOnly is a store opened only to read, for the cross-repo view
// (openspec/changes/archive/2026-12-05-cross-repo-view design.md 5.1). It has no function that writes.
type ReadOnly struct {
	db   *sql.DB
	mu   sync.Mutex // guards conn, which renew replaces
	conn *sql.Conn  // the one connection, its length limit lowered
	path string
	o    *opening    // how it was opened (the deadline of CrossSummary)
	fi   os.FileInfo // the file opened (Replaced); nil when it could not be told
}

// The bounds of a reading of the cross-repo view (design.md 5.1, 5.2).
const (
	CrossTimeout   = 2 * time.Second
	readBusyWait   = 500 * time.Millisecond // the read-only connection's busy_timeout
	maxValueLength = 1 << 20                // SQLITE_LIMIT_LENGTH of the connection
	maxCrossText   = review.MaxCrossText    // characters of a branch or a title read
)

// OpenReadOnly opens the store of the repository whose git folder is common (a plain
// clone's .git) only to read: it makes nothing, migrates nothing, mends no permission and
// takes no copy (design.md 5.1). The checks before and after opening are OpenExisting's;
// the connection is read-only (mode=ro, query_only) with the schema not trusted, and
// reads no value longer than 1 MiB. Its version is checked by CrossSummary, in the
// transaction it reads in. SQLite may make -shm (and -wal) in the existing .git/yugao, as
// for any reader of a store in WAL mode.
func OpenReadOnly(ctx context.Context, common repopath.Common) (*ReadOnly, error) {
	return osOpening().openReadOnly(ctx, common)
}

func (o *opening) openReadOnly(ctx context.Context, common repopath.Common) (*ReadOnly, error) {
	p, err := o.checkExisting(common)
	if err != nil {
		return nil, err
	}
	// What file the connection reads, taken before opening: a store put in its place while
	// opening then differs from it, and Replaced tells it (taken after, the new one would
	// be remembered and never told).
	fi, _ := os.Stat(p.path)
	db := openChecked(p, "mode=ro", "_pragma=query_only(1)", "_pragma=trusted_schema(0)", "_pragma=busy_timeout("+strconv.Itoa(int(slowed(readBusyWait)/time.Millisecond))+")")
	db.SetMaxOpenConns(1)
	conn, err := limitedConn(ctx, db)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &ReadOnly{db: db, conn: conn, path: p.path, o: o, fi: fi}, nil
}

// limitedConn is the one connection of db: no longer values, and no other database
// attached (ATTACH would make its file).
func limitedConn(ctx context.Context, db *sql.DB) (*sql.Conn, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, openErr(err)
	}
	for _, l := range []struct{ id, v int }{{sqlite3.SQLITE_LIMIT_LENGTH, maxValueLength}, {sqlite3.SQLITE_LIMIT_ATTACHED, 0}} {
		if _, err := sqlite.Limit(conn, l.id, l.v); err != nil {
			conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

// c is the connection now.
func (r *ReadOnly) c() *sql.Conn {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.conn
}

// readTx begins a read transaction on the connection, for queries run with ctx (#151).
// A transaction begun with a context is rolled back on database/sql's own goroutine when
// the context ends: a reading cut by its deadline could return before that rollback, and
// the next reading on the connection found it still in the transaction ("cannot start a
// transaction within a transaction"). So the transaction is begun on ctx without its end
// (a context already ended begins none), the queries in it take ctx and are cut by it,
// and end, which the reading defers, rolls it back itself before the reading returns. A
// rollback that fails may leave the connection in the transaction: it is dropped
// (renew).
func (r *ReadOnly) readTx(ctx context.Context) (tx *sql.Tx, end func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	tx, err = r.c().BeginTx(context.WithoutCancel(ctx), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	return tx, func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			r.renew()
		}
	}, nil
}

// renew drops the connection and takes a new one: driver.ErrBadConn closes it instead of
// putting it back in the pool (closing waits for what still uses it), so that a
// connection a failed rollback left in a transaction is not used again. The new
// connection is checked as every connection is (safeConnector: the same file). When none
// can be had, the old one stays closed and every reading fails (sql.ErrConnDone) until
// the store is opened again.
func (r *ReadOnly) renew() {
	r.mu.Lock()
	defer r.mu.Unlock()
	_ = r.conn.Raw(func(any) error { return driver.ErrBadConn })
	ctx, cancel := r.o.withDeadline(context.Background(), CrossTimeout)
	defer cancel()
	if conn, err := limitedConn(ctx, r.db); err == nil {
		r.conn = conn
	}
}

// Close closes the store.
func (r *ReadOnly) Close() error {
	r.c().Close()
	return r.db.Close()
}

// Version is the store's version (PRAGMA user_version).
func (r *ReadOnly) Version(ctx context.Context) (int, error) {
	var v int
	err := r.c().QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	return v, openErr(err)
}

// View runs fn in one read transaction of the store (app.ReadStore,
// openspec/changes/archive/2026-12-07-approval-show design.md 2 章): first that the store is of this build's
// version (else a *VersionError: an older store is not migrated here) with no views or
// triggers, then fn with the reading functions only. A value longer than the connection
// reads is ErrTooBigValue.
func (r *ReadOnly) View(ctx context.Context, fn func(*ReadTx) error) error {
	tx, end, err := r.readTx(ctx)
	if err != nil {
		return openErr(err)
	}
	defer end()
	var v int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return openErr(err)
	}
	if err := noViewsOrTriggers(ctx, tx); err != nil {
		return openErr(err)
	}
	if want := len(r.o.migrations()); v != want {
		return &VersionError{Have: v, Want: want}
	}
	return openErr(fn(&ReadTx{ctx: ctx, tx: tx}))
}

// crossColumns are the tables and columns CrossSummary reads.
var crossColumns = map[string][]string{
	"changes": {"id", "role", "head_branch", "base_branch", "title", "turn", "round", "state", "pr_number", "updated_at", "head_oid", "lane",
		"base_oid", "under_oid", "under_rewritten", "stack_number", "stack_position", "stack_size", "created_at", "head_repo"},
	"change_refs": {"change_id", "key", "value", "written_by"},
	"threads": {"id", "change_id", "origin", "state", "gh_awaiting", "hold", "gh_subject", "gh_gone", "created_by",
		"path", "line", "cur_path", "cur_line", "proposed_at", "question"},
	"comments": {"thread_id", "author", "origin", "state", "gh_kind", "gh_review_state", "gh_author_type", "seen", "imported_at",
		"created_at", "updated_at", "body"},
	"thread_marks": {"thread_id", "seen_at", "touched_oid", "touched_seen", "checked_oid"},
	"outbox":       {"id", "change_id", "approval_id", "approval_kind", "kind", "payload", "state", "created_at", "updated_at"},
	// How the cleanup after a merge went (crossMerged).
	"merge_cleanups": {"change_id", "approval_id", "step", "state", "reason", "owner", "lease_until", "updated_at"},
	"pr_snapshots": {"change_id", "state", "review_decision", "checks", "synced_at", "head_oid", "viewer_login", "author", "reviewers",
		"base_branch", "merge_state"},
	"rounds":     {"change_id", "number", "handed_off_at", "closed_by"},
	"pr_edits":   {"change_id"},
	"gh_replies": {"thread_id", "state", "memo", "picked", "written_by", "accepted_at", "request_id"},
	"agent_requests": {"id", "change_id", "kind", "state", "note", "result_note", "threads", "created_at",
		"updated_at", "created_by"},
	// The conversation's marks (conversationMarks): no body is read.
	"agent_messages": {"change_id", "author", "kind", "created_at", "thread_id"},
	"message_reads":  {"change_id", "read_at"},
	// The plans' states and times (threadTalks): no body is read.
	"thread_plans": {"thread_id", "change_id", "state", "updated_at", "accepted_at"},
}

// CrossSummary reads what the cross-repo view shows of the store (design.md 5.2), in one
// read transaction of at most CrossTimeout: first that the store is of this build's
// version (else a *VersionError: an older store is not migrated here) with no views or
// triggers and the tables and columns it reads (else ErrShape; these are skipped for a
// schema of the same digest as one checked before, checkedSchemas), then the live changes,
// the newest first, at most review.MaxCrossChanges of them with their counts, and how
// many more there are, and their threads' states (readonly_states.go: the comments' authors,
// kinds and times, whether a body is blank, never a body). Texts are cut in the SQL;
// nothing else is read (no bodies, no URLs).
//
// With heads (the branches of the worktrees, openspec/changes/cross-planned design.md 3
// 章), it also reads in the same transaction which of them one's own changes, in any
// state, have as their head (MineHeads). More than review.MaxCrossHeads heads are refused.
func (r *ReadOnly) CrossSummary(ctx context.Context, heads ...string) (review.CrossSummary, error) {
	if len(heads) > review.MaxCrossHeads {
		return review.CrossSummary{}, i18n.Errorf(tTooManyHeads)
	}
	ctx, cancel := r.o.withDeadline(ctx, CrossTimeout)
	defer cancel()
	out, err := r.crossSummary(ctx, heads)
	if err != nil && ctx.Err() != nil {
		return review.CrossSummary{}, ErrTimeout
	}
	var ve *VersionError
	if err != nil && !errors.As(err, &ve) && !errors.Is(err, ErrShape) {
		err = openErr(err)
	}
	return out, err
}

func (r *ReadOnly) crossSummary(ctx context.Context, heads []string) (review.CrossSummary, error) {
	var out review.CrossSummary
	tx, end, err := r.readTx(ctx)
	if err != nil {
		return out, err
	}
	defer end()
	var v int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return out, err
	}
	// The schema is checked unless this store's was checked with the same digest
	// (checkedSchemas). A digest that cannot be read is no reason to skip.
	digest, derr := schemaDigest(ctx, tx, v)
	known := derr == nil && checkedSchemas.checked(r.path, digest)
	if !known {
		if r.o.checkSchema != nil {
			r.o.checkSchema()
		}
		if err := noViewsOrTriggers(ctx, tx); err != nil {
			return out, err
		}
	}
	if want := len(r.o.migrations()); v != want {
		// An older store lacks the columns read below: only its version is said.
		return out, &VersionError{Have: v, Want: want}
	}
	if !known {
		for table, cols := range crossColumns {
			if err := hasColumns(ctx, tx, table, cols); err != nil {
				return out, err
			}
		}
		if derr == nil {
			checkedSchemas.put(r.path, digest)
		}
	}

	rows, err := tx.QueryContext(ctx, `SELECT `+txt("id", "64")+`, `+txt("head_branch", "?1")+`, `+txt("base_branch", "?1")+`,
  `+txt("title", "?1")+`, `+txt("turn", "16")+`, CASE WHEN typeof(round) = 'integer' THEN round ELSE -1 END, `+txt("state", "16")+`,
  CASE WHEN typeof(pr_number) = 'integer' THEN pr_number ELSE 0 END, `+txt("updated_at", "64")+`, `+txt("lane", "128")+`, `+layerCols("")+`
FROM changes WHERE role = 'mine' AND state IN ('open', 'published') ORDER BY updated_at DESC LIMIT ?2`, maxCrossText, review.MaxCrossChanges+1)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var c review.CrossChange
		var updated, lane string
		var l layerScan
		if err := rows.Scan(append([]any{&c.ID, &c.Head, &c.Base, &c.Title, &c.Turn, &c.Round, &c.State, &c.PRNumber, &updated, &lane}, l.dest()...)...); err != nil {
			rows.Close()
			return out, err
		}
		c.Layer = l.layer()
		c.UpdatedAt, c.Lane = parseTime(updated), review.LaneOf(lane)
		c.Head, c.Base, c.Title = cutRunes(c.Head, maxCrossText), cutRunes(c.Base, maxCrossText), cutRunes(c.Title, maxCrossText)
		out.Changes = append(out.Changes, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	if len(out.Changes) > review.MaxCrossChanges {
		out.Changes = out.Changes[:review.MaxCrossChanges]
		var n int64
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM changes WHERE role = 'mine' AND state IN ('open', 'published')`).Scan(&n); err != nil {
			return out, err
		}
		out.More = max(n-review.MaxCrossChanges, 0)
	}
	// One's own closed changes, the newest (tui-redesign design-dashboard.md 2 章: is:closed),
	// with no counts.
	crows, err := tx.QueryContext(ctx, `SELECT `+txt("id", "64")+`, `+txt("head_branch", "?1")+`, `+txt("base_branch", "?1")+`,
  `+txt("title", "?1")+`, CASE WHEN typeof(round) = 'integer' THEN round ELSE -1 END,
  CASE WHEN typeof(pr_number) = 'integer' THEN pr_number ELSE 0 END, `+txt("updated_at", "64")+`
FROM changes WHERE role = 'mine' AND state = 'closed' ORDER BY updated_at DESC, id LIMIT ?2`, maxCrossText, review.MaxCrossClosed)
	if err != nil {
		return out, err
	}
	for crows.Next() {
		c := review.CrossChange{State: "closed"}
		var updated string
		if err := crows.Scan(&c.ID, &c.Head, &c.Base, &c.Title, &c.Round, &c.PRNumber, &updated); err != nil {
			crows.Close()
			return out, err
		}
		c.UpdatedAt = parseTime(updated)
		c.Head, c.Base, c.Title = cutRunes(c.Head, maxCrossText), cutRunes(c.Base, maxCrossText), cutRunes(c.Title, maxCrossText)
		out.Closed = append(out.Closed, c)
	}
	if err := crows.Err(); err != nil {
		crows.Close()
		return out, err
	}
	crows.Close()
	if out.Merged, err = crossMerged(ctx, tx); err != nil {
		return out, err
	}
	if err := crossRefsFill(ctx, tx, out.Changes, out.Closed); err != nil {
		return out, err
	}
	// Other people's pull requests under review here (design-theirs.md 3.1: their rows
	// in the cross-repo view are marked).
	// With each, how many of the viewer's threads someone answered (design-review.md 4.1:
	// the sync writes gh_awaiting only on those), not those kept from the agent, as one's own
	// pull request counts them.
	// With each, whether the viewer's own latest review approves it (stacked-prs tasks
	// 4b.5): the snapshot's reviewer of the viewer's login, the list not trusted (as
	// changesBy reads it).
	// With each, its title, turn and head, and the pull request's state and head as last
	// synced (cross-repo-first tasks 1.1: screen 2's rows and 新しい push), the texts cut
	// in the SQL.
	trows, err := tx.QueryContext(ctx, `SELECT CASE WHEN typeof(c.pr_number) = 'integer' THEN c.pr_number ELSE 0 END, `+txt("c.id", "64")+`,
  (SELECT count(*) FROM threads t WHERE t.change_id = c.id AND t.gh_awaiting = 1 AND t.hold <> 'hold'),
  `+txt("c.title", "?2")+`, `+txt("c.turn", "16")+`, `+txt("c.head_oid", "64")+`, `+txt("s.state", "16")+`, `+txt("s.head_oid", "64")+`,
  `+txt("c.updated_at", "64")+`, `+txt("c.lane", "128")+`,
  `+txt("c.head_branch", "?2")+`, `+txt("c.base_branch", "?2")+`, `+txt("s.base_branch", "?2")+`, ifnull(c.head_repo, '') <> '',
  `+txt("s.review_decision", "32")+`,
  CASE WHEN json_valid(s.checks) THEN `+txt("json_extract(s.checks, '$.state')", "32")+` ELSE '' END,
  `+txt("s.merge_state", "32")+`,
  (SELECT count(*) FROM json_each(CASE WHEN length(s.reviewers) > ?3 OR NOT json_valid(s.reviewers) THEN '[]'
     WHEN json_type(s.reviewers) = 'array' THEN s.reviewers ELSE '[]' END) e
   WHERE typeof(s.viewer_login) = 'text' AND s.viewer_login <> '' AND CASE WHEN e.type = 'object'
     THEN json_extract(e.value, '$.login') = s.viewer_login AND json_extract(e.value, '$.state') = 'APPROVED' ELSE 0 END) > 0,
  `+layerCols("c.")+`
FROM changes c LEFT JOIN pr_snapshots s ON s.change_id = c.id
WHERE c.role = 'theirs' AND c.state = 'open' ORDER BY c.updated_at DESC, c.id LIMIT ?1`, review.MaxOpenTheirs, maxCrossText, maxReviewersJSON)
	if err != nil {
		return out, err
	}
	for trows.Next() {
		var n int
		var id string
		var awaiting int64
		var t review.CrossTheirs
		var updated, lane, mergeState string
		var l layerScan
		if err := trows.Scan(append([]any{&n, &id, &awaiting, &t.Title, &t.Turn, &t.Head, &t.PRState, &t.PRHead, &updated, &lane,
			&t.HeadBranch, &t.Base, &t.PRBase, &t.Fork, &t.ReviewDecision, &t.Checks, &mergeState, &t.ViewerApproved}, l.dest()...)...); err != nil {
			trows.Close()
			return out, err
		}
		t.Layer, t.Awaiting = l.layer(), awaiting
		t.Layer.MergeState = mergeState
		t.HeadBranch, t.Base, t.PRBase = cutRunes(t.HeadBranch, maxCrossText), cutRunes(t.Base, maxCrossText), cutRunes(t.PRBase, maxCrossText)
		t.UpdatedAt, t.Lane = parseTime(updated), review.LaneOf(lane)
		t.Title = cutRunes(t.Title, maxCrossText)
		// A number twice (a store whose unique index was dropped) keeps its first, the
		// newest, as readmodel.TheirsOpenOf does.
		if _, twice := out.Theirs[n]; !twice && review.ValidPRNumber(n) && review.ValidID(review.PrefixChange, id) {
			t.Number, t.ID = int64(n), id
			out.TheirsOpen = append(out.TheirsOpen, t)
			if out.Theirs == nil {
				out.Theirs = map[int]string{}
			}
			out.Theirs[n] = id
			if awaiting > 0 {
				if out.TheirsAwaiting == nil {
					out.TheirsAwaiting = map[int]int64{}
				}
				out.TheirsAwaiting[n] = awaiting
			}
		}
	}
	if err := trows.Err(); err != nil {
		trows.Close()
		return out, err
	}
	trows.Close()
	ids := make([]string, 0, len(out.Changes)+len(out.TheirsOpen))
	for i := range out.Changes {
		if err := crossCounts(ctx, tx, &out.Changes[i]); err != nil {
			return out, err
		}
		ids = append(ids, out.Changes[i].ID)
	}
	for i := range out.TheirsOpen {
		// Other people's pull requests have the conversation's marks too (design-status.md 11.1).
		m, err := conversationMarks(ctx, tx, out.TheirsOpen[i].ID)
		if err != nil {
			return out, err
		}
		out.TheirsOpen[i].Marks = m
		ids = append(ids, out.TheirsOpen[i].ID)
	}
	// The threads' states, drafts and proposals of every change read, in one query
	// (tui-redesign design-dashboard.md 6 章).
	counts, many, err := dashCounts(ctx, tx, ids)
	if err != nil {
		return out, err
	}
	out.DashMany = many
	for i := range out.Changes {
		n := counts[out.Changes[i].ID]
		out.Changes[i].States, out.Changes[i].Drafts, out.Changes[i].Proposals = n.States, n.Drafts, n.Proposals
		out.Changes[i].NewBy, out.Changes[i].NewAt = n.NewBy, n.NewAt
	}
	if !many {
		if err := fillLocal(ctx, tx, out.Changes, counts); err != nil {
			return out, err
		}
	}
	for i := range out.TheirsOpen {
		n := counts[out.TheirsOpen[i].ID]
		out.TheirsOpen[i].States, out.TheirsOpen[i].Drafts, out.TheirsOpen[i].Proposals = n.States, n.Drafts, n.Proposals
	}
	mine, err := mineHeads(ctx, tx, heads)
	if err != nil {
		return out, err
	}
	out.MineHeads = mine
	linked, full, err := linkedPRs(ctx, tx)
	if err != nil {
		return out, err
	}
	out.Linked, out.LinkedFull = linked, full
	reqs, err := crossRequests(ctx, tx)
	if err != nil {
		return out, err
	}
	out.Requests = reqs
	// Whether the dashboard reads the groups of approvals (approvalGroups), cheaply.
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM approval_groups g WHERE `+listedGroup+`)`).
		Scan(&out.HasGroups); err != nil {
		return out, err
	}
	return out, nil
}

// crossRequests are the newest requests to the agents (at most review.MaxCrossRequests),
// each with its change's number and title and how many proposals tied to it wait for the
// user (tui-redesign design-agent.md 4 章: the dashboard's section 4). The notes are cut
// in the SQL; no proposal's body is read.
func crossRequests(ctx context.Context, tx *sql.Tx) ([]review.CrossRequest, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+txt("r.id", "64")+`, `+txt("r.change_id", "64")+`,
  CASE WHEN typeof(c.pr_number) = 'integer' THEN c.pr_number ELSE 0 END, `+txt("c.title", "?1")+`,
  `+txt("r.kind", "16")+`, `+txt("r.state", "16")+`, `+txt("r.note", "?1")+`, `+txt("r.result_note", "?1")+`,
  CASE WHEN json_valid(r.threads) AND json_type(r.threads) = 'array' THEN json_array_length(r.threads) ELSE 0 END,
  `+txt("r.created_at", "64")+`, `+txt("r.updated_at", "64")+`,
  (SELECT count(*) FROM gh_replies g WHERE g.request_id = r.id AND g.state = 'draft' AND ifnull(g.memo = 1, 0) = 0
    AND ifnull(substr(CAST(g.written_by AS TEXT), 1, 5), '') <> 'user:' AND ifnull(g.picked = 1, 0) = 0
    AND g.accepted_at IS NULL), `+txt("r.created_by", "16")+`
FROM agent_requests r JOIN changes c ON c.id = r.change_id ORDER BY r.rowid DESC LIMIT ?2`, maxCrossText, review.MaxCrossRequests)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.CrossRequest
	for rows.Next() {
		var r review.CrossRequest
		var created, updated string
		if err := rows.Scan(&r.ID, &r.ChangeID, &r.PRNumber, &r.Title, &r.Kind, &r.State, &r.Note, &r.ResultNote,
			&r.Threads, &created, &updated, &r.Waiting, &r.CreatedBy); err != nil {
			return nil, err
		}
		r.CreatedAt, r.UpdatedAt = parseTime(created), parseTime(updated)
		r.Title, r.Note, r.ResultNote = cutRunes(r.Title, maxCrossText), cutRunes(r.Note, maxCrossText), cutRunes(r.ResultNote, maxCrossText)
		out = append(out, r)
	}
	return out, rows.Err()
}

// linkedPRs are the pull request numbers linked to an unclosed change (at most
// review.MaxCrossLinked); full is true when there are more than review.MaxCrossLinked.
func linkedPRs(ctx context.Context, tx *sql.Tx) (map[int]bool, bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT pr_number FROM changes
WHERE state != 'closed' AND typeof(pr_number) = 'integer' AND pr_number BETWEEN 1 AND 2147483647 LIMIT ?`, review.MaxCrossLinked+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out map[int]bool
	count := 0
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			return nil, false, err
		}
		if n < 1 || n > 1<<31-1 {
			continue
		}
		count++
		if count > review.MaxCrossLinked {
			return nil, true, nil
		}
		if out == nil {
			out = map[int]bool{}
		}
		out[int(n)] = true
	}
	return out, false, rows.Err()
}

// mineHeads are those of heads that one's own changes, in any state, have as their head
// branch (cross-planned design.md 3 章). A value is taken only when it is one of heads,
// as it was asked.
func mineHeads(ctx context.Context, tx *sql.Tx, heads []string) (map[string]bool, error) {
	if len(heads) == 0 {
		return nil, nil
	}
	asked := make(map[string]bool, len(heads))
	args := make([]any, 0, len(heads))
	marks := make([]string, 0, len(heads))
	for _, h := range heads {
		if asked[h] {
			continue
		}
		asked[h] = true
		args = append(args, h)
		marks = append(marks, "?")
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT `+txt("head_branch", "256")+` FROM changes
WHERE role = 'mine' AND typeof(head_branch) = 'text' AND head_branch IN (`+strings.Join(marks, ", ")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out map[string]bool
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		if asked[h] {
			if out == nil {
				out = map[string]bool{}
			}
			out[h] = true
		}
	}
	return out, rows.Err()
}

// txt is the SQL of column col as text cut to n characters ("" when NULL): no long value
// is read whole, and no blob passes as text past the driver's termsafe.
func txt(col, n string) string { return "ifnull(substr(CAST(" + col + " AS TEXT), 1, " + n + "), '')" }

// cutRunes cuts s to n characters as Go counts them. SQLite's substr counts a lead byte and
// every continuation byte after it as one character, so a value that is not UTF-8 can come
// out of txt longer than n (#219).
func cutRunes(s string, n int) string {
	i := 0
	for at := range s {
		if i == n {
			return s[:at]
		}
		i++
	}
	return s
}

// crossRefsFill fills the references of the changes of the cross reading (#216, design.md
// 5 章), read by refsFor in the same transaction. A change id the store was rewritten to
// hold in another form reads none.
func crossRefsFill(ctx context.Context, q querier, lists ...[]review.CrossChange) error {
	var ids []string
	for _, l := range lists {
		for _, c := range l {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	refs, err := refsFor(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, l := range lists {
		for i := range l {
			l[i].Refs = refs[l[i].ID]
		}
	}
	return nil
}

// layerCols are the columns of changes (with prefix p) a review.CrossLayer is read of,
// cut and of their types in the SQL; layerScan takes them.
func layerCols(p string) string {
	num := func(col string) string {
		return "CASE WHEN typeof(" + p + col + ") = 'integer' THEN " + p + col + " ELSE 0 END"
	}
	return txt(p+"head_oid", "64") + ", " + txt(p+"base_oid", "64") + ", " + txt(p+"under_oid", "64") + ", " +
		num("stack_number") + ", " + num("stack_position") + ", " + num("stack_size") + ", " + txt(p+"created_at", "64") +
		", CASE WHEN typeof(" + p + "under_rewritten) = 'integer' AND " + p + "under_rewritten = 1 THEN 1 ELSE 0 END"
}

type layerScan struct {
	head, base, under      string
	number, position, size int64
	created                string
	rewritten              bool
}

func (l *layerScan) dest() []any {
	return []any{&l.head, &l.base, &l.under, &l.number, &l.position, &l.size, &l.created, &l.rewritten}
}

// layer is what was read: an oid or a stack not of its form is none.
func (l *layerScan) layer() review.CrossLayer {
	oid := func(s string) string {
		if review.ValidOID(s) {
			return s
		}
		return ""
	}
	return review.CrossLayer{HeadOID: oid(l.head), BaseOID: oid(l.base), UnderOID: oid(l.under),
		UnderRewritten: l.rewritten && oid(l.under) != "",
		Stack:          stackRef(l.number, l.position, l.size), CreatedAt: parseTime(l.created)}
}

// hasColumns is ErrShape unless table is a plain table with cols.
func hasColumns(ctx context.Context, tx *sql.Tx, table string, cols []string) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = ? AND sql LIKE 'CREATE TABLE%'`,
		table).Scan(&n); err != nil {
		return err
	}
	if n != 1 {
		return ErrShape
	}
	rows, err := tx.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return err
	}
	defer rows.Close()
	have := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		have[name] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range cols {
		if !have[c] {
			return ErrShape
		}
	}
	return nil
}

// maxReviewersJSON is the longest list of reviewers changesBy reads (in characters).
const maxReviewersJSON = 64 << 10

// changesBy are the logins of the repository's people (anyone can review a public one's)
// who ask for changes of change id's pull request as last synced, review.MaxChangesBy at
// most. The list is not trusted: what is not a list of reviewers names nobody.
func changesBy(ctx context.Context, tx *sql.Tx, id string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN e.type = 'object' THEN `+txt("json_extract(e.value, '$.login')", "64")+` ELSE '' END
FROM pr_snapshots s, json_each(CASE WHEN length(s.reviewers) > ?2 OR NOT json_valid(s.reviewers) THEN '[]'
  WHEN json_type(s.reviewers) = 'array' THEN s.reviewers ELSE '[]' END) e
WHERE s.change_id = ?1 AND CASE WHEN e.type = 'object'
  THEN json_extract(e.value, '$.state') = 'CHANGES_REQUESTED' AND json_extract(e.value, '$.insider') = 1 ELSE 0 END
LIMIT ?3`, id, maxReviewersJSON, review.MaxChangesBy)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var login string
		if err := rows.Scan(&login); err != nil {
			return nil, err
		}
		if review.ValidLogin(login) {
			out = append(out, login)
		}
	}
	return out, rows.Err()
}

// crossCounts reads the counts of change c (design.md 5.2 の 2).
func crossCounts(ctx context.Context, tx *sql.Tx, c *review.CrossChange) error {
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM threads WHERE change_id = ? AND origin = 'local' AND state IN ('open', 'addressed')`,
		c.ID).Scan(&c.Unresolved); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM threads t JOIN changes c ON c.id = t.change_id
WHERE t.change_id = ? AND c.state = 'published' AND t.gh_awaiting = 1 AND t.hold <> 'hold'`, c.ID).Scan(&c.Awaiting); err != nil {
		return err
	}
	err := tx.QueryRowContext(ctx, `SELECT `+txt("o.approval_kind", "32")+`,
  (SELECT count(*) FROM outbox p WHERE p.approval_id = o.approval_id AND p.change_id = o.change_id AND p.state IN ('pending', 'sending')),
  (SELECT count(*) FROM outbox p WHERE p.approval_id = o.approval_id AND p.change_id = o.change_id AND p.state = 'held'),
  (SELECT count(*) FROM outbox p WHERE p.approval_id = o.approval_id AND p.change_id = o.change_id AND p.state = 'failed')
FROM outbox o WHERE o.change_id = ? AND ifnull(o.approval_kind, '') <> 'artifact_pr'
ORDER BY o.created_at DESC, o.approval_id DESC LIMIT 1`, c.ID).
		Scan(&c.ApprovalKind, &c.OpsPending, &c.OpsHeld, &c.OpsFailed)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var synced sql.NullString
	var decision, checks sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT `+txt("state", "16")+`, substr(CAST(review_decision AS TEXT), 1, 32),
  CASE WHEN json_valid(checks) THEN substr(CAST(json_extract(checks, '$.state') AS TEXT), 1, 32) END,
  substr(CAST(synced_at AS TEXT), 1, 64), `+txt("head_oid", "64")+`,
  (SELECT `+txt("c.head_oid", "64")+` FROM changes c WHERE c.id = pr_snapshots.change_id), `+txt("base_branch", "256")+`,
  `+txt("merge_state", "32")+`
FROM pr_snapshots WHERE change_id = ?`, c.ID).Scan(&c.PRState, &decision, &checks, &synced, &c.PRHeadOID, &c.HeadOID, &c.PRBase, &c.Layer.MergeState)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	c.ReviewDecision, c.Checks = decision.String, checks.String
	if synced.Valid {
		c.SyncedAt = parseTime(synced.String)
	}
	if c.ChangesBy, err = changesBy(ctx, tx, c.ID); err != nil {
		return err
	}
	var handed sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT substr(CAST(handed_off_at AS TEXT), 1, 64) FROM rounds
WHERE change_id = ? AND closed_by IS NULL ORDER BY number DESC LIMIT 1`, c.ID).Scan(&handed)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if handed.Valid {
		c.HandedOffAt = parseTime(handed.String)
	}
	// A proposal of rewriting the pull request's title and body (openspec/changes/archive/2026-12-15-pr-edit
	// design.md 9 章の 5: the row's ✎), of one's own published change only.
	var edits int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pr_edits e JOIN changes c ON c.id = e.change_id
WHERE e.change_id = ? AND c.state = 'published'`, c.ID).Scan(&edits); err != nil {
		return err
	}
	c.Edit = edits > 0
	// The artifacts to put (openspec/changes/pr-artifacts design-write.md 4・7 章), of a pull
	// request that is still open, as last synced.
	if err := tx.QueryRowContext(ctx, `SELECT
  (SELECT count(*) FROM artifact_drafts d WHERE d.change_id = c.id),
  (SELECT count(*) FROM outbox o WHERE o.change_id = c.id AND o.approval_kind = 'artifact_pr' AND o.state IN ('pending', 'sending')),
  (SELECT count(*) FROM outbox o WHERE o.change_id = c.id AND o.approval_kind = 'artifact_pr' AND o.state = 'held'),
  (SELECT count(*) FROM outbox o WHERE o.change_id = c.id AND o.approval_kind = 'artifact_pr' AND o.state = 'failed')
FROM changes c WHERE c.id = ? AND c.state = 'published'
  AND NOT EXISTS (SELECT 1 FROM pr_snapshots s WHERE s.change_id = c.id AND s.state <> 'OPEN')`, c.ID).
		Scan(&c.Artifacts.Drafts, &c.Artifacts.Waiting, &c.Artifacts.Held, &c.Artifacts.Failed); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// The conversation's marks (openspec/changes/archive/2026-12-22-agent-watch design-status.md 11.1: ✉ and ⏳).
	m, err := conversationMarks(ctx, tx, c.ID)
	if err != nil {
		return err
	}
	c.Marks = m
	return nil
}
