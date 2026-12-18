package mcpserver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// change-refs (#216) stage 3: the references are on every line, so they count in the 512 KiB
// a result may be: the lines that do not fit are left for the next call, none is lost or
// doubled, and the cursor goes on.
func TestListEventsRefsAttackFitsOutput(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil)}, "c")
	var cur readmodel.EventList
	mustCall(t, cs, "list_events", nil, &cur)
	var in review.RefsInput
	for i := range review.MaxRefs {
		in = append(in, evrSet(fmt.Sprintf("key%d", i), strings.Repeat(string(rune('a'+i)), 200)))
	}
	f.setWebRefs(t, actor.AgentMCP("hub"), in)
	const total = 1500
	evs := make([]review.Event, 0, total)
	for range total {
		evs = append(evs, evmQueued(f.webID, evmT))
	}
	evmPut(t, f.web.Dir, evs...)

	since, got, calls := cur.Cursor, 0, 0
	seen := map[string]bool{}
	for {
		calls++
		if calls > 100 {
			t.Fatal("no end")
		}
		res := call(t, cs, "list_events", map[string]any{"since": since, "limit": 500}, nil)
		if res.IsError {
			t.Fatalf("call %d: %.200s", calls, text(res))
		}
		if n := len(text(res)); n > 512<<10 {
			t.Fatalf("call %d: %d bytes", calls, n)
		}
		var l readmodel.EventList
		mustCall(t, cs, "list_events", map[string]any{"since": since, "limit": 500}, &l)
		if len(l.Events) == 0 && l.More {
			t.Fatalf("call %d: nothing and more", calls)
		}
		for _, e := range l.Events {
			if len(e.Refs) != review.MaxRefs || e.Refs["key3"] != strings.Repeat("d", 200) {
				t.Fatalf("refs = %v", e.Refs)
			}
			if seen[e.Cursor] {
				t.Fatalf("line twice: %s", e.Cursor)
			}
			seen[e.Cursor] = true
		}
		got += len(l.Events)
		since = l.Cursor
		if !l.More {
			break
		}
	}
	if got != total {
		t.Errorf("got %d of %d in %d calls", got, total, calls)
	}
	if calls < 3 {
		t.Errorf("one call took what 512 KiB cannot hold: %d calls", calls)
	}
}
