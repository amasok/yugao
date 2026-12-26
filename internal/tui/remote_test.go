package tui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// A place given through the socket (tui-open design-tui.md 1・4・5 章).

// remoteClock is the view's clock in these tests.
type remoteClock struct {
	mu  sync.Mutex
	now time.Time
}

func (k *remoteClock) Now() time.Time { k.mu.Lock(); defer k.mu.Unlock(); return k.now }
func (k *remoteClock) add(d time.Duration) {
	k.mu.Lock()
	k.now = k.now.Add(d)
	k.mu.Unlock()
}

// remoteModel is the view on api and web (acme/api, acme/web), all read, api with a
// change; going into a repository is recorded and fails. Its clock is the test's.
func remoteModel(t *testing.T, edit func(*CrossOptions)) (*CrossModel, *enterLog, *remoteClock) {
	t.Helper()
	log := &enterLog{}
	clock := &remoteClock{now: reposNow}
	opt := reposOpts()
	opt.Enter, opt.Now = log.enter, clock.Now
	if edit != nil {
		edit(&opt)
	}
	c := NewCross(context.Background(), opt)
	c.width, c.height = 120, 30
	giveView(c, regRead{reg: app.Registration{Repos: regOf("api", "web")}})
	givePeek(c, peekOf{name: "api", repo: okRepo("api", xrow("api", "chg_start000000000000000001", "user"))})
	givePeek(c, peekOf{name: "web", repo: okRepo("web")})
	_, cmd := c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runAll(c, cmd)
	return c, log, clock
}

// give gives the view target as the socket does, received at at (the zero time: now),
// and returns its answer.
func give(c *CrossModel, target, from string, approval bool, at time.Time) remoteReply {
	if at.IsZero() {
		at = c.opt.Now()
	}
	reply := make(chan remoteReply, 1)
	_, cmd := c.Update(remoteMsg{target: target, approval: approval, from: from, at: at, reply: reply})
	runAll(c, cmd)
	select {
	case r := <-reply:
		return r
	default:
		return remoteReply{state: "(none)"}
	}
}

const remoteChange = "acme/api:chg_start000000000000000001"

func TestRemoteOpens(t *testing.T) {
	t.Parallel()
	c, log, _ := remoteModel(t, nil)
	if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != remoteOpened {
		t.Fatalf("answer %+v", got)
	}
	if got := log.got(); len(got) != 1 || got[0] != "api" {
		t.Errorf("went into %v", got)
	}
	if c.dash.sec != readmodel.DashLocal || !strings.Contains(dashCurID(c), "chg_start000000000000000001") {
		t.Errorf("the dashboard's place: %v %q", c.dash.sec, dashCurID(c))
	}
}

// Not found: said on the line below after 外から開きました.
func TestRemoteNotFoundSays(t *testing.T) {
	t.Parallel()
	c, log, _ := remoteModel(t, nil)
	if got := give(c, "acme/api:add-limiter", "cli", false, time.Time{}); got.state != remoteOpened {
		t.Fatalf("answer %+v", got)
	}
	if len(log.got()) != 0 || !c.isErr || !strings.HasPrefix(c.status, "外から開きました: add-limiter という変更がありません") {
		t.Errorf("status %q, went into %v", c.status, log.got())
	}
}

