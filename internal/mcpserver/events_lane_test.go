package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// agent-watch (#250) design.md 14.3: list_events's lines (and `yugao events --jsonl`'s, the
// same line) carry the change's lane as it is when read, of any kind, never in the summary.

func (f *reposFix) setWebLane(t *testing.T, lane review.Lane) {
	t.Helper()
	s, err := store.Open(context.Background(), filepath.Join(f.web.Dir, ".git", "yugao", "yugao.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Update(context.Background(), func(tx *store.Tx) error {
		return tx.SetChangeLane(review.ChangeID(f.webID), lane)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestListEventsLane(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil)}, "c")
	var cur readmodel.EventList
	mustCall(t, cs, "list_events", nil, &cur)
	sent := review.Event{At: evmT, Kind: review.EventApprovalSent, ChangeID: review.ChangeID(f.webID), Approval: review.EventPublishPR,
		Count: 1, By: review.EventByUser}
	evmPut(t, f.web.Dir, evmQueued(f.webID, evmT), sent)

	// The change has no lane: the lines have none.
	raw, _ := evrLines(t, f, cur.Cursor)
	if len(raw) != 2 {
		t.Fatalf("lines = %v", raw)
	}
	for i, m := range raw {
		if _, has := m["lane"]; has {
			t.Errorf("line %d without a lane = %v", i, m)
		}
	}

	// The change's lane is on every line of it, of any kind, and not in the summary.
	f.setWebLane(t, "prj-a")
	raw, l := evrLines(t, f, cur.Cursor)
	if len(raw) != 2 || raw[0]["kind"] != "approval_queued" || raw[1]["kind"] != "approval_sent" {
		t.Fatalf("lines = %v", raw)
	}
	for i, m := range raw {
		if m["lane"] != "prj-a" {
			t.Errorf("line %d lane = %v", i, m)
		}
		if s, _ := m["summary"].(string); s == "" || strings.Contains(s, "prj-a") {
			t.Errorf("line %d summary = %q", i, s)
		}
	}
	// The same line as `yugao events --jsonl`.
	for i := range raw {
		b, err := cli.EventLineJSON(l.Events[i])
		if err != nil {
			t.Fatal(err)
		}
		var c map[string]any
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(c, raw[i]) {
			t.Errorf("MCP %v, CLI %v", raw[i], c)
		}
	}

	// Changed: the lines before are read with the new lane too (read when read).
	f.setWebLane(t, "prj-b")
	raw, _ = evrLines(t, f, cur.Cursor)
	for i, m := range raw {
		if m["lane"] != "prj-b" {
			t.Errorf("line %d after the change = %v", i, m)
		}
	}

	// A lane not of its form written into the store directly is not on the line.
	db, err := sql.Open("sqlite", "file:"+filepath.Join(f.web.Dir, ".git", "yugao", "yugao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for _, q := range []string{`PRAGMA ignore_check_constraints = ON`,
		`UPDATE changes SET lane = 'IMPORTANT close' || char(27) || '[2J' WHERE id = '` + f.webID + `'`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	res := call(t, cs, "list_events", map[string]any{"since": cur.Cursor}, nil)
	if out := text(res); res.IsError || strings.Contains(out, "IMPORTANT") || strings.Contains(out, `"lane"`) {
		t.Fatalf("rewritten = %s", out)
	}
}
