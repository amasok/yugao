package tui

import (
	"context"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/amasok/yugao/internal/testsupport/await"
)

// Waiting until nothing is left to happen, instead of a time (ADR 0123): the probes of
// teatest's programs keep the commands their model returned that have not ended (work), and
// settle sends a marker down the program's own line of messages.

// work is the commands of one program that have not ended. A command has ended once the
// program took its message, and a batch once its commands are kept in its place: when the
// marker is handled with nothing kept, all that came of the messages before it is done, and
// the screen drawn. The timers (tea.Tick) are not kept: a view that polls always has one.
type work struct {
	ready chan struct{} // closed once prog is known
	prog  *tea.Program
	ended chan struct{} // closed when the program ended
	all   *await.Program

	mu   sync.Mutex
	last int
	left map[int]string // the commands' functions, for a test that fails
}

// settledMsg is settle's marker: the probe answers it, the model does not see it.
type settledMsg struct{ reply chan<- []string }

func newWork() *work {
	return &work{ready: make(chan struct{}), ended: make(chan struct{}), left: map[int]string{}}
}

// start runs m, whose commands w keeps, on a terminal of width x height.
func (w *work) start(t *testing.T, m tea.Model, width, height int) (tm *teatest.TestModel) {
	t.Helper()
	w.all = await.StartProgram(func() { tm = teatest.NewTestModel(t, m, teatest.WithInitialTermSize(width, height)) })
	w.prog = tm.GetProgram()
	close(w.ready)
	go func() { w.prog.Wait(); close(w.ended) }()
	return tm
}

// quit ends the program, for a test's cleanup, and comes back once all it began has ended:
// its commands (sync, refresh, git) write under .git/yugao, so they must be over before the
// temporary folders are removed (cleanups run last-in first-out). cancel stops what they
// wait on; closed is run between the program's end and the wait for the commands (nil: none).
func (w *work) quit(t *testing.T, tm *teatest.TestModel, cancel, closed func()) {
	t.Helper()
	go func() { _ = tm.Quit() }() // (it does not come back from a program that is stuck)
	cancel()
	select {
	case <-w.ended:
	case <-time.After(screenWait):
		t.Errorf("the program did not end in %v", screenWait)
		return
	}
	if closed != nil {
		closed()
	}
	w.all.WaitGone(t, screenWait)
}

// answered reports whether msg was the marker, and answers it.
func (w *work) answered(msg tea.Msg) bool {
	m, ok := msg.(settledMsg)
	if ok {
		w.mu.Lock()
		defer w.mu.Unlock()
		left := make([]string, 0, len(w.left))
		for _, name := range w.left {
			left = append(left, name)
		}
		m.reply <- left
	}
	return ok
}

// keep is cmd, kept in w till it ended.
func (w *work) keep(cmd tea.Cmd) tea.Cmd {
	if cmd == nil || isTimer(cmd) {
		return cmd
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.last++
	id := w.last
	w.left[id] = funcName(cmd)
	return func() tea.Msg {
		defer func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			delete(w.left, id)
		}()
		msg := cmd()
		if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == cmdType { // tea.BatchMsg, tea.Sequence's
			out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
			for i := range v.Len() {
				out.Index(i).Set(reflect.ValueOf(w.keep(v.Index(i).Interface().(tea.Cmd))))
			}
			return out.Interface()
		}
		if msg != nil {
			// Sent from here, not returned: the program has it before the command counts as
			// ended, so that no marker comes between the two.
			<-w.ready
			w.prog.Send(msg)
		}
		return nil
	}
}

func funcName(cmd tea.Cmd) string {
	return runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name()
}

// timerFunc is the name of the command tea.Tick or tea.Every makes, in its own package or
// inlined into the function that called it.
var timerFunc = regexp.MustCompile(`\.(Tick|Every)\.func\d+$`)

// isTimer reports whether cmd is a timer's. One wrapped (the messages of the repository gone
// into from the dashboard, CrossModel.wrap) is not seen as one.
func isTimer(cmd tea.Cmd) bool { return timerFunc.MatchString(funcName(cmd)) }