// 1〜3: refused, and nothing on the screen changes.
func TestRemoteRefuses(t *testing.T) {
	t.Parallel()
	for target, want := range map[string]string{
		"add-limiter":           remoteBadTarget,
		"acme/api:a b":          remoteBadTarget,
		"acme/api#0":            remoteBadTarget,
		"acme/zzz#1":            remoteNotRegistered,
		"acme/api:\x1b[31mx":    remoteBadTarget,
		strings.Repeat("a", 30): remoteBadTarget,
	} {
		c, log, _ := remoteModel(t, nil)
		before := crossScreen(c)
		if got := give(c, target, "cli", false, time.Time{}); got.refusal != want || got.state != "" {
			t.Errorf("%q = %+v, want %s", target, got, want)
		}
		if len(log.got()) != 0 || crossScreen(c) != before || c.given.kept != nil {
			t.Errorf("%q changed the view", target)
		}
	}
	// Started inside api (a bare repository's, StartRepo): another repository's is refused,
	// and before the registration is read (its scope not known) every one.
	c, _, _ := remoteModel(t, func(o *CrossOptions) { o.StartRepo = "api" })
	if got := give(c, "acme/web#1", "cli", false, time.Time{}); got.refusal != remoteOtherRepo {
		t.Errorf("other repo = %+v", got)
	}
	if got := give(c, "ACME/API#1", "cli", false, time.Time{}); got.refusal == remoteOtherRepo {
		t.Errorf("its own refused: %+v", got)
	}
	fresh := NewCross(context.Background(), CrossOptions{StartRepo: "api", Now: func() time.Time { return reposNow }, Auto: -1, Poll: -1, PlannedPoll: -1})
	if got := give(fresh, "acme/api#1", "cli", false, time.Time{}); got.refusal != remoteOtherRepo {
		t.Errorf("scope not known = %+v", got)
	}
}

// 4〜8: only kept (held).
func TestRemoteHeld(t *testing.T) {
	t.Parallel()
	cases := map[string]func(c *CrossModel, k *remoteClock) (from string, approval bool, at time.Time){
		"late": func(c *CrossModel, k *remoteClock) (string, bool, time.Time) {
			return "cli", false, k.Now().Add(-remoteLate - time.Millisecond)
		},
		"mcp": func(*CrossModel, *remoteClock) (string, bool, time.Time) { return "mcp:claude", false, time.Time{} },
		"typing": func(c *CrossModel, _ *remoteClock) (string, bool, time.Time) {
			c.dash.typing = true
			return "cli", false, time.Time{}
		},
		"a key 1.9s ago": func(c *CrossModel, k *remoteClock) (string, bool, time.Time) {
			press2(c, "j")
			k.add(1900 * time.Millisecond)
			return "cli", false, time.Time{}
		},
		"$EDITOR open": func(c *CrossModel, _ *remoteClock) (string, bool, time.Time) {
			c.editorOpen = true
			return "cli", false, time.Time{}
		},
	}
	for name, setup := range cases {
		c, log, k := remoteModel(t, nil)
		from, approval, at := setup(c, k)
		if got := give(c, remoteChange, from, approval, at); got.state != remoteHeld {
			t.Errorf("%s: %+v", name, got)
		}
		if len(log.got()) != 0 || c.given.kept == nil || c.given.kept.at.Change != "chg_start000000000000000001" || c.given.kept.from != from {
			t.Errorf("%s: went into %v, kept %+v", name, log.got(), c.given.kept)
		}
	}
	// A key 2.1 seconds ago: gone to.
	c, log, k := remoteModel(t, nil)
	press2(c, "j")
	k.add(2100 * time.Millisecond)
	if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != remoteOpened || len(log.got()) != 1 {
		t.Errorf("after 2.1s: %+v %v", got, log.got())
	}
	// Gone to 0.9 seconds ago: the next is held; 1.1: gone to.
	k.add(900 * time.Millisecond)
	if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != remoteHeld {
		t.Errorf("0.9s after going: %+v", got)
	}
	k.add(200 * time.Millisecond)
	if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != remoteOpened {
		t.Errorf("1.1s after going: %+v", got)
	}
}

// For 0.4 seconds after going, keys are dropped.
func TestRemoteSettle(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	give(c, remoteChange, "cli", false, time.Time{})
	sec := c.dash.sec
	k.add(300 * time.Millisecond)
	press2(c, "1")
	if c.dash.sec != sec {
		t.Errorf("a key 0.3s after going was taken")
	}
	k.add(200 * time.Millisecond)
	press2(c, "1")
	if c.dash.sec != readmodel.DashReview {
		t.Errorf("a key 0.5s after going was dropped: %v", c.dash.sec)
	}
}

// Clicks and the wheel are dropped too for 0.4 seconds after going (a focus is not).
func TestRemoteSettleMouse(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	give(c, remoteChange, "cli", false, time.Time{})
	k.add(100 * time.Millisecond)
	for _, m := range []tea.Msg{tea.MouseClickMsg{}, tea.MouseWheelMsg{}} {
		if !c.noteInput(m) {
			t.Errorf("%T taken", m)
		}
	}
	if c.noteInput(tea.FocusMsg{}) {
		t.Error("focus dropped")
	}
	k.add(400 * time.Millisecond)
	for _, m := range []tea.Msg{tea.MouseClickMsg{}, tea.MouseWheelMsg{}} {
		if c.noteInput(m) {
			t.Errorf("%T dropped after 0.5s", m)
		}
	}
}

