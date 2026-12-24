package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// Attacks on list_events (#197, openspec/changes/archive/2026-12-17-external-tools tasks.md 2.7): the bounds of
// its input, its range, its waiting, and what its lines show, on real stores.

var evmT = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

func evmPut(t *testing.T, dir string, evs ...review.Event) {
	t.Helper()
	s, err := store.Open(context.Background(), filepath.Join(dir, ".git", "yugao", "yugao.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Update(context.Background(), func(tx *store.Tx) error {
		for _, e := range evs {
			if err := tx.AddEvent(e); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func evmQueued(id string, at time.Time) review.Event {
	return review.Event{At: at, Kind: review.EventApprovalQueued, ChangeID: review.ChangeID(id), Approval: review.EventPublishPR, By: review.EventByAgent}
}

func evmHanded(id string, at time.Time) review.Event {
	return review.Event{At: at, Kind: review.EventThreadHanded, ChangeID: review.ChangeID(id), Count: 3, By: review.EventByUser}
}

// 1. The input's bounds are refused before anything is read, and a since not of the form
// does not come back in the error.
func TestEventsAttackInputBounds(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil)}, "c")
	for _, args := range []map[string]any{
		{"repo": "acme/web", "limit": 0}, {"repo": "acme/web", "limit": 501}, {"repo": "acme/web", "limit": -1},
		{"repo": "acme/web", "wait_sec": -1}, {"repo": "acme/web", "wait_sec": 601},
		{"repo": "acme/web", "since": "../../etc/passwd"}, {"repo": "acme/web", "since": "e1_/"},
		{"repo": "acme/web", "since": "e1_" + strings.Repeat("a", 9000)},
		{"repo": "acme/web", "since": "e1_deadbeef.0123456789a.1"},
	} {
		res := call(t, cs, "list_events", args, nil)
		if !res.IsError {
			t.Errorf("%v taken: %s", args, text(res))
			continue
		}
		if strings.Contains(text(res), "passwd") || strings.Contains(text(res), "aaaaaaaa") {
			t.Errorf("%.40v: the error repeats the input: %.200s", args, text(res))
		}
	}
	for _, args := range []map[string]any{{"repo": "acme/web", "limit": 1}, {"repo": "acme/web", "limit": 500}, {"repo": "acme/web", "wait_sec": 0}} {
		if res := call(t, cs, "list_events", args, nil); res.IsError {
			t.Errorf("%v refused: %s", args, text(res))
		}
	}
	// wait_sec 600 is within bounds (not waited: since is given and a limit ends nothing;
	// it is cancelled with the test), so only the refusal of 601 is observed above.
}

// 2. The range: only the repositories allowed are read; one outside [mcp] repos is neither
// read nor named, whatever repo says.
func TestEventsAttackRangeIsTheAllowedRepos(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil)}, "c")
	var first readmodel.EventList
	mustCall(t, cs, "list_events", nil, &first)
	if len(first.Events) != 0 || first.More || first.Cursor == "" {
		t.Fatalf("first = %+v", first)
	}
	// api is registered but not allowed: its store is not even opened (made unreadable).
	evmPut(t, f.api.Dir, evmQueued("chg_01J0000000000000000000AAAA", evmT))
	if err := os.WriteFile(filepath.Join(f.api.Dir, ".git", "yugao", "yugao.db"), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	evmPut(t, f.web.Dir, evmQueued(f.webID, evmT))
	var l readmodel.EventList
	mustCall(t, cs, "list_events", map[string]any{"since": first.Cursor}, &l)
	if len(l.Events) != 1 || l.Events[0].Repo != "acme/web" {
		t.Fatalf("events = %+v", l.Events)
	}
	if c, err := readmodel.ParseCursor(l.Cursor); err != nil || len(c) != 1 || c[readmodel.EventKey("acme/web")].Seq != 1 {
		t.Errorf("cursor %q = %v %v: only web's position", l.Cursor, c, err)
	}
	if res := call(t, cs, "list_events", map[string]any{"repo": "acme/api"}, nil); !res.IsError {
		t.Errorf("repo acme/api (not allowed) read: %s", text(res))
	}
	// A cursor that names api's key does not read it: the position of a store out of range
	// is carried (the server's range is not the whole registration), never opened.
	api := readmodel.EventKey("acme/api")
	var l2 readmodel.EventList
	mustCall(t, cs, "list_events", map[string]any{"since": "e1_" + api + ".0123456789ab.7_" + readmodel.EventKey("acme/web") + ".0123456789ab.1"}, &l2)
	if len(l2.Events) != 0 && l2.Events[0].Repo == "acme/api" {
		t.Errorf("api read: %+v", l2.Events)
	}
}

