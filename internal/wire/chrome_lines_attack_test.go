package wire

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/workspace"
)

// Breaking the panel's way to a line on real stores and git
// (openspec/changes/archive/2026-12-25-chrome-ask-panel-lines).

// panelOf asks files, and gives the pull request's fields with the diff's version, and the
// files by their paths.
func panelOf(t *testing.T, c *fakeChrome, pr map[string]any) (func(map[string]any) map[string]any, map[string]map[string]any, map[string]any) {
	t.Helper()
	res := c.ok("files", pr)
	list := map[string]map[string]any{}
	for _, v := range res["files"].([]any) {
		f := v.(map[string]any)
		list[f["path"].(string)] = f
	}
	return func(more map[string]any) map[string]any {
		out := map[string]any{"base_oid": res["base_oid"], "head_oid": res["head_oid"]}
		for k, v := range pr {
			out[k] = v
		}
		for k, v := range more {
			out[k] = v
		}
		return out
	}, list, res
}

// textsOf is the items of lines, one string each: "-2 text", "+2 text", " 1 text" or the
// hunk's heading.
func textsOf(res map[string]any) []string {
	var out []string
	for _, v := range res["lines"].([]any) {
		l := v.(map[string]any)
		switch {
		case l["hunk"] != nil:
			out = append(out, l["hunk"].(string))
		case l["new"] == nil:
			out = append(out, fmt.Sprintf("-%v %v", l["old"], l["text"]))
		case l["old"] == nil:
			out = append(out, fmt.Sprintf("+%v %v", l["new"], l["text"]))
		default:
			out = append(out, fmt.Sprintf(" %v %v", l["new"], l["text"]))
		}
	}
	return out
}

// On the user's own pull request the panel's ask starts a local talk, not a question only, on
// the line added and on the line taken away.
func TestChromeAttackPanelOwnChange(t *testing.T) {
	t.Parallel()
	f := published(t)
	registerMCP(t, workspace.Entry{GitHub: "octo/hello", Path: f.repo.Dir})
	repos := NewChromeRepos(WithEnv(tenv(t)))
	t.Cleanup(repos.Close)
	before, err := f.s.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	asked := len(f.fake.Queries())
	c := startChrome(t, repos)
	pr := map[string]any{"repo": "octo/hello", "pr": 1}
	version, _, _ := panelOf(t, c, pr)
	got := textsOf(c.ok("lines", version(map[string]any{"hash": hashOf("a.go"), "from": 0})))
	want := []string{"@@ -1,3 +1,3 @@", " 1 1", "-2 2", "+2 two", " 3 3"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("lines = %q", got)
	}
	if after, err := f.s.DataVersion(ctx); err != nil || after != before {
		t.Errorf("data_version %d, then %d (%v)", before, after, err)
	}
	for n, side := range []string{"L", "R"} {
		sent := c.ok("ask", version(map[string]any{"body": "?", "mark": markOf(n + 1),
			"place": map[string]any{"hash": hashOf("a.go"), "side": side, "line": 2}}))
		ths, err := f.s.Query.Threads(ctx, user, f.change, app.ThreadFilter{State: "all"})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, th := range ths {
			if th.ID != sent["thread"] {
				continue
			}
			found = true
			wantSide := map[string]string{"L": "LEFT", "R": "RIGHT"}[side]
			if th.Question || th.Anchor == nil || th.Anchor.Path != "a.go" || string(th.Anchor.Side) != wantSide || th.Anchor.Line != 2 {
				t.Errorf("%s: the thread = %+v %+v", side, th, th.Anchor)
			}
		}
		if !found {
			t.Errorf("%s: no thread %v", side, sent["thread"])
		}
	}
	if n := len(f.fake.Queries()); n != asked {
		t.Errorf("GitHub was asked %d times", n-asked)
	}
}

