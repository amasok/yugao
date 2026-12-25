package wire

import (
	"encoding/json"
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

// The times of a review_pr item (openspec/changes/archive/2026-12-25-approval-times design.md 2・7 章), through
// the use cases an agent calls and list_approvals: the three checks of #374.

// dashMark is the dashboard's mark of change id, read as the TUI reads it.
func (w *theirsFixture) dashMark(t *testing.T, id string) readmodel.ReviewMark {
	t.Helper()
	ro, err := store.OpenReadOnly(ctx, foundCommon(filepath.Join(w.repo.Dir, ".git")))
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	cands, err := ro.ApprovalCandidates(ctx, review.MaxApprovalCandidates)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := app.ListedReviews(cands)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := ms[id]
	if !ok {
		t.Fatalf("no mark of %s: %+v", id, ms)
	}
	return m
}

func TestApprovalTimesScenario(t *testing.T) {
	t.Parallel()
	w, th := drafted(t)
	db := w.rawDB(t)
	var id string
	if err := db.QueryRow(`SELECT id FROM changes WHERE role = 'theirs'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	m := w.openMCP(t)
	l, err := OpenApprovalList(ctx, w.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), ApprovalList: l, Version: "test"})
	// list is the item list_approvals gives, the same as the CLI's --json, in both versions.
	list := func(what string) (readmodel.ApprovalItem, int) {
		t.Helper()
		var out readmodel.ApprovalItem
		var schema int
		for _, version := range []int{1, 2} {
			res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_approvals", Arguments: map[string]any{"schema_version": version}})
			if err != nil || res.IsError {
				t.Fatalf("%s: list_approvals: %v %+v", what, err, res)
			}
			var tool readmodel.ApprovalList
			if err := json.Unmarshal([]byte(res.Content[0].(*mcpsdk.TextContent).Text), &tool); err != nil {
				t.Fatal(err)
			}
			got, err := l.ListAt(ctx, "", version, "")
			if err != nil {
				t.Fatal(err)
			}
			out, schema = reviewItemOf(t, tool, id), tool.SchemaVersion
			mcp, _ := json.Marshal(out.Review)
			if cli, _ := json.Marshal(reviewItemOf(t, got, id).Review); string(mcp) != string(cli) {
				t.Errorf("%s: v%d: MCP %s, CLI %s", what, version, mcp, cli)
			}
		}
		return out, schema
	}
	propose := func(event, mode string) {
		t.Helper()
		if _, err := w.s.Review.ProposeReview(ctx, agent, "", id, app.ProposeReviewInput{Event: event, SendMode: mode, Reason: "理由"}); err != nil {
			t.Fatal(err)
		}
	}
	// rewind sets the stored times of the proposal and of the drafts to an old one, so that
	// what the next call moves is told without waiting for the clock.
	old, err := time.Parse(time.RFC3339Nano, markTime)
	if err != nil {
		t.Fatal(err)
	}
	rewind := func() {
		t.Helper()
		mustExec(t, db, `UPDATE review_proposals SET proposed_at = ?`, markTime)
		mustExec(t, db, `UPDATE gh_replies SET updated_at = ?`, markTime)
	}

	// Before a proposal: the draft's time only.
	before, schema := list("drafted")
	if r := before.Review; !r.ProposedAt.IsZero() || r.DraftsUpdatedAt.IsZero() || r.Drafts != (readmodel.ReviewDrafts{Waiting: 1}) {
		t.Fatalf("drafted: %+v", r)
	}

	// 1. A kind and a draft on a line: both times, the item's own time and the version as before.
	propose(review.EventRequestChanges, "")
	it, v := list("proposed")
	if r := it.Review; r.ProposedEvent != review.EventRequestChanges || !r.ProposedAt.After(old) || !r.DraftsUpdatedAt.Equal(before.Review.DraftsUpdatedAt) ||
		r.ProposedAt.Location() != time.UTC || r.DraftsUpdatedAt.Location() != time.UTC {
		t.Errorf("1: %+v", r)
	}
	if v != schema || !it.CreatedAt.Equal(before.CreatedAt) {
		t.Errorf("1: version %d (was %d), created at %s (was %s)", v, schema, it.CreatedAt, before.CreatedAt)
	}

	// 2. The proposal put again on the same head: its time only.
	rewind()
	if r := mustItem(t, list, "rewound").Review; !r.ProposedAt.Equal(old) || !r.DraftsUpdatedAt.Equal(old) {
		t.Fatalf("rewound: %+v", r)
	}
	propose(review.EventRequestChanges, "")
	it, _ = list("proposed again")
	if r := it.Review; !r.ProposedAt.After(old) || !r.DraftsUpdatedAt.Equal(old) || !it.CreatedAt.Equal(before.CreatedAt) {
		t.Errorf("2: %+v, created at %s", r, it.CreatedAt)
	}

	// 3. The draft edited: the drafts' time only.
	rewind()
	draft, err := w.s.Review.DraftReply(ctx, agent, th, "名前を parseDate に")
	if err != nil {
		t.Fatal(err)
	}
	it, _ = list("edited")
	if r := it.Review; !r.DraftsUpdatedAt.After(old) || !r.ProposedAt.Equal(old) || !it.CreatedAt.Equal(before.CreatedAt) ||
		r.Drafts != (readmodel.ReviewDrafts{Waiting: 1}) {
		t.Errorf("3: %+v, created at %s", r, it.CreatedAt)
	}
	// The dashboard's mark has the same two.
	if dm := w.dashMark(t, id); !dm.ProposedAt.Equal(it.Review.ProposedAt) || !dm.DraftsAt.Equal(it.Review.DraftsUpdatedAt) {
		t.Errorf("the dashboard's: %+v, the list's %+v", dm, it.Review)
	}

	// Taken by the user, nothing else changed: the drafts' time moves.
	rewind()
	draft, err = w.s.Review.PickSeen(ctx, user, th, draft.Body, draft.Version, true)
	if err != nil {
		t.Fatal(err)
	}
	it, _ = list("taken")
	if r := it.Review; !r.DraftsUpdatedAt.After(old) || !r.ProposedAt.Equal(old) || r.Drafts != (readmodel.ReviewDrafts{Accepted: 1}) {
		t.Errorf("taken: %+v", r)
	}

	// Only a way of sending: no kind, and its time; the dashboard, which says no proposal, has none.
	rewind()
	propose("", "pending")
	it, _ = list("only a way")
	if r := it.Review; r.ProposedEvent != "" || !r.ProposedAt.After(old) || !r.DraftsUpdatedAt.Equal(old) {
		t.Errorf("only a way: %+v", r)
	}
	if b, _ := json.Marshal(it.Review); !strings.Contains(string(b), `"proposed_event":"","proposal_old":false,"proposed_at":"`) {
		t.Errorf("only a way: %s", b)
	}
	if dm := w.dashMark(t, id); dm.Event != "" || !dm.ProposedAt.IsZero() || !dm.DraftsAt.Equal(old) {
		t.Errorf("only a way, the dashboard's: %+v", dm)
	}

	// The draft discarded: no draft, no time of one.
	if err := w.s.Review.DeleteReply(ctx, user, th, draft.Body, draft.Version); err != nil {
		t.Fatal(err)
	}
	it, _ = list("discarded")
	if b, _ := json.Marshal(it.Review); it.Review.Drafts != (readmodel.ReviewDrafts{}) || strings.Contains(string(b), "drafts_updated_at") ||
		!strings.Contains(string(b), "proposed_at") {
		t.Errorf("discarded: %s", b)
	}
}

func mustItem(t *testing.T, list func(string) (readmodel.ApprovalItem, int), what string) readmodel.ApprovalItem {
	t.Helper()
	it, _ := list(what)
	return it
}
