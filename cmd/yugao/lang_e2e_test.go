package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/tui"
	"github.com/amasok/yugao/internal/wire"
)

// The whole of yugao in English, end to end (Issue #46 段 16, openspec/changes/archive/2026-12-20-i18n
// tasks.md 16): a review started, its pull request made, a review received and answered,
// and the pull request merged, with the TUI (tui.Model drawn in teatest), the CLI and the
// MCP server, against a repository of gitfixture (ASCII data), a bare repository for the
// pushes and the fake GitHub. Nothing reaches the real GitHub, and the store is the
// temporary repository's.
//
// Not parallel: they set the environment and i18n's default.

const e2eOrigin = "https://github.com/octo/hello.git"

// e2e is the repository, the fake GitHub and the services a test drives.
type e2e struct {
	repo  *gitfixture.Repo
	env   env.Env
	fake  *fakegithub.Server
	pulls *fakegithub.Pulls
	// offline makes the GitHub client of the TUI's services fail before anything is sent
	// (a NotSent: the operation stays pending, approved).
	offline atomic.Bool
}

// newE2E is a repository whose feat/x changes line 2 of a.go, with origin github.com/octo/hello
// pushed to a bare repository, the current directory, with the settings and the state in
// temporary folders.
func newE2E(t *testing.T) *e2e {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("CLAUDECODE", "")
	r := gitfixture.New(t)
	// (line 2 is neither "two" nor the fixes' "2": the whole diff is not empty after a fix)
	r.Write("a.go", "1\nx\n3\n4\n5\n")
	r.Commit("base")
	r.Git("remote", "add", "origin", e2eOrigin)
	r.Git("update-ref", "refs/remotes/origin/main", r.OID("main"))
	r.Feature("feat/x", "a.go", "1\ntwo\n3\n4\n5\n")
	bare := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	r.Git("push", "-q", bare, "main:refs/heads/main")
	gitrepo.RedirectRepoForTests(t, r.Dir, e2eOrigin, bare)
	t.Chdir(r.Dir)
	x := &e2e{repo: r, env: env.OS(), fake: fakegithub.New(t)}
	x.pulls = x.fake.ServePulls("octo", "hello")
	return x
}

// gatedTransport fails every request, before writing it, while its e2e is offline.
type gatedTransport struct {
	x  *e2e
	rt http.RoundTripper
}

func (g gatedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if g.x.offline.Load() {
		return nil, errors.New("offline (test)")
	}
	return g.rt.RoundTrip(r)
}

// client is the fake's GitHub client; gated, it follows offline.
func (x *e2e) client(gated bool) wire.Option {
	return wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		hc := x.fake.Client()
		if gated {
			hc = &http.Client{Transport: gatedTransport{x: x, rt: hc.Transport}, Timeout: hc.Timeout}
		}
		return github.New("gho_test", github.WithEndpoint(x.fake.URL+"/graphql"), github.WithHTTPClient(hc))
	})
}

