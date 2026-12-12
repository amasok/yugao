package mcpserver

import (
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Prose that mentions a thread (mid-line, quoted, indented, id followed by text, several
// ids) never links a commit at request_review; a line alone in an earlier paragraph (CRLF
// too) does.
func TestAttackBodyProseDoesNotLinkOverMCP(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\n三\n4\n5\n")
	id := f.start(t)
	th := f.handOff(t, "四も漢字に")
	f.repo.Write("a.go", "1\n2\n三\n四\n5\n")
	f.repo.Commit("prose\n\nsee Yugao-Thread: " + th + "\n> Yugao-Thread: " + th + "\n  Yugao-Thread: " + th +
		"\nYugao-Thread: " + th + " done\nYugao-Thread: " + th + ", " + th + "\n\nCo-Authored-By: Claude <noreply@anthropic.com>")
	f.repo.Write("a.go", "1\n2\n三\n四!\n5\n")
	fix := f.repo.Commit("fix2\r\n\r\nYugao-Thread: " + th + "\r\n\r\nCo-Authored-By: Claude <noreply@anthropic.com>\r\n")
	var req readmodel.RequestResult
	mustCall(t, f.cs, "request_review", map[string]any{"change": id}, &req)
	var threads readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"change": id, "state": "all"}, &threads)
	if fcs := threads.Threads[0].FixCommits; len(fcs) != 1 || fcs[0].OID != fix {
		t.Fatalf("fix commits = %+v", fcs)
	}
}
