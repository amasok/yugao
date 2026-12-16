package tui

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the TUI opened in a repository (openspec/changes/archive/2026-12-15-cross-repo-first
// design-inrepo.md): the keys of the list of all changes, GitHub's reads, a registration that
// fails, the messages of the screen behind screen 2.

// hereAttackCross is hereCross with a registration that may fail and be taken off.
type hereAttackCross struct {
	*hereCross
	failRegister error
	unregisters  atomic.Int32
}

func (h *hereAttackCross) Register(ctx context.Context, by actor.Actor, repos []app.RegisteredRepo) error {
	if h.failRegister != nil {
		return h.failRegister
	}
	return h.hereCross.Register(ctx, by, repos)
}

func (h *hereAttackCross) Unregister(context.Context, actor.Actor, string) error {
	h.unregisters.Add(1)
	h.registered.Store(false)
	return nil
}

// hereAttackSync is the screen's Options.Sync: it counts what O and N read.
type hereAttackSync struct {
	Syncer
	others, candidates atomic.Int32
}

func (s *hereAttackSync) Others(context.Context) (readmodel.Others, error) {
	s.others.Add(1)
	return readmodel.Others{PRs: []readmodel.OtherPR{{Number: 9, Title: "t", Author: "alice"}}}, nil
}

func (s *hereAttackSync) StartCandidates(context.Context, actor.Actor) ([]review.OpenPR, error) {
	s.candidates.Add(1)
	return nil, nil
}

type hereAttack struct {
	c     *CrossModel
	cross *hereAttackCross
	sync  *hereAttackSync
	send  *hereAttackSender
}

// hereAttackSender is the screen's outbox: it fails when asked to.
type hereAttackSender struct {
	Publisher
	fail error
}

func (p *hereAttackSender) Send(context.Context) (readmodel.SendResult, error) {
	return readmodel.SendResult{}, p.fail
}

func newHereAttack(t *testing.T, registered bool, auto time.Duration, fail error) *hereAttack {
	t.Helper()
	reg := &atomicBool{}
	reg.Store(registered)
	h := &hereAttack{
		cross: &hereAttackCross{hereCross: &hereCross{registered: reg.b()}},
		sync:  &hereAttackSync{},
		send:  &hereAttackSender{fail: fail},
	}
	opt := reposOpts()
	opt.Auto = auto
	opt.Cross = h.cross
	opt.Folder = "/r/api"
	opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		t.Error("went in by the registration's path")
		return Options{}, nil, context.Canceled
	}
	q := &fakeQuery{}
	opt.Here = &HereRepo{Key: hereKeyAPI, Registered: reg.b().Load,
		Options: Options{Query: q, Review: noWrites{}, Publish: h.send, Sync: h.sync, Poll: -1, SyncPoll: -1}}
	h.c = NewCross(context.Background(), opt)
	h.c.width, h.c.height = 100, 30
	if auto > 0 {
		runBounded(h.c, h.c.Init())
	} else {
		runAll(h.c, h.c.Init())
	}
	return h
}

// runBounded is runAll for a view whose timers are long: what does not answer within a
// moment (a tick) is dropped.
func runBounded(c *CrossModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-ch:
	case <-time.After(300 * time.Millisecond):
		return
	}
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, x := range b {
			runBounded(c, x)
		}
		return
	}
	if msg == nil {
		return
	}
	_, next := c.Update(msg)
	runBounded(c, next)
}

// atomicBool is an atomic.Bool whose pointer the options and the fake share.
type atomicBool struct{ v atomic.Bool }

func (a *atomicBool) Store(x bool)    { a.v.Store(x) }
func (a *atomicBool) b() *atomic.Bool { return &a.v }

