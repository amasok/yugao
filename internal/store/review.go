package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ReadTx is the reading functions of a transaction on the review's tables: it has no
// function that writes (openspec/changes/archive/2026-12-07-approval-show design.md 2 章). Every query has its
// values as parameters.
type ReadTx struct {
	ctx context.Context
	tx  *sql.Tx
}

// Tx is a transaction on the review's tables: ReadTx's functions and the ones that write.
type Tx struct {
	ReadTx
}

func newTx(ctx context.Context, tx *sql.Tx) *Tx { return &Tx{ReadTx{ctx: ctx, tx: tx}} }

// Update runs fn in a write transaction (holding the write lock from its start, see Open):
// what fn reads stays true until it commits. Keep fn short: no git and no network in it.
func (s *Store) Update(ctx context.Context, fn func(*Tx) error) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if s.guard {
			// Checked under the write lock: a trigger added from a sandbox since the store
			// was opened does not run on this transaction's writes (existing.go).
			if err := noViewsOrTriggers(ctx, tx); err != nil {
				return err
			}
		}
		return fn(newTx(ctx, tx))
	})
}

// View runs fn in a read-only transaction (it neither waits for writers nor holds them).
func (s *Store) View(ctx context.Context, fn func(*Tx) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return fn(newTx(ctx, tx))
}

// DataVersion is SQLite's data_version on one connection kept for it: it changes when
// another connection (another process too) commits, so a reader can poll it cheaply.
func (s *Store) DataVersion(ctx context.Context) (int64, error) {
	s.dvMu.Lock()
	defer s.dvMu.Unlock()
	if s.dvConn == nil {
		c, err := s.db.Conn(ctx)
		if err != nil {
			return 0, err
		}
		s.dvConn = c
	}
	var v int64
	err := s.dvConn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&v)
	if err != nil {
		s.dvConn.Close()
		s.dvConn = nil
	}
	return v, err
}

// SchemaVersion is the store's version as the file records it now (PRAGMA user_version):
// another yugao may have migrated it since it was opened.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	return v, err
}

// timeLayout is fixed-width UTC, so that the text sorts as the time does.
const timeLayout = "2006-01-02T15:04:05.000000000Z"

func fmtTime(t time.Time) string { return t.UTC().Format(timeLayout) }