// A mark is one sending: the panel's ask with it again for another line, side, text or after
// a say writes nothing, and the same sending with a stale version gives what was written.
func TestChromeAttackPanelMarkReused(t *testing.T) {
	t.Parallel()
	f := published(t)
	registerMCP(t, workspace.Entry{GitHub: "octo/hello", Path: f.repo.Dir})
	repos := NewChromeRepos(WithEnv(tenv(t)))
	t.Cleanup(repos.Close)
	c := startChrome(t, repos)
	pr := map[string]any{"repo": "octo/hello", "pr": 1}
	version, _, _ := panelOf(t, c, pr)
	ask := func(mark int, side string, line int, body string) map[string]any {
		return version(map[string]any{"body": body, "mark": markOf(mark),
			"place": map[string]any{"hash": hashOf("a.go"), "side": side, "line": line}})
	}
	count := func() int {
		ths, err := f.s.Query.Threads(ctx, user, f.change, app.ThreadFilter{State: "all"})
		if err != nil {
			t.Fatal(err)
		}
		return len(ths)
	}
	base := count()
	first := c.ok("ask", ask(1, "R", 2, "一つめ"))
	c.refused("mark_used", "ask", ask(1, "L", 2, "一つめ"))
	c.refused("mark_used", "ask", ask(1, "R", 1, "一つめ"))
	c.refused("mark_used", "ask", ask(1, "R", 99, "一つめ"))
	c.refused("mark_used", "ask", ask(1, "R", 2, "別の文"))
	other := ask(1, "R", 2, "一つめ")
	other["place"] = map[string]any{"hash": hashOf("b.go"), "side": "R", "line": 2}
	c.refused("mark_used", "ask", other)
	c.ok("say", map[string]any{"repo": "octo/hello", "pr": 1, "body": "全体", "mark": markOf(2)})
	c.refused("mark_used", "ask", ask(2, "R", 2, "全体"))
	stale := ask(1, "R", 2, "一つめ")
	stale["base_oid"] = stale["head_oid"]
	if again := c.ok("ask", stale); again["thread"] != first["thread"] || again["message"] != first["message"] {
		t.Errorf("sent again: %v, then %v", first, again)
	}
	if n := count(); n != base+1 {
		t.Errorf("%d threads written", n-base)
	}
}

// otherDiff is another person's pull request whose head change made, taken in and registered.
func otherDiff(t *testing.T, change func(w *theirsFixture)) (*chromeFix, *fakeChrome) {
	t.Helper()
	w := newTheirs(t)
	change(w)
	gitRun(t, w.other, "commit", "-q", "-m", "change")
	gitRun(t, w.other, "push", "-q", "-f", w.bare, "HEAD:refs/pull/2/head")
	w.head = gitRun(t, w.other, "rev-parse", "HEAD")
	w.answer(t, w.head)
	c := w.start(t)
	registerMCP(t, workspace.Entry{GitHub: "octo/hello", Path: w.repo.Dir})
	f := &chromeFix{theirsFixture: w, change: c, repos: NewChromeRepos(WithEnv(tenv(t)))}
	t.Cleanup(f.repos.Close)
	return f, startChrome(t, f.repos)
}

func writeAdd(t *testing.T, w *theirsFixture, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(w.other, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, w.other, "add", "--", name)
}

