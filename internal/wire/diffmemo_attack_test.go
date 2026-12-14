package wire

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on get_diff reading a diff a page at a time while the diff kept by DiffRange
// is there (#157 段 b): through the real git and store.

func getDiffPage(t *testing.T, cs *mcpsdk.ClientSession, args map[string]any) (readmodel.Diff, string) {
	t.Helper()
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "get_diff", Arguments: args})
	if err != nil {
		return readmodel.Diff{}, err.Error()
	}
	var text string
	for _, x := range res.Content {
		if tc, ok := x.(*mcpsdk.TextContent); ok {
			text += tc.Text
		}
	}
	if res.IsError {
		return readmodel.Diff{}, text
	}
	var d readmodel.Diff
	if err := json.Unmarshal([]byte(text), &d); err != nil {
		t.Fatalf("get_diff: %v: %s", err, text[:min(len(text), 200)])
	}
	return d, ""
}

func bigLines(prefix string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "%s %05d %s\n", prefix, i, strings.Repeat("x", 60))
	}
	return b.String()
}

// The cursor of a page of the diff at one head is refused at another, and the diff read
// without a cursor is the new head's: nothing of the old head is given.
func TestAttackGetDiffHeadMovesBetweenPages(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	r.Write("big.txt", bigLines("old", 6000))
	r.Commit("big")
	c := start(t, s)
	cs := connectMCP(t, &mcpserver.Server{Agent: s.Agent(), Version: "test"})

	first, msg := getDiffPage(t, cs, map[string]any{"change": c.ID})
	if msg != "" || !first.Truncated || first.Cursor == "" {
		t.Fatalf("first page: truncated=%v cursor=%q msg=%q", first.Truncated, first.Cursor, msg)
	}
	// The next page of the same head works (and is read from the kept diff).
	second, msg := getDiffPage(t, cs, map[string]any{"change": c.ID, "cursor": first.Cursor})
	if msg != "" || len(second.Files) == 0 {
		t.Fatalf("second page: %q", msg)
	}

	r.Write("big.txt", bigLines("new", 6000))
	r.Commit("big again")
	if _, err := s.Review.Refresh(ctx, agent, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	_, msg = getDiffPage(t, cs, map[string]any{"change": c.ID, "cursor": first.Cursor})
	if msg == "" {
		t.Error("a cursor of the old head was taken after the head moved")
	}
	_, msg = getDiffPage(t, cs, map[string]any{"change": c.ID, "cursor": second.Cursor})
	if msg == "" && second.Cursor != "" {
		t.Error("a later cursor of the old head was taken after the head moved")
	}
	fresh, msg := getDiffPage(t, cs, map[string]any{"change": c.ID})
	if msg != "" {
		t.Fatal(msg)
	}
	if fresh.HeadOID == first.HeadOID || fresh.HeadOID != r.Head() {
		t.Errorf("head after the move = %s (was %s, repository's %s)", fresh.HeadOID, first.HeadOID, r.Head())
	}
	raw, _ := json.Marshal(fresh)
	if strings.Contains(string(raw), "old 0") || !strings.Contains(string(raw), "new 0") {
		t.Error("the diff given after the head moved is not the new head's")
	}
	// All its pages are the new head's, to the end.
	d := fresh
	for i := 0; d.Cursor != ""; i++ {
		if i > 100 {
			t.Fatal("the pages do not end")
		}
		if d, msg = getDiffPage(t, cs, map[string]any{"change": c.ID, "cursor": d.Cursor}); msg != "" {
			t.Fatal(msg)
		}
		raw, _ := json.Marshal(d)
		if strings.Contains(string(raw), "old 0") {
			t.Fatal("a page after the head moved has the old head's lines")
		}
	}
}

// The pages with and without a path never mix: a path's cursor is refused for the whole
// diff and the other way round, and each reads its own files.
func TestAttackGetDiffPathsApart(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	r.Write("big.txt", bigLines("big", 6000))
	r.Write("small.txt", "one\n")
	r.Commit("two files")
	c := start(t, s)
	cs := connectMCP(t, &mcpserver.Server{Agent: s.Agent(), Version: "test"})

	all, msg := getDiffPage(t, cs, map[string]any{"change": c.ID})
	if msg != "" || all.Cursor == "" {
		t.Fatalf("whole diff: cursor=%q %q", all.Cursor, msg)
	}
	only, msg := getDiffPage(t, cs, map[string]any{"change": c.ID, "path": "small.txt"})
	if msg != "" || len(only.Files) != 1 || only.Files[0].Path != "small.txt" || only.Cursor != "" {
		t.Fatalf("path small.txt: %+v %q", only, msg)
	}
	if _, msg := getDiffPage(t, cs, map[string]any{"change": c.ID, "path": "small.txt", "cursor": all.Cursor}); msg == "" {
		t.Error("the whole diff's cursor was taken for a path")
	}
	if _, msg := getDiffPage(t, cs, map[string]any{"change": c.ID, "path": "nope.txt"}); msg == "" {
		t.Error("a path not in the diff was given")
	}
	again, msg := getDiffPage(t, cs, map[string]any{"change": c.ID, "cursor": all.Cursor})
	if msg != "" || len(again.Files) == 0 {
		t.Errorf("the whole diff's next page after a path was read: %q", msg)
	}
}

// Many callers reading the pages of one diff at once, each to the end, all see the same
// lines (what is given a caller is its own copy).
func TestAttackGetDiffConcurrentPages(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	r.Write("big.txt", bigLines("big", 6000))
	r.Commit("big")
	c := start(t, s)
	cs := connectMCP(t, &mcpserver.Server{Agent: s.Agent(), Version: "test"})

	count := func() (int, string) {
		n := 0
		args := map[string]any{"change": c.ID}
		for range 100 {
			d, msg := getDiffPage(t, cs, args)
			if msg != "" {
				return 0, msg
			}
			for _, f := range d.Files {
				for _, h := range f.Hunks {
					n += len(h.Lines)
				}
			}
			if d.Cursor == "" {
				return n, ""
			}
			args = map[string]any{"change": c.ID, "cursor": d.Cursor}
		}
		return 0, "no end"
	}
	want, msg := count()
	if msg != "" || want < 6000 {
		t.Fatalf("lines = %d (%q)", want, msg)
	}
	var results [6]struct {
		n   int
		msg string
	}
	done := make(chan int)
	for i := range results {
		go func() {
			results[i].n, results[i].msg = count()
			done <- i
		}()
	}
	for range results {
		<-done
	}
	for i, res := range results {
		// the server limits the diffs read at once: a refusal is not a wrong answer.
		if res.msg == "" && res.n != want {
			t.Errorf("caller %d read %d lines, want %d", i, res.n, want)
		}
	}
}
