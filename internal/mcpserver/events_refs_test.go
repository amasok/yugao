package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// change-refs (#216) tasks.md 3.4: list_events's lines (and `yugao events --jsonl`'s, the
// same line) carry the change's references with a value as they are when read.

func (f *reposFix) setWebRefs(t *testing.T, by actor.Actor, in review.RefsInput) {
	t.Helper()
	s, err := wire.Open(context.Background(), f.web.Dir, wire.WithEnv(f.e))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Agent().Review.SetRefs(context.Background(), by, f.webID, in); err != nil {
		t.Fatal(err)
	}
}

func evrSet(k, v string) review.RefEdit { return review.RefEdit{Key: k, Op: review.RefSet, Value: v} }

// evrLines are list_events's lines after since, as the raw JSON objects and as decoded.
func evrLines(t *testing.T, f *reposFix, since string) ([]map[string]any, readmodel.EventList) {
	t.Helper()
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil)}, "c")
	res := call(t, cs, "list_events", map[string]any{"since": since}, nil)
	if res.IsError {
		t.Fatal(text(res))
	}
	var raw struct {
		Events []map[string]any `json:"events"`
	}
	var l readmodel.EventList
	if err := json.Unmarshal([]byte(text(res)), &raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(text(res)), &l); err != nil {
		t.Fatal(err)
	}
	return raw.Events, l
}

func evrRefs(m map[string]any) map[string]any { r, _ := m["refs"].(map[string]any); return r }

func TestListEventsRefs(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil)}, "c")
	var cur readmodel.EventList
	mustCall(t, cs, "list_events", nil, &cur)
	evmPut(t, f.web.Dir, evmQueued(f.webID, evmT))

	// None: the line has no refs.
	raw, _ := evrLines(t, f, cur.Cursor)
	if len(raw) != 1 || raw[0]["refs"] != nil {
		t.Fatalf("none = %v", raw)
	}

	// The change has no pull request: the line has its references with a value, and not the
	// key the user cleared nor the writers.
	f.setWebRefs(t, actor.UserTUI, review.RefsInput{evrSet("prj", "prj-sec"), {Key: "jira", Op: review.RefUnset}})
	f.setWebRefs(t, actor.AgentMCP("hub"), review.RefsInput{evrSet("asana", "https://app.asana.com/0/1/2")})
	raw, l := evrLines(t, f, cur.Cursor)
	if len(raw) != 1 {
		t.Fatalf("lines = %v", raw)
	}
	r := evrRefs(raw[0])
	if _, has := raw[0]["number"]; has || len(r) != 2 || r["prj"] != "prj-sec" || r["asana"] != "https://app.asana.com/0/1/2" ||
		raw[0]["refs_by"] != nil || raw[0]["v"] != float64(1) || raw[0]["change"] != "feat/x" {
		t.Fatalf("line = %v", raw[0])
	}
	// The same line as `yugao events --jsonl`.
	b, err := cli.EventLineJSON(l.Events[0])
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if len(c) != len(raw[0]) {
		t.Errorf("MCP %v, CLI %v", raw[0], c)
	}
	cr := evrRefs(c)
	if len(cr) != 2 || cr["prj"] != "prj-sec" || cr["asana"] != r["asana"] {
		t.Errorf("CLI refs %v", c)
	}

	// Put again: the line before is read with the new value too (read when read).
	f.setWebRefs(t, actor.AgentMCP("hub"), review.RefsInput{evrSet("asana", "desk:3f9a")})
	evmPut(t, f.web.Dir, evmHanded(f.webID, evmT))
	raw, _ = evrLines(t, f, cur.Cursor)
	if len(raw) != 2 {
		t.Fatalf("lines = %v", raw)
	}
	for i, m := range raw {
		if r := evrRefs(m); len(r) != 2 || r["asana"] != "desk:3f9a" || r["prj"] != "prj-sec" {
			t.Errorf("line %d refs = %v", i, m)
		}
	}

	// A value rewritten from a sandbox is not on the line; the others are.
	db, err := sql.Open("sqlite", "file:"+filepath.Join(f.web.Dir, ".git", "yugao", "yugao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for _, q := range []string{`PRAGMA ignore_check_constraints = ON`,
		`UPDATE change_refs SET value = 'IMPORTANT' || char(27) || '[2J' || char(10) || 'close' WHERE key = 'asana'`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	res := call(t, cs, "list_events", map[string]any{"since": cur.Cursor}, nil)
	out := text(res)
	if res.IsError || strings.Contains(out, "IMPORTANT") || strings.Contains(out, `\u001b`) || strings.Contains(out, "asana") {
		t.Fatalf("rewritten = %s", out)
	}
	raw, _ = evrLines(t, f, cur.Cursor)
	for i, m := range raw {
		if r := evrRefs(m); len(r) != 1 || r["prj"] != "prj-sec" {
			t.Errorf("line %d after the rewrite = %v", i, m)
		}
	}
}
