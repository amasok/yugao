package tui

import (
	"bytes"
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/webauthn"
)

// Attacks on the key screen (webkeys.go): what saves, what stops the registration's
// server, which key x removes, and that the keys of the list below do not reach through.

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	if !await.PollFor(screenWait, ok) {
		t.Fatalf("never: %s", what)
	}
}

func (w *webRun) waiting() {
	w.t.Helper()
	w.key("W")
	w.waitFor("登録した鍵")
	w.key("a")
	w.waitFor("y でブラウザを開く")
	w.key("y")
	w.waitFor("ブラウザの登録の画面を待っています")
}

// quietRegistering is settle while a registration runs: its one command waits for the browser,
// or for an interruption once the key came. (The screen's update begins it; what a key
// starts is of another function.)
func (w *webRun) quietRegistering() { w.t.Helper(); w.settleHeld("(*webKeys).update.") }

func (w *webRun) removedN() int {
	w.keys.mu.Lock()
	defer w.keys.mu.Unlock()
	return len(w.keys.removed)
}

func contains(s, sub string) bool { return bytes.Contains([]byte(s), []byte(sub)) }

func TestAttackWebKeysEscWhileWaitingStopsTheServer(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"esc", "n", "q"} {
		t.Run(k, func(t *testing.T) {
			w := startWeb(t, true)
			w.waiting()
			w.key(k)
			eventually(t, "server stopped", w.reg.closed.Load)
			w.waitFor("登録しませんでした")
			// A key arriving afterwards (a stale message) saves nothing.
			w.reg.give(testKey(0x7b), nil)
			w.key("y")
			w.settle()
			if w.keys.addedN() != 0 {
				t.Error("saved after the registration was called off")
			}
		})
	}
}

func TestAttackWebKeysEscAfterReceivedSavesNothing(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.received()
	w.key("esc")
	eventually(t, "server stopped", w.reg.closed.Load)
	w.key("y")
	w.settle()
	if w.keys.addedN() != 0 {
		t.Error("saved after esc")
	}
}

func TestAttackWebKeysTimeoutStopsTheServer(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.waiting()
	w.reg.give(webauthn.Credential{}, app.ErrWebRegistrationTimeout)
	w.waitFor("時間内に登録が届きませんでした")
	eventually(t, "server stopped", w.reg.closed.Load)
	w.key("y", "y")
	w.settle()
	if w.keys.addedN() != 0 {
		t.Error("saved after a timeout")
	}
}

func TestAttackWebKeysOtherErrorStopsTheServer(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.waiting()
	w.reg.give(webauthn.Credential{}, errors.New("鍵を確かめられません"))
	w.waitFor("登録しませんでした")
	eventually(t, "server stopped", w.reg.closed.Load)
	if w.keys.addedN() != 0 {
		t.Error("saved a key that did not verify")
	}
}

// An interruption before the key came: the key that then arrives is not saved.
func TestAttackWebKeysInterruptedBeforeTheKey(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.waiting()
	w.reg.interrupt()
	w.reg.give(testKey(0x7b), nil)
	w.waitFor("割り込みがありました")
	eventually(t, "server stopped", w.reg.closed.Load)
	w.key("y")
	w.settle()
	if w.keys.addedN() != 0 {
		t.Error("saved a key that came with an interruption")
	}
}

func TestAttackWebKeysInterruptedStopsTheServer(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.received()
	w.reg.interrupt()
	w.waitFor("割り込みがありました")
	eventually(t, "server stopped", w.reg.closed.Load)
}

func TestAttackWebKeysYBeforeTheKeyIsNothing(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.waiting()
	w.key("y", "Y", "y")
	w.quietRegistering()
	if w.keys.addedN() != 0 || w.reg.closed.Load() {
		t.Errorf("y before the key: added %d, closed %v", w.keys.addedN(), w.reg.closed.Load())
	}
	w.reg.give(testKey(0x7b), nil)
	w.waitFor("指を置きましたか")
	if w.keys.addedN() != 0 {
		t.Error("saved without a y after the key")
	}
}