// parseTime reads a time of the store, in UTC. One that does not read is the zero time (no
// time), and so is one whose year in UTC is not of 1 to 9999: a time written with a zone can
// read and still be one (9999-12-31T23:00:00-05:00), JSON cannot hold it, and a whole list
// would not be told for the one row. Nor can JSON hold a zone of 24 hours, which reads
// (+24:00): the zone is not kept.
func parseTime(s string) time.Time {
	t, err := time.Parse(timeLayout, s)
	if err != nil {
		t, _ = time.Parse(time.RFC3339Nano, s)
	}
	t = t.UTC()
	if y := t.Year(); y < 1 || y > 9999 {
		return time.Time{}
	}
	return t
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return fmtTime(t)
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func isUnique(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && (se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || se.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return review.ErrNotFound
	}
	return err
}

// RepoMeta is the repository's row, and whether there is one.
func (t *ReadTx) RepoMeta() (review.RepoMeta, bool, error) {
	var m review.RepoMeta
	var owner, name, remote sql.NullString
	var at string
	err := t.tx.QueryRowContext(t.ctx, `SELECT owner, name, remote, updated_at FROM repo_meta WHERE id = 1`).Scan(&owner, &name, &remote, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return m, false, nil
	}
	if err != nil {
		return m, false, err
	}
	m.Owner, m.Name, m.Remote, m.UpdatedAt = owner.String, name.String, remote.String, parseTime(at)
	return m, true, nil
}

// InitRepoMeta writes the repository's row when there is none yet (it is written once).
func (t *Tx) InitRepoMeta(m review.RepoMeta) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT OR IGNORE INTO repo_meta (id, owner, name, remote, updated_at) VALUES (1, ?, ?, ?, ?)`,
		nullStr(m.Owner), nullStr(m.Name), nullStr(m.Remote), fmtTime(m.UpdatedAt))
	return err
}

const changeCols = `id, role, base_branch, head_branch, start_oid, base_oid, head_oid, reviewed_oid, turn, round, state,
  title, body, pr_number, pr_node_id, pr_url, created_by, created_at, updated_at, head_repo`

// changeSelect is changeCols with the columns no use case inserts (the link's signature).
// The references outside are in change_refs (refsFor, refs.go). The lane only
// SetChangeLane writes.
const changeSelect = changeCols + `, pr_link_sig, closed_by, lane, under_oid,
  CASE WHEN typeof(stack_number) = 'integer' THEN stack_number ELSE 0 END,
  CASE WHEN typeof(stack_position) = 'integer' THEN stack_position ELSE 0 END,
  CASE WHEN typeof(stack_size) = 'integer' THEN stack_size ELSE 0 END,
  CASE WHEN typeof(under_rewritten) = 'integer' AND under_rewritten = 1 THEN 1 ELSE 0 END`

func scanChange(sc interface{ Scan(...any) error }) (review.Change, error) {
	var c review.Change
	var reviewed, nodeID, prURL, sig, closedBy sql.NullString
	var prNumber sql.NullInt64
	var id, role, turn, state, by, created, updated, lane, under string
	var stackNumber, stackPosition, stackSize int64
	err := sc.Scan(&id, &role, &c.BaseBranch, &c.HeadBranch, &c.StartOID, &c.BaseOID, &c.HeadOID, &reviewed,
		&turn, &c.Round, &state, &c.Title, &c.Body, &prNumber, &nodeID, &prURL, &by, &created, &updated, &c.HeadRepo, &sig, &closedBy, &lane,
		&under, &stackNumber, &stackPosition, &stackSize, &c.UnderRewritten)
	if err != nil {
		return c, err
	}
	// What is not of its form (a sandbox may have written anything) is none.
	if review.ValidOID(under) {
		c.UnderOID = under
	} else {
		c.UnderRewritten = false
	}
	c.Stack = stackRef(stackNumber, stackPosition, stackSize)
	c.Lane = review.LaneOf(lane)
	if c.ID, err = changeID(id); err != nil {
		return review.Change{}, err
	}
	c.Role, c.Turn, c.State, c.CreatedBy = review.Role(role), review.Turn(turn), review.State(state), actor.Actor(by)
	c.ReviewedOID, c.PRNodeID, c.PRURL, c.PRNumber = reviewed.String, nodeID.String, prURL.String, int(prNumber.Int64)
	c.PRLinkSig, c.ClosedBy = sig.String, closedBy.String
	c.CreatedAt, c.UpdatedAt = parseTime(created), parseTime(updated)
	return c, nil
}

// InsertChange adds c. A live change of the same head branch makes it fail with
// review.ErrChangeExists.
func (t *Tx) InsertChange(c review.Change) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO changes (`+changeCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, string(c.Role), c.BaseBranch, c.HeadBranch, c.StartOID, c.BaseOID, c.HeadOID, nullStr(c.ReviewedOID),
		string(c.Turn), c.Round, string(c.State), c.Title, c.Body, nullInt(c.PRNumber), nullStr(c.PRNodeID), nullStr(c.PRURL),
		string(c.CreatedBy), fmtTime(c.CreatedAt), fmtTime(c.UpdatedAt), c.HeadRepo)
	if isUnique(err) {
		return review.ErrChangeExists
	}
	return err
}

// Change is the change id (review.ErrNotFound when there is none).
func (t *ReadTx) Change(id review.ChangeID) (review.Change, error) {
	c, err := scanChange(t.tx.QueryRowContext(t.ctx, `SELECT `+changeSelect+` FROM changes WHERE id = ?`, id))
	if err == nil {
		err = t.withRef(&c)
	}
	return c, notFound(err)
}

