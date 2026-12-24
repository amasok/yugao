package wire

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/chromehost"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
)

// `yugao chrome host` on real stores and git (openspec/changes/chrome-ask design-bridge.md 6
// 章, design.md 6 章 の通し).

// fakeChrome speaks to a host as Chrome does.
type fakeChrome struct {
	t       *testing.T
	in      *io.PipeWriter
	answers chan map[string]any
	events  chan map[string]any
	out     *syncBuffer // every byte the host wrote
	done    chan error
	id      int
}

// chromePorts are what the host works with: *ChromeRepos, or it with its readings counted.
type chromePorts interface {
	chromehost.Repos
	chromehost.Limiter
}

// countedReads counts the readings of the stores that ended (the watch's, once the test
// asks for nothing).
type countedReads struct {
	*ChromeRepos
	n atomic.Int64
}

func (c *countedReads) Read(ctx context.Context, repo string, fn func(chromehost.Reader) error) error {
	defer c.n.Add(1)
	return c.ChromeRepos.Read(ctx, repo, fn)
}

// looked waits until the watch looked twice from now on: the second time, at least, it began
// after now.
func (c *countedReads) looked(t *testing.T) {
	t.Helper()
	was := c.n.Load()
	await.Until(t, "two looks of the watch", func() bool { return c.n.Load() >= was+2 })
}

func startChrome(t *testing.T, repos chromePorts) *fakeChrome {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &fakeChrome{t: t, in: inW, answers: make(chan map[string]any, 100), events: make(chan map[string]any, 100),
		out: &syncBuffer{}, done: make(chan error, 1)}
	go func() {
		err := chromehost.Run(context.Background(), chromehost.Options{In: inR, Out: io.MultiWriter(outW, c.out), Version: "1.2.3",
			Repos: repos, Writes: repos})
		outW.Close()
		c.done <- err
	}()
	go func() {
		for {
			var n [4]byte
			if _, err := io.ReadFull(outR, n[:]); err != nil {
				return
			}
			b := make([]byte, binary.NativeEndian.Uint32(n[:]))
			if _, err := io.ReadFull(outR, b); err != nil {
				return
			}
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Errorf("not JSON: %s", b)
				return
			}
			if m["event"] != nil {
				c.events <- m
			} else {
				c.answers <- m
			}
		}
	}()
	t.Cleanup(func() {
		inW.Close()
		if err := <-c.done; err != nil {
			t.Errorf("the host ended with %v", err)
		}
	})
	return c
}