func TestAttackWebKeysYTwiceSavesOnce(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.received()
	w.key("y", "y", "Y", "y")
	eventually(t, "saved", func() bool { return w.keys.addedN() >= 1 })
	w.settle()
	if w.keys.addedN() != 1 {
		t.Errorf("added %d", w.keys.addedN())
	}
}

func TestAttackWebKeysOtherKeysDoNotSave(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.received()
	w.key("enter", "a", "x", "j", "k", "W", "tab")
	w.quietRegistering()
	if w.keys.addedN() != 0 {
		t.Error("a key other than y saved")
	}
	w.waitFor("指を置きましたか")
	w.key("y")
	w.waitFor("を登録しました")
}

type failingKeys struct {
	*memKeys
	addErr    error
	removeErr error
}

func (f failingKeys) Add(c webauthn.Credential) error {
	if f.addErr != nil {
		return f.addErr
	}
	return f.memKeys.Add(c)
}

func (f failingKeys) Remove(id []byte) error {
	if f.removeErr != nil {
		return f.removeErr
	}
	return f.memKeys.Remove(id)
}

func startWebWith(t *testing.T, mk func(*memKeys) app.WebCredentials, regs app.WebRegistrar, open func(string) error) *webRun {
	t.Helper()
	q, _ := fakeFixture() // the list, read from the fakes (startWebSettle)
	w := &webRun{keys: &memKeys{}, reg: newFakeReg()}
	w.regs = &fakeRegistrar{reg: w.reg}
	var creds app.WebCredentials = w.keys
	if mk != nil {
		creds = mk(w.keys)
	}
	if regs == nil {
		regs = w.regs
	}
	opt := q.options()
	// y is taken at once (the wait for the browser: TestWebKeysYWaitsForTheBrowser).
	opt.WebKeys = WebKeys{Enabled: true, Credentials: creds, Registrar: regs, OpenURL: open, Settle: time.Nanosecond}
	w.run = start(t, opt)
	w.waitFor("feat/x → main")
	return w
}

func TestAttackWebKeysAddFailureIsShown(t *testing.T) {
	t.Parallel()
	w := startWebWith(t, func(m *memKeys) app.WebCredentials { return failingKeys{memKeys: m, addErr: errors.New("disk full")} },
		nil, func(string) error { return nil })
	w.key("W")
	w.waitFor("登録した鍵")
	w.key("a", "y")
	w.waitFor("ブラウザの登録の画面を待っています")
	w.reg.give(testKey(0x7b), nil)
	w.waitFor("指を置きましたか")
	w.key("y")
	w.waitFor("disk full")
	if w.keys.addedN() != 0 {
		t.Error("added despite the failure")
	}
}

type errRegistrar struct{ calls atomic.Int32 }

func (e *errRegistrar) Register(context.Context, []webauthn.Credential) (app.WebRegistration, error) {
	e.calls.Add(1)
	return nil, errors.New("port busy")
}

func TestAttackWebKeysRegistrarFailure(t *testing.T) {
	t.Parallel()
	er := &errRegistrar{}
	w := startWebWith(t, nil, er, func(string) error { return nil })
	w.key("W")
	w.waitFor("登録した鍵")
	w.key("a", "y")
	w.waitFor("port busy")
	w.key("y")
	w.settle()
	if w.keys.addedN() != 0 {
		t.Error("saved")
	}
	w.key("a")
	w.waitFor("y でブラウザを開く")
}

func TestAttackWebKeysOpenFailureStopsTheServer(t *testing.T) {
	t.Parallel()
	w := startWebWith(t, nil, nil, func(string) error { return errors.New("no browser") })
	w.key("W")
	w.waitFor("登録した鍵")
	w.key("a", "y")
	w.waitFor("ブラウザを開けません")
	eventually(t, "server stopped", w.reg.closed.Load)
	if w.keys.addedN() != 0 {
		t.Error("saved")
	}
}

func TestAttackWebKeysNeedsAYForTheBrowser(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.key("W")
	w.waitFor("登録した鍵")
	w.key("a", "n")
	w.settle()
	if w.regs.calls.Load() != 0 || w.opened.Load() != 0 {
		t.Error("a registration started without y")
	}
	w.key("a", "enter")
	w.settle()
	if w.regs.calls.Load() != 0 {
		t.Error("enter started a registration")
	}
}

