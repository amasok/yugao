package tui

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// The stores of an older yugao migrated when the view opens ([store] migrate = "auto",
// #377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 3・4 章), on a fake of the reads and
// of the migration: when it begins, what it leaves and says, and the keys meanwhile.

// autoCross is the registration and the stores' readings of a view whose stores are
// migrated on opening: status is what each store is read as.
type autoCross struct {
	CrossRepos
	mu     sync.Mutex
	names  []string
	status map[string]string
	bare   map[string]bool
	peeks  int
}

func (a *autoCross) Registration(context.Context) (app.Registration, error) {
	return app.Registration{Repos: regOf(a.names...)}, nil
}

func (a *autoCross) Peek(_ context.Context, key string) readmodel.CrossRepo {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.peeks++
	name := strings.TrimPrefix(key, "acme/")
	for _, r := range regOf(a.names...) {
		if r.RepoKey() == key {
			name = r.Name
		}
	}
	cr := readmodel.CrossRepo{Name: name, Status: a.status[name], ReadAt: reposNow, Bare: a.bare[name]}
	if cr.Status == readmodel.CrossOlder {
		cr.Version, cr.Reason = 34, "版が違います (古い yugao のデータ)。enter で移して開けます"
	}
	return cr
}

func (a *autoCross) SyncProgress() (done, total int)      { return 0, 0 }
func (a *autoCross) SyncNotes() []readmodel.CrossSyncNote { return nil }

func (a *autoCross) set(name, status string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.status[name] = status
}

// autoFake is the view of the registered repositories names, those of older read as of an
// older yugao (version 34), with migrate as CrossOptions.AutoMigrate: calls are the
// repositories it was called for, in order.
type autoFake struct {
	cross *autoCross
	calls []string
	froms []int
	// each is how the migration of a repository ends ("" key: the others'). A store
	// migrated, or current, is read as ok after.
	each map[string]AutoMigrated
	// during runs inside the migration of a repository (the view is not locked then).
	during func(name string)
}

func newAutoFake(names []string, older ...string) *autoFake {
	f := &autoFake{cross: &autoCross{names: names, status: map[string]string{}, bare: map[string]bool{}}, each: map[string]AutoMigrated{"": {Done: true}}}
	for _, n := range names {
		f.cross.status[n] = readmodel.CrossOK
	}
	for _, n := range older {
		f.cross.status[n] = readmodel.CrossOlder
	}
	return f
}

func (f *autoFake) options() CrossOptions {
	opt := reposOpts()
	opt.Cross = f.cross
	opt.AutoMigrate = f.migrate
	return opt
}

func (f *autoFake) migrate(_ context.Context, key string, from int) AutoMigrated {
	name := key
	for _, r := range regOf(f.cross.names...) {
		if r.RepoKey() == key {
			name = r.Name
		}
	}
	f.calls = append(f.calls, name)
	f.froms = append(f.froms, from)
	if f.during != nil {
		f.during(name)
	}
	res, ok := f.each[name]
	if !ok {
		res = f.each[""]
	}
	if res.Done || res.Current {
		f.cross.set(name, readmodel.CrossOK)
	}
	return res
}

// open is the view opened and run till nothing is left to do.
func (f *autoFake) open(t *testing.T, opt CrossOptions) *CrossModel {
	t.Helper()
	c := NewCross(context.Background(), opt)
	c.width, c.height = 140, 40
	pumpCross(c, c.Init())
	return c
}

func (f *autoFake) called() string { return strings.Join(f.calls, ",") }

