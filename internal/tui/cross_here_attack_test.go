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

// Auto > 0: GitHub's list of the others' is read once on opening, and not again by the
// registration changing, the five minutes, going into the screen and back.
func TestHereAttackAutoReadsOthersOnce(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, false, time.Hour, nil)
	c := h.c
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
	c.toPage(pageRepos)
	toRow(t, c, "R\x00")
	for _, k := range []string{"enter", "esc"} {
		_, cmd = c.Update(keyMsg(k))
		runBounded(c, cmd)
	}
	if o, _ := h.cross.counts(); o != 1 {
		t.Errorf("others read %d times, want 1", o)
	}
}

// The messages of the screen behind the dashboard: what quits or runs on the terminal is
// not run while it is behind; a nil and a batch of nils are harmless; the size is forwarded.
func TestHereAttackMessagesBehind(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, true, -1, nil)
	c := h.c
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
	// Into the screen (by its row on R), a quit of it is the program's.
	c.toPage(pageRepos)
	toRow(t, c, "R\x00")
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

// The registration of the dashboard's a fails: the error shows, still not registered, and
// a may be tried again.
func TestHereAttackRegisterFails(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, false, -1, nil)
	c := h.c
	if c.page != pageDash {
		t.Fatalf("opened on %v", c.page)
	}
	h.cross.failRegister = errors.New("disk full")
	press2(c, "a")
	if !c.isErr || !strings.Contains(c.status, "disk full") {
		t.Errorf("status %q, err %v", c.status, c.isErr)
	}
	if c.hereReg || !strings.Contains(c.render(), tHereUnregistered.In(c.lang)) {
		t.Errorf("registered after a failure:\n%s", c.render())
	}
	h.cross.failRegister = nil
	press2(c, "a")
	if !c.hereReg || strings.Contains(c.render(), tHereUnregistered.In(c.lang)) {
		t.Errorf("not registered by a second a:\n%s", c.render())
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
