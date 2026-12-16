package mcpserver

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/wire"
)

// The requests over MCP, with rows written to the store's file as whoever can write it
// would (the use cases ask only for a change with a pull request, which this fixture has
// not; the rounds with a pull request are app's TestRequestRoundTrip and
// TestRequestAttack*).

const reqA = "req_01J00000000000000000000001"
const reqB = "req_01J00000000000000000000002"

func (f *fixture) seedRequest(t *testing.T, id, change, kind, state, threads, note string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+store.Path(filepath.Join(f.repo.Dir, ".git"))+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
VALUES (?,?,?,?,?,'x',?,'user:tui','2031-05-05T12:00:00Z','2031-05-05T12:00:00Z')`, id, change, kind, note, threads, state); err != nil {
		t.Fatal(err)
	}
}

func TestRequestMCPTwoAgentsTake(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	change := f.start(t)
	f.seedRequest(t, reqA, change, "reply", "queued", "[]", "\x1b[31mred\x07 ‮ note")
	var w readmodel.RequestWait
	mustCall(t, f.cs, "wait_for_request", map[string]any{"timeout_sec": 1}, &w)
	if w.Status != "queued" || len(w.Requests) != 1 || strings.ContainsAny(w.Requests[0].Note.String(), "\x1b\x07‮") {
		t.Fatalf("wait = %+v", w)
	}
	srv2, err := wire.Open(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv2.Close() })
	cs2 := connect(t, &Server{Agent: srv2.Agent(), Version: "test"}, "other")
	var wg sync.WaitGroup
	ok := make([]bool, 2)
	for i, cs := range []*mcp.ClientSession{f.cs, cs2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "take_request", Arguments: map[string]any{"request": reqA}})
			ok[i] = err == nil && !res.IsError
		}()
	}
	wg.Wait()
	if ok[0] == ok[1] {
		t.Fatalf("takes = %v, want exactly one", ok)
	}
	winner, loser := f.cs, cs2
	if ok[1] {
		winner, loser = cs2, f.cs
	}
	if res := call(t, loser, "finish_request", map[string]any{"request": reqA, "result": "done"}, nil); !res.IsError {
		t.Error("the loser finished the request")
	}
	if res := call(t, loser, "take_request", map[string]any{"request": reqA}, nil); !res.IsError {
		t.Error("the loser took it again")
	}
	var up readmodel.RequestUpdate
	mustCall(t, winner, "finish_request", map[string]any{"request": reqA, "result": "failed", "note": "\x1b[2Jcleared\x00"}, &up)
	if up.Request.State != "failed" || strings.ContainsAny(up.Request.ResultNote.String(), "\x1b\x00") {
		t.Errorf("finish = %+v", up.Request)
	}
	if res := call(t, winner, "finish_request", map[string]any{"request": reqA, "result": "done"}, nil); !res.IsError {
		t.Error("finished twice")
	}
	// The user's side sees clean text too.
	rs, err := f.user.Query.Requests(context.Background(), actor.UserTUI, "")
	if err != nil || len(rs.Requests) != 1 || strings.ContainsAny(rs.Requests[0].ResultNote.String(), "\x1b\x00") {
		t.Errorf("user's list: %+v %v", rs, err)
	}
}

func TestRequestMCPCancelAndLimits(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	change := f.start(t)
	f.seedRequest(t, reqA, change, "reply", "queued", "[]", "")
	f.seedRequest(t, reqB, change, "review", "taken", "[]", "")
	if _, err := f.user.Review.Cancel(context.Background(), actor.UserTUI, reqA); err != nil {
		t.Fatal(err)
	}
	if res := call(t, f.cs, "take_request", map[string]any{"request": reqA}, nil); !res.IsError {
		t.Error("take after cancel")
	}
	if res := call(t, f.cs, "finish_request", map[string]any{"request": reqA, "result": "done"}, nil); !res.IsError {
		t.Error("finish after cancel")
	}
	var w readmodel.RequestWait
	mustCall(t, f.cs, "wait_for_request", map[string]any{"timeout_sec": 1}, &w)
	if w.Status != "timeout" || len(w.Requests) != 0 {
		t.Errorf("a canceled request was waited for: %+v", w)
	}
	// reqB was taken by nobody the server knows: this writer may not finish it.
	if res := call(t, f.cs, "finish_request", map[string]any{"request": reqB, "result": "done"}, nil); !res.IsError {
		t.Error("finish of a request taken by no one")
	}
	for name, args := range map[string]map[string]any{
		"finish_request":   {"request": reqB, "result": "done", "note": strings.Repeat("a", 4097)},
		"take_request":     {"request": strings.Repeat("r", 5000)},
		"wait_for_request": {"timeout_sec": 0},
	} {
		if res := call(t, f.cs, name, args, nil); !res.IsError {
			t.Errorf("%s %.40v was taken", name, args)
		}
	}
	// A writer in the input is not taken.
	for _, extra := range []string{"by", "taken_by", "writer", "created_by"} {
		if res := call(t, f.cs, "take_request", map[string]any{"request": reqB, extra: "user:tui"}, nil); !res.IsError {
			t.Errorf("take_request took %q", extra)
		}
	}
	// A draft tied to a request nobody took, or one of a canceled request.
	th := f.handOff(t, "直して")
	for _, req := range []string{reqA, reqB, "x", "req_01J00000000000000000000099"} {
		if res := call(t, f.cs, "draft_reply", map[string]any{"thread": th, "body": "x", "request": req}, nil); !res.IsError {
			t.Errorf("draft_reply tied to %s", req)
		}
	}
	if res := call(t, f.cs, "propose_review", map[string]any{"change": change, "body": "x", "request": reqB}, nil); !res.IsError {
		t.Error("propose_review on one's own change")
	}
}

// wait_for_request is not a write: more of it than the hour's writes does not stop the
// writes.
func TestRequestMCPWaitIsNotAWrite(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	change := f.start(t)
	f.seedRequest(t, reqA, change, "reply", "queued", "[]", "")
	for i := 0; i < 650; i++ {
		if res := call(t, f.cs, "wait_for_request", map[string]any{"timeout_sec": 1}, nil); res.IsError {
			t.Fatalf("wait %d: %s", i, text(res))
		}
	}
	mustCall(t, f.cs, "take_request", map[string]any{"request": reqA}, nil)
}

// A request row naming a thread nobody handed over shows no comment to the agent.
func TestRequestMCPTakeLeaksNoUnhandedThread(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	change := f.start(t)
	ctx := context.Background()
	secret, err := f.user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Body: "SECRET-NOT-HANDED", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	f.seedRequest(t, reqA, change, "reply", "queued", `["`+string(secret.ID)+`"]`, "")
	f.seedRequest(t, reqB, change, "reply", "queued", `{broken`, "")
	for _, id := range []string{reqA, reqB} {
		res := call(t, f.cs, "take_request", map[string]any{"request": id}, nil)
		if res.IsError {
			t.Fatalf("take %s: %s", id, text(res))
		}
		if strings.Contains(text(res), "SECRET-NOT-HANDED") {
			t.Errorf("take_request %s leaked a thread that was not handed over:\n%s", id, text(res))
		}
	}
}