// open is another process's services on the repository, with the fake GitHub.
func (x *e2e) open(t *testing.T, gated bool) *wire.Services {
	t.Helper()
	s, err := wire.Open(context.Background(), x.repo.Dir, wire.WithEnv(x.env), x.client(gated), wire.WithWriteGap(time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// cli runs `yugao args...` in the repository: it must work, and prints no Japanese when
// the language is English.
func (x *e2e) cli(t *testing.T, args ...string) string {
	t.Helper()
	out, errOut, err := run(t, args...)
	if err != nil {
		t.Fatalf("yugao %v: %v\n%s%s", args, err, out, errOut)
	}
	if i18n.Default() == i18n.En {
		noJapanese(t, args, out, errOut)
	}
	return out
}

// screens is the TUI in teatest, keeping every screen it drew.
type screens struct {
	t    *testing.T
	tm   *teatest.TestModel
	m    *tui.Model
	mu   *sync.Mutex
	last *string
	all  *[]string
	cmds *sync.WaitGroup
	stop func()
}

func (s screens) Init() tea.Cmd { return s.m.Init() }

func (s screens) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := s.m.Update(msg)
	if cmd == nil {
		return s, nil
	}
	s.cmds.Add(1)
	return s, func() tea.Msg {
		defer s.cmds.Done()
		return cmd()
	}
}

func (s screens) View() tea.View {
	v := s.m.View()
	plain := ansi.Strip(v.Content)
	s.mu.Lock()
	if plain != *s.last {
		*s.last = plain
		*s.all = append(*s.all, plain)
	}
	s.mu.Unlock()
	return v
}

// startTUI runs the TUI of the repository on s in l, as `yugao tui` makes it
// (repoOptions), with no syncs of its own and no browser.
func (x *e2e) startTUI(t *testing.T, s *wire.Services, l i18n.Lang) *screens {
	t.Helper()
	return x.startTUIWith(t, s, screenOptions{env: x.env, lang: l, theme: tui.ThemeFor("")})
}

// startTUIWith is startTUI with what every screen of the TUI is given.
func (x *e2e) startTUIWith(t *testing.T, s *wire.Services, theme screenOptions) *screens {
	t.Helper()
	o := repoOptions(s, theme)
	o.NudgeAlone = true // (as tui.Run, with no view over it)
	o.SyncPoll = -1
	o.OpenURL = func(string) error { return nil }
	o.RunEditor = nil
	ctx, cancel := context.WithCancel(context.Background())
	last := ""
	sc := &screens{t: t, m: tui.New(ctx, o), mu: &sync.Mutex{}, last: &last, all: &[]string{}, cmds: &sync.WaitGroup{}}
	sc.tm = teatest.NewTestModel(t, *sc, teatest.WithInitialTermSize(120, 40))
	var once sync.Once
	sc.stop = func() {
		once.Do(func() {
			_ = sc.tm.Quit()
			cancel()
			sc.tm.WaitFinished(t, teatest.WithFinalTimeout(30*time.Second))
			done := make(chan struct{})
			go func() { sc.cmds.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(30 * time.Second):
				t.Error("the TUI's commands did not finish after it quit")
			}
		})
	}
	t.Cleanup(sc.stop)
	return sc
}

func (s *screens) screen() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *s.last
}

// waitFor waits until the screen has want.
func (s *screens) waitFor(want string) {
	s.t.Helper()
	if !await.Poll(func() bool { return strings.Contains(s.screen(), want) }) {
		s.t.Fatalf("the screen did not show %q:\n%s", want, s.screen())
	}
}

// keyUntil presses k every second until the screen has want.
func (s *screens) keyUntil(k, want string) {
	s.t.Helper()
	s.key(k)
	pressed := time.Now()
	if !await.Poll(func() bool {
		if strings.Contains(s.screen(), want) {
			return true
		}
		if time.Since(pressed) >= time.Second {
			s.key(k)
			pressed = time.Now()
		}
		return false
	}) {
		s.t.Fatalf("the screen did not show %q after %s:\n%s", want, k, s.screen())
	}
}

func (s *screens) key(keys ...string) {
	for _, k := range keys {
		s.tm.Send(e2eKey(k))
	}
}

// e2eKey is the key press k ("j", "enter", "esc", "ctrl+r").
func e2eKey(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	}
	if c, ok := strings.CutPrefix(k, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}

// noJapaneseScreens fails the test for every screen the TUI drew with Japanese in it.
func (s *screens) noJapaneseScreens() {
	s.t.Helper()
	s.mu.Lock()
	all := append([]string(nil), *s.all...)
	s.mu.Unlock()
	if len(all) < 5 {
		s.t.Errorf("only %d screens drawn", len(all))
	}
	for _, sc := range all {
		if i18n.HasJapanese(sc) {
			s.t.Errorf("a screen in English has Japanese:\n%s", sc)
		}
	}
}

// review is the fake's review of pull request #1 at the head of feat/x: one thread of
// rev's on a.go:2.
func (x *e2e) review() {
	head := x.repo.OID("feat/x")
	x.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.HeadOID = head
		d.Threads = []fakegithub.Thread{{Path: "a.go", Line: 2, Comments: []fakegithub.Comment{
			{Author: "rev", Association: "MEMBER", Body: "Use a digit here"}}}}
	})
}

// mcpSession is a client of `yugao mcp` in the repository (its server made as main makes
// it, with the fake GitHub), the server in l.
func (x *e2e) mcpSession(t *testing.T, l i18n.Lang) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	s, err := wire.OpenMCP(ctx, x.repo.Dir, wire.WithEnv(x.env), x.client(false))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	srv := &mcpserver.Server{Version: "test", Lang: l}
	setHome(srv, s)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.New().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "claude-code", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// mcpCall calls tool, which must work, and returns its text, with no Japanese when the
// test is in English.
func mcpCall(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	if res.IsError {
		t.Fatalf("%s %v: %s", tool, args, b.String())
	}
	if i18n.Default() == i18n.En && i18n.HasJapanese(b.String()) {
		t.Errorf("%s answered Japanese in English:\n%s", tool, b.String())
	}
	return b.String()
}