// O and N are the screen's own on the list of all the changes, as when started outside.
func TestHereAttackAllListOAndN(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, true, -1, nil)
	c := h.c
	c.toPage(pageRepo, hereKeyAPI)
	items, _ := c.layout(max(c.width, 20))
	found := false
	for i, it := range items {
		if it.kind == itemAll {
			c.cursor, found = i, true
		}
	}
	if !found {
		t.Fatalf("no row of all the changes:\n%s", c.render())
	}
	press2(c, "enter")
	if c.inner != c.here || !onTop[*listView](c.here) {
		t.Fatalf("not in its list: inner %v", c.inner == c.here)
	}
	press2(c, "N")
	if n := h.sync.candidates.Load(); n != 1 {
		t.Errorf("N read candidates %d times", n)
	}
	press2(c, "O")
	if n := h.sync.others.Load(); n != 1 {
		t.Errorf("O read others %d times", n)
	}
	if c.here.others == nil {
		t.Errorf("O showed nothing: %q", c.here.status)
	}
	// Leaving the picker and the list goes back to screen 2 without closing the screen.
	press2(c, "esc")
	press2(c, "esc")
	if c.inner != nil || c.here.ctx.Err() != nil {
		t.Errorf("inner %v, ctx %v", c.inner != nil, c.here.ctx.Err())
	}
}

// Auto > 0: GitHub's list of the others' is read once on opening, and not again by the
// registration changing, the five minutes, going into the screen and back.
func TestHereAttackAutoReadsOthersOnce(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, false, time.Hour, nil)
	c := h.c
	c.toPage(pageRepo, hereKeyAPI)
	if o, _ := h.cross.counts(); o != 1 {
		t.Fatalf("opening read others %d times", o)
	}
	_, cmd := c.Update(keyMsg("a")) // registered: the registration changes
	runBounded(c, cmd)
	if !c.hereReg {
		t.Fatal("not registered")
	}
	_, cmd = c.Update(crossAutoMsg{})
	runBounded(c, cmd)
	_, cmd = c.Update(crossAutoMsg{})
	runBounded(c, cmd)
	c.Update(regMsg{gen: c.gen, reg: c.reg, hereReg: true})
	items, _ := c.layout(max(c.width, 20))
	for i, it := range items {
		if it.kind == itemAll {
			c.cursor = i
		}
	}
	for _, k := range []string{"enter", "esc"} {
		_, cmd = c.Update(keyMsg(k))
		runBounded(c, cmd)
	}
	if o, _ := h.cross.counts(); o != 1 {
		t.Errorf("others read %d times, want 1", o)
	}
}

// The registration fails: still not registered, esc stays, x is refused, a may be tried again.
func TestHereAttackRegisterFails(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, false, -1, nil)
	c := h.c
	c.toPage(pageRepo, hereKeyAPI)
	h.cross.failRegister = errors.New("disk full")
	press2(c, "a")
	if !c.isErr || !strings.Contains(c.status, "disk full") {
		t.Errorf("status %q, err %v", c.status, c.isErr)
	}
	if c.hereReg || !strings.Contains(c.render(), tHereUnregistered.In(c.lang)) {
		t.Errorf("registered after a failure:\n%s", c.render())
	}
	press2(c, "esc")
	if c.page != pageRepo {
		t.Errorf("esc went to %v", c.page)
	}
	press2(c, "x")
	if c.status != tHereNotRegistered.In(c.lang) || len(h.cross.adds) != 0 || h.cross.unregisters.Load() != 0 {
		t.Errorf("x: %q", c.status)
	}
	press2(c, "p")
	if c.status != tHereNotRegistered.In(c.lang) {
		t.Errorf("p: %q", c.status)
	}
	h.cross.failRegister = nil
	press2(c, "a")
	if !c.hereReg {
		t.Errorf("not registered by a second a")
	}
}

// a is pressed twice quickly: the second one is registered again by nothing worse than
// the same entry, and a registered repository's a is screen 1's (it says so).
func TestHereAttackAfterRegisteredKeys(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, false, -1, nil)
	c := h.c
	c.toPage(pageRepo, hereKeyAPI)
	press2(c, "a")
	if !c.hereReg {
		t.Fatal("not registered")
	}
	press2(c, "a")
	if len(h.cross.adds) != 1 {
		t.Errorf("registered %d times", len(h.cross.adds))
	}
	// x takes it off: the screen stays where it is, and goes back to the unregistered keys.
	press2(c, "x", "y")
	if h.cross.unregisters.Load() != 1 {
		t.Fatalf("unregistered %d times (confirm %v, status %q)", h.cross.unregisters.Load(), c.confirm != nil, c.status)
	}
	if c.page != pageRepo || c.pageKey != hereKeyAPI || c.hereReg {
		t.Errorf("page %v %q, registered %v", c.page, c.pageKey, c.hereReg)
	}
	press2(c, "esc")
	if c.page != pageRepo {
		t.Errorf("esc left screen 2 of an unregistered repository: %v", c.page)
	}
}

