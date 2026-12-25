package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// The overview's O (#395, openspec/changes/archive/2026-12-25-open-command design.md 3 章, 8 章): the user's
// command is a fake here. Nothing waits on a clock: the fake ends when the test says.

// fakeOpen is a command that ends with what the test sends to end.
type fakeOpen struct {
	calls chan string // scope#number of each run, as it starts
	end   chan OpenResult
}

func newFakeOpen() (*fakeOpen, *OpenCommand) {
	f := &fakeOpen{calls: make(chan string, 8), end: make(chan OpenResult)}
	return f, NewOpenCommand("/opt/bin/my-explain", true, func(scope string, number int) OpenResult {
		ref, _ := prRef(scope, number)
		f.calls <- ref
		return <-f.end
	})
}

// openTheirs is the overview of another person's pull request #42, registered as scope,
// under a cross-repo view that shows it.
func openTheirs(t *testing.T, w int, scope string, oc *OpenCommand) (*CrossModel, *Model) {
	t.Helper()
	c := NewCross(context.Background(), CrossOptions{OpenCommand: oc})
	t.Cleanup(c.Close)
	c.width, c.height = w, 40
	m := theirsModel(w, 40, "説明", sentThreads()...)
	m.opt.Scope, m.opt.OpenCommand = scope, oc
	c.inner, c.innerCancel = m, func() {}
	return c, m
}

// done gives the view the end of the run it waits for.
func (f *fakeOpen) done(t *testing.T, c *CrossModel, r OpenResult) {
	t.Helper()
	f.end <- r
	msg := c.openWait()()
	if _, ok := msg.(openDoneMsg); !ok {
		t.Fatalf("the view's wait gave %T", msg)
	}
	c.Update(msg)
}

func openLines(m *Model) (status, keys string) {
	lines := strings.Split(strings.TrimRight(screenOf(m), "\n"), "\n")
	return lines[len(lines)-2], lines[len(lines)-1]
}

func TestOpenCommandRunsAndSaysNothingWhenItEndsWell(t *testing.T) {
	t.Parallel()
	f, oc := newFakeOpen()
	c, m := openTheirs(t, 120, "acme/api", oc)
	m.ov.PRNumber = 52
	m.ov.Turn = "agent" // (the agent's turn: it runs all the same)
	if _, keys := openLines(m); !strings.Contains(keys, "O コマンド") {
		t.Fatalf("keys = %q", keys)
	}
	press(m, "O")
	if got := <-f.calls; got != "acme/api#52" {
		t.Fatalf("ran with %q", got)
	}
	status, _ := openLines(m)
	if strings.TrimSpace(status) != "my-explain を動かしています… (acme/api#52)" || m.isErr {
		t.Fatalf("status = %q (err %v)", status, m.isErr)
	}
	// A second O while it runs starts nothing.
	press(m, "O")
	if m.status != "まだ動いています: my-explain" {
		t.Fatalf("second O: %q", m.status)
	}
	select {
	case got := <-f.calls:
		t.Fatalf("ran again with %q", got)
	default:
	}
	// Ended with 0: the busy line stays (it is not the running line), nothing is added.
	f.done(t, c, OpenResult{Kind: OpenDone})
	if m.status != "まだ動いています: my-explain" {
		t.Fatalf("after 0: %q", m.status)
	}
	// Again: now the running line is on show, and is taken away.
	press(m, "O")
	<-f.calls
	f.done(t, c, OpenResult{Kind: OpenDone})
	if m.status != "" || m.isErr {
		t.Fatalf("after 0: status %q err %v", m.status, m.isErr)
	}
}

func TestOpenCommandFailureLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		w    int
		want string
	}{
		{120, " my-explain が失敗しました (終了コード 2, acme/api#52): page is stale: run `my-explain build acme/api#52` first"},
		{80, " my-explain が失敗しました (終了コード 2, acme/api#52): page is stale: run `my-…"},
	} {
		f, oc := newFakeOpen()
		c, m := openTheirs(t, tc.w, "acme/api", oc)
		m.ov.PRNumber = 52
		press(m, "O")
		<-f.calls
		f.done(t, c, OpenResult{Kind: OpenFailed, Code: 2, Stderr: termsafe.TextOf("page is stale: run `my-explain build acme/api#52` first")})
		status, keys := openLines(m)
		if strings.TrimRight(status, " ") != tc.want || !m.isErr {
			t.Errorf("width %d: status %q (err %v)\nwant        %q", tc.w, status, m.isErr, tc.want)
		}
		if tc.w == 120 && strings.TrimRight(keys, " ") != " d 差分  O コマンド  C 全体のコメント  s 渡す  enter 開く  ? すべて" {
			t.Errorf("keys = %q", keys)
		}
	}
}

func TestOpenCommandOtherEnds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		res  OpenResult
		want string
	}{
		{OpenResult{Kind: OpenFailed, Code: 1}, "my-explain が失敗しました (終了コード 1, acme/api#52)"},
		{OpenResult{Kind: OpenSignaled}, "my-explain がシグナルで止まりました (acme/api#52)"},
		{OpenResult{Kind: OpenNotFound}, "my-explain が見つかりません (PATH を確かめてください)"},
		{OpenResult{Kind: OpenWaiting}, "my-explain はまだ動いています。待つのをやめました (acme/api#52)"},
		{OpenResult{Kind: OpenNotStarted, Err: "permission denied"}, "my-explain を動かせませんでした (acme/api#52): permission denied"},
	} {
		f, oc := newFakeOpen()
		c, m := openTheirs(t, 120, "acme/api", oc)
		m.ov.PRNumber = 52
		press(m, "O")
		<-f.calls
		f.done(t, c, tc.res)
		if m.status != tc.want || !m.isErr {
			t.Errorf("%+v: status %q (err %v)", tc.res, m.status, m.isErr)
		}
		// No longer waited for: the next O runs.
		press(m, "O")
		<-f.calls
		f.end <- OpenResult{}
	}
}