func (c *fakeChrome) call(cmd string, fields map[string]any) map[string]any {
	c.t.Helper()
	c.id++
	m := map[string]any{"id": c.id, "cmd": cmd}
	for k, v := range fields {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := c.in.Write(append(binary.NativeEndian.AppendUint32(nil, uint32(len(b))), b...)); err != nil {
		c.t.Fatal(err)
	}
	select {
	case got := <-c.answers:
		if got["id"] != float64(c.id) {
			c.t.Fatalf("the answer to %d: %v", c.id, got)
		}
		return got
	case <-time.After(30 * time.Second):
		c.t.Fatalf("no answer to %s", cmd)
		return nil
	}
}

func (c *fakeChrome) ok(cmd string, fields map[string]any) map[string]any {
	c.t.Helper()
	got := c.call(cmd, fields)
	res, ok := got["result"].(map[string]any)
	if !ok || got["error"] != nil {
		c.t.Fatalf("%s: %v", cmd, got)
	}
	return res
}

func (c *fakeChrome) refused(kind, cmd string, fields map[string]any) {
	c.t.Helper()
	if got := c.call(cmd, fields); got["error"] != kind || got["result"] != nil {
		c.t.Errorf("%s: %v, want %s", cmd, got, kind)
	}
}

func (c *fakeChrome) changed(repo string, pr int) {
	c.t.Helper()
	select {
	case e := <-c.events:
		if e["event"] != "changed" || e["repo"] != repo || e["pr"] != float64(pr) {
			c.t.Fatalf("event = %v", e)
		}
	case <-time.After(20 * time.Second):
		c.t.Fatal("no changed")
	}
}

func hashOf(path string) string {
	s := sha256.Sum256([]byte(path))
	return hex.EncodeToString(s[:])
}

func markOf(n int) string { return fmt.Sprintf("%032x", n) }

// chromeFix is another person's pull request octo/hello#2, brought in and registered; its
// diff has b.go, one line "parser".
type chromeFix struct {
	*theirsFixture
	change review.Change
	repos  *ChromeRepos
}

func newChromeFix(t *testing.T) *chromeFix {
	t.Helper()
	w := newTheirs(t)
	c := w.start(t)
	registerMCP(t, workspace.Entry{GitHub: "octo/hello", Path: w.repo.Dir})
	f := &chromeFix{theirsFixture: w, change: c, repos: NewChromeRepos(WithEnv(tenv(t)))}
	t.Cleanup(f.repos.Close)
	return f
}

func parserLine() map[string]any {
	return map[string]any{"hash": hashOf("b.go"), "side": "R", "line": 1,
		"rows": []any{map[string]any{"side": "R", "line": 1, "text": "parser"}}}
}

func pr2(more map[string]any) map[string]any {
	out := map[string]any{"repo": "octo/hello", "pr": 2}
	for k, v := range more {
		out[k] = v
	}
	return out
}

// The whole way: a question asked in the browser wakes an agent waiting for the user's words
// in another process, its answer is told to the browser and read there, and GitHub is asked
// nothing.
func TestChromeAskAnswered(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	asked := len(f.fake.Queries())
	c := startChrome(t, f.repos)
	if h := c.ok("hello", map[string]any{"version": "1.2.3"}); h["match"] != true || h["version"] != "1.2.3" {
		t.Errorf("hello = %v", h)
	}
	c.ok("watch", map[string]any{"prs": []any{map[string]any{"repo": "octo/hello", "pr": 2}}})
	if r := c.ok("talks", pr2(nil)); r["theirs"] != true || len(r["talks"].([]any)) != 0 || r["watch"].(map[string]any)["state"] != "none" {
		t.Errorf("talks = %v", r)
	}

	mcp, err := OpenMCP(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer mcp.Close()
	me := actor.AgentMCP("claude-code")
	type heard struct {
		ms  readmodel.Messages
		err error
	}
	got := make(chan heard, 1)
	go func() {
		ms, err := mcp.Agent().Query.WaitThreadMessages(ctx, me, string(f.change.ID), "", "", 30*time.Second)
		got <- heard{ms, err}
	}()
	c.changed("octo/hello", 2) // the agent watches now
	if r := c.ok("talks", pr2(nil)); r["watch"].(map[string]any)["state"] != "watching" {
		t.Errorf("watch = %v", r["watch"])
	}

	place := c.ok("check", pr2(map[string]any{"places": []any{parserLine()}}))["places"].([]any)[0].(map[string]any)
	if place["path"] != "b.go" || place["head_oid"] != f.head || place["refused"] != nil {
		t.Fatalf("check = %v", place)
	}
	ask := pr2(map[string]any{"place": parserLine(), "head_oid": f.head, "body": "なぜ parser だけ?", "mark": markOf(1)})
	sent := c.ok("ask", ask)
	if again := c.ok("ask", ask); again["thread"] != sent["thread"] || again["message"] != sent["message"] {
		t.Errorf("sent again: %v, then %v", sent, again)
	}
	thread := sent["thread"].(string)
	h := <-got
	if h.err != nil || len(h.ms.Messages) != 1 || h.ms.Messages[0].Body != "なぜ parser だけ?" || h.ms.Messages[0].Author != "user:chrome" || h.ms.Messages[0].Thread != thread {
		t.Fatalf("the agent heard %+v %v", h.ms, h.err)
	}
	if r := c.ok("sent", pr2(map[string]any{"mark": markOf(1)})); r["sent"] != true || r["thread"] != thread {
		t.Errorf("sent = %v", r)
	}
	if r := c.ok("sent", pr2(map[string]any{"mark": markOf(2)})); r["sent"] != false {
		t.Errorf("not sent = %v", r)
	}
	tk := c.ok("talks", pr2(nil))["talks"].([]any)[0].(map[string]any)
	if tk["thread"] != thread || tk["hash"] != hashOf("b.go") || tk["side"] != "R" || tk["line"] != float64(1) || tk["path"] != "b.go" ||
		tk["waiting"] != true || tk["state"] != "awaiting_agent" || tk["first"] != "なぜ parser だけ?" || tk["local"] != true {
		t.Errorf("the talk = %v", tk)
	}
	for len(c.events) > 0 {
		<-c.events
	}

	answer, err := mcp.Agent().Review.Say(ctx, me, app.SayInput{Change: string(f.change.ID), Thread: thread, Body: "1 行だから"})
	if err != nil {
		t.Fatal(err)
	}
	c.changed("octo/hello", 2)
	items := c.ok("read", pr2(map[string]any{"thread": thread, "after": sent["message"]}))["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["body"] != "1 行だから" || items[0].(map[string]any)["id"] != answer.ID ||
		items[0].(map[string]any)["author_kind"] != "agent" {
		t.Errorf("read = %v", items)
	}
	tk = c.ok("talks", pr2(nil))["talks"].([]any)[0].(map[string]any)
	if tk["waiting"] != nil || tk["last_answer"] != answer.ID {
		t.Errorf("the talk answered = %v", tk)
	}

	c.ok("say", pr2(map[string]any{"thread": thread, "body": "ありがとう", "mark": markOf(3)}))
	c.ok("say", pr2(map[string]any{"body": "全体では?", "mark": markOf(4)}))
	if r := c.ok("talks", pr2(nil)); r["whole"].(map[string]any)["first"] != "全体では?" {
		t.Errorf("the whole change's talk = %v", r["whole"])
	}
	if n := len(f.fake.Queries()); n != asked {
		t.Errorf("GitHub was asked %d times", n-asked)
	}
	if s := c.out.String(); strings.Contains(s, f.repo.Dir) || strings.Contains(s, filepath.Dir(f.repo.Dir)) {
		t.Error("a place of this computer went out")
	}
}

// A new head taken in is told, though the talks stay on their lines: the lines of GitHub's page
// are to be compared with the diff here again.
func TestChromeTellsNewHead(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	if _, _, err := f.s.Review.StartThread(ctx, user, app.CommentInput{Change: string(f.change.ID), Path: "b.go", Side: "RIGHT", Line: 1, Body: "q"}); err != nil {
		t.Fatal(err)
	}
	repos := &countedReads{ChromeRepos: f.repos}
	c := startChrome(t, repos)
	c.ok("hello", map[string]any{"version": "1.2.3"})
	c.ok("watch", map[string]any{"prs": []any{map[string]any{"repo": "octo/hello", "pr": 2}}})
	before := c.ok("talks", pr2(nil))
	repos.looked(t) // the watch has seen what is there
	for len(c.events) > 0 {
		<-c.events
	}
	head := f.commit(t, "b.go", "parser\nmore\n", "x")
	f.answer(t, head)
	if _, err := f.s.Sync.SyncPR(ctx, user, "pr:2", app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	c.changed("octo/hello", 2)
	after := c.ok("talks", pr2(nil))
	if after["head_oid"] != head || before["head_oid"] == head || after["base_oid"] != f.repo.OID("main") {
		t.Errorf("before %v, after %v", before, after)
	}
	if b, a := fmt.Sprint(before["talks"]), fmt.Sprint(after["talks"]); a != b {
		t.Errorf("the talks changed too: %s, %s", b, a)
	}
}

// What does not hold is refused by kind, and nothing is written.
func TestChromeRefusals(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	c := startChrome(t, f.repos)
	for _, repo := range []string{"octo/other", "../hello", "octo/hello/..", "octo", "/etc", "octo/hel\x00lo"} {
		c.refused("not_registered", "talks", map[string]any{"repo": repo, "pr": 2})
	}
	c.ok("talks", map[string]any{"repo": "OCTO/Hello", "pr": 2})
	c.refused("no_change", "talks", map[string]any{"repo": "octo/hello", "pr": 3})

	bad := func(change func(p map[string]any)) map[string]any {
		p := parserLine()
		change(p)
		return p
	}
	places := []any{
		bad(func(p map[string]any) { p["hash"] = hashOf("c.go") }),
		bad(func(p map[string]any) { p["line"] = 2; p["rows"].([]any)[0].(map[string]any)["line"] = 2 }),
		bad(func(p map[string]any) { p["rows"].([]any)[0].(map[string]any)["text"] = "parses" }),
	}
	res := c.ok("check", pr2(map[string]any{"places": places}))["places"].([]any)
	for i, want := range []string{"path", "outside", "text"} {
		if got := res[i].(map[string]any); got["refused"] != want || got["path"] != nil {
			t.Errorf("place %d: %v, want %s", i, got, want)
		}
	}
	ask := func(p map[string]any, head string) map[string]any {
		return pr2(map[string]any{"place": p, "head_oid": head, "body": "?", "mark": markOf(9)})
	}
	c.refused("text", "ask", ask(places[2].(map[string]any), f.head))
	c.refused("moved", "ask", ask(parserLine(), strings.Repeat("a", 40)))

	// A thread of another change, of the same store.
	other, _, err := f.s.Review.StartThread(ctx, user, app.CommentInput{Change: f.pubFixture.change, Path: "a.go", Side: "RIGHT", Line: 2, Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	c.refused("no_thread", "read", pr2(map[string]any{"thread": string(other.ID)}))
	if got := c.call("say", pr2(map[string]any{"thread": string(other.ID), "body": "x", "mark": markOf(8)})); got["error"] != "no_thread" {
		t.Errorf("say on another change's thread: %v", got)
	}
	ms, err := f.s.Query.Messages(ctx, user, string(f.change.ID), "")
	if err != nil || len(ms.Messages) != 0 {
		t.Errorf("written: %+v %v", ms.Messages, err)
	}
}

// Reading neither runs git nor writes the store.
func TestChromeReadsOnly(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	setVar(t, "PATH", t.TempDir()) // no git, no gh
	repos := &countedReads{ChromeRepos: NewChromeRepos(WithEnv(tenv(t)))}
	t.Cleanup(repos.Close)
	before, err := f.s.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c := startChrome(t, repos)
	c.ok("watch", map[string]any{"prs": []any{map[string]any{"repo": "octo/hello", "pr": 2}}})
	c.ok("talks", pr2(nil))
	c.ok("read", pr2(nil))
	c.ok("sent", pr2(map[string]any{"mark": markOf(1)}))
	repos.looked(t)
	if after, err := f.s.DataVersion(ctx); err != nil || after != before {
		t.Errorf("data_version %d, then %d (%v)", before, after, err)
	}
	// The diff needs git: it fails by kind.
	c.refused("unavailable", "check", pr2(map[string]any{"places": []any{parserLine()}}))
}

// A store another yugao migrates while it is open is closed and refused, to read and to write,
// and told to whoever watches.
func TestChromeStoreVersions(t *testing.T) {
	t.Parallel()
	for add, kind := range map[int]string{-1: "store_old", 1: "store_new"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			f := newChromeFix(t)
			db := filepath.Join(f.repo.Dir, ".git", "yugao", "yugao.db")
			v := StoreVersion()
			c := startChrome(t, f.repos)
			c.ok("watch", map[string]any{"prs": []any{map[string]any{"repo": "octo/hello", "pr": 2}}})
			c.ok("talks", pr2(nil))
			setUserVersion(t, db, v+add)
			c.changed("octo/hello", 2)
			c.refused(kind, "talks", pr2(nil))
			c.refused(kind, "say", pr2(map[string]any{"body": "x", "mark": markOf(1)}))
			c.refused(kind, "check", pr2(map[string]any{"places": []any{parserLine()}}))
			setUserVersion(t, db, v)
			c.ok("talks", pr2(nil))
		})
	}
}

// The writes of two hosts are counted together, and reading goes on past the limit.
func TestChromeWritesCounted(t *testing.T) {
	t.Parallel()
	f := newChromeFix(t)
	second := NewChromeRepos(WithEnv(tenv(t)))
	t.Cleanup(second.Close)
	a, b := startChrome(t, f.repos), startChrome(t, second)
	say := func(n int) map[string]any { return pr2(map[string]any{"body": "x", "mark": markOf(n)}) }
	for i := range approvalkey.ChromeWritesPerMinute {
		c := a
		if i%2 == 1 {
			c = b
		}
		c.ok("say", say(i))
	}
	for _, c := range []*fakeChrome{a, b} {
		got := c.call("say", say(100))
		if got["error"] != "rate" || got["retry_after"] == nil {
			t.Errorf("past the limit: %v", got)
		}
		c.ok("read", pr2(nil))
		c.ok("say", say(0)) // written before: not another write
	}
}

// A repository registered in bare form: the reads need no worktree, the writes are done in
// the one of the change's branch, and refused without one.
func TestChromeBare(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotBare)
	wt := b.Feature // of feat/x
	wt.Write("a.go", "changed\n")
	wt.Commit("change a.go")
	s, err := Open(ctx, wt.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	change, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Base: "main", Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	registerMCP(t, workspace.Entry{GitHub: "acme/api", Path: b.Dir})
	repos := NewChromeRepos(WithEnv(tenv(t)))
	defer repos.Close()
	id := string(change.ID)
	diff := func() (d app.RawDiff, err error) {
		err = repos.Write(ctx, "acme/api", id, func(w chromehost.Writer) (err error) {
			d, err = w.RawDiff(ctx, id)
			return err
		})
		return d, err
	}
	if d, err := diff(); err != nil || len(d.Files) != 1 || d.Files[0].Path != "a.go" {
		t.Fatalf("diff = %+v %v", d, err)
	}
	if out, err := exec.Command("git", "-C", wt.Dir, "switch", "-q", "--detach").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := diff(); err == nil || err.Error() != string(chromehost.KindUnavailable) {
		t.Errorf("without the branch's worktree: %v", err)
	}
	if err := repos.Read(ctx, "acme/api", func(r chromehost.Reader) error {
		_, err := r.Summary(ctx, actor.UserChrome, id)
		return err
	}); err != nil {
		t.Errorf("reading: %v", err)
	}
}

// Neither key is read, nor any made: the approvals' key stays unmade.
func TestChromeLoadsNoKey(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\ntwo\n3\n")
	s, err := OpenMCP(ctx, r.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Base: "main", Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	registerMCP(t, workspace.Entry{GitHub: "acme/api", Path: r.Dir})
	cfg := filepath.Join(tget(t, "XDG_CONFIG_HOME"), "yugao")
	key := filepath.Join(cfg, approvalkey.FileName)
	broken := []byte("not a key")
	if err := os.WriteFile(key, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	repos := NewChromeRepos(WithEnv(tenv(t)))
	defer repos.Close()
	if err := repos.Write(ctx, "acme/api", string(c.ID), func(w chromehost.Writer) error {
		_, err := w.Say(ctx, actor.UserChrome, app.SayInput{Change: string(c.ID), Body: "x"})
		return err
	}); err != nil {
		t.Errorf("say with a key that cannot be read: %v", err)
	}
	if got, err := os.ReadFile(key); err != nil || !bytes.Equal(got, broken) {
		t.Errorf("the key: %q %v", got, err)
	}
}

// ChromeInside is what install refuses: a registered repository, its git folder and its
// worktrees' places.
func TestChromeInside(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	out := t.TempDir()
	registerMCP(t, workspace.Entry{GitHub: "acme/api", Path: r.Dir, Worktrees: workspace.Places{out}})
	inside, err := ChromeInside(WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "in")
	if err := os.Symlink(r.Dir, link); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{r.Dir: true, filepath.Join(r.Dir, ".git", "x"): true, filepath.Join(out, "yugao"): true,
		filepath.Join(link, ".git", "git"): true, link: true, filepath.Dir(link): false} {
		if inside(p) != want {
			t.Errorf("inside(%s) = %v", p, !want)
		}
	}
	reg := filepath.Join(tget(t, "XDG_CONFIG_HOME"), "yugao", "repos.toml")
	if err := os.WriteFile(reg, []byte("= broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ChromeInside(WithEnv(tenv(t))); err == nil {
		t.Error("a registration not read was taken as none")
	}
}