// Every store of an older yugao is migrated once the first reading ended, in the
// registration's order, from the version read; the line says how many, and the rows are
// read again.
func TestAutoMigrateOnOpening(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web", "docs"}, "api", "docs")
	var lines []string
	var c *CrossModel
	f.during = func(string) { lines = append(lines, c.way.line) }
	c = NewCross(context.Background(), f.options())
	pumpCross(c, c.Init())
	if got := f.called(); got != "api,docs" {
		t.Fatalf("migrated %q, want api,docs", got)
	}
	if f.froms[0] != 34 || f.froms[1] != 34 {
		t.Errorf("from %v, want the version read (34)", f.froms)
	}
	want := []string{"store を新しい版に移しています (1/2)  api …", "store を新しい版に移しています (2/2)  docs …"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("lines while migrating = %q, want %q", lines, want)
	}
	if c.status != "2 個の store を移しました (写しは各リポジトリの .git/yugao/backups/)" || c.isErr {
		t.Errorf("status = %q (err %v)", c.status, c.isErr)
	}
	if c.way.line != "" || c.way.migrating || c.auto != nil {
		t.Errorf("still migrating: opening %q, migrating %v, auto %v", c.way.line, c.way.migrating, c.auto)
	}
	for _, n := range []string{"api", "docs"} {
		if s := c.repos[n].Status; s != readmodel.CrossOK {
			t.Errorf("%s is read as %q after, want ok", n, s)
		}
	}
}

// Without the setting (no AutoMigrate) nothing begins: the rows stay as they were read.
func TestAutoMigrateNotWithoutTheSetting(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web"}, "api", "web")
	opt := f.options()
	opt.AutoMigrate = nil
	c := f.open(t, opt)
	if len(f.calls) != 0 || c.way.line != "" || c.status != "" {
		t.Errorf("calls %v, opening %q, status %q", f.calls, c.way.line, c.status)
	}
	if s := c.repos["api"].Status; s != readmodel.CrossOlder {
		t.Errorf("api is read as %q", s)
	}
}

// Nothing to migrate: nothing is said, and the view's work is not stopped.
func TestAutoMigrateNothingToDo(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web"})
	c := f.open(t, f.options())
	if len(f.calls) != 0 || c.status != "" || c.auto != nil || c.gen != 0 {
		t.Errorf("calls %v, status %q, auto %v, gen %d", f.calls, c.status, c.auto, c.gen)
	}
}

// One that cannot be migrated does not stop the others; its row says why (2 lines a row,
// and 1 line a row on a low terminal), the line counts it, and it is not tried again.
func TestAutoMigrateLeavesWhatFails(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web", "notes", "tools", "docs"}, "api", "web", "notes", "tools", "docs")
	f.cross.bare["notes"] = true
	f.each["web"] = AutoMigrated{Why: "ほかの yugao が使っています"}
	f.each["notes"] = AutoMigrated{Bare: true}
	f.each["tools"] = AutoMigrated{Copied: 34}
	f.each["docs"] = AutoMigrated{Current: true}
	c := f.open(t, f.options())
	if got := f.called(); got != "api,web,notes,tools,docs" {
		t.Fatalf("migrated %q", got)
	}
	if want := "1 個の store を移しました。3 個は移せませんでした (R で見られます)"; c.status != want || !c.isErr {
		t.Errorf("status = %q (err %v), want %q as an error", c.status, c.isErr, want)
	}
	c.toPage(pageRepos)
	c.reposOpen = true
	whys := []string{
		"自動で移せませんでした: ほかの yugao が使っています",
		"bare は自動で移しません。enter で worktree を選んで移します",
		"前に作った写し (版 34) があるので、自動では移しません。enter で確かめて移します",
	}
	c.width, c.height = 200, 40
	tall := crossScreen(c)
	for _, w := range whys {
		if !strings.Contains(tall, w) {
			t.Errorf("2 lines a row: no %q:\n%s", w, tall)
		}
	}
	if !strings.Contains(tall, "版が違います (古い yugao のデータ)。enter で移して開けます") {
		t.Errorf("2 lines a row: the first line changed:\n%s", tall)
	}
	c.height = 12
	low := crossScreen(c)
	for _, w := range whys[:2] {
		if !strings.Contains(low, "版が違います。"+w) {
			t.Errorf("1 line a row: no %q:\n%s", w, low)
		}
	}
	// Read again (ctrl+r): not tried again, and the reasons stay.
	n := len(f.calls)
	_, cmd := c.Update(keyMsg("ctrl+r"))
	pumpCross(c, cmd)
	if len(f.calls) != n || c.way.line != "" {
		t.Errorf("tried again on ctrl+r: %v", f.calls[n:])
	}
	if !strings.Contains(crossScreen(c), whys[0]) {
		t.Error("the reason is gone after ctrl+r")
	}
	// Migrated by hand since (read as ok): its reason is gone.
	f.cross.set("web", readmodel.CrossOK)
	_, cmd = c.Update(keyMsg("ctrl+r"))
	pumpCross(c, cmd)
	if strings.Contains(crossScreen(c), whys[0]) {
		t.Error("the reason stays on a row no longer of an older yugao")
	}
}

