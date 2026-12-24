package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The conversation with the agent (agent_messages, migration 18, openspec/changes/archive/2026-12-17-tui-redesign
// design-store.md 3 章). Anyone who can write the .git directory can write the table, so a
// row is not trusted: one of no known kind, or whose id or change does not read, is left out;
// a line that is no positive integer is none. The callers decide what of the rest to show
// (an agent sees no writer of an unknown kind, app.Query.Messages).

const messageCols = `ifnull(CAST(id AS TEXT), ''), ifnull(CAST(change_id AS TEXT), ''), ifnull(CAST(author AS TEXT), ''),
  ifnull(CAST(kind AS TEXT), ''), ifnull(CAST(body AS TEXT), ''), ifnull(CAST(path AS TEXT), ''),
  CASE WHEN typeof(line) = 'integer' AND line > 0 THEN line ELSE 0 END, ifnull(CAST(thread_id AS TEXT), ''),
  ifnull(CAST(created_at AS TEXT), ''), ifnull(CAST(request_id AS TEXT), ''),
  CASE WHEN proposal_kind IN ('reply', 'plan') THEN proposal_kind ELSE '' END,
  CASE WHEN typeof(proposal_version) = 'integer' AND proposal_version BETWEEN 1 AND 1000000000 THEN proposal_version ELSE 0 END`

// InsertMessage adds message m. Past review.MaxMessagesPerChange of its change, the oldest
// an agent said goes first (never one of the user's nor user:auto's, nor of another kind);
// when there is none, it is refused with review.ErrTooManyMessages.
func (t *Tx) InsertMessage(m review.Message) error {
	var n int
	if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM agent_messages WHERE change_id = ?`, m.ChangeID).Scan(&n); err != nil {
		return err
	}
	for ; n >= review.MaxMessagesPerChange; n-- {
		res, err := t.tx.ExecContext(t.ctx, `DELETE FROM agent_messages WHERE rowid = (SELECT rowid FROM agent_messages
  WHERE change_id = ? AND kind = 'say' AND substr(CAST(author AS TEXT), 1, 5) <> 'user:' ORDER BY rowid LIMIT 1)`, m.ChangeID)
		if err != nil {
			return err
		}
		if k, err := res.RowsAffected(); err != nil {
			return err
		} else if k == 0 {
			return review.ErrTooManyMessages
		}
	}
	var line any
	if m.Line > 0 {
		line = m.Line
	}
	var pkind, pversion any
	if review.ValidProposalKind(m.ProposalKind) {
		pkind = string(m.ProposalKind)
		if m.ProposalVersion > 0 {
			pversion = m.ProposalVersion
		}
	}
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO agent_messages (id, change_id, author, kind, body, path, line, thread_id, created_at, request_id,
  proposal_kind, proposal_version) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, m.ID, m.ChangeID, string(m.Author), string(m.Kind), m.Body,
		nullString(m.Path), line, nullString(string(m.ThreadID)), fmtTime(m.CreatedAt), nullString(m.RequestID), pkind, pversion)
	return err
}

// Messages are change changeID's messages in the order said; with after, only those said
// after the message of that id (review.ErrNoMessage when the change has none of it).
func (t *ReadTx) Messages(changeID review.ChangeID, after string) ([]review.Message, error) {
	var row int64
	if after != "" {
		r, err := t.MessageRow(changeID, after)
		if err != nil {
			return nil, err
		}
		row = r
	}
	return t.MessagesAfterRow(changeID, row)
}

// Message is the message of id, of whichever change (review.ErrNoMessage when there is none,
// or its row is of no message's form).
func (t *ReadTx) Message(id string) (review.Message, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+messageCols+` FROM agent_messages WHERE id = ?`, id)
	if err != nil {
		return review.Message{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return review.Message{}, err
		}
		return review.Message{}, review.ErrNoMessage
	}
	m, ok, err := scanMessage(rows)
	if err != nil {
		return review.Message{}, err
	}
	if !ok {
		return review.Message{}, review.ErrNoMessage
	}
	return m, nil
}

// MessageRow is the position (rowid) of change changeID's message id, review.ErrNoMessage
// when the change has none of it. A wait reads on from the position, so a message removed
// meanwhile (review.MaxMessagesPerChange) does not stop it (design-wait.md 2.4).
func (t *ReadTx) MessageRow(changeID review.ChangeID, id string) (int64, error) {
	var r int64
	err := t.tx.QueryRowContext(t.ctx, `SELECT rowid FROM agent_messages WHERE change_id = ? AND id = ?`, changeID, id).Scan(&r)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, review.ErrNoMessage
	}
	return r, err
}

// LastMessageRow is the position of change changeID's last message of an id that reads (0
// when it has none): where a wait from now starts. The id is that of the last such message
// whose writer and thread ("" for none) shown says yes to ("" for none): the cursor of a
// wait from now, which names no message its reader is not shown. Only the ids, the writers
// and the threads are read.
func (t *ReadTx) LastMessageRow(changeID review.ChangeID, shown func(actor.Actor, review.ThreadID) bool) (int64, string, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT rowid, ifnull(CAST(id AS TEXT), ''), ifnull(CAST(author AS TEXT), ''),
  ifnull(CAST(kind AS TEXT), ''), ifnull(CAST(thread_id AS TEXT), '') FROM agent_messages WHERE change_id = ? ORDER BY rowid DESC`, changeID)
	if err != nil {
		return 0, "", err
	}
	defer rows.Close()
	var row int64
	for rows.Next() {
		var r int64
		var id, author, kind, th string
		if err := rows.Scan(&r, &id, &author, &kind, &th); err != nil {
			return 0, "", err
		}
		if !review.ValidID(review.PrefixMessage, id) || !review.ValidMessageKind(review.MessageKind(kind)) {
			continue
		}
		if row == 0 {
			row = r
		}
		// The thread as scanMessage reads it (none when of no id's form).
		tid, _ := threadID(th)
		if shown(actor.Actor(author), tid) {
			return row, id, nil
		}
	}
	return row, "", rows.Err()
}