// LiveChangeByHead is one's own open or published change of the head branch, if any
// (another person's pull request may have a branch of the same name).
func (t *ReadTx) LiveChangeByHead(branch string) (review.Change, bool, error) {
	c, err := scanChange(t.tx.QueryRowContext(t.ctx,
		`SELECT `+changeSelect+` FROM changes WHERE head_branch = ? AND role = 'mine' AND state IN ('open','published')`, branch))
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err == nil {
		err = t.withRef(&c)
	}
	return c, err == nil, err
}

// LiveTheirs is the open change of another person's pull request number, if any
// (openspec/changes/archive/2026-12-06-review-others design-theirs.md 1.1: one per pull request).
func (t *ReadTx) LiveTheirs(number int) (review.Change, bool, error) {
	c, err := scanChange(t.tx.QueryRowContext(t.ctx,
		`SELECT `+changeSelect+` FROM changes WHERE pr_number = ? AND role = 'theirs' AND state = 'open'`, number))
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err == nil {
		err = t.withRef(&c)
	}
	return c, err == nil, err
}

// OpenTheirsCount is how many changes of other people's pull requests are open.
func (t *ReadTx) OpenTheirsCount() (int, error) {
	var n int
	err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM changes WHERE role = 'theirs' AND state = 'open'`).Scan(&n)
	return n, err
}

// InsertTheirs adds c, another person's pull request with its signed link. A second open
// change of the same pull request makes it fail with review.ErrChangeExists.
func (t *Tx) InsertTheirs(c review.Change) error {
	if c.Role != review.RoleTheirs {
		return errors.New("store: not a change of another person's pull request")
	}
	if err := t.InsertChange(c); err != nil {
		return err
	}
	return t.SetPRLinkSig(c.ID, c.PRLinkSig)
}

// Changes are all the changes, the newest first.
func (t *ReadTx) Changes() ([]review.Change, error) {
	return t.changesWhere(`ORDER BY created_at DESC, id DESC`)
}

// ChangesByHead are the changes of the head branch, in any state and of either role, the
// newest first.
func (t *ReadTx) ChangesByHead(branch string) ([]review.Change, error) {
	return t.changesWhere(`WHERE head_branch = ? ORDER BY created_at DESC, id DESC`, branch)
}

// changesWhere are the changes of the SQL after FROM changes, with their references.
func (t *ReadTx) changesWhere(where string, args ...any) ([]review.Change, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+changeSelect+` FROM changes `+where, args...)
	if err != nil {
		return nil, err
	}
	var out []review.Change
	for rows.Next() {
		c, err := scanChange(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if err := t.withRefs(out); err != nil {
		return nil, err
	}
	return out, nil
}

// FindIDs are the ids with prefix (review.PrefixChange or review.PrefixThread) that end in
// suffix (which must have passed review.ValidSuffix).
func (t *ReadTx) FindIDs(prefix, suffix string) ([]string, error) {
	var table string
	switch prefix {
	case review.PrefixChange:
		table = "changes"
	case review.PrefixThread:
		table = "threads"
	case review.PrefixComment:
		table = "comments"
	default:
		return nil, fmt.Errorf("unknown id prefix %q", prefix)
	}
	if !review.ValidSuffix(suffix) {
		return nil, nil
	}
	// substr on the end, not LIKE: the suffix is matched exactly.
	rows, err := t.tx.QueryContext(t.ctx, `SELECT id FROM `+table+` WHERE substr(id, -6) = ? LIMIT 2`, suffix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// UpdateChange writes the fields of c that the turn and the state move (not its title
// and description, which SetDescription writes: what was read of them went through
// termsafe, and writing it back would drop what termsafe dropped).
func (t *Tx) UpdateChange(c review.Change) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET base_branch = ?, base_oid = ?, head_oid = ?, reviewed_oid = ?,
  turn = ?, round = ?, state = ?, pr_number = ?, pr_node_id = ?, pr_url = ?, closed_by = ?, updated_at = ? WHERE id = ?`,
		c.BaseBranch, c.BaseOID, c.HeadOID, nullStr(c.ReviewedOID), string(c.Turn), c.Round, string(c.State),
		nullInt(c.PRNumber), nullStr(c.PRNodeID), nullStr(c.PRURL), nullStr(c.ClosedBy), fmtTime(c.UpdatedAt), c.ID)
	if isUnique(err) {
		return review.ErrChangeExists
	}
	return affectedOne(res, err)
}

