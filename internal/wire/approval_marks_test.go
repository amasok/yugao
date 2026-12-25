package wire

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// The marks of a review_pr item (openspec/changes/archive/2026-12-23-approval-marks design.md 2・5・7・8 章),
// against the screens that decide them.

// reviewItem is the change's review_pr item of the list read inside the repository.
func (w *theirsFixture) reviewItem(t *testing.T, id string) readmodel.ApprovalItem {
	t.Helper()
	l, err := listAt(t, w.repo.Dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return reviewItemOf(t, l, id)
}

func reviewItemOf(t *testing.T, l readmodel.ApprovalList, id string) readmodel.ApprovalItem {
	t.Helper()
	for _, it := range l.Approvals {
		if it.ChangeID == id && it.Kind == readmodel.ScreenReview {
			if it.Review == nil {
				t.Fatalf("no review on %+v", it)
			}
			return it
		}
	}
	t.Fatalf("no review_pr item of %s: %+v", id, l)
	return readmodel.ApprovalItem{}
}

func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

const markTime = "2026-12-01T00:00:00.000000000Z"

// The counts are those of the drafts the confirmation screen lists, but the memos, and are
// told apart as list_drafts tells an agent: over random stores holding every kind of draft
// (an agent's, taken, picked, the user's, a memo, one sent; on a line, a resolved line, a
// thread on GitHub handed or not, one gone; the body of this head and of an older one).
func TestApprovalMarksCountWhatTheScreenLists(t *testing.T) {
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
	gone := "th_01J0000000000000000000GNE1"
	mustExec(t, db, `INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, created_by, created_at, updated_at,
  origin, gh_node_id, gh_subject, gh_can_reply, gh_gone) VALUES (?, ?, 'open', 'b.go', 'RIGHT', 1, 1, ?, 'github:me', ?, ?, 'github',
  'PRRT_gone', 'line', 1, 1)`, gone, w.id, head, markTime, markTime)
	gh := []string{w.thread(t, "PRRT_mine").ID, w.thread(t, "PRRT_alice").ID, gone}

	var total readmodel.ReviewDrafts
	for seed := range 16 {
		r := rand.New(rand.NewSource(int64(seed)))
		pick := func(vs ...any) any { return vs[r.Intn(len(vs))] }
		mustExec(t, db, `DELETE FROM gh_replies`)
		mustExec(t, db, `DELETE FROM comments WHERE thread_id LIKE 'th_%TNE%'`)
		mustExec(t, db, `DELETE FROM threads WHERE id LIKE 'th_%TNE%'`)
		n := 0
		draft := func(th string) {
			n++
			mustExec(t, db, `INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at,
  memo, accepted_at, head_oid) VALUES (?, ?, ?, '本文', ?, ?, ?, ?, ?, ?, ?, ?)`, fmt.Sprintf("rp_01J0000000000000000000%04d", n), w.id, th,
				pick("agent:cli", "agent:mcp:x", "user:tui", "user:web"), pick(0, 0, 1), pick("draft", "draft", "draft", "posted"),
				markTime, markTime, pick(0, 0, 0, 1), pick(nil, nil, markTime), pick(nil, head, strings.Repeat("a", 40), "no oid"))
		}
		for i := range 12 {
			th := fmt.Sprintf("th_01J00000000000000000TNE%03d", i)
			mustExec(t, db, `INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, created_by, created_at,
  updated_at) VALUES (?, ?, ?, 'b.go', 'RIGHT', 1, 1, ?, 'agent:cli', ?, ?)`, th, w.id, pick("open", "open", "addressed", "resolved"),
				head, markTime, markTime)
			if st := pick("", "", "draft", "sent_local"); st != "" {
				mustExec(t, db, `INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at)
  VALUES (?, ?, 'user:tui', ?, 'x', ?, ?)`, fmt.Sprintf("cm_01J00000000000000000TNE%03d", i), th, st, markTime, markTime)
			}
			draft(th)
		}
		for _, th := range append([]string{conv}, gh...) {
			if r.Intn(4) > 0 {
				draft(th)
			}
		}
		for _, th := range gh {
			mustExec(t, db, `UPDATE comments SET agent_visible = ? WHERE thread_id = ? AND origin = 'github'`, r.Intn(2), th)
		}

		pv := w.prepareReview(t, w.id)
		ds, err := w.s.Query.Drafts(ctx, agent, w.id)
		if err != nil {
			t.Fatal(err)
		}
		reached := map[string]bool{}
		for _, d := range ds.Drafts {
			reached[d.Thread] = true
		}
		var want readmodel.ReviewDrafts
		count := func(thread string, memo, proposal bool) {
			switch {
			case memo:
			case !reached[thread]:
				want.Hidden++
			case proposal:
				want.Waiting++
			default:
				want.Accepted++
			}
		}
		if pv.Body != nil {
			count(pv.Body.ThreadID, pv.Body.Memo, pv.Body.Proposal)
		}
		for _, l := range pv.Lines {
			count(l.ThreadID, l.Memo, l.Proposal)
		}
		for _, it := range pv.Replies {
			count(it.ThreadID, it.Memo, it.Proposal)
		}
		if got := w.reviewItem(t, w.id).Review.Drafts; got != want {
			t.Errorf("seed %d: drafts %+v, the screen lists %+v", seed, got, want)
		}
		total.Waiting, total.Accepted, total.Hidden = total.Waiting+want.Waiting, total.Accepted+want.Accepted, total.Hidden+want.Hidden
	}
	if total.Waiting == 0 || total.Accepted == 0 || total.Hidden == 0 {
		t.Errorf("nothing compared: %+v", total)
	}
}

// The proposal's marks agree with the screen's own (proposalView), and an author's push
// known but not fetched makes the proposal old.
func TestApprovalMarksProposal(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	db := w.rawDB(t)
	var id, head string
	if err := db.QueryRow(`SELECT id, head_oid FROM changes WHERE role = 'theirs'`).Scan(&id, &head); err != nil {
		t.Fatal(err)
	}
	it := w.reviewItem(t, id)
	if it.PRNumber != 2 || it.Review.ProposedEvent != "" || it.Review.ProposalOld || it.Review.Drafts != (readmodel.ReviewDrafts{Waiting: 1}) {
		t.Fatalf("no proposal: %+v %+v", it, it.Review)
	}
	propose := func(event, mode string) {
		t.Helper()
		if _, err := w.s.Review.ProposeReview(ctx, agent, "", id, app.ProposeReviewInput{Event: event, SendMode: mode, Reason: "理由の文"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, ev := range []string{"APPROVE", "COMMENT", "REQUEST_CHANGES", ""} {
		propose(ev, "pending")
		if m := w.reviewItem(t, id).Review; m.ProposedEvent != ev || m.ProposalOld {
			t.Errorf("%q: %+v", ev, m)
		}
	}
	propose("COMMENT", "")
	// GitHub's head moved, not fetched yet: the kind stays, marked old. Closed on GitHub, a
	// moved head is nothing to fetch.
	var synced string
	if err := db.QueryRow(`SELECT head_oid FROM pr_snapshots WHERE change_id = ?`, id).Scan(&synced); err != nil || synced != head {
		t.Fatalf("synced head %q, %v", synced, err)
	}
	mustExec(t, db, `UPDATE pr_snapshots SET head_oid = ?`, strings.Repeat("b", 40))
	if m := w.reviewItem(t, id).Review; m.ProposedEvent != "COMMENT" || !m.ProposalOld {
		t.Errorf("pushed: %+v", m)
	}
	mustExec(t, db, `UPDATE pr_snapshots SET head_oid = ?`, head)
	// Of another head.
	mustExec(t, db, `UPDATE review_proposals SET head_oid = ?`, strings.Repeat("c", 40))
	if m := w.reviewItem(t, id).Review; m.ProposedEvent != "COMMENT" || !m.ProposalOld {
		t.Errorf("another head: %+v", m)
	}
	if v := w.prepareReview(t, id).Proposal; v == nil || v.Current {
		t.Errorf("the screen's = %+v", v)
	}
	// Only a way of sending is never old.
	propose("", "pending")
	mustExec(t, db, `UPDATE review_proposals SET head_oid = ?`, strings.Repeat("c", 40))
	if m := w.reviewItem(t, id).Review; m.ProposedEvent != "" || m.ProposalOld {
		t.Errorf("no kind: %+v", m)
	}
	// A review approved after it (sent or not): not used, by the list as by the screen; put
	// again after, used.
	propose("REQUEST_CHANGES", "")
	op := func(at time.Time) {
		t.Helper()
		mustExec(t, db, `DELETE FROM outbox`)
		mustExec(t, db, `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES ('op_01J00000000000000000000OP1', ?, 'ap_01J00000000000000000000AP1',
  'review_pr', 1, 'submit_review', '{}', 'd', 'user:tui', ?, 'U', 'me', 'discarded', ?, ?)`, id,
			at.UTC().Format("2006-01-02T15:04:05.000000000Z"), markTime, markTime)
	}
	for _, tc := range []struct {
		at   time.Time
		want string
	}{{time.Now().Add(-time.Hour), "REQUEST_CHANGES"}, {time.Now().Add(time.Hour), ""}} {
		op(tc.at)
		v := w.prepareReview(t, id).Proposal
		if v == nil || v.SentAfter != (tc.want == "") {
			t.Fatalf("the screen's = %+v", v)
		}
		// (Its time goes with it: openspec/changes/archive/2026-12-25-approval-times design.md 2 章.)
		if m := w.reviewItem(t, id).Review; m.ProposedEvent != tc.want || m.ProposalOld || m.ProposedAt.IsZero() != (tc.want == "") {
			t.Errorf("approved at %s: %+v", tc.at, m)
		}
	}
}

// A draft an agent wrote stays the agent's (AgentDrafts) once the user edits it, which names
// the user as its writer; one the user wrote is not.
func TestApprovalMarksAgentDrafts(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	mustExec(t, w.rawDB(t), `DELETE FROM gh_replies`)
	th := w.thread(t, "PRRT_mine")
	mustExec(t, w.rawDB(t), `UPDATE comments SET agent_visible = 1 WHERE origin = 'github'`)
	check := func(when string, want bool) {
		t.Helper()
		ro, err := store.OpenReadOnly(ctx, foundCommon(filepath.Join(w.repo.Dir, ".git")))
		if err != nil {
			t.Fatal(err)
		}
		defer ro.Close()
		got, err := ro.ApprovalCandidates(ctx, review.MaxApprovalCandidates)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range got.Changes {
			if c.ID == w.id {
				if c.AgentDrafts != want || c.Drafts.Waiting+c.Drafts.Accepted != 1 {
					t.Errorf("%s: %v %+v, want %v", when, c.AgentDrafts, c.Drafts, want)
				}
				return
			}
		}
		t.Fatalf("%s: no candidate", when)
	}
	if _, err := w.s.Review.DraftReply(ctx, agent, th.ID, "エージェントの案"); err != nil {
		t.Fatal(err)
	}
	check("proposed", true)
	if r, err := w.s.Review.DraftReply(ctx, user, th.ID, "直した案"); err != nil || !r.WrittenBy.IsUser() {
		t.Fatalf("%+v, %v", r, err)
	}
	check("edited by the user", true)
	mustExec(t, w.rawDB(t), `DELETE FROM gh_replies`)
	if _, err := w.s.Review.DraftReply(ctx, user, th.ID, "自分の返信"); err != nil {
		t.Fatal(err)
	}
	check("the user's own", false)
}

// An agent asking list_approvals learns of a draft of the user's on a GitHub thread not
// handed to it only that there is one; the CLI's --json is the same, in version 1 too.
func TestApprovalMarksHideWhatIsNotHanded(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	db := w.rawDB(t)
	th := w.thread(t, "PRRT_mine")
	mustExec(t, db, `UPDATE comments SET agent_visible = 0 WHERE origin = 'github'`)
	if _, err := w.s.Review.DraftReply(ctx, user, th.ID, "見せない返信"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `UPDATE gh_replies SET written_by = 'user:web'`)
	mustExec(t, db, `INSERT INTO review_proposals (change_id, event, send_mode, reason, head_oid, proposed_by, proposed_at)
  SELECT id, 'COMMENT', '', '見せない理由', head_oid, 'agent:mcp:hidden-writer', ? FROM changes WHERE role = 'theirs'`, markTime)
	m := w.openMCP(t)
	l, err := OpenApprovalList(ctx, w.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), ApprovalList: l, Version: "test"})
	for _, version := range []int{1, 2} {
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_approvals", Arguments: map[string]any{"schema_version": version}})
		if err != nil || res.IsError {
			t.Fatalf("list_approvals: %v %+v", err, res)
		}
		b, _ := json.Marshal(res)
		s := string(b)
		// (Nor when it was last changed: openspec/changes/archive/2026-12-25-approval-times design.md 2 章.)
		for _, no := range []string{"見せない", th.ID, "PRRT_mine", "b.go", "hidden-writer", "user:web", "drafts_updated_at"} {
			if strings.Contains(s, no) {
				t.Errorf("v%d shows %q: %s", version, no, s)
			}
		}
		got, err := l.ListAt(ctx, "", version, "")
		if err != nil {
			t.Fatal(err)
		}
		it := reviewItemOf(t, got, w.id)
		if it.PRNumber != 2 || it.Review == nil || it.Review.Drafts != (readmodel.ReviewDrafts{Hidden: 1}) || it.Review.ProposedEvent != "COMMENT" {
			t.Errorf("v%d: %+v %+v", version, it, it.Review)
		}
		cli, _ := json.Marshal(it.Review)
		var tool readmodel.ApprovalList
		if err := json.Unmarshal([]byte(res.Content[0].(*mcpsdk.TextContent).Text), &tool); err != nil {
			t.Fatal(err)
		}
		if mcp, _ := json.Marshal(reviewItemOf(t, tool, w.id).Review); string(mcp) != string(cli) {
			t.Errorf("v%d: MCP %s, CLI %s", version, mcp, cli)
		}
	}
	// The user's own screen has the time of the draft not handed.
	dm := w.dashMark(t, w.id)
	if dm.Accepted != 1 || dm.DraftsAt.IsZero() {
		t.Errorf("the dashboard's: %+v", dm)
	}
	// Handed, it is counted as the user's, and its time is told.
	mustExec(t, db, `UPDATE comments SET agent_visible = 1 WHERE origin = 'github'`)
	if m := w.reviewItem(t, w.id).Review; m.Drafts != (readmodel.ReviewDrafts{Accepted: 1}) || !m.DraftsUpdatedAt.Equal(dm.DraftsAt) {
		t.Errorf("handed: %+v", m)
	}
}