// From a repository's screen: it is left as esc does, then the place opened.
func TestRemoteFromInside(t *testing.T) {
	t.Parallel()
	c, log, _ := remoteModel(t, nil)
	cancelled := false
	c.inner = New(context.Background(), Options{})
	c.into.cancel = func() { cancelled = true }
	c.gen++
	// (the commands are not run: the view here has no registration to read again)
	reply := make(chan remoteReply, 1)
	c.Update(remoteMsg{target: remoteChange, from: "cli", at: c.opt.Now(), reply: reply})
	if got := <-reply; got.state != remoteOpened {
		t.Fatalf("%+v", got)
	}
	if !cancelled || c.inner != nil || c.page != pageDash {
		t.Errorf("not left: cancelled %v inner %v page %v", cancelled, c.inner != nil, c.page)
	}
	if c.start == nil || c.start.Change != "chg_start000000000000000001" {
		t.Errorf("the place is not to be opened: %+v", c.start)
	}
	_ = log
}

// The preview's editor: its end puts the view's mark down and its text comes back.
func TestRemotePeekEditor(t *testing.T) {
	t.Parallel()
	c, _, _ := peekDash(t, 120, 40)
	peek := c.opt.Peek
	var ended func(error) tea.Msg
	c.opt.Peek = func(ctx context.Context, name string) (Options, func() error, error) {
		o, cl, err := peek(ctx, name)
		o.TempDir = t.TempDir()
		o.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
			ended = done
			return func() tea.Msg { return nil }
		}
		return o, cl, err
	}
	c.dash.tab = tabAgent
	peekPress(c, "k", "j", "e", "ctrl+e")
	if ended == nil || !c.editorOpen {
		t.Fatalf("editor run %v, open %v", ended != nil, c.editorOpen)
	}
	_, cmd := c.Update(ended(nil))
	peekPump(c, cmd, 0)
	if c.editorOpen {
		t.Error("the mark stayed up")
	}
	if in := c.peek.m.input; in == nil || in.editing {
		t.Errorf("the input did not come back: %+v", in)
	}
}

// From R's management of the repositories, to the dashboard.
func TestRemoteFromRepos(t *testing.T) {
	t.Parallel()
	c, log, _ := remoteModel(t, nil)
	c.toPage(pageRepos)
	if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != remoteOpened {
		t.Fatalf("%+v", got)
	}
	if c.page != pageDash || len(log.got()) != 1 {
		t.Errorf("page %v, went into %v", c.page, log.got())
	}
}

// A place given before the first reading waits for it, as `yugao tui <where>` does.
func TestRemoteBeforeFirstReading(t *testing.T) {
	t.Parallel()
	log := &enterLog{}
	opt := reposOpts()
	opt.Enter = log.enter
	c := NewCross(context.Background(), opt)
	c.width, c.height = 120, 30
	if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != remoteOpened || len(log.got()) != 0 {
		t.Fatalf("%+v %v", got, log.got())
	}
	giveView(c, regRead{reg: app.Registration{Repos: regOf("api", "web")}})
	givePeek(c, peekOf{name: "api", repo: okRepo("api", xrow("api", "chg_start000000000000000001", "user"))})
	_, cmd := givePeek(c, peekOf{name: "web", repo: okRepo("web")})
	runAll(c, cmd)
	if got := log.got(); len(got) != 1 || got[0] != "api" {
		t.Errorf("went into %v", got)
	}
}