// SetChangeLane writes the change's lane (#221, design.md 4.2), checked again here:
// one not in its form is review.ErrBadLane and nothing is written. "" clears it.
func (t *Tx) SetChangeLane(id review.ChangeID, lane review.Lane) error {
	if lane != "" && !review.ValidLane(string(lane)) {
		return review.ErrBadLane
	}
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET lane = ? WHERE id = ?`, string(lane), id)
	return affectedOne(res, err)
}

// SetHeadRepo writes the head's repository of another person's pull request
// (review.ForkHead's).
func (t *Tx) SetHeadRepo(id review.ChangeID, repo string) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET head_repo = ? WHERE id = ? AND role = 'theirs'`, repo, id)
	return affectedOne(res, err)
}

// SetDescription writes the change's title and description, each only when given.
func (t *Tx) SetDescription(id review.ChangeID, title, body *string, now time.Time) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET title = coalesce(?, title), body = coalesce(?, body), updated_at = ? WHERE id = ?`,
		title, body, fmtTime(now), id)
	return affectedOne(res, err)
}

// SetChangeHead writes the head and the merge-base read from git, only when the change's
// head is still fromHead (what the reader saw when it began reading): an older reading
// never overwrites a newer one. It reports whether it wrote.
func (t *Tx) SetChangeHead(m review.HeadMove, now time.Time) (bool, error) {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET head_oid = ?, base_oid = ?, updated_at = ? WHERE id = ? AND head_oid = ?`,
		m.Head, m.Base, fmtTime(now), m.ID, m.FromHead)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// stackRef is the stack of the three columns as read: none when they are not of their form.
func stackRef(number, position, size int64) review.StackRef {
	const most = int64(review.MaxPRNumber)
	if number < 0 || number > most || position < 0 || position > most || size < 0 || size > most {
		return review.StackRef{}
	}
	return review.StackRefOf(int(number), int(position), int(size))
}

// SetChangeUnder writes under, the lower layer's head last seen in the change's history
// ("" for none; openspec/changes/archive/2026-12-25-stacked-prs design.md 3.1), only while the change's head
// is still head (what the reader of git saw). It reports whether it wrote. The change's
// time of update stays: nothing the user did.
func (t *Tx) SetChangeUnder(id review.ChangeID, head, under string) (bool, error) {
	if under != "" && !review.ValidOID(under) {
		return false, errors.New("store: the lower layer's head is not a commit's id")
	}
	// Another lower head is not yet known to be rewritten away (SetUnderRewritten says).
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET under_rewritten = CASE WHEN under_oid = ? THEN under_rewritten ELSE 0 END,
  under_oid = ? WHERE id = ? AND head_oid = ?`, under, under, id, head)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SetUnderRewritten writes whether the lower layer's history has the change's recorded
// lower head no more (a rebase, an amend: review.StaleLowerRewritten), only while that
// head is still under. The change's time of update stays.
func (t *Tx) SetUnderRewritten(id review.ChangeID, under string, rewritten bool) error {
	_, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET under_rewritten = ? WHERE id = ? AND under_oid = ? AND under_oid <> ''`,
		rewritten, id, under)
	return err
}

