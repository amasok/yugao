package mcpserver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// planned makes a thread with a plan of body: its id.
func (f *fixture) planned(t *testing.T, change, body string) string {
	t.Helper()
	var th readmodel.ThreadResult
	mustCall(t, f.cs, "add_comment", map[string]any{"change": change, "body": "直す"}, &th)
	mustCall(t, f.cs, "draft_reply", map[string]any{"thread": th.Thread.ID, "plan": body}, nil)
	return th.Thread.ID
}

// Threads whose plans go past the result's limit (#259): the list still comes, the plans
// left out are marked and have no part of their text, the small ones stay, and each is read
// whole with thread.
func TestListThreadsManyLargePlans(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	want := map[string]string{}
	small := f.planned(t, id, "小さな案")
	want[small] = "小さな案"
	for i := range 40 {
		body := fmt.Sprintf("案 %02d ", i)
		body += strings.Repeat("x", review.MaxPlanBytes-len(body))
		want[f.planned(t, id, body)] = body
	}
	var got readmodel.ThreadsResult
	res := call(t, f.cs, "list_threads", map[string]any{"change": id, "state": "all"}, &got)
	if res.IsError || len(text(res)) > maxOutput {
		t.Fatalf("list_threads: error %v, %d bytes, %.200s", res.IsError, len(text(res)), text(res))
	}
	if len(got.Threads) != len(want) {
		t.Fatalf("%d threads, want %d", len(got.Threads), len(want))
	}
	omitted := ""
	n := 0
	for _, th := range got.Threads {
		switch {
		case th.Plan == nil || th.Plan.Version != 1 || th.Plan.State != "waiting":
			t.Fatalf("%s: plan %+v", th.ID, th.Plan)
		case th.Plan.BodyOmitted:
			omitted = th.ID
			n++
			if th.Plan.Body != "" {
				t.Errorf("%s: omitted, with a body of %d bytes", th.ID, len(th.Plan.Body))
			}
		case th.Plan.Body.String() != want[th.ID]:
			t.Errorf("%s: a plan of %d bytes, not whole and not marked", th.ID, len(th.Plan.Body))
		}
		if th.ID == small && th.Plan.BodyOmitted {
			t.Error("the small plan is left out before the large ones")
		}
	}
	// No more than needed: about 640 KiB of plans, of which about 512 fit.
	if n == 0 || n > 15 {
		t.Fatalf("%d plans left out", n)
	}
	// The thread alone names its change.
	for _, args := range []map[string]any{{"thread": omitted}, {"change": id, "thread": omitted, "state": "all"}} {
		var one readmodel.ThreadsResult
		mustCall(t, f.cs, "list_threads", args, &one)
		if len(one.Threads) != 1 || one.Threads[0].ID != omitted || one.Threads[0].Plan.BodyOmitted ||
			one.Threads[0].Plan.Body.String() != want[omitted] {
			t.Errorf("%v: %d threads, not the whole plan", args, len(one.Threads))
		}
	}
}

// One thread past the limit is refused, its plan not left out: saying to read it with
// thread would lead nowhere. A list past it without its plans says to read with thread.
func TestListThreadsStillTooLarge(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	th := f.planned(t, id, strings.Repeat("p", review.MaxPlanBytes))
	body := strings.Repeat("c", 60000)
	for range 9 {
		mustCall(t, f.cs, "reply", map[string]any{"thread": th, "body": body}, nil)
	}
	res := call(t, f.cs, "list_threads", map[string]any{"change": id}, nil)
	if !res.IsError || !strings.Contains(text(res), "thread で 1 件") {
		t.Errorf("the list: %.300s", text(res))
	}
	res = call(t, f.cs, "list_threads", map[string]any{"thread": th}, nil)
	if !res.IsError || !strings.Contains(text(res), "512 KiB") || !strings.Contains(text(res), "list_drafts") {
		t.Errorf("the thread: %.300s", text(res))
	}
}

// fitThreads leaves out the largest plans first, by their size as JSON, of the equal ones
// the last, never one it would gain nothing from, and changes nothing it is given.
func TestFitThreads(t *testing.T) {
	t.Parallel()
	th := func(id, body string) readmodel.Thread {
		return readmodel.Thread{ID: id, Plan: &readmodel.Plan{Body: termsafe.TextOf(body)}}
	}
	left := func(ths []readmodel.Thread) string {
		var out []string
		for _, th := range ths {
			if th.Plan != nil && th.Plan.BodyOmitted {
				out = append(out, th.ID)
			}
		}
		return strings.Join(out, ",")
	}
	in := []readmodel.Thread{th("a", strings.Repeat("x", 3000)), th("quotes", strings.Repeat(`"`, 2500)), {ID: "none"},
		th("b", strings.Repeat("x", 3000)), th("tiny", "x")}
	size := func(ths []readmodel.Thread) int {
		b, err := result(readmodel.ThreadsResult{Threads: ths}, maxOutput)
		if err != nil {
			t.Fatal(err)
		}
		return len(b)
	}
	whole := size(in)
	for _, c := range []struct {
		limit int
		want  string
	}{{whole, ""}, {whole - 1, "quotes"}, {whole - 5000, "quotes,b"}, {whole - 8000, "a,quotes,b"}} {
		got := fitThreads(in, c.limit)
		if left(got) != c.want || size(got) > c.limit {
			t.Errorf("limit %d: left out %q in %d bytes, want %q", c.limit, left(got), size(got), c.want)
		}
	}
	// It cannot fit: as it was given, for the error.
	if got := fitThreads(in, 10); left(got) != "" {
		t.Errorf("cannot fit: left out %q", left(got))
	}
	if left(in) != "" || size(in) != whole {
		t.Error("the threads given were changed")
	}
}