// MessagesAfterRow are change changeID's messages said after position row (all for 0), in
// the order said: Messages read from a position (MessageRow, LastMessageRow).
func (t *ReadTx) MessagesAfterRow(changeID review.ChangeID, row int64) ([]review.Message, error) {
	q := `SELECT ` + messageCols + ` FROM agent_messages WHERE change_id = ?`
	args := []any{changeID}
	if row > 0 {
		q += ` AND rowid > ?`
		args = append(args, row)
	}
	rows, err := t.tx.QueryContext(t.ctx, q+` ORDER BY rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.Message
	for rows.Next() {
		m, ok, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		if !ok || m.ChangeID != changeID {
			continue
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// scanMessage reads a row of messageCols: false when it is of no message's form (its id,
// change or kind does not read).
func scanMessage(rows *sql.Rows) (review.Message, bool, error) {
	var m review.Message
	var chg, author, kind, th, created, req, pkind string
	if err := rows.Scan(&m.ID, &chg, &author, &kind, &m.Body, &m.Path, &m.Line, &th, &created, &req, &pkind, &m.ProposalVersion); err != nil {
		return m, false, err
	}
	if m.ProposalKind = review.ProposalKind(pkind); m.ProposalKind == "" {
		m.ProposalVersion = 0
	}
	m.Kind, m.Author = review.MessageKind(kind), actor.Actor(author)
	cid, err := changeID(chg)
	if err != nil || !review.ValidID(review.PrefixMessage, m.ID) || !review.ValidMessageKind(m.Kind) {
		return m, false, nil
	}
	m.ChangeID = cid
	if id, err := threadID(th); err == nil {
		m.ThreadID = id
	}
	if review.ValidID(review.PrefixRequest, req) {
		m.RequestID = req
	}
	if m.Path == "" {
		m.Line = 0
	}
	m.CreatedAt = parseTime(created)
	return m, true, nil
}

// ReadConversation moves where the user has read change changeID's conversation to upTo
// (message_reads, openspec/changes/archive/2026-12-22-agent-watch design-status.md 11.2), only forward: it
// writes nothing, and is false, when the place is upTo or later already, so that a write
// does not wake the readers (data_version) to write again.
func (t *Tx) ReadConversation(changeID review.ChangeID, upTo time.Time) (bool, error) {
	res, err := t.tx.ExecContext(t.ctx, `INSERT INTO message_reads (change_id, read_at) VALUES (?1, ?2)
ON CONFLICT (change_id) DO UPDATE SET read_at = excluded.read_at
WHERE typeof(message_reads.read_at) <> 'text' OR excluded.read_at > message_reads.read_at`, changeID, fmtTime(upTo))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ConversationMarks are change changeID's marks of the conversation (design-status.md 11.1),
// the times of the talk of the whole change among them (wholeTalks).
func (t *ReadTx) ConversationMarks(changeID review.ChangeID) (review.ConversationMarks, error) {
	m, err := conversationMarks(t.ctx, t.tx, string(changeID))
	if err != nil {
		return m, err
	}
	cs := []review.CrossChange{{ID: string(changeID), Marks: m}}
	err = wholeTalks(t.ctx, t.tx, cs)
	return cs[0].Marks, err
}

// UnreadByThread is how many of the agents' words not read are on each thread of change
// changeID, of the newest maxUnreadCounted (openspec/changes/local-canvas design-review.md
// 2.3): the words conversationMarks counts, on the same index. A thread named may be gone.
func (t *ReadTx) UnreadByThread(changeID review.ChangeID) (map[review.ThreadID]int, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+txt("thread_id", "64")+` FROM agent_messages
WHERE change_id = ?1 AND typeof(created_at) = 'text' AND created_at > ifnull((SELECT
    CASE WHEN typeof(read_at) = 'text' THEN read_at ELSE '' END FROM message_reads WHERE change_id = ?1), '')
  AND kind = 'say' AND substr(CAST(author AS TEXT), 1, 6) = 'agent:'
ORDER BY created_at DESC LIMIT ?2`, changeID, maxUnreadCounted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[review.ThreadID]int{}
	for rows.Next() {
		var th string
		if err := rows.Scan(&th); err != nil {
			return nil, err
		}
		if id, err := threadID(th); err == nil && id != "" {
			out[id]++
		}
	}
	return out, rows.Err()
}

// maxUnreadCounted is how many unread words of the agents conversationMarks counts at most.
const maxUnreadCounted = 100

// conversationMarks reads change id's marks of the conversation in one query: the agents'
// words (kind say, a writer agent:*) after the place read (all when there is none; a
// proposal's record, discarded, accepted or edited, is the user's doing and not counted),
// the times of the user's last say or request and the agents' last say, and the place
// read. The times are compared as the store writes them (fmtTime, fixed width), text only
// (a read_at of another type is none, as ReadConversation takes it; a created_at of
// another type is no message's time), on the index agent_messages(change_id, created_at):
// the agents' last say is the first met from the end, the user's last only looked for
// after it, and the unread counted up to maxUnreadCounted (a row shows 99+).
// WholeUserAt and WholeAgentAt are not read here (wholeTalks).
func conversationMarks(ctx context.Context, q querier, id string) (review.ConversationMarks, error) {
	var out review.ConversationMarks
	rows, err := q.QueryContext(ctx, `WITH
  r AS (SELECT CASE WHEN typeof(read_at) = 'text' THEN read_at ELSE '' END AS at FROM message_reads WHERE change_id = ?1),
  a AS (SELECT created_at AS at, substr(CAST(thread_id AS TEXT), 1, 64) AS thread FROM agent_messages
    WHERE change_id = ?1 AND typeof(created_at) = 'text'
    AND kind = 'say' AND substr(CAST(author AS TEXT), 1, 6) = 'agent:' ORDER BY created_at DESC LIMIT 1)
SELECT
  (SELECT count(*) FROM (SELECT 1 FROM agent_messages WHERE change_id = ?1 AND typeof(created_at) = 'text'
    AND created_at > ifnull((SELECT at FROM r), '') AND kind = 'say' AND substr(CAST(author AS TEXT), 1, 6) = 'agent:'
    LIMIT ?2)),
  ifnull((SELECT substr(created_at, 1, 64) FROM agent_messages WHERE change_id = ?1 AND typeof(created_at) = 'text'
    AND created_at > ifnull((SELECT at FROM a), '') AND kind IN ('say', 'request')
    AND substr(CAST(author AS TEXT), 1, 5) = 'user:' ORDER BY created_at DESC LIMIT 1), ''),
  ifnull((SELECT substr(at, 1, 64) FROM a), ''),
  ifnull((SELECT substr(at, 1, 64) FROM r), ''),
  ifnull((SELECT thread FROM a), '')`, id, maxUnreadCounted)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	if !rows.Next() {
		return out, rows.Err()
	}
	var user, agent, read, thread string
	if err := rows.Scan(&out.Unread, &user, &agent, &read, &thread); err != nil {
		return out, err
	}
	if thread != "" {
		id, err := threadID(thread)
		out.UnreadThread, out.UnreadLost = id, err != nil
	}
	if u := parseTime(user); !u.IsZero() && (agent == "" || u.After(parseTime(agent))) {
		out.AwaitingSince = u
	}
	out.ReadAt = parseTime(read)
	return out, rows.Err()
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