// SetChangeStack writes GitHub's stack the change's pull request is in as a sync read it
// (the zero value for none). One not of its form is written as none.
func (t *Tx) SetChangeStack(id review.ChangeID, s review.StackRef) error {
	if !s.Valid() {
		s = review.StackRef{}
	}
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET stack_number = ?, stack_position = ?, stack_size = ? WHERE id = ?`,
		s.Number, s.Position, s.Size, id)
	return affectedOne(res, err)
}

func affectedOne(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return review.ErrNotFound
	}
	return nil
}

const threadCols = `id, change_id, state, path, side, start_line, line, commit_oid, base_oid,
  cur_path, cur_start_line, cur_line, outdated, created_by, created_at, updated_at, about, about_quote, question`

// threadSelect is threadCols with the columns of a GitHub thread (written only by the
// sync, githubThreadCols).
const threadSelect = threadCols + `, origin, gh_node_id, gh_subject, gh_outdated_local, gh_can_reply, gh_can_resolve,
  gh_gone, gh_awaiting, gh_local_at, resolve_on_send, hold, gh_first_comment`

func scanThread(sc interface{ Scan(...any) error }) (review.Thread, error) {
	var th review.Thread
	var path, side, commit, base, curPath, about, quote, origin, nodeID, subject, localAt, first sql.NullString
	var start, line, curStart, curLine sql.NullInt64
	var id, chg, state, by, created, updated, hold string
	err := sc.Scan(&id, &chg, &state, &path, &side, &start, &line, &commit, &base,
		&curPath, &curStart, &curLine, &th.Outdated, &by, &created, &updated, &about, &quote, &th.Question,
		&origin, &nodeID, &subject, &th.GH.OutdatedLocal, &th.GH.CanReply, &th.GH.CanResolve, &th.GH.Gone, &th.GH.Awaiting, &localAt,
		&th.ResolveOnSend, &hold, &first)
	if err != nil {
		return th, err
	}
	if th.ID, err = threadID(id); err != nil {
		return review.Thread{}, err
	}
	if th.ChangeID, err = changeID(chg); err != nil {
		return review.Thread{}, err
	}
	th.State, th.CreatedBy, th.Hold = review.ThreadState(state), actor.Actor(by), review.Hold(hold)
	th.BaseOID = base.String
	th.Origin = review.Origin(origin.String)
	th.Question = th.Question && !th.IsGitHub() // (yugao makes none on GitHub's: the row was rewritten)
	th.GH.NodeID, th.GH.Subject, th.GH.FirstComment = nodeID.String, review.GHSubject(subject.String), first.String
	if localAt.Valid {
		th.GH.LocalAt = parseTime(localAt.String)
	}
	// A line thread has a path and a line; a GitHub thread on a whole file, or whose
	// path was not used, has a path to show and no line. A local thread about the title or
	// the body has no path: its lines are the body's, and outdated tells that its text was
	// rewritten (About's alone, never th.Outdated).
	switch part := review.BodyPart(about.String); {
	case path.Valid && line.Valid:
		th.Anchor = &anchor.Anchor{Path: path.String, Side: anchor.Side(side.String), StartLine: int(start.Int64),
			Line: int(line.Int64), CommitOID: commit.String}
	case path.Valid && th.IsGitHub():
		th.GH.Path = path.String
	case !path.Valid && !th.IsGitHub() && review.ValidBodyPart(part):
		th.About = &review.BodyPlace{Part: part, StartLine: int(start.Int64), Line: int(line.Int64), Quote: quote.String, Changed: th.Outdated}
		th.Outdated = false
	}
	if curPath.Valid {
		th.Current = &review.Position{Path: curPath.String, StartLine: int(curStart.Int64), Line: int(curLine.Int64)}
	}
	th.CreatedAt, th.UpdatedAt = parseTime(created), parseTime(updated)
	return th, nil
}

func threadArgs(th review.Thread) (path, side, start, line, commit, curPath, curStart, curLine any) {
	if a := th.Anchor; a != nil {
		path, side, start, line, commit = a.Path, string(a.Side), a.StartLine, a.Line, a.CommitOID
	}
	if c := th.Current; c != nil {
		curPath, curStart, curLine = c.Path, c.StartLine, c.Line
	}
	return
}

// InsertThread adds th.
func (t *Tx) InsertThread(th review.Thread) error {
	path, side, start, line, commit, curPath, curStart, curLine := threadArgs(th)
	outdated := th.Outdated
	var about, quote any
	if p := th.About; p != nil {
		if th.Anchor != nil || th.Current != nil {
			return errors.New("store: a thread both on the diff and about the title or the body")
		}
		about, quote, start, line, outdated = string(p.Part), p.Quote, nullInt(p.StartLine), nullInt(p.Line), p.Changed
	}
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO threads (`+threadCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		th.ID, th.ChangeID, string(th.State), path, side, start, line, commit, nullStr(th.BaseOID),
		curPath, curStart, curLine, outdated, string(th.CreatedBy), fmtTime(th.CreatedAt), fmtTime(th.UpdatedAt), about, quote, th.Question)
	return err
}