// Renamed, binary and hidden characters in paths and lines.
func TestChromeAttackPanelRealDiff(t *testing.T) {
	t.Parallel()
	_, c := otherDiff(t, func(w *theirsFixture) {
		gitRun(t, w.other, "mv", "a.go", "moved.go")
		writeAdd(t, w, "moved.go", "1\n2\n4\n")
		writeAdd(t, w, "bin.dat", "a\x00b")
		writeAdd(t, w, "rtl\u202e.go", "x\u202ey\x1b[31m\rz\n")
		writeAdd(t, w, "tab\tname", "t\n")
		writeAdd(t, w, "esc\x1b]0;t\x07", "e\n")
		writeAdd(t, w, "bad\u2028name", "u\n")
	})
	version, files, res := panelOf(t, c, pr2(nil))
	// b.go of the fixture's first commit, moved.go and bin.dat; the others have no name to give.
	if len(files) != 3 || res["unnamed"] != float64(4) {
		t.Fatalf("files = %v", res)
	}
	m := files["moved.go"]
	if m["old_path"] != "a.go" || m["status"] != "renamed" || m["lines"] != true || m["additions"] != float64(1) || m["deletions"] != float64(1) {
		t.Errorf("moved = %v", m)
	}
	if b := files["bin.dat"]; b["lines"] != false {
		t.Errorf("binary = %v", b)
	}
	if got := c.ok("lines", version(map[string]any{"hash": hashOf("bin.dat"), "from": 0})); len(got["lines"].([]any)) != 0 || got["next"] != nil {
		t.Errorf("binary lines = %v", got)
	}
	ask := func(mark int, path, side string, line int) map[string]any {
		return version(map[string]any{"body": "?", "mark": markOf(mark),
			"place": map[string]any{"hash": hashOf(path), "side": side, "line": line}})
	}
	c.refused("outside", "ask", ask(1, "bin.dat", "R", 1))
	c.refused("path", "ask", ask(1, "a.go", "L", 3)) // the old name is no file of the diff
	for n, path := range []string{"rtl\u202e.go", "tab\tname", "esc\x1b]0;t\x07", "bad\u2028name"} {
		c.refused("path", "lines", version(map[string]any{"hash": hashOf(path), "from": 0}))
		c.refused("path", "ask", ask(10+n, path, "R", 1))
	}
	c.ok("ask", ask(2, "moved.go", "L", 3))
	c.ok("ask", ask(3, "moved.go", "R", 3))
	for _, bad := range []string{"\u202e", "\\u001b", "\\r"} {
		if strings.Contains(c.out.String(), bad) {
			t.Errorf("%+q went out", bad)
		}
	}
}

// A file that became a link is two parts of git's diff with one path: it is listed once, with
// the lines of both, so its counts are of both too.
func TestChromeAttackPanelTypeChange(t *testing.T) {
	t.Parallel()
	_, c := otherDiff(t, func(w *theirsFixture) {
		if err := os.Remove(filepath.Join(w.other, "a.go")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("elsewhere", filepath.Join(w.other, "a.go")); err != nil {
			t.Fatal(err)
		}
		gitRun(t, w.other, "add", "a.go")
	})
	version, files, res := panelOf(t, c, pr2(nil))
	if len(res["files"].([]any)) != 2 {
		t.Fatalf("files = %v", res)
	}
	got := textsOf(c.ok("lines", version(map[string]any{"hash": hashOf("a.go"), "from": 0})))
	if len(got) != 6 {
		t.Fatalf("lines = %q", got)
	}
	if a := files["a.go"]; a["additions"] != float64(1) || a["deletions"] != float64(3) || a["status"] == "deleted" {
		t.Errorf("listed as %v, with the lines %q", a, got)
	}
}

// Without git the diff cannot be read: refused by its kind alone, with nothing of this
// computer.
func TestChromeAttackPanelNoGit(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	setVar(t, "PATH", t.TempDir())
	repos := NewChromeRepos(WithEnv(tenv(t)))
	t.Cleanup(repos.Close)
	before, err := f.s.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c := startChrome(t, repos)
	c.refused("unavailable", "files", pr2(nil))
	version := pr2(map[string]any{"base_oid": f.head, "head_oid": f.head, "hash": hashOf("b.go"), "from": 0})
	c.refused("unavailable", "lines", version)
	if after, err := f.s.DataVersion(ctx); err != nil || after != before {
		t.Errorf("data_version %d, then %d (%v)", before, after, err)
	}
	if s := c.out.String(); strings.Contains(s, filepath.Dir(f.repo.Dir)) || strings.Contains(s, "git") {
		t.Errorf("more than the kind went out: %s", s)
	}
}
