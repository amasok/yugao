package wire

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/chromehost"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on `yugao chrome host` with real stores and git (chrome-ask stage 2).

func chromeThreads(t *testing.T, f *chromeFix) int {
	t.Helper()
	ths, err := f.s.Query.Threads(ctx, user, string(f.change.ID), app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	return len(ths)
}

func chromeSaid(t *testing.T, f *chromeFix) int {
	t.Helper()
	ms, err := f.s.Query.Messages(ctx, user, string(f.change.ID), "")
	if err != nil {
		t.Fatal(err)
	}
	return len(ms.Messages)
}

// Two hosts send the same ask with the same mark at once: one thread, one message, one
// answer to both.
func TestChromeAttackSameMarkAtOnce(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	second := NewChromeRepos(WithEnv(tenv(t)))
	t.Cleanup(second.Close)
	hosts := []*fakeChrome{startChrome(t, f.repos), startChrome(t, second)}
	for _, c := range hosts {
		c.ok("talks", pr2(nil))
	}
	base := chromeThreads(t, f) // the one brought in from GitHub
	for n := range 4 {
		ask := pr2(map[string]any{"place": parserLine(), "head_oid": f.head, "body": "同じ送り", "mark": markOf(100 + n)})
		ask["cmd"], ask["id"] = "ask", 1000+n
		b, err := json.Marshal(ask)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for _, c := range hosts {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := c.in.Write(append(binary.NativeEndian.AppendUint32(nil, uint32(len(b))), b...)); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		var got []string
		for _, c := range hosts {
			a := <-c.answers
			res, ok := a["result"].(map[string]any)
			if !ok {
				t.Fatalf("round %d: %v", n, a)
			}
			got = append(got, res["thread"].(string)+" "+res["message"].(string))
		}
		if got[0] != got[1] {
			t.Errorf("round %d: two answers: %v", n, got)
		}
		if ths, ms := chromeThreads(t, f), chromeSaid(t, f); ths != base+n+1 || ms != n+1 {
			t.Errorf("round %d: %d threads, %d messages", n, ths, ms)
		}
	}
}

// A mark used once is refused for any other text, place or thread, and nothing is written.
func TestChromeAttackMarkReused(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	c := startChrome(t, f.repos)
	base := chromeThreads(t, f)
	ask := func(mark, body string) map[string]any {
		return pr2(map[string]any{"place": parserLine(), "head_oid": f.head, "body": body, "mark": mark})
	}
	first := c.ok("ask", ask(markOf(1), "一つめ"))
	other := c.ok("ask", ask(markOf(2), "二つめ"))
	c.refused("mark_used", "ask", ask(markOf(1), "別の文"))
	c.refused("mark_used", "say", pr2(map[string]any{"thread": other["thread"], "body": "一つめ", "mark": markOf(1)}))
	c.refused("mark_used", "say", pr2(map[string]any{"body": "一つめ", "mark": markOf(1)}))
	c.ok("say", pr2(map[string]any{"body": "全体", "mark": markOf(3)}))
	c.refused("mark_used", "ask", ask(markOf(3), "全体"))
	c.refused("mark_used", "say", pr2(map[string]any{"thread": first["thread"], "body": "全体", "mark": markOf(3)}))
	left := parserLine()
	left["side"] = "L"
	left["rows"].([]any)[0].(map[string]any)["side"] = "L"
	lm := ask(markOf(1), "一つめ")
	lm["place"] = left
	c.refused("mark_used", "ask", lm)
	if ths, ms := chromeThreads(t, f), chromeSaid(t, f); ths != base+2 || ms != 3 {
		t.Errorf("%d threads, %d messages", ths, ms)
	}
}

// What was written stays found after the host that wrote it is gone, and is not written
// again when the sending is repeated to another one, after the pull request moved.
func TestChromeAttackSentAgainAfterAMove(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	c := startChrome(t, f.repos)
	base := chromeThreads(t, f)
	ask := pr2(map[string]any{"place": parserLine(), "head_oid": f.head, "body": "?", "mark": markOf(1)})
	sent := c.ok("ask", ask)
	head := f.commit(t, "b.go", "lexer\n", "moved")
	f.answer(t, head)
	if _, err := f.s.Sync.SyncPR(ctx, user, string(f.change.ID), app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	second := NewChromeRepos(WithEnv(tenv(t)))
	t.Cleanup(second.Close)
	d := startChrome(t, second)
	if r := d.ok("sent", pr2(map[string]any{"mark": markOf(1)})); r["sent"] != true || r["message"] != sent["message"] {
		t.Errorf("sent = %v", r)
	}
	if again := d.ok("ask", ask); again["message"] != sent["message"] || again["thread"] != sent["thread"] {
		t.Errorf("sent again: %v, then %v", sent, again)
	}
	d.refused("moved", "ask", pr2(map[string]any{"place": parserLine(), "head_oid": f.head, "body": "?", "mark": markOf(2)}))
	if ths := chromeThreads(t, f); ths != base+1 {
		t.Errorf("%d threads", ths)
	}
}

// Files with a CR, no newline at the end, names git quotes, a file taken away and one with
// another name: what the page shows of them is found, and a question can be asked there.
func TestChromeAttackRealDiffEdges(t *testing.T) {
	t.Parallel()
	type at struct {
		path, side string
		line       int
		rows       []string // from line-1 (or line, when line is 1)
	}
	for name, c := range map[string]struct {
		change func(t *testing.T, w *theirsFixture)
		places []at
	}{
		"added": {func(t *testing.T, w *theirsFixture) {
			dir := filepath.Join(w.other, "dir 名")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, `q"uo te.go`), []byte("x\r\ny\r\n\r\nlast"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitRun(t, w.other, "add", "dir 名")
			w.commit(t, "c.go", "\t\n", "add")
		}, []at{
			{`dir 名/q"uo te.go`, "R", 1, []string{"x", "y"}},
			{`dir 名/q"uo te.go`, "R", 3, []string{"y", "", "last"}},
			{`dir 名/q"uo te.go`, "R", 4, []string{"", "last"}},
			{"c.go", "R", 1, []string{""}},
		}},
		"removed": {func(t *testing.T, w *theirsFixture) {
			gitRun(t, w.other, "rm", "-q", "a.go")
			w.commit(t, "c.go", "c\n", "remove")
		}, []at{{"a.go", "L", 1, []string{"1", "2"}}, {"a.go", "L", 3, []string{"2", "3"}}}},
		"renamed": {func(t *testing.T, w *theirsFixture) {
			gitRun(t, w.other, "mv", "a.go", "moved.go")
			w.commit(t, "moved.go", "1\n2\n4\n", "rename")
		}, []at{{"moved.go", "L", 3, []string{"2", "3"}}, {"moved.go", "R", 3, []string{"2", "4"}}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newTheirs(t)
			c.change(t, w)
			head := gitRun(t, w.other, "rev-parse", "HEAD")
			w.answer(t, head)
			change := w.start(t)
			registerMCP(t, workspace.Entry{GitHub: "octo/hello", Path: w.repo.Dir})
			f := &chromeFix{theirsFixture: w, change: change, repos: NewChromeRepos(WithEnv(tenv(t)))}
			t.Cleanup(f.repos.Close)
			h := startChrome(t, f.repos)
			for n, p := range c.places {
				first := max(1, p.line-1)
				var rows []any
				for i, s := range p.rows {
					rows = append(rows, map[string]any{"side": p.side, "line": first + i, "text": s})
				}
				place := map[string]any{"hash": hashOf(p.path), "side": p.side, "line": p.line, "rows": rows}
				got := h.ok("check", pr2(map[string]any{"places": []any{place}}))["places"].([]any)[0].(map[string]any)
				if got["path"] != p.path {
					t.Errorf("%s %s%d: check = %v", p.path, p.side, p.line, got)
					continue
				}
				res := h.call("ask", pr2(map[string]any{"place": place, "head_oid": head, "body": "?", "mark": markOf(n)}))
				if res["error"] != nil {
					t.Errorf("%s %s%d: ask = %v", p.path, p.side, p.line, res)
				}
			}
		})
	}
}

// A store taken away is not made again, is told to whoever watches, and is found again when
// it is back. A link put in its place is not followed.
func TestChromeAttackStoreGoneAndLinked(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	c := startChrome(t, f.repos)
	c.ok("watch", map[string]any{"prs": []any{map[string]any{"repo": "octo/hello", "pr": 2}}})
	c.ok("talks", pr2(nil))
	if err := f.s.Close(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.repo.Dir, ".git", "yugao")
	away := filepath.Join(t.TempDir(), "away")
	if err := os.Rename(dir, away); err != nil {
		t.Fatal(err)
	}
	c.changed("octo/hello", 2)
	for cmd, fields := range map[string]map[string]any{
		"talks": nil,
		"say":   {"body": "x", "mark": markOf(1)},
		"check": {"places": []any{parserLine()}},
		"ask":   {"place": parserLine(), "head_oid": f.head, "body": "x", "mark": markOf(2)},
	} {
		if got := c.call(cmd, pr2(fields)); got["error"] == nil {
			t.Errorf("%s without a store: %v", cmd, got)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "yugao.db")); err == nil {
		t.Error("a store was made")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(away, dir); err != nil {
		t.Fatal(err)
	}
	c.changed("octo/hello", 2)
	c.ok("talks", pr2(nil))

	db := filepath.Join(dir, "yugao.db")
	real := filepath.Join(t.TempDir(), "elsewhere.db")
	was, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, was, 0o600); err != nil {
		t.Fatal(err)
	}
	// Another file than the one open, behind a link.
	if err := os.Rename(db, db+".was"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, db); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(real)
	if err != nil {
		t.Fatal(err)
	}
	for cmd, fields := range map[string]map[string]any{"talks": nil, "say": {"body": "x", "mark": markOf(3)}} {
		if got := c.call(cmd, pr2(fields)); got["error"] == nil {
			t.Errorf("%s through a link: %v", cmd, got)
		}
	}
	if after, err := os.ReadFile(real); err != nil || len(after) != len(before) {
		t.Errorf("the file linked to was written (%v)", err)
	}
}

// The registration is read at each command: a repository taken out is refused at once, and
// nothing of the computer's places goes out.
func TestChromeAttackRegistrationChanges(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	c := startChrome(t, f.repos)
	c.ok("talks", pr2(nil))
	repos := filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile)
	was, err := os.ReadFile(repos)
	if err != nil {
		t.Fatal(err)
	}
	for kind, body := range map[string]string{
		"not_registered": "version = 1\n",
		"unavailable":    "version = 1\n[[repo]\n",
	} {
		if err := os.WriteFile(repos, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		c.refused(kind, "talks", pr2(nil))
		c.refused(kind, "say", pr2(map[string]any{"body": "x", "mark": markOf(1)}))
		c.refused(kind, "check", pr2(map[string]any{"places": []any{parserLine()}}))
	}
	if err := os.WriteFile(repos, was, 0o600); err != nil {
		t.Fatal(err)
	}
	c.ok("talks", pr2(nil))
	if n := chromeSaid(t, f); n != 0 {
		t.Errorf("%d written", n)
	}
	for _, repo := range []string{"octo/hello\n", "octo/hello ", "octo//hello", "octo/hello/", "./hello", "octo/..", "ＯＣＴＯ/hello"} {
		c.refused("not_registered", "talks", map[string]any{"repo": repo, "pr": 2})
	}
	if s := c.out.String(); strings.Contains(s, f.repo.Dir) {
		t.Error("a place of this computer went out")
	}
}

// Writes are not made when the count cannot be kept.
func TestChromeAttackWriteCountBroken(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	state, err := stateDirOf(f.repos.o)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	count := filepath.Join(state, approvalkey.ChromeWriteFile)
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, count); err != nil {
		t.Fatal(err)
	}
	c := startChrome(t, f.repos)
	c.refused("failed", "say", pr2(map[string]any{"body": "x", "mark": markOf(1)}))
	c.refused("failed", "ask", pr2(map[string]any{"place": parserLine(), "head_oid": f.head, "body": "x", "mark": markOf(2)}))
	if b, err := os.ReadFile(target); err != nil || string(b) != "mine" {
		t.Errorf("the file linked to: %q %v", b, err)
	}
	if fi, err := os.Lstat(count); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("the link: %v %v", fi, err)
	}
	if n := chromeSaid(t, f); n != 0 {
		t.Errorf("%d written", n)
	}
}

// Commands of many kinds at once, on the repositories the host shares (for -race).
func TestChromeAttackAllAtOnce(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := f.repos.Read(ctx, "octo/hello", func(r chromehost.Reader) error {
				_, err := r.ChangeOfPR(ctx, "octo/hello", 2)
				if err == nil {
					_, err = r.Version(ctx)
				}
				return err
			})
			if err != nil {
				t.Error(err)
			}
			id := string(f.change.ID)
			if err := f.repos.Write(context.Background(), "OCTO/HELLO", id, func(w chromehost.Writer) error {
				if i%2 == 0 {
					_, err := w.RawDiff(ctx, id)
					return err
				}
				_, err := w.Say(ctx, actor.UserChrome, app.SayInput{Change: id, Body: "x", Mark: markOf(i)})
				return err
			}); err != nil {
				t.Error(err)
			}
			if err := f.repos.Take(); err != nil && !strings.Contains(err.Error(), string(chromehost.KindRate)) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := chromeSaid(t, f); n != 6 {
		t.Errorf("%d written", n)
	}
}
