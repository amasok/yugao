package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The threads' talks with the agent (openspec/changes/archive/2026-12-22-review-layout design-local.md 6 章):
// what a local thread's state is worked out from besides its comments. The rows are not
// trusted: a message, a request or a fix link only counts for a thread of its own change,
// a writer of no known kind is no one's word, and a time that does not read is none.

// ThreadTalks are the talks of change changeID's threads, by thread (a thread with none is
// not in it), before review.ThreadTalk.OfKind: a thread's kind is not read here.
func (t *ReadTx) ThreadTalks(changeID review.ChangeID) (map[review.ThreadID]review.ThreadTalk, error) {
	return threadTalks(t.ctx, t.tx, []string{string(changeID)})
}

// threadTalks reads the talks of the threads of changes ids: the says on each thread (the
// user's and the agents' times and counts, and the user's first), the open requests (reply
// or fix, queued or taken) that name it, when an agent last ended a fix that names it, when
// a fix was last linked to it, its plan's times and the last of the agents' proposals.
func threadTalks(ctx context.Context, q querier, ids []string) (map[review.ThreadID]review.ThreadTalk, error) {
	out := map[review.ThreadID]review.ThreadTalk{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	const inIDs = `(SELECT DISTINCT CAST(value AS TEXT) FROM json_each(?1))`
	get := func(id review.ThreadID) review.ThreadTalk { return out[id] }

	// The says: only the writers' kinds and the times are read.
	rows, err := q.QueryContext(ctx, `SELECT `+txt("m.thread_id", "64")+`, `+txt("m.author", "128")+`, `+txt("m.created_at", "64")+`
FROM agent_messages m JOIN threads th ON th.id = m.thread_id AND th.change_id = m.change_id
WHERE m.change_id IN `+inIDs+` AND m.kind = 'say' ORDER BY m.rowid`, string(list))
	if err != nil {
		return nil, err
	}
	err = func() error {
		defer rows.Close()
		for rows.Next() {
			var tid, author, created string
			if err := rows.Scan(&tid, &author, &created); err != nil {
				return err
			}
			id, err := threadID(tid)
			if err != nil {
				continue
			}
			a, at := actor.Actor(author), parseTime(created)
			tk := get(id)
			switch {
			case a.IsUser():
				tk.UserSays++
				if at.After(tk.UserAt) {
					tk.UserAt = at
				}
			case a.IsAgent():
				tk.AgentSays++
				if at.After(tk.AgentAt) {
					tk.AgentAt = at
				}
			default:
				continue
			}
			out[id] = tk
		}
		return rows.Err()
	}()
	if err != nil {
		return nil, err
	}

	// The user's first say on each thread: what a thread made by a say is about.
	rows, err = q.QueryContext(ctx, `SELECT `+messageCols+` FROM agent_messages WHERE rowid IN (
  SELECT min(m.rowid) FROM agent_messages m JOIN threads th ON th.id = m.thread_id AND th.change_id = m.change_id
  WHERE m.change_id IN `+inIDs+` AND m.kind = 'say' AND substr(CAST(m.author AS TEXT), 1, 5) = 'user:'
  GROUP BY m.thread_id)`, string(list))
	if err != nil {
		return nil, err
	}
	err = func() error {
		defer rows.Close()
		for rows.Next() {
			m, ok, err := scanMessage(rows)
			if err != nil {
				return err
			}
			if !ok || m.ThreadID == "" || !m.Author.IsUser() {
				continue
			}
			if tk, ok := out[m.ThreadID]; ok {
				tk.First = &m
				out[m.ThreadID] = tk
			}
		}
		return rows.Err()
	}()
	if err != nil {
		return nil, err
	}

	// The requests that name a thread: the open ones (1, 3 when an agent took it), and the
	// fixes an agent ended (2), with when; and the fix links' last time (0).
	rows, err = q.QueryContext(ctx, `SELECT `+txt("th.id", "64")+`, CASE r.state WHEN 'taken' THEN 3 WHEN 'queued' THEN 1 ELSE 2 END, `+txt("r.updated_at", "64")+`
FROM agent_requests r,
  json_each(CASE WHEN json_valid(r.threads) AND json_type(r.threads) = 'array' THEN r.threads ELSE '[]' END) j
  JOIN threads th ON th.id = CAST(j.value AS TEXT) AND th.change_id = r.change_id
WHERE r.change_id IN `+inIDs+` AND (r.state IN ('queued', 'taken') AND r.kind IN ('reply', 'fix')
  OR r.state IN ('done', 'failed', 'withdrawn') AND r.kind = 'fix')
UNION ALL
SELECT `+txt("f.thread_id", "64")+`, 0, max(`+txt("f.linked_at", "64")+`) FROM fix_links f JOIN threads th ON th.id = f.thread_id
WHERE th.change_id IN `+inIDs+` GROUP BY f.thread_id`, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tid, when string
		var what int
		if err := rows.Scan(&tid, &what, &when); err != nil {
			return nil, err
		}
		id, err := threadID(tid)
		if err != nil {
			continue
		}
		tk, at := get(id), parseTime(when)
		switch what {
		case 1:
			tk.Requested = true
		case 3:
			tk.Requested, tk.Taken = true, true
		case 2:
			if at.After(tk.FinishedAt) {
				tk.FinishedAt = at
			}
		default:
			if at.After(tk.FixedAt) {
				tk.FixedAt = at
			}
		}
		out[id] = tk
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	// The plans: when one waiting was last put or rewritten, and when one was accepted.
	rows, err = q.QueryContext(ctx, `SELECT `+txt("p.thread_id", "64")+`, `+txt("p.state", "16")+`, `+txt("p.updated_at", "64")+`,
  `+txt("p.accepted_at", "64")+` FROM thread_plans p JOIN threads th ON th.id = p.thread_id AND th.change_id = p.change_id
WHERE p.change_id IN `+inIDs, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tid, state, updated, accepted string
		if err := rows.Scan(&tid, &state, &updated, &accepted); err != nil {
			return nil, err
		}
		id, err := threadID(tid)
		if err != nil {
			continue
		}
		tk := get(id)
		switch review.PlanState(state) {
		case review.PlanWaiting:
			tk.PlanWaitingAt = parseTime(updated)
			if tk.PlanWaitingAt.IsZero() {
				continue // a time that does not read: no move to compare
			}
		case review.PlanAccepted:
			if tk.PlanAcceptedAt = parseTime(accepted); tk.PlanAcceptedAt.IsZero() {
				continue
			}
		default:
			continue
		}
		out[id] = tk
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	// When an agent last wrote a proposal on each (proposedAt), whatever became of it since.
	rows, err = q.QueryContext(ctx, `SELECT `+txt("id", "64")+`, `+txt("proposed_at", "64")+`
FROM threads WHERE change_id IN `+inIDs+` AND proposed_at IS NOT NULL`, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tid, when string
		if err := rows.Scan(&tid, &when); err != nil {
			return nil, err
		}
		id, err := threadID(tid)
		if err != nil {
			continue
		}
		if tk, at := get(id), parseTime(when); at.After(tk.ProposedAt) {
			tk.ProposedAt = at
			out[id] = tk
		}
	}
	return out, rows.Err()
}

// proposedAt writes that an agent wrote a proposal on thread id at at: the time stays when
// the proposal is accepted, edited, sent or thrown away (ThreadTalk.ProposedAt, #274). It is
// only moved forward.
func (t *Tx) proposedAt(id review.ThreadID, at time.Time) error {
	_, err := t.tx.ExecContext(t.ctx, `UPDATE threads SET proposed_at = ?1 WHERE id = ?2 AND (proposed_at IS NULL OR proposed_at < ?1)`,
		fmtTime(at), id)
	return err
}

// planProposed is proposedAt of plan p written by an agent and waiting for the user.
func (t *Tx) planProposed(p review.ThreadPlan) error {
	if !p.Waiting() || !p.WrittenBy.IsAgent() {
		return nil
	}
	return t.proposedAt(p.ThreadID, p.UpdatedAt)
}

// replyProposed is proposedAt of reply draft r written by an agent and waiting for the user.
func (t *Tx) replyProposed(r review.GHReply) error {
	if !r.IsProposal() || !r.WrittenBy.IsAgent() {
		return nil
	}
	return t.proposedAt(r.ThreadID, r.UpdatedAt)
}
