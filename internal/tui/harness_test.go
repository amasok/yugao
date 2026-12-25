package tui

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// Every git of the tests runs with gitfixture's environment, the process's, set before any
// test runs (openspec/changes/archive/2026-12-14-test-env design-tests.md 6 章).
func init() {
	if err := gitfixture.ProcessEnv(); err != nil {
		panic(err)
	}
}

// agent is the agent that writes from "another process" in the tests.
var agent = actor.AgentMCP("claude-code")

// fixture is a repository with a review started by the agent on feat/x, and two sets of
// use cases on its store: one for the TUI, and one standing for another process (the
// MCP server), with a connection of its own.
type fixture struct {
	repo   *gitfixture.Repo
	env    env.Env // the test's own environment (XDG folders), for every wire.Open of the test
	tui    *wire.Services
	other  *wire.Services
	change string
}

// newFixture changes a.go on feat/x: lines 3 and 4 become "three" and "four".
func newFixture(t *testing.T) *fixture {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\nfour\n5\n")
	return openFixture(t, r)
}

func openFixture(t *testing.T, r *gitfixture.Repo) *fixture {
	t.Helper()
	ctx := context.Background()
	f := &fixture{repo: r, env: testenv.New(t)}
	var err error
	if f.other, err = wire.Open(ctx, r.Dir, wire.WithEnv(f.env)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.other.Close() })
	c, err := f.other.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Title: "三と四を英語に", Body: "a.go の 3 行と 4 行を変える"})
	if err != nil {
		t.Fatal(err)
	}
	f.change = string(c.ID)
	if f.tui, err = wire.Open(ctx, r.Dir, wire.WithEnv(f.env)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.tui.Close() })
	return f
}

func (f *fixture) options() Options {
	return Options{Review: f.tui.Review, Query: f.tui.Query, DataVersion: f.tui.DataVersion,
		TempDir: "", Now: time.Now}
}

// probe wraps the model to keep what it last drew, so that the tests read the whole
// screen (the renderer writes only what changed to the terminal).
type probe struct {
	m      *Model
	screen *atomic.Value   // the screen without colors
	raw    *atomic.Value   // the screen as drawn
	cmds   *sync.WaitGroup // the commands the model returned that have not finished
	ovRead *atomic.Int64   // when the reading of the overview shown began (Model.ovRead)
	syncs  *atomic.Int64   // the ticks of the syncs the model runs by itself (syncTickMsg) handled
	work   *work           // the commands that have not ended, for settle
}

func (p probe) Init() tea.Cmd { return p.work.keep(p.m.Init()) }

func (p probe) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if p.work.answered(msg) {
		return p, nil
	}
	var cmd tea.Cmd
	if on, ok := msg.(onModel); ok {
		cmd = on(p.m)
	} else {
		_, cmd = p.m.Update(msg)
	}
	p.ovRead.Store(p.m.ovRead.seq)
	if _, ok := msg.(syncTickMsg); ok {
		p.syncs.Add(1)
	}
	if cmd == nil {
		return p, nil
	}
	cmd = p.work.keep(cmd)
	p.cmds.Add(1)
	return p, func() tea.Msg {
		defer p.cmds.Done()
		return cmd()
	}
}

func (p probe) View() tea.View {
	v := p.m.View()
	p.raw.Store(v.Content)
	p.screen.Store(ansi.Strip(v.Content))
	return v
}

// run is the TUI running in teatest.
type run struct {
	t   *testing.T
	tm  *teatest.TestModel
	p   probe
	clk *aheadClock // the clock of the program: opt.Now, ahead by what the test passed
}

func start(t *testing.T, opt Options) *run {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	clk := newAheadClock(opt.Now)
	opt.Now = clk.Now
	p := probe{m: New(ctx, opt), screen: &atomic.Value{}, raw: &atomic.Value{}, cmds: &sync.WaitGroup{}, ovRead: &atomic.Int64{},
		syncs: &atomic.Int64{}, work: newWork()}
	// The tests that count reads of data_version (shownSoon) bound the time by it only if
	// the TUI reads it every second, as it does by default (design.md: 1 秒ごとに見て).
	if opt.Poll == 0 && p.m.opt.Poll != time.Second {
		t.Fatalf("the default poll is %v, not a second", p.m.opt.Poll)
	}
	p.screen.Store("")
	p.raw.Store("")
	tm := teatest.NewTestModel(t, p, teatest.WithInitialTermSize(120, 40))
	p.work.runs(tm)
	r := &run{t: t, tm: tm, p: p, clk: clk}
	// The model's background commands (sync, refresh) write under .git/yugao, so they must
	// be over before the temporary directories are removed (cleanups run last-in first-out).
	// Quit, cancel what they wait on, then wait for the program and for the commands.
	t.Cleanup(func() {
		_ = tm.Quit()
		cancel()
		tm.WaitFinished(t, teatest.WithFinalTimeout(slow(10*time.Second)))
		done := make(chan struct{})
		go func() { p.cmds.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(slow(10 * time.Second)):
			t.Error("the model's commands did not finish after the program quit")
		}
	})
	return r
}

func (r *run) screen() string { return r.p.screen.Load().(string) }
func (r *run) raw() string    { return r.p.raw.Load().(string) }

