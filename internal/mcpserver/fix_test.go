package mcpserver

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// hunk is a hunk of n added lines, each of the text given.
func hunk(start, n int, prefix string) readmodel.DiffHunk {
	h := readmodel.DiffHunk{NewStart: start, NewLines: n}
	for i := range n {
		h.Lines = append(h.Lines, readmodel.DiffLine{Kind: "add", New: start + i, Text: termsafe.Text(fmt.Sprintf("%s %04d %s", prefix, i, strings.Repeat("x", 40)))})
	}
	return h
}

// Pages of many files and hunks: every line once, in order; no text file shows without
// its hunks; a cut falls between hunks when the next hunk fits in a page.
func TestPageNeverShowsAFileWithoutItsHunks(t *testing.T) {
	t.Parallel()
	files := []readmodel.DiffFile{
		{Path: "a", Status: "modified", Hunks: []readmodel.DiffHunk{hunk(1, 30, "a0"), hunk(100, 30, "a1")}},
		{Path: "bin", Status: "modified", Binary: true, Hunks: []readmodel.DiffHunk{}},
		{Path: "b", Status: "added", Hunks: []readmodel.DiffHunk{hunk(1, 60, "b0")}},
		{Path: "c", Status: "modified", Hunks: []readmodel.DiffHunk{hunk(1, 10, "c0"), hunk(50, 300, "c1"), hunk(900, 5, "c2")}},
	}
	var want []string
	for _, f := range files {
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				want = append(want, string(f.Path+":"+l.Text))
			}
		}
	}
	for _, budget := range []int{3000, 4000, 5000, 8000, 20000} {
		var got []string
		start := pos{}
		binSeen := 0
		for pages := 0; ; pages++ {
			if pages > 1000 {
				t.Fatalf("budget %d: no end", budget)
			}
			out, next := page(files, start, budget)
			if len(out) == 0 {
				t.Fatalf("budget %d: empty page at %+v", budget, start)
			}
			for _, f := range out {
				if f.Binary {
					binSeen++
				} else if len(f.Hunks) == 0 {
					t.Fatalf("budget %d: %s without hunks at %+v", budget, f.Path, start)
				}
				for _, h := range f.Hunks {
					for _, l := range h.Lines {
						got = append(got, string(f.Path+":"+l.Text))
					}
				}
			}
			if next == nil {
				break
			}
			start = *next
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") || binSeen != 1 {
			t.Fatalf("budget %d: %d lines of %d, binary %d times", budget, len(got), len(want), binSeen)
		}
	}
}

// Threads too many for one result: wait_for_review still answers your_turn, with those
// that need the agent, or none, and says so.
func TestFitWait(t *testing.T) {
	t.Parallel()
	long := termsafe.Text(strings.Repeat("あ", 20000)) // 60 KB
	th := func(id string, needs bool) readmodel.Thread {
		return readmodel.Thread{ID: id, State: "open", NeedsAgent: needs, Comments: []readmodel.Comment{{Body: long}}}
	}
	small := readmodel.WaitResult{Status: "your_turn", Threads: []readmodel.Thread{th("1", true)}, NextAction: "n"}
	if got := fitWait(small); got.Truncated || len(got.Threads) != 1 {
		t.Fatalf("small = %+v", got)
	}
	var many readmodel.WaitResult
	many.Status, many.NextAction = "your_turn", "n"
	for i := range 12 {
		many.Threads = append(many.Threads, th(fmt.Sprint(i), i < 3))
	}
	got := fitWait(many)
	if !got.Truncated || len(got.Threads) != 3 || !strings.Contains(got.NextAction, "list_threads") {
		t.Fatalf("many: truncated %v, %d threads, %q", got.Truncated, len(got.Threads), got.NextAction)
	}
	for i := range many.Threads {
		many.Threads[i].NeedsAgent = true
	}
	got = fitWait(many)
	if !got.Truncated || got.Threads == nil || len(got.Threads) != 0 {
		t.Fatalf("all needing: truncated %v, %v", got.Truncated, got.Threads)
	}
	if _, err := result(got, maxOutput); err != nil {
		t.Fatal(err)
	}
}

// At most maxWaits waits at once; one more is refused at once, and a slot comes back.
func TestWaitsAtOnce(t *testing.T) {
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errs := make(chan error, maxWaits)
	for range maxWaits {
		go func() {
			_, err := f.cs.CallTool(ctx, &mcp.CallToolParams{Name: "wait_for_review", Arguments: map[string]any{"change": id, "timeout_sec": 30}})
			errs <- err
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.srv.busy.mu.Lock()
		n := f.srv.busy.n["wait_for_review"]
		f.srv.busy.mu.Unlock()
		if n == maxWaits {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d waits running", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
	res := call(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": 1}, nil)
	if !res.IsError || !strings.Contains(text(res), "同時に多すぎます") {
		t.Fatalf("one more: %s", text(res))
	}
	cancel()
	for range maxWaits {
		<-errs
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		f.srv.busy.mu.Lock()
		n := f.srv.busy.n["wait_for_review"]
		f.srv.busy.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d waits still running after the cancel", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var w readmodel.WaitResult
	mustCall(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": 1}, &w)
	if w.Status != "timeout" {
		t.Fatalf("after: %+v", w)
	}
}

// When the client goes away (its end of stdin closes) in the middle of a wait, the wait
// stops and the session ends at once, not when the wait would have timed out.
func TestWaitStopsWhenTheClientGoesAway(t *testing.T) {
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	toServer, fromClient := io.Pipe()
	toClient, fromServer := io.Pipe()
	ctx := context.Background()
	ss, err := f.srv.New().Connect(ctx, &mcp.IOTransport{Reader: toServer, Writer: fromServer}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "b", Version: "1"}, nil).Connect(ctx, &mcp.IOTransport{Reader: toClient, Writer: fromClient}, nil)
	if err != nil {
		t.Fatal(err)
	}
	go cs.CallTool(ctx, &mcp.CallToolParams{Name: "wait_for_review", Arguments: map[string]any{"change": id, "timeout_sec": 60}})
	time.Sleep(500 * time.Millisecond)
	began := time.Now()
	fromClient.Close() // the client is gone: the server reads EOF
	ended := make(chan struct{})
	go func() { ss.Wait(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the session did not end")
	}
	if el := time.Since(began); el > 3*time.Second {
		t.Fatalf("ended after %v", el)
	}
	toClient.Close()
}