// Thread is the thread id (review.ErrNotFound when there is none).
func (t *ReadTx) Thread(id review.ThreadID) (review.Thread, error) {
	th, err := scanThread(t.tx.QueryRowContext(t.ctx, `SELECT `+threadSelect+` FROM threads WHERE id = ?`, id))
	return th, notFound(err)
}

// Threads are the change's threads, in the order they were made.
func (t *ReadTx) Threads(changeID review.ChangeID) ([]review.Thread, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+threadSelect+` FROM threads WHERE change_id = ? ORDER BY rowid`, changeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.Thread
	for rows.Next() {
		th, err := scanThread(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, th)
	}
	return out, rows.Err()
}

// UpdateThread writes the thread's state, current position and outdated mark (its
// original position and whether it is a question never change). A GitHub thread's position and outdated are the
// sync's (UpdateGHThread), and those of a thread about the title or the body are
// MoveBodyThread's: only its state is written here.
func (t *Tx) UpdateThread(th review.Thread) error {
	_, _, _, _, _, curPath, curStart, curLine := threadArgs(th)
	res, err := t.tx.ExecContext(t.ctx, `UPDATE threads SET state = ?,
  cur_path = CASE WHEN origin = 'github' THEN cur_path ELSE ? END,
  cur_start_line = CASE WHEN origin = 'github' THEN cur_start_line ELSE ? END,
  cur_line = CASE WHEN origin = 'github' THEN cur_line ELSE ? END,
  outdated = CASE WHEN origin = 'github' OR about IS NOT NULL THEN outdated ELSE ? END, updated_at = ? WHERE id = ?`,
		string(th.State), curPath, curStart, curLine, th.Outdated, fmtTime(th.UpdatedAt), th.ID)
	return affectedOne(res, err)
}

// SetThreadChoices writes the user's choices of a GitHub thread: resolving it when the
// replies are sent, and holding it from the agent (design.md 3.2).
func (t *Tx) SetThreadChoices(th review.Thread) error {
	hold := th.Hold
	if hold == "" {
		hold = review.HoldAuto
	}
	res, err := t.tx.ExecContext(t.ctx, `UPDATE threads SET resolve_on_send = ?, hold = ?, updated_at = ?
  WHERE id = ? AND origin = 'github'`, th.ResolveOnSend, string(hold), fmtTime(th.UpdatedAt), th.ID)
	return affectedOne(res, err)
}