// mcpDescribedInEnglish fails for Japanese in the server's instructions, its tools'
// descriptions and schemas, and its prompts.
func mcpDescribedInEnglish(t *testing.T, cs *mcp.ClientSession) {
	t.Helper()
	ctx := context.Background()
	if in := cs.InitializeResult().Instructions; in == "" || i18n.HasJapanese(in) {
		t.Errorf("instructions in English:\n%s", in)
	}
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) < 10 {
		t.Fatalf("tools = %d", len(tools.Tools))
	}
	for _, tool := range tools.Tools {
		j, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		if i18n.HasJapanese(string(j)) {
			t.Errorf("tool %s in English:\n%s", tool.Name, j)
		}
	}
	prompts, err := cs.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range prompts.Prompts {
		if j, _ := json.Marshal(p); i18n.HasJapanese(string(j)) {
			t.Errorf("prompt %s in English:\n%s", p.Name, j)
		}
	}
}

// githubThread is the id of the one thread from GitHub, as the agent lists it.
func githubThread(t *testing.T, cs *mcp.ClientSession) string {
	t.Helper()
	var got struct {
		Threads []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(mcpCall(t, cs, "list_threads", map[string]any{"change": "feat/x", "state": "all", "origin": "github"})), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Threads) != 1 {
		t.Fatalf("threads from GitHub = %+v", got)
	}
	return got.Threads[0].ID
}

// From the start of a review to its merge in English: every screen of the TUI, what the
// CLI prints (and its help), and the MCP server's descriptions and answers have no
// Japanese; what reaches GitHub has the English heading (16.1).
func TestEnglishEndToEnd(t *testing.T) {
	cliInLang(t, i18n.En)
	x := newE2E(t)

	// The agent starts the review with the CLI; its help is in English too.
	for _, args := range [][]string{{"--help"}, {"review", "--help"}, {"thread", "--help"}, {"approval", "--help"}, {"status", "--help"}} {
		x.cli(t, args...)
	}
	x.cli(t, "review", "start", "--title", "Spell two", "--body", "Line 2 of a.go")
	x.cli(t, "review", "show")

	// The user makes the pull request on the TUI.
	s := x.open(t, false)
	r := x.startTUI(t, s, i18n.En)
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P open a PR")
	r.key("P")
	r.waitFor("sent as @me")
	r.key("k", "enter") // the push: its diff is looked at first
	r.waitFor("+1 −1")
	r.key("esc", "j")
	r.keyUntil("space", "all read")
	r.keyUntil("y", "last sent") // (not in the first second)
	r.key("esc")
	r.waitFor("create the pull request ✓ #1")
	if cs := x.pulls.Creates(); len(cs) != 1 {
		t.Fatalf("creates = %+v", cs)
	}

	// A review comes; the user pulls it in and hands it to the agent.
	// (The list of what to send, read again after the send, may be what pulls it in: what
	// the line at the bottom says of it depends on which was first.)
	x.review()
	r.keyUntil("ctrl+r", "GitHub threads (open 1 / send 0")
	r.key("s")
	r.waitFor("hand over 1 comment on GitHub?")
	r.key("y")
	r.waitFor("T take back")

	// The agent, on MCP and the CLI: reads, fixes with a commit, drafts the reply, asks.
	cs := x.mcpSession(t, i18n.En)
	mcpDescribedInEnglish(t, cs)
	mcpCall(t, cs, "get_status", nil)
	mcpCall(t, cs, "get_review", map[string]any{"change": "feat/x"})
	mcpCall(t, cs, "sync_reviews", map[string]any{"change": "feat/x"})
	th := githubThread(t, cs)
	mcpCall(t, cs, "get_diff", map[string]any{"change": "feat/x"})
	x.cli(t, "thread", "list", "--origin", "github")
	x.repo.Write("a.go", "1\n2\n3\n4\n5\n")
	fix := x.repo.Commit("fix: two to 2\n\nYugao-Thread: " + th)
	mcpCall(t, cs, "draft_reply", map[string]any{"thread": th, "body": "Changed it to 2"})
	x.cli(t, "diff")
	x.cli(t, "review", "request", "--message", "Replied")
	x.cli(t, "status")
	x.cli(t, "approval", "show")
	mcpCall(t, cs, "get_approval", map[string]any{"change": "feat/x"})

	// The user reads the diff, the fix commit's diff and the list of keys.
	r.waitFor("reply draft")
	r.key("d")
	r.waitFor("range: whole (from main)")
	r.waitFor("Use a digit here") // (the thread among the diff's rows, for })
	// The fix commit's link is written by a refresh (the trailer), which may come after the
	// reply draft is on the screen: F says "no fix commit" until the thread shows it.
	r.waitFor("fix commit: " + fix[:7])
	r.key("}", "F")
	r.waitFor("range: [fix commits")
	r.waitFor("a.go (1/1) · " + fix[:7] + " fix: two to 2")
	// The hint row keeps six keys at most (#252): R whole is in the "?" list now.
	r.waitFor("esc back to the range")
	r.key("?")
	r.waitFor("── Anywhere") // (the sections after it may be below the first screen of the list)
	r.key("esc")
	r.waitFor("esc back to the range")
	r.key("esc")
	r.waitFor("range: whole (from main)")
	r.key("1")

	// The user approves the reply on the TUI and sends it.
	r.waitFor("reply draft")
	r.key("enter")
	r.waitFor("review (GitHub)")
	r.key("a")
	r.waitFor("[✓] send") // (with its mark: the word is there before a too)
	r.key("q")
	r.waitFor("S to send")
	r.key("S")
	r.waitFor("sent as @me")
	r.waitFor("all read")        // (the push too: its diff was on the diff's tab above)
	r.keyUntil("y", "last sent") // (not in the first second)
	r.key("esc")
	ws := x.pulls.Writes()
	url := "https://github.com/octo/hello/pull/1/commits/" + fix
	if len(ws) == 0 || ws[0].Op != "AddThreadReply" || !strings.HasPrefix(ws[0].Body, "Changed it to 2\n\nFixed in ["+fix[:7]+"]("+url+")\n\n<!-- yugao:op=") {
		t.Fatalf("writes = %+v", ws)
	}

	// GitHub approves; the user merges on the TUI.
	head := x.repo.OID("feat/x")
	x.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.HeadOID = head
		d.ReviewDecision = "APPROVED"
		d.ChecksState = "SUCCESS"
		d.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "APPROVED"}}
	})
	// (M waits for the end of the send's pull-in after the replies: until then the screen
	// says it is sending, and M is pressed again)
	r.keyUntil("M", "merged as @me")
	r.waitFor("y approve and merge")
	r.key("y")
	r.waitFor("merge ✓")
	if ms := x.pulls.Merges(); len(ms) != 1 || ms[0].HeadOID != head {
		t.Fatalf("merges = %+v", ms)
	}
	r.stop()
	r.noJapaneseScreens()

	// After it: the CLI and MCP still in English.
	x.cli(t, "review", "list")
	x.cli(t, "status")
	x.cli(t, "approval", "list")
	mcpCall(t, cs, "get_status", nil)
	mcpCall(t, cs, "list_approvals", nil)
}