// Every field that means something is being written makes typing() true (design-tui.md 4
// 章), and keeps an approval's place for its reason (words; openspec/changes/archive/2026-12-23-open-approval-move
// design.md 2.2), section 4 on show. A new field that takes letters or asks belongs here,
// with its word.
func TestRemoteTypingFields(t *testing.T) {
	t.Parallel()
	const un, bz, ap = remoteWhyUnfinished, remoteWhyBusy, remoteWhyApproval
	words := map[string]string{
		"confirm": un, "mig": un, "wk": un, "planAsk": un, "mineAsk": un, "getAsk": un, "wtPick": un, "place": un,
		"places": un, "ghReg": un, "pick": un, "filtering": un, "opening": bz, "waitIn": bz, "leaving": bz, "editor": un,
		"dash /": un, "dash f": un, "peek e": un, "remoteAsk": un,
	}
	inner := map[string]string{
		"input": un, "confirm": un, "wk": un, "N": un, "O": un, "filter": un, "ask": un, "refs": un, "publish": ap,
		"sendAll": ap, "merge": ap, "sending": bz, "syncing": bz, "inflight": bz,
	}
	heldFor := func(c *CrossModel, name, want string) {
		t.Helper()
		if want == "" {
			t.Errorf("%s: no word", name)
		}
		// Nor may it be closed from outside (tui-quit design.md 3.1).
		doing := activityWriting
		if want == bz {
			doing = activityBusy
		}
		if got := c.activity(); got != doing {
			t.Errorf("%s: activity %s, want %s", name, got, doing)
		}
		if got := give(c, remoteChange, "cli", true, time.Time{}); got.state != remoteHeld || got.why != want || c.given.kept == nil {
			t.Errorf("%s: %+v (kept %v), want held %s", name, got, c.given.kept != nil, want)
		}
	}
	cross := map[string]func(c *CrossModel){
		"remoteAsk": func(c *CrossModel) { c.given.ask = &remoteAskState{} },
		"confirm":   func(c *CrossModel) { c.confirm = &confirmState{} },
		"mig":       func(c *CrossModel) { c.mig = &migState{} },
		"wk":        func(c *CrossModel) { c.wk = &webKeys{} },
		"planAsk":   func(c *CrossModel) { c.planAsk = &planAsk{} },
		"mineAsk":   func(c *CrossModel) { c.mineAsk = &mineAsk{} },
		"getAsk":    func(c *CrossModel) { c.getAsk = &getPlan{} },
		"wtPick":    func(c *CrossModel) { c.wtPick = &wtPick{} },
		"place":     func(c *CrossModel) { c.place = &placeInput{} },
		"places":    func(c *CrossModel) { c.places = &placePick{} },
		"ghReg":     func(c *CrossModel) { c.ghReg = &ghRegState{} },
		"pick":      func(c *CrossModel) { c.pick = &regPickState{} },
		"filtering": func(c *CrossModel) { c.filtering = true },
		"opening":   func(c *CrossModel) { c.way.line = "api" },
		"waitIn":    func(c *CrossModel) { c.way.wait = &enterReq{} },
		"leaving":   func(c *CrossModel) { c.into.leaving = true },
		"editor":    func(c *CrossModel) { c.editorOpen = true },
		"dash /":    func(c *CrossModel) { c.dash.typing = true },
		"dash f":    func(c *CrossModel) { c.dash.pick = &dashPick{} },
		"peek e": func(c *CrossModel) {
			c.peek.m = New(context.Background(), Options{})
			c.peek.m.input = &inputState{}
		},
	}
	for name, set := range cross {
		c, _, _ := remoteModel(t, nil)
		if c.typing() {
			t.Fatalf("typing before %s", name)
		}
		set(c)
		if !c.typing() {
			t.Errorf("%s: not typing", name)
		}
		c.dash.sec = readmodel.DashApprovals
		heldFor(c, name, words[name])
	}
	model := map[string]func(m *Model){
		"input":    func(m *Model) { m.input = &inputState{} },
		"confirm":  func(m *Model) { m.confirm = &confirmState{} },
		"wk":       func(m *Model) { m.wk = &webKeys{} },
		"N":        func(m *Model) { m.gh.pick = &pickState{} },
		"O":        func(m *Model) { m.others = &othersPick{} },
		"filter":   func(m *Model) { m.stack[0].(*listView).filtering = true },
		"ask":      func(m *Model) { m.stack = append(m.stack, &askView{}) },
		"refs":     func(m *Model) { m.stack = append(m.stack, &refsView{}) },
		"publish":  func(m *Model) { m.stack = append(m.stack, &pubView{}) },
		"sendAll":  func(m *Model) { m.stack = append(m.stack, &sendView{}) },
		"merge":    func(m *Model) { m.stack = append(m.stack, &mergeView{}) },
		"sending":  func(m *Model) { m.sending = true },
		"syncing":  func(m *Model) { m.gh.syncing = map[string]bool{"chg": true} },
		"inflight": func(m *Model) { m.inflight = 1 },
	}
	for name, set := range model {
		m := New(context.Background(), Options{})
		if m.typing() {
			t.Fatalf("typing before %s", name)
		}
		set(m)
		if !m.typing() {
			t.Errorf("model %s: not typing", name)
		}
		c, _, _ := remoteModel(t, nil)
		c.inner = m
		heldFor(c, "model "+name, inner[name])
	}
}