// screenWait is how long a test waits for the screen to show what it waits for. It only
// bounds how long a failing test takes: a screen that shows comes back at once, so the
// wait is long enough for a machine busy with other tests (-race, another go test) to
// run the model's commands (git, the store) slowly (#43 item 15). A test that checks how
// soon something shows counts the TUI's polls of data_version (shownSoon). Under -race it
// is raceSlow times longer: the whole package under -race with other packages beside it
// made a screen wait more than 20 seconds (#202).
const screenWait = 20 * time.Second * raceSlow

// waitFor waits until the screen has want, or fails.
func (r *run) waitFor(want string) {
	r.t.Helper()
	r.waitUntil(want, screenWait, func(s string) bool { return strings.Contains(s, want) })
}

// countReads makes opt count its reads of data_version (one each poll). The polls are on
// a real clock, a second apart (start checks that the default is a second), so the count
// is about the seconds that went by: a check in reads bounds the time to a few polls
// without a limit in time of its own. It does not leave out the time a busy machine takes
// to read the store again (that runs while the polls go on); it is the bound in seconds
// loosened to soonReads polls.
func countReads(opt *Options) *atomic.Int64 {
	var n atomic.Int64
	dv := opt.DataVersion
	opt.DataVersion = func(ctx context.Context) (int64, error) {
		n.Add(1)
		return dv(ctx)
	}
	return &n
}

// readAfterNow, called right after a write, waits until the model shows an overview whose
// reading began after the call, instead of a time (#149). A reading that only returned is
// not enough: the model may not have it yet, or drop it to read again (readSpan.overlaps),
// and a key pressed then would act on the overview before.
func (r *run) readAfterNow() {
	r.t.Helper()
	mark := r.p.m.seq.Load()
	r.waitUntil("the overview read again", screenWait, func(string) bool { return r.p.ovRead.Load() > mark })
}

// polled waits until reads (countReads) has at least n reads of data_version that returned:
// the reads are one after the other, so the n+1st begun means the nth returned.
func (r *run) polled(reads *atomic.Int64, n int64) {
	r.t.Helper()
	r.waitUntil("data_version read", screenWait, func(string) bool { return reads.Load() > n })
}

// soonReads is how many reads of data_version (one a second by default) may go by from a
// write by another process until the screen shows it: the first read after the write sees
// it, and the rest are for reading the store again and drawing on a busy machine. A write
// the TUI misses never shows, which the wait for the screen catches.
const soonReads = 4

// shownSoon fails the test if more than soonReads reads went by since at (reads.Load()
// right after the write) — call it once the screen shows what was written.
func (r *run) shownSoon(what string, reads *atomic.Int64, at int64) {
	r.t.Helper()
	if n := reads.Load() - at; n > soonReads {
		r.t.Errorf("%s showed only after %d reads of data_version (at most %d)", what, n, soonReads)
	}
}

func (r *run) waitUntil(what string, d time.Duration, ok func(string) bool) {
	r.t.Helper()
	if !await.PollFor(d, func() bool { return ok(r.screen()) }) {
		r.t.Fatalf("the screen did not show %q in %v:\n%s", what, d, r.screen())
	}
}

func (r *run) key(keys ...string) {
	for _, k := range keys {
		r.tm.Send(keyMsg(k))
	}
}

// yAgain presses y on a confirmation screen read again with something else on it, or on a
// question that came late, once the second it takes no y for (holdY, confirmState.after)
// passed on the program's clock. Settled first: a reading still on its way would begin the
// second again.
func (r *run) yAgain() {
	r.t.Helper()
	r.settle()
	r.clk.add(remoteWaitY)
	r.key("y")
}

// onModel is run on the program's model, as one of its keys is.
type onModel func(*Model) tea.Cmd

// groupKey is the key k as enter on an item of the agent's group runs it: the screens of
// the group's items are not S's list.
func (r *run) groupKey(k string) {
	r.t.Helper()
	r.settle()
	r.tm.Send(onModel(func(m *Model) tea.Cmd {
		m.fromGroup = true
		defer func() { m.fromGroup = false }()
		cmd, _ := m.publishOverviewKey(k)
		return cmd
	}))
}

// readAll reads all of S's list that was not, as the user does: n to the next, and space,
// a second apart, until each was shown to its end and is in.
func (r *run) readAll() {
	r.t.Helper()
	const unseen = "見ていない"
	for range 40 {
		r.settle()
		list := strings.Contains(r.screen(), "送るもの ─")
		switch {
		case strings.Contains(r.screen(), unseen):
		case list:
			return
		default:
			r.key("esc") // (a push is seen as its diff came on show)
			continue
		}
		r.clk.add(remoteWaitY)
		if list {
			r.key("n")
			r.settle()
		}
		r.clk.add(remoteWaitY)
		r.key("space")
	}
	r.t.Fatalf("not all read:\n%s", r.screen())
}

// sendPR is P: the pull request and its push are read, and approved with one y.
func (r *run) sendPR() {
	r.t.Helper()
	r.key("P")
	r.waitFor("(PR はまだ)")
	r.readAll()
	r.yAgain()
}

func (r *run) typeText(s string) { r.tm.Type(s) }

// keyMsg is the key press k ("j", "V", "enter", "esc", "ctrl+s").
func keyMsg(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	}
	if c, ok := strings.CutPrefix(k, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}
