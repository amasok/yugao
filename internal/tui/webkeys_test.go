package tui

import (
	"bytes"
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/webauthn"
)

// memKeys is the passkeys' file in memory.
type memKeys struct {
	mu      sync.Mutex
	list    []webauthn.Credential
	added   []webauthn.Credential
	removed [][]byte
}

func (k *memKeys) Load() ([]webauthn.Credential, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]webauthn.Credential(nil), k.list...), nil
}

func (k *memKeys) Add(c webauthn.Credential) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.list = append(k.list, c)
	k.added = append(k.added, c)
	return nil
}

func (k *memKeys) Remove(id []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := k.list[:0:0]
	for _, c := range k.list {
		if !bytes.Equal(c.ID, id) {
			out = append(out, c)
		}
	}
	k.list = out
	k.removed = append(k.removed, id)
	return nil
}

func (k *memKeys) RaiseSignCount([]byte, uint32) error { return nil }

func (k *memKeys) addedN() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.added)
}

// fakeReg is a registration whose outcome the test gives.
type fakeReg struct {
	result      chan struct{}
	cred        webauthn.Credential
	err         error
	broken      chan struct{}
	breakOnce   sync.Once
	closed      atomic.Bool
	breakOnStop bool // a request broke in right before the server stopped
}

func newFakeReg() *fakeReg { return &fakeReg{result: make(chan struct{}), broken: make(chan struct{})} }

func (g *fakeReg) URL() string { return "http://localhost:1/?t=x" }

func (g *fakeReg) Received(ctx context.Context) (webauthn.Credential, error) {
	select {
	case <-g.result:
		return g.cred, g.err
	case <-ctx.Done():
		return webauthn.Credential{}, ctx.Err()
	}
}

func (g *fakeReg) Interrupted() <-chan struct{} { return g.broken }

func (g *fakeReg) interrupt() { g.breakOnce.Do(func() { close(g.broken) }) }

func (g *fakeReg) Close() {
	if g.breakOnStop {
		g.interrupt()
	}
	g.closed.Store(true)
}

func (g *fakeReg) give(c webauthn.Credential, err error) {
	g.cred, g.err = c, err
	close(g.result)
}

type fakeRegistrar struct {
	reg   *fakeReg
	calls atomic.Int32
}

func (r *fakeRegistrar) Register(context.Context, []webauthn.Credential) (app.WebRegistration, error) {
	r.calls.Add(1)
	return r.reg, nil
}

func testKey(id byte) webauthn.Credential {
	aaguid := []byte{0xfb, 0xfc, 0x30, 0x07, 0x15, 0x4e, 0x4e, 0xcc, 0x8c, 0x0b, 0x6e, 0x02, 0x05, 0x57, 0xd7, 0xbd}
	return webauthn.Credential{ID: []byte{id, 0x3c, 0x9a, 0x02, 9}, PublicKey: []byte{1}, Alg: webauthn.AlgES256,
		AAGUID: aaguid, CreatedAt: time.Date(2026, 12, 8, 10, 12, 0, 0, time.Local)}
}

type webRun struct {
	*run
	keys   *memKeys
	reg    *fakeReg
	regs   *fakeRegistrar
	opened atomic.Int32
}

func startWeb(t *testing.T, enabled bool) *webRun {
	return startWebSettle(t, enabled, time.Nanosecond)
}

func startWebSettle(t *testing.T, enabled bool, settle time.Duration) *webRun {
	t.Helper()
	// The keys' screen is the TUI's own (the keys and the registration are fakes): the
	// list it opens over is read from the fakes, no store or git (#147 段 6c).
	q, _ := fakeFixture()
	w := &webRun{keys: &memKeys{}, reg: newFakeReg()}
	w.regs = &fakeRegistrar{reg: w.reg}
	opt := q.options()
	opt.WebKeys = WebKeys{Enabled: enabled, Credentials: w.keys, Registrar: w.regs,
		OpenURL: func(string) error { w.opened.Add(1); return nil }, Settle: settle}
	w.run = start(t, opt)
	w.waitFor("feat/x → main")
	return w
}

// design-web.md 8 章「無効の設定」: W with enabled = false starts no server.
func TestWebKeysDisabled(t *testing.T) {
	t.Parallel()
	w := startWeb(t, false)
	w.key("W")
	w.waitFor("Web の承認は設定で無効です")
	w.key("a", "y")
	time.Sleep(100 * time.Millisecond)
	if w.regs.calls.Load() != 0 || w.opened.Load() != 0 {
		t.Error("a registration started while disabled")
	}
}

func (w *webRun) received() {
	w.t.Helper()
	w.key("W")
	w.waitFor("登録した鍵")
	w.key("a")
	w.waitFor("remote debugging を止めてください。y でブラウザを開く")
	w.key("y")
	w.waitFor("ブラウザの登録の画面を待っています")
	w.reg.give(testKey(0x7b), nil)
	w.waitFor("受け付けました")
	w.waitFor("iCloud キーチェーン (申告)")
	w.waitFor("指を置きましたか")
}