// DeleteThread removes the thread and its comments, fix links, marks, plan, proposals'
// versions, withdrawn drafts and suggestions to withdraw (the foreign keys hold: they go
// first).
func (t *Tx) DeleteThread(id review.ThreadID) error {
	for _, q := range []string{`DELETE FROM comments WHERE thread_id = ?`, `DELETE FROM fix_links WHERE thread_id = ?`,
		`DELETE FROM thread_marks WHERE thread_id = ?`, `DELETE FROM thread_plans WHERE thread_id = ?`,
		`DELETE FROM proposal_versions WHERE thread_id = ?`, `DELETE FROM withdrawn_drafts WHERE thread_id = ?`,
		`DELETE FROM withdraw_suggestions WHERE thread_id = ?`} {
		if _, err := t.tx.ExecContext(t.ctx, q, id); err != nil {
			return err
		}
	}
	res, err := t.tx.ExecContext(t.ctx, `DELETE FROM threads WHERE id = ?`, id)
	return affectedOne(res, err)
}

const commentCols = `c.id, c.thread_id, c.author, c.state, c.body, c.round, c.created_at, c.updated_at,
  c.origin, c.gh_node_id, c.gh_url, c.gh_kind, c.gh_review_state, c.gh_author_type, c.gh_insider, c.gh_edited, c.gh_local_at,
  c.hidden_html, c.truncated, c.seen, c.agent_visible, c.imported_at`

func scanComment(sc interface{ Scan(...any) error }) (review.Comment, error) {
	var c review.Comment
	var round sql.NullInt64
	var origin, nodeID, url, kind, reviewState, authorType, localAt, imported sql.NullString
	var id, th, author, state, created, updated string
	err := sc.Scan(&id, &th, &author, &state, &c.Body, &round, &created, &updated,
		&origin, &nodeID, &url, &kind, &reviewState, &authorType, &c.GH.Insider, &c.GH.Edited, &localAt,
		&c.GH.HiddenHTML, &c.GH.Truncated, &c.Seen, &c.AgentVisible, &imported)
	if err != nil {
		return c, err
	}
	if c.ID, err = commentID(id); err != nil {
		return review.Comment{}, err
	}
	if c.ThreadID, err = threadID(th); err != nil {
		return review.Comment{}, err
	}
	c.Author, c.State, c.Round = actor.Actor(author), review.CommentState(state), int(round.Int64)
	c.CreatedAt, c.UpdatedAt = parseTime(created), parseTime(updated)
	c.Origin = review.Origin(origin.String)
	c.GH.NodeID, c.GH.URL, c.GH.Kind, c.GH.ReviewState, c.GH.AuthorType =
		nodeID.String, url.String, kind.String, reviewState.String, authorType.String
	if localAt.Valid {
		c.GH.LocalAt = parseTime(localAt.String)
	}
	if imported.Valid {
		c.ImportedAt = parseTime(imported.String)
	}
	return c, nil
}

// InsertComment adds c.
func (t *Tx) InsertComment(c review.Comment) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at)
  VALUES (?,?,?,?,?,?,?,?)`,
		c.ID, c.ThreadID, string(c.Author), string(c.State), c.Body, nullInt(c.Round), fmtTime(c.CreatedAt), fmtTime(c.UpdatedAt))
	return err
}

// Comment is the comment id (review.ErrNotFound when there is none).
func (t *ReadTx) Comment(id review.CommentID) (review.Comment, error) {
	c, err := scanComment(t.tx.QueryRowContext(t.ctx, `SELECT `+commentCols+` FROM comments c WHERE c.id = ?`, id))
	return c, notFound(err)
}

// Comments are the thread's comments, in the order they were written.
func (t *ReadTx) Comments(threadID review.ThreadID) ([]review.Comment, error) {
	return t.comments(`SELECT `+commentCols+` FROM comments c WHERE c.thread_id = ? ORDER BY c.rowid`, string(threadID))
}

// CommentsOfChange are the comments of every thread of the change, in the order they were
// written.
func (t *ReadTx) CommentsOfChange(changeID review.ChangeID) ([]review.Comment, error) {
	return t.comments(`SELECT `+commentCols+` FROM comments c JOIN threads th ON th.id = c.thread_id
  WHERE th.change_id = ? ORDER BY c.rowid`, string(changeID))
}

func (t *ReadTx) comments(q string, arg string) ([]review.Comment, error) {
	rows, err := t.tx.QueryContext(t.ctx, q, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.Comment
	for rows.Next() {
		c, err := scanComment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateComment writes the comment's state, body and round.
func (t *Tx) UpdateComment(c review.Comment) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE comments SET state = ?, body = ?, round = ?, updated_at = ? WHERE id = ?`,
		string(c.State), c.Body, nullInt(c.Round), fmtTime(c.UpdatedAt), c.ID)
	return affectedOne(res, err)
}