// settle waits until the program did all that came of what it was sent: the messages handled,
// the commands they started ended and their messages handled too, and the screen drawn. What
// did not happen then does not happen, but by a timer. held is a part of the function's name
// of the one command that does not end because the test holds it ("" none), as a registration
// the browser has not answered: the count alone would take another command for it.
// A program that ended has settled.
func (w *work) settle(t *testing.T, held string, screen func() string) {
	t.Helper()
	var left []string
	if !await.PollFor(screenWait, func() bool {
		reply := make(chan []string, 1)
		go w.prog.Send(settledMsg{reply}) // (it does not come back from a program that is stuck)
		select {
		case <-time.After(screenWait):
			return false
		case left = <-reply:
			if held == "" {
				return len(left) == 0
			}
			return len(left) == 1 && strings.Contains(left[0], held)
		case <-w.ended:
			return true
		}
	}) {
		slices.Sort(left)
		t.Fatalf("not settled in %v: these commands have not ended (held: %q):\n  %s\n%s",
			screenWait, held, strings.Join(left, "\n  "), screen())
	}
}

func (r *run) settle() { r.t.Helper(); r.settleHeld("") }

func (r *run) settleHeld(held string) { r.t.Helper(); r.p.work.settle(r.t, held, r.screen) }

// aheadClock is the clock the tests' programs run on: base, ahead by what the test passed.
type aheadClock struct {
	base  func() time.Time
	ahead atomic.Int64
}

func newAheadClock(base func() time.Time) *aheadClock {
	if base == nil {
		base = time.Now
	}
	return &aheadClock{base: base}
}

func (k *aheadClock) Now() time.Time      { return k.base().Add(time.Duration(k.ahead.Load())) }
func (k *aheadClock) add(d time.Duration) { k.ahead.Add(int64(d)) }

// The models' timers are told from their other commands.
func TestIsTimer(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m := New(context.Background(), q.options())
	c := NewCross(context.Background(), CrossOptions{Auto: time.Hour})
	nothing := func(time.Time) tea.Msg { return nil }
	for name, cmd := range map[string]tea.Cmd{"Tick": tea.Tick(time.Hour, nothing), "Every": tea.Every(time.Hour, nothing),
		"Model.tick": m.tick(), "CrossModel.autoTick": c.autoTick()} {
		if cmd == nil || !isTimer(cmd) {
			t.Errorf("%s: not seen as a timer", name)
		}
	}
	for name, cmd := range map[string]tea.Cmd{"readDV": m.readDV(), "loadBoard": m.loadBoard(), "Quit": tea.Quit,
		"Batch": tea.Batch(m.tick(), m.readDV()), "Sequence": tea.Sequence(m.tick(), m.readDV())} {
		if isTimer(cmd) {
			t.Errorf("%s: seen as a timer", name)
		}
	}
}

// stepModel runs, on a key, a batch in a sequence whose last command waits for the test, and
// then one command more: what settle must wait for.
type stepModel struct {
	*work
	hold chan struct{}
	done *atomic.Int32
}

type stepMsg struct{ next tea.Cmd }

func (s stepModel) Init() tea.Cmd  { return nil }
func (s stepModel) View() tea.View { return tea.NewView("") }
func (s stepModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if s.answered(msg) {
		return s, nil
	}
	step := func(next tea.Cmd) tea.Cmd { return func() tea.Msg { return stepMsg{next} } }
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return s, s.keep(tea.Sequence(step(nil), tea.Batch(step(step(nil)), nil, s.heldBack(step(nil))), tea.Tick(time.Hour, nil)))
	case stepMsg:
		s.done.Add(1)
		return s, s.keep(msg.next)
	}
	return s, nil
}

// heldBack is a step that ends once the test lets it, with next after it.
//
//go:noinline
func (s stepModel) heldBack(next tea.Cmd) tea.Cmd {
	return func() tea.Msg { <-s.hold; return stepMsg{next} }
}

// settle comes back only once every command is done, whatever it is in, and with the ones
// held it waits for the others.
func TestSettleWaitsForEveryCommand(t *testing.T) {
	t.Parallel()
	s := stepModel{work: newWork(), hold: make(chan struct{}), done: &atomic.Int32{}}
	tm := s.start(t, s, 80, 24)
	none := func() string { return "" }
	for range 20 {
		s.done.Store(0)
		tm.Send(keyMsg("x"))
		// The sequence's first, and the batch's first with what it started; the one held.
		s.settle(t, "heldBack", none)
		if n := s.done.Load(); n != 3 {
			t.Fatalf("settled with one held after %d steps, want 3", n)
		}
		s.hold <- struct{}{}
		s.settle(t, "", none)
		if n := s.done.Load(); n != 5 {
			t.Fatalf("settled after %d steps, want 5", n)
		}
	}
	_ = tm.Quit()
	await.Closed(t, "the program's end", s.ended)
	s.settle(t, "", none) // (it has ended: nothing to wait for)
}