// Only stores that could not be migrated: the line does not say 0 were.
func TestAutoMigrateNoneMigrated(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api"}, "api")
	f.each["api"] = AutoMigrated{Why: "版が変わりました"}
	c := f.open(t, f.options())
	if want := "1 個の store は自動で移せませんでした (R で見られます)"; c.status != want || !c.isErr {
		t.Errorf("status = %q (err %v), want %q", c.status, c.isErr, want)
	}
}

// One another yugao migrated first is no failure, and nothing is said of it alone.
func TestAutoMigrateCurrentIsNoFailure(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api"}, "api")
	f.each["api"] = AutoMigrated{Current: true}
	c := f.open(t, f.options())
	if c.status != "" || c.isErr || len(c.autoWhy) != 0 {
		t.Errorf("status %q (err %v), reasons %v", c.status, c.isErr, c.autoWhy)
	}
	if s := c.repos["api"].Status; s != readmodel.CrossOK {
		t.Errorf("api is read as %q after", s)
	}
}

// While it runs no key is taken (the page stays, nothing quits); ctrl+c ends the TUI once
// the store being migrated is done, the rest left as they were.
func TestAutoMigrateKeysMeanwhile(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web", "docs"}, "api", "web", "docs")
	var c *CrossModel
	var quits []tea.Cmd
	f.during = func(name string) {
		if name != "api" {
			return
		}
		for _, k := range []string{"R", "q", "enter", "?", "ctrl+r"} {
			if _, cmd := c.Update(keyMsg(k)); cmd != nil {
				quits = append(quits, cmd)
			}
		}
		if c.page != pageDash || c.help || c.quitting {
			t.Errorf("a key was taken: page %v, help %v, quitting %v", c.page, c.help, c.quitting)
		}
		if _, cmd := c.Update(keyMsg("ctrl+c")); cmd != nil {
			t.Error("ctrl+c ended the TUI before the store was migrated")
		}
		if !strings.Contains(c.way.line, "これが終わったら終了します") {
			t.Errorf("line after ctrl+c = %q", c.way.line)
		}
	}
	c = NewCross(context.Background(), f.options())
	quit := pumpTillQuit(c, c.Init())
	if len(quits) != 0 {
		t.Errorf("%d keys started something while migrating", len(quits))
	}
	if got := f.called(); got != "api" {
		t.Errorf("migrated %q, want api alone (the rest are left after ctrl+c)", got)
	}
	if !quit || !c.quitting {
		t.Errorf("the TUI did not end once api was done: quit %v, quitting %v", quit, c.quitting)
	}
}

// pumpTillQuit is pumpCross that tells whether the view asked to quit.
func pumpTillQuit(c *CrossModel, cmd tea.Cmd) (quit bool) {
	var run func(cmd tea.Cmd, depth int)
	run = func(cmd tea.Cmd, depth int) {
		if cmd == nil || depth > 40 {
			return
		}
		switch msg := cmd().(type) {
		case nil:
		case tea.QuitMsg:
			quit = true
		case tea.BatchMsg:
			for _, x := range msg {
				run(x, depth+1)
			}
		default:
			_, next := c.Update(msg)
			run(next, depth+1)
		}
	}
	run(cmd, 0)
	return quit
}