// DeleteComment removes the comment.
func (t *Tx) DeleteComment(id review.CommentID) error {
	res, err := t.tx.ExecContext(t.ctx, `DELETE FROM comments WHERE id = ?`, id)
	return affectedOne(res, err)
}

const roundCols = `change_id, number, handed_off_at, handed_off_oid, requested_at, requested_oid, message, closed_by`

func scanRound(sc interface{ Scan(...any) error }) (review.Round, error) {
	var r review.Round
	var chg, handed string
	var requestedAt, requestedOID, message, closedBy sql.NullString
	err := sc.Scan(&chg, &r.Number, &handed, &r.HandedOffOID, &requestedAt, &requestedOID, &message, &closedBy)
	if err != nil {
		return r, err
	}
	if r.ChangeID, err = changeID(chg); err != nil {
		return review.Round{}, err
	}
	r.HandedOffAt = parseTime(handed)
	if requestedAt.Valid {
		r.RequestedAt = parseTime(requestedAt.String)
	}
	r.RequestedOID, r.Message, r.ClosedBy = requestedOID.String, message.String, closedBy.String
	return r, nil
}

// InsertRound adds r.
func (t *Tx) InsertRound(r review.Round) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO rounds (`+roundCols+`) VALUES (?,?,?,?,?,?,?,?)`,
		r.ChangeID, r.Number, fmtTime(r.HandedOffAt), r.HandedOffOID, nullTime(r.RequestedAt), nullStr(r.RequestedOID),
		nullStr(r.Message), nullStr(r.ClosedBy))
	return err
}

// OpenRound is the change's round that has not ended, if any.
func (t *ReadTx) OpenRound(changeID review.ChangeID) (review.Round, bool, error) {
	return t.oneRound(`SELECT `+roundCols+` FROM rounds WHERE change_id = ? AND closed_by IS NULL ORDER BY number DESC LIMIT 1`, changeID)
}

// LastClosedRound is the change's latest round that has ended, if any.
func (t *ReadTx) LastClosedRound(changeID review.ChangeID) (review.Round, bool, error) {
	return t.oneRound(`SELECT `+roundCols+` FROM rounds WHERE change_id = ? AND closed_by IS NOT NULL ORDER BY number DESC LIMIT 1`, changeID)
}

// LastRequestedRound is the change's latest round the agent closed by asking for a review
// (the head the user was last asked to review), if any.
func (t *ReadTx) LastRequestedRound(changeID review.ChangeID) (review.Round, bool, error) {
	return t.oneRound(`SELECT `+roundCols+` FROM rounds WHERE change_id = ? AND requested_oid IS NOT NULL ORDER BY number DESC LIMIT 1`, changeID)
}

func (t *ReadTx) oneRound(q string, changeID review.ChangeID) (review.Round, bool, error) {
	r, err := scanRound(t.tx.QueryRowContext(t.ctx, q, changeID))
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

// UpdateRound writes how the round ended.
func (t *Tx) UpdateRound(r review.Round) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE rounds SET requested_at = ?, requested_oid = ?, message = ?, closed_by = ?
  WHERE change_id = ? AND number = ?`,
		nullTime(r.RequestedAt), nullStr(r.RequestedOID), nullStr(r.Message), nullStr(r.ClosedBy), r.ChangeID, r.Number)
	return affectedOne(res, err)
}
