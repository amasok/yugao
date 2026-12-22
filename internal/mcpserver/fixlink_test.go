package mcpserver

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The second stage over MCP: trailers and mark_addressed's commits link fix commits,
// request_review warns of the trailers it did not link, and get_diff shows the ranges
// since_review and thread.
func TestFixCommitsOverMCP(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\n三\n4\n5\n")
	id := f.start(t)
	th := f.handOff(t, "四も漢字に")
	f.repo.Write("a.go", "1\n2\n三\n四\n5\n")
	byTrailer := f.repo.Commit("fix: 四\n\nYugao-Thread: " + th + "\nYugao-Thread: th_bogus")
	f.repo.Write("a.go", "一\n2\n三\n四\n5\n")
	explicit := f.repo.Commit("fix: 一")

	var marked readmodel.AddressedResult
	mustCall(t, f.cs, "mark_addressed", map[string]any{"thread": th, "commits": []string{explicit[:12]}}, &marked)
	if marked.Thread.State != "addressed" || len(marked.Thread.FixCommits) != 2 {
		t.Fatalf("marked: %+v", marked.Thread)
	}
	var req readmodel.RequestResult
	mustCall(t, f.cs, "request_review", map[string]any{"change": id}, &req)
	// mark_addressed read the head first; request_review still warns of the trailer.
	if len(req.Warnings) != 1 || !strings.Contains(req.Warnings[0].String(), "th_bogus") {
		t.Fatalf("warnings = %q", req.Warnings)
	}
	var threads readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"change": id, "state": "all"}, &threads)
	got := map[string]string{}
	for _, fc := range threads.Threads[0].FixCommits {
		got[fc.OID] = fc.Source + ":" + string(fc.Subject)
	}
	if got[byTrailer] != "trailer:fix: 四" || got[explicit] != "explicit:fix: 一" {
		t.Fatalf("fix commits = %v", got)
	}

	var d readmodel.Diff
	mustCall(t, f.cs, "get_diff", map[string]any{"range": "thread", "thread": th}, &d)
	// Both fix commits as one diff: the first one's parent to the last.
	if d.Range != "thread" || len(d.Files) != 1 || d.BaseOID != f.repo.OID(byTrailer+"^") || d.HeadOID != explicit {
		t.Fatalf("thread diff: %+v", d)
	}
	mustCall(t, f.cs, "get_diff", map[string]any{"change": id, "range": "since_review"}, &d)
	if d.Range != "since_review" || d.Note != "" || len(d.Files) != 1 || len(d.Files[0].Hunks) != 1 {
		t.Fatalf("since review: %+v", d)
	}
	if c := d.Files[0].Commit; c == nil || c.OID != explicit || c.Subject != "fix: 一" {
		t.Errorf("since review: the file's commit = %+v", c)
	}
	d = readmodel.Diff{}
	mustCall(t, f.cs, "get_diff", map[string]any{"change": id}, &d)
	if len(d.Files) != 1 || d.Files[0].Commit != nil {
		t.Errorf("the whole change: %+v", d.Files)
	}
	for _, args := range []map[string]any{
		{"change": id, "thread": th},
		{"change": id, "range": "thread", "thread": "th_bogus"},
	} {
		if res := call(t, f.cs, "get_diff", args, nil); !res.IsError {
			t.Errorf("%v: %s", args, text(res))
		}
	}
	if res := call(t, f.cs, "mark_addressed", map[string]any{"thread": th, "commits": []string{"--all"}}, nil); !res.IsError {
		t.Errorf("an option as a commit: %s", text(res))
	}
}

// A Yugao-Thread trailer with a Co-Authored-By paragraph after it links the commit at
// request_review (#80).
func TestTrailerBeforeCoAuthoredByOverMCP(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\n三\n4\n5\n")
	id := f.start(t)
	th := f.handOff(t, "四も漢字に")
	f.repo.Write("a.go", "1\n2\n三\n四\n5\n")
	fix := f.repo.Commit("fix: 四\n\nYugao-Thread: " + th + "\n\nCo-Authored-By: Claude <noreply@anthropic.com>")
	var req readmodel.RequestResult
	mustCall(t, f.cs, "request_review", map[string]any{"change": id}, &req)
	if len(req.Warnings) != 0 {
		t.Fatalf("warnings = %q", req.Warnings)
	}
	var threads readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"change": id, "state": "all"}, &threads)
	if fcs := threads.Threads[0].FixCommits; len(fcs) != 1 || fcs[0].OID != fix || fcs[0].Source != "trailer" {
		t.Fatalf("fix commits = %+v", fcs)
	}
}

// A trailer request_review reads itself comes back as a warning.
func TestRequestReviewWarnings(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\n三\n4\n5\n")
	id := f.start(t)
	f.handOff(t, "x")
	f.repo.Write("a.go", "1\n2\n三\n四\n5\n")
	f.repo.Commit("fix\n\nYugao-Thread: \x1b]52;c;AAAA\x07th_x")
	var req readmodel.RequestResult
	mustCall(t, f.cs, "request_review", map[string]any{"change": id}, &req)
	if len(req.Warnings) != 1 || !strings.Contains(req.Warnings[0].String(), "Yugao-Thread") {
		t.Fatalf("warnings = %q", req.Warnings)
	}
	assertSafe(t, "warning", req.Warnings[0].String())
}