// The messages of the screen behind screen 2: what quits or runs on the terminal is not
// run while it is behind; a nil and a batch of nils are harmless; the size is forwarded.
func TestHereAttackMessagesBehind(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, true, -1, nil)
	c := h.c
	c.toPage(pageRepo, hereKeyAPI)
	if _, cmd := c.Update(hereMsg{msg: tea.QuitMsg{}}); cmd != nil {
		t.Errorf("a quit of the screen behind quit the program: %v", cmd())
	}
	if _, cmd := c.Update(hereMsg{msg: nil}); cmd != nil {
		t.Errorf("a nil message made %T", cmd())
	}
	if _, cmd := c.Update(hereMsg{msg: tea.BatchMsg{nil, nil}}); cmd != nil {
		runAll(c, cmd)
	}
	c.Update(tea.WindowSizeMsg{Width: 77, Height: 22})
	if c.here.width != 77 || c.here.height != 22 {
		t.Errorf("the screen behind is %dx%d", c.here.width, c.here.height)
	}
	// Into the screen, a quit of it is the program's.
	items, _ := c.layout(max(c.width, 20))
	for i, it := range items {
		if it.kind == itemAll {
			c.cursor = i
		}
	}
	press2(c, "enter")
	if c.inner != c.here {
		t.Fatal("not in")
	}
	_, cmd := c.Update(hereMsg{msg: tea.QuitMsg{}})
	if cmd == nil {
		t.Fatal("a quit of the screen gone into was dropped")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("made %T", cmd())
	}
	// Closing twice, and a message after it, do not panic.
	c.Close()
	c.Close()
	c.Update(hereMsg{msg: tea.QuitMsg{}})
}

// A sending that fails behind screen 2 is said on top of it, as an error; a key clears it.
func TestHereAttackSendErrorShowsAndClears(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, true, -1, errors.New("GitHub が 503"))
	c := h.c
	if s := c.render(); !strings.Contains(s, "503") {
		t.Fatalf("the error is not shown:\n%s", s)
	}
	if !c.hereNoteErr {
		t.Error("shown as a notice, not as an error")
	}
	press2(c, "j")
	if c.hereNote != "" || strings.Contains(c.render(), "503") {
		t.Errorf("not cleared by a key: %q", c.hereNote)
	}
}

// The notice lines do not make the screen taller than the registered one's, on the
// smallest terminals either (the room for the body is already 1 line there: the lines of
// hereLines must be taken from the header's room too).
func TestHereAttackTinyTerminal(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, false, -1, nil)
	base := newHereAttack(t, true, -1, nil)
	for _, size := range [][2]int{{20, 6}, {20, 8}} {
		h.c.width, h.c.height = size[0], size[1]
		base.c.width, base.c.height = size[0], size[1]
		got, want := len(strings.Split(h.c.render(), "\n")), len(strings.Split(base.c.render(), "\n"))
		if got > want {
			t.Errorf("%dx%d: %d lines, registered %d", size[0], size[1], got, want)
		}
	}
}

// The notice lines and the keys of the smaller terminals still fit the screen.
func TestHereAttackSmallScreens(t *testing.T) {
	t.Parallel()
	// Compared with the same repository registered (no notice lines): as tall as it.
	h := newHereAttack(t, false, -1, nil)
	base := newHereAttack(t, true, -1, nil)
	for _, size := range [][2]int{{30, 10}, {60, 12}, {100, 30}} {
		h.c.width, h.c.height = size[0], size[1]
		base.c.width, base.c.height = size[0], size[1]
		got, want := len(strings.Split(h.c.render(), "\n")), len(strings.Split(base.c.render(), "\n"))
		if got != want {
			t.Errorf("%dx%d: %d lines, registered %d", size[0], size[1], got, want)
		}
	}
}
