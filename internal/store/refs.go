package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// A change's references outside live in change_refs (#216, openspec/changes/archive/2026-12-18-change-refs
// design.md 3 章): one row a key, the writer's kind only, no value for a key the user
// cleared.

// refsChunk is how many changes one reading of the references asks for.
const refsChunk = 200

// querier is a *sql.Tx or a *sql.Conn.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// refsWhere is the form of a row checked in the SQL (design.md 3 章), before the driver's
// termsafe could make a row of another form one of the form (by taking out an escape, a
// NUL or a bidi character). Byte length equal to character length leaves no NUL (length
// stops there) and no character outside ASCII.
const refsWhere = `typeof(key) = 'text' AND length(CAST(key AS BLOB)) BETWEEN 1 AND 32
     AND length(CAST(key AS BLOB)) = length(key)
     AND key GLOB '[a-z]*' AND key NOT GLOB '*[^a-z0-9_-]*'
     AND typeof(written_by) = 'text' AND written_by IN ('user','agent')
     AND (value IS NULL AND written_by = 'user' OR typeof(value) = 'text'
          AND length(CAST(value AS BLOB)) BETWEEN 1 AND 200
          AND length(CAST(value AS BLOB)) = length(value) AND value NOT GLOB '*[^!-~]*')`

// refsFor are the references of the changes ids, read in q (the transaction the changes
// were read in), 200 changes a query. A row not of its form is dropped whole (a value made
// none would read as a key the user cleared), at most review.MaxRefs a change are read,
// and what is read is checked again (review.RefsOf). A change without rows is not in the
// map. The ids are the changes' id columns as read (strings: no id is made here).
func refsFor(ctx context.Context, q querier, ids []string) (map[string]review.Refs, error) {
	out := map[string]review.Refs{}
	for len(ids) > 0 {
		chunk := ids[:min(len(ids), refsChunk)]
		ids = ids[len(chunk):]
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		marks := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		rows, err := q.QueryContext(ctx, `SELECT change_id, key, value, written_by FROM (
  SELECT change_id, key, value, written_by,
         row_number() OVER (PARTITION BY change_id ORDER BY key) AS n
    FROM change_refs WHERE change_id IN (`+marks+`)
     AND `+refsWhere+`)
 WHERE n <= `+strconv.Itoa(review.MaxRefs), args...)
		if err != nil {
			return nil, err
		}
		got := map[string][]review.Ref{}
		for rows.Next() {
			var id, key, by string
			var value sql.NullString
			if err := rows.Scan(&id, &key, &value, &by); err != nil {
				rows.Close()
				return nil, err
			}
			got[id] = append(got[id], review.Ref{Key: key, Value: value.String, By: actor.Kind(by)})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		for id, rs := range got {
			if r := review.RefsOf(rs); len(r) > 0 {
				out[id] = r
			}
		}
	}
	return out, nil
}

// withRefs fills the references of cs, read in the same transaction.
func (t *ReadTx) withRefs(cs []review.Change) error {
	if len(cs) == 0 {
		return nil
	}
	ids := make([]string, len(cs))
	for i, c := range cs {
		ids[i] = string(c.ID)
	}
	refs, err := refsFor(t.ctx, t.tx, ids)
	if err != nil {
		return err
	}
	for i := range cs {
		cs[i].Refs = refs[string(cs[i].ID)]
	}
	return nil
}

// withRef is withRefs for one change.
func (t *ReadTx) withRef(c *review.Change) error {
	cs := []review.Change{*c}
	if err := t.withRefs(cs); err != nil {
		return err
	}
	c.Refs = cs[0].Refs
	return nil
}

// SetRefs writes the change's references from cur, as read, to next (design.md 2.4): only
// the keys that differ, each only while its row is still as read (a key written after the
// reading is never overwritten). A key whose row is not as read is review.ErrRefsChanged,
// and the caller rolls the transaction back. It neither moves updated_at nor decides whose
// a key may be (review.PlanRefs does).
//
// cur is the references as refsFor read them (review.RefsOf): a row dropped there is none.
// The agent's INSERT of such a key meets the row and is review.ErrRefsChanged; the user's
// writes over it, so that no row rewritten into another form keeps a key from everyone.
// A row next holds that the store would read otherwise is refused (review.ErrBadRefKey,
// review.ErrBadRefValue, actor.ErrUnknownActor), as is more than review.MaxRefs rows.
func (t *Tx) SetRefs(id review.ChangeID, cur, next review.Refs) error {
	if len(next) > review.MaxRefs {
		return review.ErrTooManyRefs
	}
	nextBy := make(map[string]review.Ref, len(next))
	for _, x := range next {
		if err := refRow(x); err != nil {
			return err
		}
		if _, dup := nextBy[x.Key]; dup {
			return review.ErrDupRefKey
		}
		nextBy[x.Key] = x
	}
	curBy := make(map[string]review.Ref, len(cur))
	for _, x := range cur {
		curBy[x.Key] = x
	}
	write := func(q string, args ...any) error {
		res, err := t.tx.ExecContext(t.ctx, q, args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return review.ErrRefsChanged
		}
		return nil
	}
	// The keys in order, so that the writes are the same each time.
	for _, x := range cur {
		if _, kept := nextBy[x.Key]; kept {
			continue
		}
		if err := write(`DELETE FROM change_refs WHERE change_id = ? AND key = ? AND value IS ? AND written_by = ?`,
			id, x.Key, nullStr(x.Value), string(x.By)); err != nil {
			return err
		}
	}
	for _, x := range next {
		was, had := curBy[x.Key]
		switch {
		case had && was == x:
			continue
		case had:
			if err := write(`UPDATE change_refs SET value = ?, written_by = ? WHERE change_id = ? AND key = ? AND value IS ? AND written_by = ?`,
				nullStr(x.Value), string(x.By), id, x.Key, nullStr(was.Value), string(was.By)); err != nil {
				return err
			}
		case x.By == actor.KindUser:
			if err := write(`INSERT INTO change_refs (change_id, key, value, written_by) VALUES (?, ?, ?, 'user')
  ON CONFLICT (change_id, key) DO UPDATE SET value = excluded.value, written_by = 'user'`,
				id, x.Key, nullStr(x.Value)); err != nil {
				return err
			}
		default:
			if err := write(`INSERT INTO change_refs (change_id, key, value, written_by) VALUES (?, ?, ?, 'agent')
  ON CONFLICT (change_id, key) DO NOTHING`, id, x.Key, x.Value); err != nil {
				return err
			}
		}
	}
	return nil
}

// refRow is nil when x is a row the store reads as it is.
func refRow(x review.Ref) error {
	switch {
	case !review.ValidRefKey(x.Key):
		return review.ErrBadRefKey
	case x.By != actor.KindUser && x.By != actor.KindAgent:
		return actor.ErrUnknownActor
	case x.Value == "" && x.By == actor.KindUser:
		return nil
	case !review.ValidRefValue(x.Value):
		return review.ErrBadRefValue
	}
	return nil
}