func TestAttackWebKeysRemoveOnlyTheSelected(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	k1, k2, k3 := testKey(0x11), testKey(0x22), testKey(0x33)
	w.keys.list = []webauthn.Credential{k1, k2, k3}
	w.key("W")
	w.waitFor("333c9a02")
	w.key("j", "x")
	w.waitFor("鍵 223c9a02 を消します")
	w.key("y")
	w.waitFor("鍵 223c9a02 を消しました")
	w.keys.mu.Lock()
	defer w.keys.mu.Unlock()
	if len(w.keys.removed) != 1 || !bytes.Equal(w.keys.removed[0], k2.ID) {
		t.Errorf("removed %x", w.keys.removed)
	}
	if len(w.keys.list) != 2 || !bytes.Equal(w.keys.list[0].ID, k1.ID) || !bytes.Equal(w.keys.list[1].ID, k3.ID) {
		t.Errorf("left %v", w.keys.list)
	}
}

func TestAttackWebKeysRemoveNeedsY(t *testing.T) {
	t.Parallel()
	for _, no := range []string{"n", "esc", "enter", "x", "q"} {
		t.Run(no, func(t *testing.T) {
			w := startWeb(t, true)
			w.keys.list = []webauthn.Credential{testKey(0x11), testKey(0x22)}
			w.key("W")
			w.waitFor("113c9a02")
			w.key("x")
			w.waitFor("を消します")
			w.key(no)
			w.waitFor("やめました")
			w.settle()
			if w.removedN() != 0 {
				t.Error("removed without y")
			}
			w.waitFor("登録した鍵")
		})
	}
}

func TestAttackWebKeysRemoveWithNoKeys(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.key("W")
	w.waitFor("ありません (a で足すと")
	w.key("x", "y")
	w.settle()
	if w.removedN() != 0 {
		t.Error("Remove called with no key")
	}
}

func TestAttackWebKeysCursorStaysInTheList(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.keys.list = []webauthn.Credential{testKey(0x11), testKey(0x22)}
	w.key("W")
	w.waitFor("223c9a02")
	w.key("j", "j", "j", "j", "x")
	w.waitFor("鍵 223c9a02 を消します")
	w.key("n")
	w.key("k", "k", "k", "k", "k", "x")
	w.waitFor("鍵 113c9a02 を消します")
	w.key("y")
	w.waitFor("鍵 113c9a02 を消しました")
	if w.removedN() != 1 {
		t.Errorf("removed %d", w.removedN())
	}
}

func TestAttackWebKeysRemoveFailureIsShown(t *testing.T) {
	t.Parallel()
	w := startWebWith(t, func(m *memKeys) app.WebCredentials {
		m.list = []webauthn.Credential{testKey(0x11)}
		return failingKeys{memKeys: m, removeErr: errors.New("locked")}
	}, nil, func(string) error { return nil })
	w.key("W")
	w.waitFor("113c9a02")
	w.key("x", "y")
	w.waitFor("locked")
}

// While the key screen is open the list's keys do not act.
func TestAttackWebKeysScreenSwallowsTheListKeys(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.key("W")
	w.waitFor("登録した鍵")
	w.key("enter", "d", "r", "A", "?", "/", "tab", "p", "m")
	w.settle()
	s := w.screen()
	if !contains(s, "登録した鍵") {
		t.Fatalf("the key screen is gone:\n%s", s)
	}
}

// W while registering must not start a second server.
func TestAttackWebKeysWTwice(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.waiting()
	w.key("W", "W", "a", "y")
	w.quietRegistering()
	if w.regs.calls.Load() != 1 {
		t.Errorf("registrations started: %d", w.regs.calls.Load())
	}
}

func TestAttackWebKeysOneServerAtATime(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.key("W")
	w.waitFor("登録した鍵")
	w.key("a", "y", "a", "y", "a", "y")
	w.waitFor("ブラウザの登録の画面を待っています")
	w.quietRegistering()
	if w.regs.calls.Load() != 1 {
		t.Errorf("registrations started: %d", w.regs.calls.Load())
	}
}

