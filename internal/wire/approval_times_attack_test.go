package wire

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the times of a review_pr item (openspec/changes/archive/2026-12-25-approval-times design.md
// 2・3・6 章).

// Over random stores holding every kind of draft, each with its own time: an agent is told
// the latest time of the drafts it reaches and the screen lists, never one of another row
// (not handed, a memo, sent, resolved, gone), and the dashboard the latest of all listed.
func TestApprovalTimesAreThoseOfTheDraftsCounted(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	db := w.rawDB(t)
	var head string
	if err := db.QueryRow(`SELECT head_oid FROM changes WHERE id = ?`, w.id).Scan(&head); err != nil {
		t.Fatal(err)
	}
	conv := "th_01J0000000000000000000CNV1"
	if err := db.QueryRow(`SELECT id FROM threads WHERE change_id = ? AND gh_subject = 'conversation'`, w.id).Scan(&conv); err != nil {
		mustExec(t, db, `INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_subject, gh_can_reply)
  VALUES (?, ?, 'open', 'github:me', ?, ?, 'github', 'conversation', 1)`, conv, w.id, markTime, markTime)
	}
	gh := []string{w.thread(t, "PRRT_mine").ID, w.thread(t, "PRRT_alice").ID}
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	seenTimes, hiddenNewer := 0, 0
	for seed := range 12 {
		r := rand.New(rand.NewSource(int64(seed)))
		pick := func(vs ...any) any { return vs[r.Intn(len(vs))] }
		mustExec(t, db, `DELETE FROM gh_replies`)
		mustExec(t, db, `DELETE FROM comments WHERE thread_id LIKE 'th_%TNE%'`)
		mustExec(t, db, `DELETE FROM threads WHERE id LIKE 'th_%TNE%'`)
		// The times are not in the order of the rows.
		minutes := r.Perm(64)
		n := 0
		draft := func(th string) {
			at := base.Add(time.Duration(minutes[n]) * time.Minute).Format("2006-01-02T15:04:05.000000000Z")
			n++
			mustExec(t, db, `INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at,
  memo, accepted_at, head_oid) VALUES (?, ?, ?, '本文', ?, ?, ?, ?, ?, ?, ?, ?)`, fmt.Sprintf("rp_01J0000000000000000000%04d", n), w.id, th,
				pick("agent:cli", "agent:mcp:x", "user:tui", "user:web"), pick(0, 0, 1), pick("draft", "draft", "draft", "posted"),
				markTime, at, pick(0, 0, 0, 1), pick(nil, nil, markTime), pick(nil, head, strings.Repeat("a", 40)))
		}
		for i := range 6 {
			th := fmt.Sprintf("th_01J00000000000000000TNE%03d", i)
			mustExec(t, db, `INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, created_by, created_at,
  updated_at) VALUES (?, ?, ?, 'b.go', 'RIGHT', 1, 1, ?, 'agent:cli', ?, ?)`, th, w.id, pick("open", "addressed", "resolved"),
				head, markTime, markTime)
			if st := pick("", "", "draft", "sent_local"); st != "" {
				mustExec(t, db, `INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at)
  VALUES (?, ?, 'user:tui', ?, 'x', ?, ?)`, fmt.Sprintf("cm_01J00000000000000000TNE%03d", i), th, st, markTime, markTime)
			}
			draft(th)
		}
		for _, th := range append([]string{conv}, gh...) {
			draft(th)
		}
		for _, th := range gh {
			mustExec(t, db, `UPDATE comments SET agent_visible = ? WHERE thread_id = ? AND origin = 'github'`, r.Intn(2), th)
		}

		times := map[string]time.Time{}
		rows, err := db.Query(`SELECT thread_id, updated_at FROM gh_replies WHERE state = 'draft'`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var th, at string
			if err := rows.Scan(&th, &at); err != nil {
				t.Fatal(err)
			}
			times[th], err = time.Parse(time.RFC3339Nano, at)
			if err != nil {
				t.Fatal(err)
			}
		}
		rows.Close()
		pv := w.prepareReview(t, w.id)
		ds, err := w.s.Query.Drafts(ctx, agent, w.id)
		if err != nil {
			t.Fatal(err)
		}
		reached := map[string]bool{}
		for _, d := range ds.Drafts {
			reached[d.Thread] = true
		}
		var all, seen time.Time
		count := func(thread string, memo bool) {
			at, ok := times[thread]
			if memo || !ok {
				return
			}
			if at.After(all) {
				all = at
			}
			if reached[thread] && at.After(seen) {
				seen = at
			}
		}
		if pv.Body != nil {
			count(pv.Body.ThreadID, pv.Body.Memo)
		}
		for _, l := range pv.Lines {
			count(l.ThreadID, l.Memo)
		}
		for _, it := range pv.Replies {
			count(it.ThreadID, it.Memo)
		}
		if got := w.reviewItem(t, w.id).Review.DraftsUpdatedAt; !got.Equal(seen) {
			t.Errorf("seed %d: an agent's %s, want %s", seed, got, seen)
		}
		if got := w.dashMark(t, w.id).DraftsAt; !got.Equal(all) {
			t.Errorf("seed %d: the dashboard's %s, want %s", seed, got, all)
		}
		if !seen.IsZero() {
			seenTimes++
		}
		if all.After(seen) {
			hiddenNewer++
		}
	}
	if seenTimes == 0 || hiddenNewer == 0 {
		t.Errorf("nothing compared: %d seen, %d hidden newer", seenTimes, hiddenNewer)
	}
}

// A proposed_at of the form of a time whose year in UTC is outside 0..9999 (the store is in
// a folder a sandbox can write) does not stop the list: it is left out or given, but JSON
// can still be made of the list, by the CLI and by list_approvals.
func TestApprovalTimesYearOutOfJSON(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	db := w.rawDB(t)
	var id string
	if err := db.QueryRow(`SELECT id FROM changes WHERE role = 'theirs'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO review_proposals (change_id, event, send_mode, reason, head_oid, proposed_by, proposed_at)
  SELECT id, 'COMMENT', '', 'r', head_oid, 'agent:cli', ? FROM changes WHERE role = 'theirs'`, markTime)
	m := w.openMCP(t)
	l, err := OpenApprovalList(ctx, w.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), ApprovalList: l, Version: "test"})
	for _, at := range []string{"9999-12-31T23:00:00-05:00", "0000-01-01T00:00:00+05:00"} {
		mustExec(t, db, `UPDATE review_proposals SET proposed_at = ?`, at)
		got, err := l.ListAt(ctx, "", 2, "")
		if err != nil {
			t.Fatalf("%s: %v", at, err)
		}
		if _, err := json.Marshal(got); err != nil {
			t.Errorf("%s: the CLI's --json: %v", at, err)
		}
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_approvals", Arguments: map[string]any{"schema_version": 2}})
		if err != nil || res.IsError {
			b, _ := json.Marshal(res)
			t.Errorf("%s: list_approvals: %v %s", at, err, b)
			continue
		}
		var tool readmodel.ApprovalList
		if err := json.Unmarshal([]byte(res.Content[0].(*mcpsdk.TextContent).Text), &tool); err != nil {
			t.Errorf("%s: list_approvals: %v", at, err)
		}
	}
}
