package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The pull request's side of a change (openspec/changes/archive/2026-12-04-review-response design.md 3.1):
// the GitHub threads and comments the sync copies, the pull request as last read, the
// link's signature and the pause after GitHub's rate limit. Only the sync (and, later, the
// outbox's results) writes the rows of origin github; the use cases write local ones.

func ghThreadArgs(th review.Thread) []any {
	path, side, start, line, commit, curPath, curStart, curLine := threadArgs(th)
	if th.Anchor == nil && th.GH.Path != "" {
		path = th.GH.Path
	}
	var nodeID, subject any
	if th.GH.NodeID != "" {
		nodeID = th.GH.NodeID
	}
	if th.GH.Subject != "" {
		subject = string(th.GH.Subject)
	}
	return []any{path, side, start, line, commit, curPath, curStart, curLine, th.Outdated, nodeID, subject,
		th.GH.OutdatedLocal, th.GH.CanReply, th.GH.CanResolve, th.GH.Gone, th.GH.Awaiting, nullTime(th.GH.LocalAt),
		nullStr(th.GH.FirstComment)}
}

// InsertGHThread adds th as a GitHub thread (origin github).
func (t *Tx) InsertGHThread(th review.Thread) error {
	args := append([]any{th.ID, th.ChangeID, string(th.State), string(th.CreatedBy), fmtTime(th.CreatedAt), fmtTime(th.UpdatedAt)},
		ghThreadArgs(th)...)
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin,
  path, side, start_line, line, commit_oid, cur_path, cur_start_line, cur_line, outdated, gh_node_id, gh_subject,
  gh_outdated_local, gh_can_reply, gh_can_resolve, gh_gone, gh_awaiting, gh_local_at, gh_first_comment)
  VALUES (?,?,?,?,?,?,'github',?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, args...)
	return err
}

// UpdateGHThread writes what the sync copies of a GitHub thread: its state, its original
// and current positions, outdated and the columns of GitHub. A local thread is not
// touched (review.ErrNotFound). The first comment, once recorded, is never written again.
func (t *Tx) UpdateGHThread(th review.Thread) error {
	args := append([]any{string(th.State), fmtTime(th.UpdatedAt)}, ghThreadArgs(th)...)
	args = append(args, th.ID)
	res, err := t.tx.ExecContext(t.ctx, `UPDATE threads SET state = ?, updated_at = ?,
  path = ?, side = ?, start_line = ?, line = ?, commit_oid = ?, cur_path = ?, cur_start_line = ?, cur_line = ?, outdated = ?,
  gh_node_id = ?, gh_subject = ?, gh_outdated_local = ?, gh_can_reply = ?, gh_can_resolve = ?, gh_gone = ?, gh_awaiting = ?,
  gh_local_at = ?, gh_first_comment = COALESCE(gh_first_comment, ?)
  WHERE id = ? AND origin = 'github'`, args...)
	return affectedOne(res, err)
}

func ghCommentArgs(c review.Comment) []any {
	return []any{nullStr(c.GH.NodeID), nullStr(c.GH.URL), nullStr(c.GH.Kind), nullStr(c.GH.ReviewState), nullStr(c.GH.AuthorType),
		c.GH.Insider, c.GH.Edited, nullTime(c.GH.LocalAt), c.GH.HiddenHTML, c.GH.Truncated, c.Seen, c.AgentVisible, nullTime(c.ImportedAt)}
}