// The run is of no screen: back on the dashboard, its failure is said there.
func TestOpenCommandFailureOnTheDashboard(t *testing.T) {
	t.Parallel()
	f, oc := newFakeOpen()
	c, m := openTheirs(t, 120, "acme/api", oc)
	m.ov.PRNumber = 52
	press(m, "O")
	<-f.calls
	c.inner = nil // (left the repository's screen)
	f.done(t, c, OpenResult{Kind: OpenFailed, Code: 1})
	if c.status != "my-explain が失敗しました (終了コード 1, acme/api#52)" || !c.isErr {
		t.Fatalf("dashboard status %q (err %v)", c.status, c.isErr)
	}
	// One that ends well leaves the dashboard's line as it is.
	c.status, c.isErr = "ほかの文", false
	c.inner = m
	press(m, "O")
	<-f.calls
	c.inner = nil
	f.done(t, c, OpenResult{Kind: OpenDone})
	if c.status != "ほかの文" {
		t.Fatalf("dashboard status %q", c.status)
	}
}

func TestOpenCommandNotRun(t *testing.T) {
	t.Parallel()
	ran := func(scope string, number int) OpenResult {
		t.Errorf("ran with %s %d", scope, number)
		return OpenResult{}
	}
	refusal := "[open] command を使いません: {target} がありません"
	for _, tc := range []struct {
		name   string
		oc     *OpenCommand
		scope  string
		number int
		status string
		isErr  bool
	}{
		{"not set", nil, "acme/api", 52, "", false},
		{"refused", RefusedOpenCommand(refusal), "acme/api", 52, refusal, true},
		{"no pull request", NewOpenCommand("tool", true, ran), "acme/api", 0, "まだ PR がありません", false},
		{"no scope", NewOpenCommand("tool", true, ran), "", 52, "PR のリポジトリ (owner/name) が分からないので動かせません", true},
		{"a - owner", NewOpenCommand("tool", true, ran), "-rf/api", 52, "PR のリポジトリ (owner/name) が分からないので動かせません", true},
		{"a number too large", NewOpenCommand("tool", true, ran), "acme/api", 1_000_000_001, "PR のリポジトリ (owner/name) が分からないので動かせません", true},
		{"no home", NewOpenCommand("tool", false, ran), "acme/api", 52, "ホームフォルダが分からないので動かせません (HOME を絶対パスにしてください)", true},
	} {
		_, m := openTheirs(t, 120, tc.scope, tc.oc)
		m.ov.PRNumber = tc.number
		press(m, "O")
		if m.status != tc.status || m.isErr != tc.isErr {
			t.Errorf("%s: status %q (err %v)", tc.name, m.status, m.isErr)
		}
		if _, keys := openLines(m); !tc.oc.used() && strings.Contains(keys, "O ") {
			t.Errorf("%s: keys %q", tc.name, keys)
		}
		m.help = true
		if got := strings.Contains(screenOf(m), "([open] command)"); got != tc.oc.used() {
			t.Errorf("%s: O in ? %v", tc.name, got)
		}
	}
}

// One's own change: O joins the line only where there is room; ? always has it.
func TestOpenCommandHintOnOnesOwn(t *testing.T) {
	t.Parallel()
	_, oc := newFakeOpen()
	var opened []string
	m := publishedModel(t, "", &opened)
	m.opt.Scope, m.opt.OpenCommand = "octo/hello", oc
	if k := m.overviewKeys(); strings.Contains(k, "O コマンド") || strings.Count(k, "  ") > hintMax-1 {
		t.Errorf("one's own turn: keys %q", k)
	}
	m.ov.State = "closed"
	if k := m.overviewKeys(); !strings.HasSuffix(k, "m 整形/生  O コマンド") {
		t.Errorf("closed: keys %q", k)
	}
	m.ov.PRNumber = 0
	if k := m.overviewKeys(); strings.Contains(k, "O コマンド") {
		t.Errorf("no pull request: keys %q", k)
	}
	m.help = true
	s := screenOf(m)
	if !strings.Contains(s, "O 設定したコマンドに PR を渡す ([open] command)") {
		t.Errorf("? has no O:\n%s", s)
	}
	if strings.Index(s, "([open] command)") > strings.Index(s, " PR を出した変更") {
		t.Errorf("O is not among the overview's own keys:\n%s", s)
	}
}

// The name shown is the program's last element, made safe and cut.
func TestOpenCommandName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"my-explain":            "my-explain",
		"/opt/bin/my-explain":   "my-explain",
		"/opt/\x1b[31mred":      "[31mred",
		strings.Repeat("n", 50): strings.Repeat("n", 39) + "…",
	} {
		if got := NewOpenCommand(in, true, nil).name; got != want {
			t.Errorf("%q: name %q, want %q", in, got, want)
		}
	}
}