// A pull request and a reply approved on a Japanese TUI are sent by an English process:
// no approval again, and GitHub gets the Japanese headings with the marker of now at the
// end (16.2).
func TestJapaneseApprovalSentInEnglish(t *testing.T) {
	x := newE2E(t)
	t.Setenv("YUGAO_LANG", "ja")
	i18n.SetDefaultForTests(t, i18n.Ja)
	ctx := context.Background()
	if out, errOut, err := run(t, "review", "start", "--title", "Spell two", "--body", "Line 2 of a.go"); err != nil {
		t.Fatalf("start: %v\n%s%s", err, out, errOut)
	}
	writeE2ETask(t, x.repo.Dir)
	link := outbox.TaskURL("1203455468597469")

	// sendInEnglish sends what is approved from another process in English, and is back
	// in Japanese after it.
	sendInEnglish := func() {
		t.Helper()
		i18n.SetDefault(i18n.En)
		defer i18n.SetDefault(i18n.Ja)
		en := x.open(t, false)
		var res readmodel.SendResult
		var err error
		// The TUI's send lets go of its lock a moment after it recorded its try.
		await.Poll(func() bool { res, err = en.Publish.Send(ctx); return err != nil || !res.Busy })
		if err != nil || res.Stopped != "" || res.Busy {
			t.Fatalf("send in English: %+v, %v", res, err)
		}
	}

	// The pull request: approved on the TUI while GitHub cannot be reached.
	tuiS := x.open(t, true)
	r := x.startTUI(t, tuiS, i18n.Ja)
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	r.waitFor("@me として送る")
	r.waitFor(link)
	r.key("k", "enter") // the push: its diff is looked at first
	r.waitFor("ファイル 1 ・ +1 −1")
	r.key("esc", "j")
	r.keyUntil("space", "全部見ました")
	x.offline.Store(true)
	r.keyUntil("y", "閉じても続きます") // (not in the first second)
	waitPending(t, tuiS, "publish_pr")
	r.stop()
	if cs := x.pulls.Creates(); len(cs) != 0 {
		t.Fatalf("created while offline: %+v", cs)
	}
	sendInEnglish()
	cs := x.pulls.Creates()
	if len(cs) != 1 {
		t.Fatalf("creates = %+v", cs)
	}
	tok, ok := outbox.MarkerAtEnd(cs[0].Body)
	if !ok || !outbox.ValidToken(tok) || !strings.HasSuffix(cs[0].Body, "\n\nAsana のタスク: "+link+"\n\n<!-- yugao:op="+tok+" -->") {
		t.Errorf("created body = %q", cs[0].Body)
	}

	// The reply: a review pulled in and answered, approved on the TUI while offline.
	x.offline.Store(false)
	x.review()
	tuiS = x.open(t, true)
	r = x.startTUI(t, tuiS, i18n.Ja)
	r.waitFor("feat/x → main")
	r.key("enter")
	// (a TUI opened on a published change pulls it in first)
	r.waitFor("GitHub のスレッド (未対応 1 / 送る 0")
	r.key("s")
	r.waitFor("GitHub の指摘 1 件を渡します")
	r.key("y")
	r.waitFor("T 取り戻す")
	agent := x.mcpSession(t, i18n.Ja)
	th := githubThread(t, agent)
	x.repo.Write("a.go", "1\n2\n3\n4\n5\n")
	fix := x.repo.Commit("fix: two to 2\n\nYugao-Thread: " + th)
	mcpCall(t, agent, "draft_reply", map[string]any{"thread": th, "body": "Changed it to 2"})
	mcpCall(t, agent, "request_review", map[string]any{"change": "feat/x", "message": "Replied"})
	r.waitFor("◆ 返信の下書き")
	r.key("enter")
	r.waitFor("指摘 (GitHub)")
	r.key("a")
	r.waitFor("[✓] 送る")
	r.key("q")
	r.waitFor("S 送るもの")
	r.key("S")
	r.waitFor("@me として送る")
	r.waitFor("見ていない 1 件は送りません")
	r.key("enter") // the push: its diff is looked at first
	r.waitFor("ファイル 2 ・ +2 −1")
	r.key("esc")
	r.waitFor("全部見ました")
	x.offline.Store(true)
	r.keyUntil("y", "閉じても続きます") // (not in the first second)
	waitPending(t, tuiS, "respond_pr")
	r.stop()
	if ws := x.pulls.Writes(); len(ws) != 0 {
		t.Fatalf("written while offline: %+v", ws)
	}
	sendInEnglish()
	ws := x.pulls.Writes()
	url := "https://github.com/octo/hello/pull/1/commits/" + fix
	if len(ws) == 0 || ws[0].Op != "AddThreadReply" || !strings.HasPrefix(ws[0].Body, "Changed it to 2\n\n修正: ["+fix[:7]+"]("+url+")\n\n<!-- yugao:op=") {
		t.Fatalf("writes = %+v", ws)
	}
	if tok, ok := outbox.MarkerAtEnd(ws[0].Body); !ok || !outbox.ValidToken(tok) {
		t.Errorf("reply's marker = %q %v in %q", tok, ok, ws[0].Body)
	}
}

// writeE2ETask is the repository's Asana task (.asana.json), for the link in the body.
func writeE2ETask(t *testing.T, dir string) {
	t.Helper()
	gitfixture.At(t, dir).Write(".asana.json", `{"task": "1203455468597469"}`)
}

// waitPending waits until an operation of the change's approval of kind was tried and waits
// to be sent again (it did not reach GitHub, and says why), or fails. One only approved is
// pending too, before its send begins: the TUI stopped then may still hold the send's lock,
// and another process sends nothing (#127).
func waitPending(t *testing.T, s *wire.Services, kind string) {
	t.Helper()
	var last string
	if !await.Poll(func() bool {
		ov, err := s.Query.Overview(context.Background(), actor.UserTUI, "feat/x")
		if err != nil {
			t.Fatal(err)
		}
		last = ""
		for _, o := range ov.Outbox {
			last += o.Approval + "/" + o.Kind + ":" + o.State + " "
			if o.Approval == kind && o.State == "pending" && o.Message.String() != "" {
				return true
			}
		}
		return false
	}) {
		t.Fatalf("no pending %s: %s", kind, last)
	}
}