// InsertGHComment adds c as a GitHub comment (origin github, sent).
func (t *Tx) InsertGHComment(c review.Comment) error {
	args := append([]any{c.ID, c.ThreadID, string(c.Author), c.Body, fmtTime(c.CreatedAt), fmtTime(c.UpdatedAt)}, ghCommentArgs(c)...)
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin,
  gh_node_id, gh_url, gh_kind, gh_review_state, gh_author_type, gh_insider, gh_edited, gh_local_at, hidden_html, truncated,
  seen, agent_visible, imported_at)
  VALUES (?,?,?,'sent_local',?,?,?,'github',?,?,?,?,?,?,?,?,?,?,?,?,?)`, args...)
	return err
}

// UpdateGHComment writes what the sync copies of a GitHub comment. A local comment is not
// touched (review.ErrNotFound).
func (t *Tx) UpdateGHComment(c review.Comment) error {
	args := append([]any{string(c.Author), c.Body, fmtTime(c.CreatedAt), fmtTime(c.UpdatedAt)}, ghCommentArgs(c)...)
	args = append(args, c.ID)
	res, err := t.tx.ExecContext(t.ctx, `UPDATE comments SET author = ?, body = ?, created_at = ?, updated_at = ?,
  gh_node_id = ?, gh_url = ?, gh_kind = ?, gh_review_state = ?, gh_author_type = ?, gh_insider = ?, gh_edited = ?, gh_local_at = ?,
  hidden_html = ?, truncated = ?, seen = ?, agent_visible = ?, imported_at = ?
  WHERE id = ? AND origin = 'github'`, args...)
	return affectedOne(res, err)
}

// SetPRLink links a change (open, or published) to a pull request with the link's
// signature and marks it published (the user's L and N, design.md 2.5).
func (t *Tx) SetPRLink(l review.SignedPRLink, now time.Time) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET state = 'published', pr_number = ?, pr_node_id = ?, pr_url = ?,
  pr_link_sig = ?, updated_at = ? WHERE id = ? AND state IN ('open','published')`, l.Number, l.NodeID, l.URL, l.Sig, fmtTime(now), l.ChangeID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return review.ErrChangeClosed
	}
	return t.dropStackProposal(l.ChangeID)
}