// Deliver waits 1.5 seconds for the view, then answers queued; a place not taken yet is
// replaced by the next.
func TestRemoteDeliver(t *testing.T) {
	t.Parallel()
	r := NewRemote()
	r.wait = 50 * time.Millisecond
	if st, why, ref := r.Deliver(RemotePlace{Target: "acme/api#1", Approval: false}, "cli", time.Now()); st != remoteQueued || why != "" || ref != "" {
		t.Errorf("no view: %q %q %q", st, why, ref)
	}
	// The first is still in the channel: the second replaces it.
	r.wait = time.Hour // (only an answer ends the ones below)
	deliver := func(target string) <-chan string {
		done := make(chan string, 1)
		go func() {
			st, why, _ := r.Deliver(RemotePlace{Target: target, Approval: false}, "cli", time.Now())
			done <- st + " " + why
		}()
		return done
	}
	second := deliver("acme/api#2")
	await.Until(t, "the second waits for its answer", func() bool {
		return await.Blocked("[select", "tui.(*Remote).Deliver(", "tui.TestRemoteDeliver.")
	})
	// So does the third the second, which is told at once.
	third := deliver("acme/api#3")
	if st := await.Recv(t, "the second's answer", second); st != "queued " {
		t.Errorf("the second answered %q", st)
	}
	m := await.Recv(t, "the third place", r.ch)
	if m.target != "acme/api#3" {
		t.Errorf("taken %q", m.target)
	}
	m.reply <- remoteReply{state: remoteHeld, why: remoteWhyBusy}
	if st := await.Recv(t, "the third's answer", third); st != "held busy" {
		t.Errorf("answered %q", st)
	}
	r.input(reposNow)
	r.setPlace(true, "acme/api")
	if in, sc, last := r.Info(); !in || sc != "acme/api" || !last.Equal(reposNow) {
		t.Errorf("Info = %v %q %v", in, sc, last)
	}
}

// The view waits for the socket's places when it has one, and the notes are said.
func TestRemoteNotes(t *testing.T) {
	t.Parallel()
	c, _, _ := remoteModel(t, nil)
	c.Update(remoteNoteMsg{lane: "prj"})
	if !strings.Contains(c.status, "外から開く口 (レーン prj) が置き換えられていたので作り直しました") {
		t.Errorf("remade: %q", c.status)
	}
	c.Update(remoteNoteMsg{lane: "prj", gaveUp: true})
	c.status = ""
	if !strings.Contains(crossScreen(c), "レーンを手放しました") {
		t.Errorf("gave up:\n%s", crossScreen(c))
	}
}

// The editor's run marks the view as writing till its end's message.
func TestRemoteEditorOpen(t *testing.T) {
	t.Parallel()
	c, _, _ := remoteModel(t, nil)
	type doneMsg struct{}
	opt := c.watchEditor(Options{RunEditor: func(path string, done func(error) tea.Msg) tea.Cmd {
		return func() tea.Msg { return done(nil) }
	}})
	cmd := opt.RunEditor("x", func(error) tea.Msg { return doneMsg{} })
	if !c.editorOpen {
		t.Fatal("not open")
	}
	msg := cmd()
	if _, ok := msg.(editorClosedMsg); !ok {
		t.Fatalf("msg %T", msg)
	}
	c.Update(msg)
	if c.editorOpen {
		t.Error("still open")
	}
}
