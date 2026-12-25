package wire

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// The panel's way to a line on real stores and git (openspec/changes/archive/2026-12-25-chrome-ask-panel-lines
// design.md 6 章): files, lines, and an ask that holds the diff's version and no lines.
func TestChromePanelLines(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	asked := len(f.fake.Queries())
	before, err := f.s.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c := startChrome(t, f.repos)
	threads := chromeThreads(t, f) // what the pull request came with

	files := c.ok("files", pr2(nil))
	base, _ := files["base_oid"].(string)
	list := files["files"].([]any)
	if files["head_oid"] != f.head || len(base) != len(f.head) || base == f.head || len(list) != 1 || files["more"] != nil || files["unnamed"] != nil {
		t.Fatalf("files = %v", files)
	}
	if b := list[0].(map[string]any); b["hash"] != hashOf("b.go") || b["path"] != "b.go" || b["status"] != "added" ||
		b["additions"] != float64(1) || b["deletions"] != float64(0) || b["lines"] != true {
		t.Errorf("the file = %v", b)
	}
	version := func(more map[string]any) map[string]any {
		out := pr2(map[string]any{"base_oid": base, "head_oid": f.head})
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	lines := c.ok("lines", version(map[string]any{"hash": hashOf("b.go"), "from": 0}))
	items := lines["lines"].([]any)
	if len(items) != 2 || lines["next"] != nil || lines["base_oid"] != base || lines["head_oid"] != f.head {
		t.Fatalf("lines = %v", lines)
	}
	if hk, l := items[0].(map[string]any), items[1].(map[string]any); hk["hunk"] != "@@ -0,0 +1,1 @@" ||
		l["new"] != float64(1) || l["old"] != nil || l["text"] != "parser" || l["cut"] != nil {
		t.Errorf("the lines = %v", items)
	}
	c.refused("path", "lines", version(map[string]any{"hash": hashOf("c.go"), "from": 0}))
	c.refused("moved", "lines", version(map[string]any{"hash": hashOf("b.go"), "from": 0, "head_oid": base}))
	c.refused("moved", "lines", version(map[string]any{"hash": hashOf("b.go"), "from": 0, "base_oid": f.head}))
	// Reading the diff wrote nothing and asked GitHub nothing.
	if after, err := f.s.DataVersion(ctx); err != nil || after != before {
		t.Errorf("data_version %d, then %d (%v)", before, after, err)
	}

	spot := func(line int) map[string]any {
		return map[string]any{"hash": hashOf("b.go"), "side": "R", "line": line}
	}
	ask := func(mark int, more map[string]any) map[string]any {
		out := version(map[string]any{"place": spot(1), "body": "なぜ parser?", "mark": markOf(mark)})
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	c.refused("moved", "ask", ask(1, map[string]any{"base_oid": f.head}))
	c.refused("moved", "ask", ask(1, map[string]any{"head_oid": base}))
	c.refused("outside", "ask", ask(1, map[string]any{"place": spot(2)}))
	c.refused("bad_request", "ask", ask(1, map[string]any{"place": parserLine()}))
	noBase := ask(1, nil)
	delete(noBase, "base_oid")
	c.refused("bad_request", "ask", noBase)
	if n := chromeThreads(t, f); n != threads || chromeSaid(t, f) != 0 {
		t.Fatalf("%d threads and %d messages written by what was refused", n-threads, chromeSaid(t, f))
	}

	sent := c.ok("ask", ask(1, nil))
	if again := c.ok("ask", ask(1, nil)); again["thread"] != sent["thread"] || again["message"] != sent["message"] {
		t.Errorf("sent again: %v, then %v", sent, again)
	}
	ths, err := f.s.Query.Threads(ctx, user, string(f.change.ID), app.ThreadFilter{State: "all"})
	if err != nil || len(ths) != threads+1 {
		t.Fatalf("the threads = %+v %v", ths, err)
	}
	found := false
	for _, th := range ths {
		if th.ID != sent["thread"] {
			continue
		}
		found = true
		if !th.Question || th.Anchor == nil || th.Anchor.Path != "b.go" || th.Anchor.Side != "RIGHT" || th.Anchor.Line != 1 {
			t.Errorf("the thread = %+v", th)
		}
	}
	if !found {
		t.Errorf("no thread %v in %+v", sent["thread"], ths)
	}
	if n := chromeSaid(t, f); n != 1 {
		t.Errorf("%d messages", n)
	}
	if n := len(f.fake.Queries()); n != asked {
		t.Errorf("GitHub was asked %d times", n-asked)
	}
	if s := c.out.String(); strings.Contains(s, f.repo.Dir) || strings.Contains(s, filepath.Dir(f.repo.Dir)) {
		t.Error("a place of this computer went out")
	}
}