// SetPRLinkSig writes the signature of the change's link to its pull request.
func (t *Tx) SetPRLinkSig(changeID review.ChangeID, sig string) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET pr_link_sig = ? WHERE id = ?`, sig, changeID)
	return affectedOne(res, err)
}

// LiveChangesOfPR are one's own open and published changes linked to pull request number
// (another person's pull request is LiveTheirs).
func (t *ReadTx) LiveChangesOfPR(number int) ([]review.Change, error) {
	return t.changesWhere(`WHERE pr_number = ? AND role = 'mine' AND state IN ('open','published')`, number)
}

const snapshotCols = `change_id, number, node_id, state, is_draft, head_oid, base_branch, review_decision, mergeable, merge_state,
  merge_methods, checks, reviewers, viewer_id, viewer_login, complete, read_at, synced_at, author,
  title, body, body_cut, text_read`

// checksCol is the JSON of the column checks: the checks' summary, and who resolved each
// thread (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 4.3), which is only of the last
// reading as the checks are and so is kept with them, without a column of its own.
type checksCol struct {
	review.Checks
	ResolvedBy map[string]string `json:"resolved_by,omitempty"`
}

// PRSnapshot is the change's pull request as last read, if it was.
func (t *ReadTx) PRSnapshot(id review.ChangeID) (review.PRSnapshot, bool, error) {
	var s review.PRSnapshot
	var decision, mergeable, mergeState sql.NullString
	var chg, methods, checks, reviewers, readAt, syncedAt, author string
	err := t.tx.QueryRowContext(t.ctx, `SELECT `+snapshotCols+` FROM pr_snapshots WHERE change_id = ?`, id).Scan(
		&chg, &s.Number, &s.NodeID, &s.State, &s.IsDraft, &s.HeadOID, &s.BaseBranch, &decision, &mergeable, &mergeState,
		&methods, &checks, &reviewers, &s.ViewerID, &s.ViewerLogin, &s.Complete, &readAt, &syncedAt, &author,
		&s.Title, &s.Body, &s.BodyCut, &s.TextRead)
	if errors.Is(err, sql.ErrNoRows) {
		return s, false, nil
	}
	if err != nil {
		return s, false, err
	}
	if s.ChangeID, err = changeID(chg); err != nil {
		return review.PRSnapshot{}, false, err
	}
	s.ReviewDecision, s.Mergeable, s.MergeState = decision.String, mergeable.String, mergeState.String
	s.ReadAt, s.SyncedAt = parseTime(readAt), parseTime(syncedAt)
	// The JSON columns are decoded through termsafe (a \u escape is a control character
	// only once decoded). A column that does not decode is left empty: the next sync
	// writes it again.
	_ = termsafe.Unmarshal([]byte(methods), &s.MergeMethods)
	var col checksCol
	if termsafe.Unmarshal([]byte(checks), &col) == nil {
		s.Checks = col.Checks
		for id, login := range col.ResolvedBy {
			if !review.ValidLogin(login) {
				delete(col.ResolvedBy, id)
			}
		}
		s.ResolvedBy = col.ResolvedBy
	}
	_ = termsafe.Unmarshal([]byte(reviewers), &s.Reviewers)
	if author != "" {
		var a review.PRAuthor
		if termsafe.Unmarshal([]byte(author), &a) == nil {
			if !review.ValidLogin(a.Login) {
				a.Login = ""
			}
			s.Author = &a
		}
	}
	return s, true, nil
}

// PutPRSnapshot writes the change's pull request as read (one row per change).
func (t *Tx) PutPRSnapshot(s review.PRSnapshot) error {
	methods, err := json.Marshal(nonNil(s.MergeMethods))
	if err != nil {
		return err
	}
	if s.Checks.Items == nil {
		s.Checks.Items = []review.CheckItem{}
	}
	checks, err := json.Marshal(checksCol{Checks: s.Checks, ResolvedBy: s.ResolvedBy})
	if err != nil {
		return err
	}
	if s.Reviewers == nil {
		s.Reviewers = []review.Reviewer{}
	}
	reviewers, err := json.Marshal(s.Reviewers)
	if err != nil {
		return err
	}
	author := ""
	if s.Author != nil {
		b, err := json.Marshal(s.Author)
		if err != nil {
			return err
		}
		author = string(b)
	}
	if !s.TextRead {
		// A snapshot without the title and body read (#166) does not empty those written.
		s.Title, s.Body, s.BodyCut = "", "", false
	}
	_, err = t.tx.ExecContext(t.ctx, `INSERT INTO pr_snapshots (`+snapshotCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
  ON CONFLICT (change_id) DO UPDATE SET number = excluded.number, node_id = excluded.node_id, state = excluded.state,
  is_draft = excluded.is_draft, head_oid = excluded.head_oid, base_branch = excluded.base_branch,
  review_decision = excluded.review_decision, mergeable = excluded.mergeable, merge_state = excluded.merge_state,
  merge_methods = excluded.merge_methods, checks = excluded.checks, reviewers = excluded.reviewers,
  viewer_id = excluded.viewer_id, viewer_login = excluded.viewer_login, complete = excluded.complete,
  read_at = excluded.read_at, synced_at = excluded.synced_at, author = excluded.author,
  title = CASE WHEN excluded.text_read THEN excluded.title ELSE pr_snapshots.title END,
  body = CASE WHEN excluded.text_read THEN excluded.body ELSE pr_snapshots.body END,
  body_cut = CASE WHEN excluded.text_read THEN excluded.body_cut ELSE pr_snapshots.body_cut END,
  text_read = CASE WHEN excluded.text_read THEN excluded.text_read ELSE pr_snapshots.text_read END`,
		s.ChangeID, s.Number, s.NodeID, s.State, s.IsDraft, s.HeadOID, s.BaseBranch, nullStr(s.ReviewDecision),
		nullStr(s.Mergeable), nullStr(s.MergeState), string(methods), string(checks), string(reviewers),
		s.ViewerID, s.ViewerLogin, s.Complete, fmtTime(s.ReadAt), fmtTime(s.SyncedAt), author,
		s.Title, s.Body, s.BodyCut, s.TextRead)
	return err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Backoff is the pause after GitHub's rate limit that the processes share (design.md
// 2.1), if there is one: until when, and how long the last pause was.
func (t *ReadTx) Backoff() (until time.Time, sec int, ok bool, err error) {
	var at string
	err = t.tx.QueryRowContext(t.ctx, `SELECT until_at, backoff_sec FROM gh_backoff WHERE id = 1`).Scan(&at, &sec)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, 0, false, nil
	}
	if err != nil {
		return time.Time{}, 0, false, err
	}
	return parseTime(at), sec, true, nil
}

// SetBackoff writes the pause: no sync until until; sec (60 to 900) is how long it is.
func (t *Tx) SetBackoff(until time.Time, sec int) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO gh_backoff (id, until_at, backoff_sec) VALUES (1, ?, ?)
  ON CONFLICT (id) DO UPDATE SET until_at = excluded.until_at, backoff_sec = excluded.backoff_sec`, fmtTime(until), sec)
	return err
}

// ClearBackoff takes the pause away (a sync went through).
func (t *Tx) ClearBackoff() error {
	_, err := t.tx.ExecContext(t.ctx, `DELETE FROM gh_backoff WHERE id = 1`)
	return err
}
