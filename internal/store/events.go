package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"

	"github.com/amasok/yugao/internal/domain/review"
)

// The events for the tools outside (events and event_meta, migration 21, #197,
// openspec/changes/archive/2026-12-17-external-tools design.md 2 章). The table has no column of text: a value
// is one of its kind's (the CHECKs, and review.ValidEvent before writing). Anyone who can
// write the .git directory can write the table, so a row read is not trusted: one that
// does not read as an event is left out.

// Event is one event (review.Event): kinds, counts and the change's id, no text.
type Event = review.Event

// The bounds of the table: past maxEvents rows, the oldest dropEvents go (in the same
// transaction as the write).
const (
	maxEvents  = 10000
	dropEvents = 1000
)

// MaxEventsRead bounds one reading of Events.
const MaxEventsRead = maxEvents

// AddEvent writes e (its Seq is the table's). e must be of its kind's fields
// (review.ValidEvent). Past 10,000 rows, the oldest 1,000 go.
func (t *Tx) AddEvent(e Event) error {
	if !review.ValidEvent(e) {
		return fmt.Errorf("store: an event of kind %q not of its fields", e.Kind)
	}
	if _, err := t.tx.ExecContext(t.ctx, `INSERT INTO events (at, kind, change_id, approval, reason, request, request_kind, count, message, by)
  VALUES (?,?,?,?,?,?,?,?,?,?)`, fmtTime(e.At), string(e.Kind), string(e.ChangeID), nullStr(string(e.Approval)),
		nullStr(string(e.Reason)), nullStr(e.Request), nullStr(string(e.RequestKind)), e.Count, nullStr(e.Message), string(e.By)); err != nil {
		return err
	}
	var n int
	if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM events`).Scan(&n); err != nil {
		return err
	}
	if n <= maxEvents {
		return nil
	}
	// The oldest 1,000, or as many more as bring the table back within 10,000 (rows a
	// sandbox added).
	_, err := t.tx.ExecContext(t.ctx, `DELETE FROM events WHERE seq IN (SELECT seq FROM events ORDER BY seq LIMIT ?)`,
		max(dropEvents, n-maxEvents))
	return err
}

// Events are the events after seq afterSeq, in the order of seq, at most limit (1 to
// MaxEventsRead), and the seq of the last row read (afterSeq when none): a row that does
// not read as an event is left out, and the reader goes on after it from last. Each text
// is cut in SQL to what an event's value may be.
func (t *ReadTx) Events(afterSeq int64, limit int) ([]Event, int64, error) {
	last := afterSeq
	if limit < 1 || limit > MaxEventsRead {
		return nil, last, fmt.Errorf("store: events read %d at once", limit)
	}
	rows, err := t.tx.QueryContext(t.ctx, `SELECT seq, `+txt("at", "40")+`, `+txt("kind", "32")+`, `+txt("change_id", "40")+`,
  `+txt("approval", "16")+`, `+txt("reason", "16")+`, `+txt("request", "65")+`, `+txt("request_kind", "16")+`,
  CASE WHEN typeof(count) = 'integer' THEN count END, `+txt("message", "65")+`, `+txt("by", "8")+`
  FROM events WHERE seq > ? ORDER BY seq LIMIT ?`, afterSeq, limit)
	if err != nil {
		return nil, last, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var at, kind, chg, approval, reason, rkind, by string
		var count sql.NullInt64
		if err := rows.Scan(&e.Seq, &at, &kind, &chg, &approval, &reason, &e.Request, &rkind, &count, &e.Message, &by); err != nil {
			return nil, last, err
		}
		last = e.Seq
		e.At = parseTime(at)
		e.Kind = review.EventKind(kind)
		cid, err := changeID(chg)
		if err != nil {
			continue
		}
		e.ChangeID = cid
		e.Approval = review.EventApproval(approval)
		e.Reason = review.EventReason(reason)
		e.RequestKind = review.RequestKind(rkind)
		e.By = review.EventBy(by)
		if !count.Valid || count.Int64 < 0 || count.Int64 > review.MaxEventCount {
			continue
		}
		e.Count = int(count.Int64)
		if e.At.IsZero() || !review.ValidEvent(e) {
			continue
		}
		out = append(out, e)
	}
	return out, last, rows.Err()
}

// ErrNoEpoch is a store whose event_meta has no epoch that reads (12 hexadecimal digits).
var ErrNoEpoch = errors.New("store: no epoch of the events")

// EventEpoch is the store's epoch: 12 hexadecimal digits made when the table was. A store
// made again has another.
func (t *ReadTx) EventEpoch() (string, error) {
	var s string
	err := t.tx.QueryRowContext(t.ctx, `SELECT ifnull(CAST(epoch AS TEXT), '') FROM event_meta WHERE id = 1`).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoEpoch
	}
	if err != nil {
		return "", err
	}
	if !isEpoch(s) {
		return "", ErrNoEpoch
	}
	return s, nil
}

func isEpoch(s string) bool {
	if len(s) != 12 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// OldestEventSeq is the seq of the oldest event kept; 0 when there is none.
func (t *ReadTx) OldestEventSeq() (int64, error) {
	var s sql.NullInt64
	if err := t.tx.QueryRowContext(t.ctx, `SELECT min(seq) FROM events`).Scan(&s); err != nil {
		return 0, err
	}
	return s.Int64, nil
}

// MaxEventSeq is the greatest seq ever given (sqlite_sequence: an event deleted keeps
// it); 0 when none was written.
func (t *ReadTx) MaxEventSeq() (int64, error) {
	var s sql.NullInt64
	// The greater of sqlite_sequence and the rows: a sandbox may lower or delete the
	// sequence's row, and a position read past it would look like a restored store (a gap
	// and the events from its beginning again, every time).
	err := t.tx.QueryRowContext(t.ctx, `SELECT max(coalesce((SELECT seq FROM sqlite_sequence WHERE name = 'events'), 0),
		coalesce((SELECT max(seq) FROM events), 0))`).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if s.Int64 < 0 {
		return 0, nil
	}
	return s.Int64, nil
}

// maxEventBranch bounds a head branch read for an event's line (a ref's name).
const maxEventBranch = 255

// EventChanges are what the lines of events name of the changes ids (those there are):
// role, state, head branch (cut at 255 characters), pull request's number and the
// references outside (refsFor, in the same transaction) and its lane as it is now (#250:
// not kept in the event but read when the line is; review.LaneOf, one not of its form is
// none). Only those columns are read: no title, body or path.
func (t *ReadTx) EventChanges(ids []review.ChangeID) (map[review.ChangeID]review.EventChange, error) {
	out := map[review.ChangeID]review.EventChange{}
	const batch = 200
	for start := 0; start < len(ids); start += batch {
		part := ids[start:min(start+batch, len(ids))]
		args := make([]any, len(part))
		marks := make([]byte, 0, 2*len(part))
		for i, id := range part {
			args[i] = string(id)
			if i > 0 {
				marks = append(marks, ',')
			}
			marks = append(marks, '?')
		}
		rows, err := t.tx.QueryContext(t.ctx, `SELECT `+txt("id", "40")+`, `+txt("role", "16")+`, `+txt("state", "16")+`, `+
			txt("head_branch", "256")+`, CASE WHEN typeof(pr_number) = 'integer' THEN pr_number END, `+txt("lane", "128")+`
  FROM changes WHERE id IN (`+string(marks)+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, role, state, head, lane string
			var pr sql.NullInt64
			if err := rows.Scan(&id, &role, &state, &head, &pr, &lane); err != nil {
				rows.Close()
				return nil, err
			}
			cid, err := changeID(id)
			if err != nil {
				continue
			}
			c := review.EventChange{Role: review.Role(role), State: review.State(state), Lane: review.LaneOf(lane)}
			if len(head) <= maxEventBranch {
				c.HeadBranch = head
			}
			if pr.Valid && pr.Int64 > 0 && pr.Int64 <= 1<<31-1 {
				c.PRNumber = int(pr.Int64)
			}
			out[cid] = c
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	found := make([]string, 0, len(out))
	for id := range out {
		found = append(found, string(id))
	}
	refs, err := refsFor(t.ctx, t.tx, found)
	if err != nil {
		return nil, err
	}
	for id, c := range out {
		if r, ok := refs[string(id)]; ok {
			c.Refs = r
			out[id] = c
		}
	}
	return out, nil
}

// Replaced reports whether the store's file is no longer the one opened (removed, or
// another in its place: a store made again or restored), which this connection would not
// read.
func (r *ReadOnly) Replaced() bool {
	fi, err := os.Stat(r.path)
	return err != nil || r.fi == nil || !os.SameFile(fi, r.fi)
}

// DataVersion is SQLite's data_version on the store's one connection: it changes when
// another connection (another process too) commits, so that a reader can poll it cheaply.
func (r *ReadOnly) DataVersion(ctx context.Context) (int64, error) {
	var v int64
	err := r.c().QueryRowContext(ctx, "PRAGMA data_version").Scan(&v)
	return v, openErr(err)
}