func TestWebKeysSavesOnlyOnY(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.received()
	if w.keys.addedN() != 0 {
		t.Fatal("saved before y")
	}
	w.key("y")
	w.waitFor("を登録しました")
	if w.keys.addedN() != 1 || !bytes.Equal(w.keys.added[0].ID, testKey(0x7b).ID) {
		t.Errorf("added %v", w.keys.added)
	}
	if !w.reg.closed.Load() {
		t.Error("the registration's server was not stopped")
	}
	w.waitFor("7b3c9a02")
}

// y right after the browser was opened is not taken: a browser slow to start would break
// in (the token's second use) only after it (issue #83).
func TestWebKeysYWaitsForTheBrowser(t *testing.T) {
	t.Parallel()
	w := startWebSettle(t, true, 2*time.Second)
	w.received()
	w.key("y")
	w.waitFor("ブラウザが開くのを待っています")
	time.Sleep(100 * time.Millisecond)
	if w.keys.addedN() != 0 {
		t.Fatal("saved before the browser had time to come")
	}
	// The browser coming late breaks in: y saves nothing.
	w.reg.interrupt()
	w.waitFor("割り込みがありました")
	w.key("y")
	time.Sleep(100 * time.Millisecond)
	if w.keys.addedN() != 0 {
		t.Error("saved after an interruption")
	}
}

// After the wait, y saves.
func TestWebKeysYAfterTheWait(t *testing.T) {
	t.Parallel()
	w := startWebSettle(t, true, 300*time.Millisecond)
	w.received()
	time.Sleep(400 * time.Millisecond)
	w.key("y")
	w.waitFor("を登録しました")
	if w.keys.addedN() != 1 {
		t.Errorf("added %d", w.keys.addedN())
	}
}

func TestWebKeysNSavesNothing(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.received()
	w.key("n")
	w.waitFor("登録しませんでした")
	time.Sleep(100 * time.Millisecond)
	if w.keys.addedN() != 0 {
		t.Error("saved on n")
	}
}

// A request breaking in while the user is asked calls the registration off: y then saves
// nothing.
func TestWebKeysInterruptedWhileAsked(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.received()
	w.reg.interrupt()
	w.waitFor("割り込みがありました")
	w.key("y")
	time.Sleep(100 * time.Millisecond)
	if w.keys.addedN() != 0 {
		t.Error("saved after an interruption")
	}
}

// One that breaks in right before y stops the server is seen after it stopped.
func TestWebKeysInterruptedRightBeforeY(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.reg.breakOnStop = true
	w.received()
	w.key("y")
	w.waitFor("割り込みがありました")
	if w.keys.addedN() != 0 {
		t.Error("saved after an interruption")
	}
}

func TestWebKeysTimeout(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.key("W")
	w.waitFor("登録した鍵")
	w.key("a", "y")
	w.waitFor("ブラウザの登録の画面を待っています")
	w.reg.give(webauthn.Credential{}, app.ErrWebRegistrationTimeout)
	w.waitFor("時間内に登録が届きませんでした")
	w.key("y")
	time.Sleep(100 * time.Millisecond)
	if w.keys.addedN() != 0 {
		t.Error("saved after the time ran out")
	}
}

// The cross-repo view's list has W too (design-web.md 4 章).
func TestWebKeysOnTheCrossView(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	keys, reg := &memKeys{}, newFakeReg()
	opt := cf.options()
	opt.WebKeys = WebKeys{Enabled: true, Credentials: keys, Registrar: &fakeRegistrar{reg: reg},
		OpenURL: func(string) error { return nil }, Settle: time.Nanosecond}
	r := startCross(t, opt)
	r.waitFor("まだ登録したリポジトリがありません")
	r.key("W")
	r.waitFor("登録した鍵")
	r.key("a", "y")
	r.waitFor("ブラウザの登録の画面を待っています")
	reg.give(testKey(0x7b), nil)
	r.waitFor("指を置きましたか")
	r.key("y")
	r.waitFor("鍵 7b3c9a02 を登録しました")
	if keys.addedN() != 1 {
		t.Errorf("added %d", keys.addedN())
	}
	r.key("esc")
	r.waitFor("まだ登録したリポジトリがありません")

	opt.WebKeys.Enabled = false
	d := startCross(t, opt)
	d.waitFor("まだ登録したリポジトリがありません")
	d.key("W")
	d.waitFor("Web の承認は設定で無効です")
}

func TestWebKeysRemove(t *testing.T) {
	t.Parallel()
	w := startWeb(t, true)
	w.keys.list = []webauthn.Credential{testKey(0x1f)}
	w.key("W")
	// A key on 2 lines (#206): its id, then its authenticator and when it was added.
	w.waitFor("1f3c9a02")
	w.waitFor("iCloud キーチェーン (申告) · 2026-12-08 10:12")
	w.key("x")
	w.waitFor("最後の 1 つなので、yugao web は起動しなくなります")
	w.key("y")
	w.waitFor("鍵 1f3c9a02 を消しました")
	w.waitFor("ありません")
	w.key("esc")
	w.waitFor("feat/x → main")
}