// A request to close from outside (`yugao tui quit`) is taken as ctrl+c is.
func TestAutoMigrateQuitFromOutside(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web"}, "api", "web")
	var c *CrossModel
	var reply quitReply
	f.during = func(name string) {
		if name != "api" {
			return
		}
		if a, auto := c.opt.Remote.activityNow(); a == activityIdle || !auto {
			t.Errorf("activity %q, migrating %v: want busy and migrating", a, auto)
		}
		q := quitMsg{until: reposNow.Add(1 << 40), state: new(atomic.Int32), reply: make(chan quitReply, 1)}
		c.Update(q)
		reply = <-q.reply
	}
	opt := f.options()
	opt.Remote = NewRemote()
	c = NewCross(context.Background(), opt)
	c.noteActivity()
	quit := pumpTillQuit(c, c.loadReg())
	if !reply.closing {
		t.Errorf("the request was answered %+v, want closing", reply)
	}
	if got := f.called(); got != "api" || !quit {
		t.Errorf("migrated %q (quit %v), want api alone then the end", got, quit)
	}
}

// Pointed at a place (`yugao tui acme/api#42`): nothing is migrated in this run, and the
// first screen gone into is told so.
func TestAutoMigrateNotWhenPointed(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web"}, "web")
	opt := f.options()
	opt.Start = StartAt{Scope: "acme/api", Number: 42, Typed: "acme/api#42"}
	c := NewCross(context.Background(), opt)
	pumpCross(c, c.loadReg())
	if len(f.calls) != 0 || c.auto != nil {
		t.Fatalf("migrated %v (auto %v)", f.calls, c.auto)
	}
	want := "版の古い store が 1 個あります。この起動では自動で移しません (次に yugao tui を開いたときに移します)"
	said := strings.Contains(c.status, want)
	for _, n := range c.opt.StartNotes {
		said = said || n == want
	}
	if !said {
		t.Errorf("not said: status %q, notes %v", c.status, c.opt.StartNotes)
	}
}

// Gone into a repository before the first reading ended: nothing is migrated in this run,
// and it is said once the view is back and read.
func TestAutoMigrateNotAfterGoingIn(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web"}, "web")
	c := NewCross(context.Background(), f.options())
	c.inner, c.into.cancel = diffModel(nil), func() {}
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 40}) // (a message while inside)
	if c.auto == nil || !c.auto.skip {
		t.Fatalf("auto = %+v, want given up for this run", c.auto)
	}
	c.inner = nil
	pumpCross(c, c.loadReg())
	if len(f.calls) != 0 || c.auto != nil {
		t.Errorf("migrated %v (auto %v)", f.calls, c.auto)
	}
	if !strings.Contains(c.status, "この起動では自動で移しません") {
		t.Errorf("status = %q", c.status)
	}
}

// While something is typed it does not begin; it does once that is closed.
func TestAutoMigrateWaitsForTyping(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api", "web"}, "web")
	c := NewCross(context.Background(), f.options())
	c.toPage(pageRepos)
	c.Update(keyMsg("/"))
	if !c.filtering {
		t.Fatal("/ did not open the filter")
	}
	pumpCross(c, c.loadReg())
	if len(f.calls) != 0 || c.way.line != "" {
		t.Fatalf("began while typing: %v, %q", f.calls, c.way.line)
	}
	c.Update(keyMsg("w"))
	if c.filter != "w" || len(f.calls) != 0 {
		t.Fatalf("filter %q, calls %v: the key did not go to the input", c.filter, f.calls)
	}
	_, cmd := c.Update(keyMsg("esc"))
	pumpCross(c, cmd)
	if got := f.called(); got != "web" {
		t.Errorf("migrated %q after the input closed, want web", got)
	}
}

// A place given from outside while it runs is kept as while going into a repository.
func TestAutoMigrateIsOnTheWay(t *testing.T) {
	t.Parallel()
	f := newAutoFake([]string{"api"}, "api")
	var c *CrossModel
	f.during = func(string) {
		if !c.onTheWay() || !c.typing() {
			t.Error("not on the way while migrating")
		}
		if c.idle() == false {
			t.Error("the view's work runs while migrating")
		}
	}
	c = NewCross(context.Background(), f.options())
	pumpCross(c, c.loadReg())
	if f.called() != "api" {
		t.Errorf("migrated %q", f.called())
	}
}
