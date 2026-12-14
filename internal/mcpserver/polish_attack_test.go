package mcpserver

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// get_diff says marked: true for a file with a direction control or tag character (in a
// line or in the path), and not for a file that only has the text ⟨U+202E⟩ written in it.
func TestAttackDiffMarkedOverMCP(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nif x ‮} {\n4\n5\n")
	f.repo.Write("doc.md", "shows ⟨U+202E⟩ and ⟨U+E0041⟩\n")
	f.repo.Write("p‮x.txt", "plain\n")
	f.repo.Write("tag.txt", "x\U000E0041y\n")
	f.repo.Commit("more")
	id := f.start(t)
	var d readmodel.Diff
	mustCall(t, f.cs, "get_diff", map[string]any{"change": id}, &d)
	marked := map[string]bool{}
	for _, file := range d.Files {
		marked[string(file.Path)] = file.Marked
	}
	for path, want := range map[string]bool{"a.go": true, "doc.md": false, "p⟨U+202E⟩x.txt": true, "tag.txt": true} {
		got, ok := marked[path]
		if !ok || got != want {
			t.Errorf("%q: marked = %v (present %v), want %v; files %v", path, got, ok, want, marked)
		}
	}
}

// The thread range, paged by cursor, gives the one diff of the fix commits: a file two
// fix commits changed comes once, every line once, and each page has the same base and
// head.
func TestAttackThreadDiffPagesAsOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	th := f.handOff(t, "直して")
	f.repo.Write("big.txt", bigFile("one"))
	fix1 := f.repo.Commit("fix one\n\nYugao-Thread: " + th)
	f.repo.Write("big.txt", bigFile("one")+bigFile("two"))
	fix2 := f.repo.Commit("fix two\n\nYugao-Thread: " + th)
	var req readmodel.RequestResult
	mustCall(t, f.cs, "request_review", map[string]any{"change": id}, &req)

	wantBase := f.repo.OID(fix1 + "^")
	args := map[string]any{"range": "thread", "thread": th}
	lines, files, pages := 0, 0, 0
	for {
		var d readmodel.Diff
		mustCall(t, f.cs, "get_diff", args, &d)
		pages++
		if d.BaseOID != wantBase || d.HeadOID != fix2 {
			t.Fatalf("page %d: base %s head %s, want %s..%s", pages, d.BaseOID, d.HeadOID, wantBase, fix2)
		}
		for _, file := range d.Files {
			if file.Path != "big.txt" {
				t.Errorf("unexpected file %q", file.Path)
			}
			files++
			for _, h := range file.Hunks {
				for _, l := range h.Lines {
					if l.Kind == "add" {
						lines++
					}
				}
			}
		}
		if d.Cursor == "" {
			break
		}
		args = map[string]any{"range": "thread", "thread": th, "cursor": d.Cursor}
		if pages > 50 {
			t.Fatal("too many pages")
		}
	}
	if lines != 6000 || pages < 2 || files < 1 {
		t.Errorf("added lines %d (want 6000) over %d pages, %d file pieces", lines, pages, files)
	}
	if strings.Contains(wantBase, "\n") {
		t.Fatal("oid")
	}
}