// 3. limit 1 pages with a clock that went back: in the order of seq, more while there are
// events, nothing lost or twice.
func TestEventsAttackLimitOneClockBack(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil)}, "c")
	var cur readmodel.EventList
	mustCall(t, cs, "list_events", nil, &cur)
	evmPut(t, f.web.Dir, evmQueued(f.webID, evmT.Add(time.Hour)), evmHanded(f.webID, evmT), evmQueued(f.webID, evmT.Add(-time.Hour)))
	var kinds []string
	since := cur.Cursor
	for i := 0; ; i++ {
		if i > 10 {
			t.Fatal("more forever")
		}
		var l readmodel.EventList
		mustCall(t, cs, "list_events", map[string]any{"since": since, "limit": 1}, &l)
		if len(l.Events) > 1 {
			t.Fatalf("limit 1 gave %d", len(l.Events))
		}
		for _, e := range l.Events {
			kinds = append(kinds, e.Kind)
			if e.Cursor != l.Cursor && l.More == false {
				t.Errorf("last line's cursor %q is not the cursor %q", e.Cursor, l.Cursor)
			}
		}
		since = l.Cursor
		if !l.More {
			break
		}
	}
	if strings.Join(kinds, ",") != "approval_queued,thread_handed,approval_queued" {
		t.Errorf("order = %v", kinds)
	}
}

// 4. wait_sec: with no since it waits for what comes after now (not what is already there),
// returns early with the event, and ends at its time with the position and no event.
func TestEventsAttackWaitWithoutSince(t *testing.T) {
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil)}, "c")
	evmPut(t, f.web.Dir, evmQueued(f.webID, evmT)) // before: not returned
	start := time.Now()
	var none readmodel.EventList
	mustCall(t, cs, "list_events", map[string]any{"wait_sec": 1}, &none)
	if d := time.Since(start); len(none.Events) != 0 || none.More || d < 900*time.Millisecond || d > 4*time.Second {
		t.Fatalf("timeout: %+v after %v", none, d)
	}
	if c, err := readmodel.ParseCursor(none.Cursor); err != nil || c[readmodel.EventKey("acme/web")].Seq != 1 {
		t.Fatalf("cursor after the timeout %q %v", none.Cursor, err)
	}
	go func() {
		// Its position is read before it waits.
		await.Poll(func() bool { return await.Blocked("[select", "app.(*EventFollow).Next(") })
		evmPut(t, f.web.Dir, evmHanded(f.webID, evmT))
	}()
	start = time.Now()
	var got readmodel.EventList
	mustCall(t, cs, "list_events", map[string]any{"wait_sec": 20}, &got)
	if d := time.Since(start); len(got.Events) != 1 || got.Events[0].Kind != "thread_handed" || d > 6*time.Second {
		t.Fatalf("wait: %+v after %v", got, d)
	}
}

// 5. The same line as `yugao events --jsonl`, and no text of the store, no path.
func TestEventsAttackLineIsTheCLILine(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil)}, "c")
	var cur readmodel.EventList
	mustCall(t, cs, "list_events", nil, &cur)
	evmPut(t, f.web.Dir, evmQueued(f.webID, evmT), evmHanded(f.webID, evmT),
		review.Event{At: evmT, Kind: review.EventAgentRequest, ChangeID: review.ChangeID(f.webID), Request: "req_01J0000000000000000000000A",
			RequestKind: review.RequestReply, Count: 2, By: review.EventByUser})
	res := call(t, cs, "list_events", map[string]any{"since": cur.Cursor}, nil)
	if res.IsError {
		t.Fatal(text(res))
	}
	var raw struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal([]byte(text(res)), &raw); err != nil || len(raw.Events) != 3 {
		t.Fatalf("%v %s", err, text(res))
	}
	var l readmodel.EventList
	mustCall(t, cs, "list_events", map[string]any{"since": cur.Cursor}, &l)
	for i, e := range l.Events {
		b, err := cli.EventLineJSON(e)
		if err != nil {
			t.Fatal(err)
		}
		var a, c map[string]any
		if err := json.Unmarshal(raw.Events[i], &a); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		if len(a) != len(c) {
			t.Errorf("line %d: MCP %v, CLI %v", i, a, c)
		}
		for k, v := range c {
			if av, ok := a[k]; !ok || av != v {
				t.Errorf("line %d field %s: MCP %v, CLI %v", i, k, av, v)
			}
		}
		if e.Change != "feat/x" || e.V != 1 {
			t.Errorf("line %d = %+v", i, e)
		}
	}
	out := text(res)
	for _, bad := range []string{"web change", f.web.Dir, f.api.Dir, os.TempDir(), "\x1b"} {
		if strings.Contains(out, bad) {
			t.Errorf("the result shows %q: %s", bad, out)
		}
	}
}