// Leaving while a registration runs stops it (Run does this after the program ends).
func TestAttackWebKeysCloseStopsTheRegistration(t *testing.T) {
	t.Parallel()
	reg := newFakeReg()
	w, _, why := openWebKeys(context.Background(), i18n.Ja, WebKeys{Enabled: true, Credentials: &memKeys{}, Registrar: &fakeRegistrar{reg: reg},
		OpenURL: func(string) error { return nil }}, nil)
	if w == nil {
		t.Fatal(why)
	}
	msg := w.start()().(wkStartedMsg)
	_ = w.update(msg)
	w.close()
	if !reg.closed.Load() {
		t.Error("close left the server running")
	}
	w.close()
}

// A start that finishes after the user said n closes its server.
func TestAttackWebKeysLateStartIsClosed(t *testing.T) {
	t.Parallel()
	reg := newFakeReg()
	w, _, _ := openWebKeys(context.Background(), i18n.Ja, WebKeys{Enabled: true, Credentials: &memKeys{}, Registrar: &fakeRegistrar{reg: reg},
		OpenURL: func(string) error { return nil }}, nil)
	msg := w.start()().(wkStartedMsg)
	w.reg = nil
	if c := w.update(msg); c != nil {
		c()
	}
	if !reg.closed.Load() {
		t.Error("a server that started late was left running")
	}
}

// leave closes the key screen, so that the cleanup's Close does not race the program.
func (r *crossRun) leave() {
	r.key("esc")
	r.waitFor("まだ登録したリポジトリがありません")
}

func crossWeb(t *testing.T, keys *memKeys, reg *fakeReg) *crossRun {
	cf := newCrossFolder(t)
	opt := cf.options()
	opt.WebKeys = WebKeys{Enabled: true, Credentials: keys, Registrar: &fakeRegistrar{reg: reg},
		OpenURL: func(string) error { return nil }, Settle: time.Nanosecond}
	r := startCross(t, opt)
	r.waitFor("まだ登録したリポジトリがありません")
	return r
}

func TestAttackWebKeysOnTheCrossViewEscStopsTheServer(t *testing.T) {
	t.Parallel()
	keys, reg := &memKeys{}, newFakeReg()
	r := crossWeb(t, keys, reg)
	r.key("W")
	r.waitFor("登録した鍵")
	r.key("a", "y")
	r.waitFor("ブラウザの登録の画面を待っています")
	r.key("esc")
	eventually(t, "server stopped", reg.closed.Load)
	reg.give(testKey(0x7b), nil)
	r.key("y")
	r.settle()
	if keys.addedN() != 0 {
		t.Error("saved")
	}
	r.leave()
}

func TestAttackWebKeysOnTheCrossViewInterrupted(t *testing.T) {
	t.Parallel()
	keys, reg := &memKeys{}, newFakeReg()
	r := crossWeb(t, keys, reg)
	r.key("W")
	r.waitFor("登録した鍵")
	r.key("a", "y")
	r.waitFor("ブラウザの登録の画面を待っています")
	reg.give(testKey(0x7b), nil)
	r.waitFor("指を置きましたか")
	reg.interrupt()
	r.waitFor("割り込みがありました")
	r.key("y")
	r.settle()
	if keys.addedN() != 0 {
		t.Error("saved after an interruption")
	}
	r.leave()
}

func TestAttackWebKeysOnTheCrossViewSwallowsListKeys(t *testing.T) {
	t.Parallel()
	keys := &memKeys{list: []webauthn.Credential{testKey(0x11), testKey(0x22)}}
	r := crossWeb(t, keys, newFakeReg())
	r.key("W")
	r.waitFor("113c9a02")
	r.key("enter", "d", "r", "/", "?", "A", "tab")
	r.settle()
	if !contains(r.screen(), "登録した鍵") {
		t.Fatalf("the key screen is gone:\n%s", r.screen())
	}
	r.key("x", "y")
	r.waitFor("を消しました")
	r.leave()
	keys.mu.Lock()
	defer keys.mu.Unlock()
	if len(keys.removed) != 1 || !bytes.Equal(keys.removed[0], testKey(0x11).ID) {
		t.Errorf("removed %x", keys.removed)
	}
}
