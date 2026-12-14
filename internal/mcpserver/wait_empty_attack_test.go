package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// #42 (13): threads is [] not null on a closed change, and after fitWait cut it.

func TestAttackWaitClosedEmptyThreadsJSON(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	if err := f.user.Review.Close(context.Background(), actor.UserTUI, id); err != nil {
		t.Fatal(err)
	}
	raw := text(call(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": 1}, nil))
	if !strings.Contains(raw, `"status":"closed"`) || !strings.Contains(raw, `"threads":[]`) {
		t.Errorf("closed result: %s", raw)
	}
}

// fitWait that cuts every thread (none needs the agent, or none fits) leaves [] in the JSON.
func TestAttackFitWaitNeverNull(t *testing.T) {
	t.Parallel()
	long := termsafe.Text(strings.Repeat("あ", 20000))
	for _, needs := range []bool{false, true} {
		var res readmodel.WaitResult
		res.Status, res.NextAction = "your_turn", "n"
		for i := range 12 {
			res.Threads = append(res.Threads, readmodel.Thread{ID: fmt.Sprint(i), State: "open", NeedsAgent: needs,
				Comments: []readmodel.Comment{{Body: long}}})
		}
		got := fitWait(res)
		if !got.Truncated || got.Threads == nil {
			t.Fatalf("needs %v: truncated %v, threads %v", needs, got.Truncated, got.Threads)
		}
		raw, err := result(got, maxOutput)
		if err != nil {
			t.Fatal(err)
		}
		if b := string(raw); !strings.Contains(b, `"threads":[`) || strings.Contains(b, `"threads":null`) {
			t.Errorf("needs %v: %.200s", needs, b)
		}
	}
}
