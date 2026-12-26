package tui

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/tui/late"
	"github.com/amasok/yugao/internal/wire"
)

// Attacks on the cross-repo view's way in and back, driving the model by hand so that the
// order of the messages is the test's.

// pump runs cmd and gives what comes back to c, until nothing is left or d passed.
//
// The commands run one by one in order. One that has not returned within pumpQuick is
// set aside and the next runs; once the queue is empty, pump waits for the set-aside ones
// (up to d). What they return is given to c, except a timer's message (timerMsg), which
// is dropped so that a timer does not keep pump going. A slow command (opening a
// repository under the load of the whole test run) is therefore still waited for, and
// does not depend on how quick the machine is. pump returns as soon as every command has
// returned (TestCrossPumpEndsWhenTheCommandsDo): d (raceSlow times longer under -race)
// only bounds a command that does not return.
func pump(c *CrossModel, cmd tea.Cmd, d time.Duration) {
	deadline := time.Now().Add(slow(d))
	queue := []tea.Cmd{cmd}
	var late []chan tea.Msg
	give := func(msg tea.Msg) {
		switch msg := msg.(type) {
		case nil, tea.QuitMsg:
		case tea.BatchMsg:
			queue = append(queue, msg...)
		default:
			_, next := c.Update(msg)
			queue = append(queue, next)
		}
	}
	for time.Now().Before(deadline) {
		if len(queue) == 0 {
			if len(late) == 0 {
				return
			}
			// Wait for whichever set-aside command returns first.
			cases := make([]reflect.SelectCase, 0, len(late)+1)
			for _, ch := range late {
				cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(ch)})
			}
			cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(time.After(time.Until(deadline)))})
			i, v, _ := reflect.Select(cases)
			if i == len(late) {
				return
			}
			late = append(late[:i], late[i+1:]...)
			if msg, _ := v.Interface().(tea.Msg); !timerMsg(msg) {
				give(msg)
			}
			continue
		}
		cmd := queue[0]
		queue = queue[1:]
		if cmd == nil {
			continue
		}
		ch := make(chan tea.Msg, 1)
		go func() { ch <- cmd() }()
		select {
		case msg := <-ch:
			give(msg)
		case <-time.After(pumpQuick):
			late = append(late, ch)
		}
	}
}

// pumpQuick is how long pump waits for a command before running the next one.
const pumpQuick = 300 * time.Millisecond

// pumpWaits reports whether the pump of test ran every command and waits for the ones it
// set aside.
func pumpWaits(test string) bool {
	return await.Blocked("reflect.Select(", "tui.pump(", "tui."+test+"(")
}

// timerMsg reports whether msg is what one of the models' timers returns (tea.Tick).
func timerMsg(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case innerMsg:
		return timerMsg(readOf(msg))
	case crossTickMsg, crossAutoMsg, plannedTickMsg, syncTickMsg, mdRetryMsg, tickMsg:
		return true
	}
	return false
}

func readyCross(t *testing.T, cf *crossFolder) *CrossModel {
	t.Helper()
	cf.register(t, "repo", "web")
	c := newCrossAll(context.Background(), cf.options())
	t.Cleanup(c.Close)
	pump(c, c.loadReg(), 5*time.Second)
	if c.repos[cf.f.repo.Dir].Status != readmodel.CrossOK {
		t.Fatalf("repo = %+v", c.repos[cf.f.repo.Dir])
	}
	return c
}

func crossPress(c *CrossModel, keys ...string) {
	for _, k := range keys {
		_, cmd := c.Update(keyMsg(k))
		pump(c, cmd, 5*time.Second)
	}
}

func crossScreen(c *CrossModel) string { return ansi.Strip(c.View().Content) }

// Opening a repository that takes longer than pumpQuick (as under the load of the whole
// test run) still goes in: pump waits for it instead of dropping it.
func TestCrossPumpWaitsForSlowEnter(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	opt := cf.options()
	enter := opt.Enter
	var aside atomic.Bool // (seen below: this may run on after a test that failed)
	opt.Enter = func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
		// The load, a slow machine: it opens only once pump gave up on it.
		aside.Store(await.Poll(func() bool { return pumpWaits("TestCrossPumpWaitsForSlowEnter") }))
		return enter(ctx, name, migrate, from)
	}
	cf.register(t, "repo", "web")
	c := newCrossAll(context.Background(), opt)
	t.Cleanup(c.Close)
	pump(c, c.loadReg(), 5*time.Second)
	crossPress(c, "home", "enter")
	if c.inner == nil {
		t.Fatalf("did not go in:\n%s", crossScreen(c))
	}
	if !aside.Load() {
		t.Error("pump did not set the slow command aside")
	}
}

func TestCrossAttackStaleMessagesAfterBack(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	crossPress(c, "home", "enter")
	if c.inner == nil {
		t.Fatalf("did not go in:\n%s", crossScreen(c))
	}
	inGen := c.ticket()
	oldInner := c.inner
	crossPress(c, "esc")
	if c.inner != nil {
		t.Fatalf("did not come back:\n%s", crossScreen(c))
	}
	before := crossScreen(c)
	rows := len(c.repos)
	// Late messages of the repository's screen and of the view's work before going in.
	for _, m := range []tea.Msg{
		late.Of(inGen, oldInner.loadMsgForTest()),
		peekOf{name: cf.f.repo.Dir, repo: readmodel.CrossRepo{Status: readmodel.CrossNoData}}.at(inGen - 1),
		late.Of(inGen-1, othersRead{others: readmodel.Others{}}),
		late.Of(inGen-1, ownSynced{}),
	} {
		if _, cmd := c.Update(m); cmd != nil {
			pump(c, cmd, time.Second)
		}
	}
	if c.inner != nil || crossScreen(c) != before || len(c.repos) != rows {
		t.Errorf("a late message changed the view:\n%s\n---\n%s", before, crossScreen(c))
	}
	if c.repos[cf.f.repo.Dir].Status != readmodel.CrossOK {
		t.Errorf("repo row = %v", c.repos[cf.f.repo.Dir].Status)
	}
	// Going in again: the old time's message does not reach the new screen.
	crossPress(c, "home", "enter")
	if c.inner == nil || c.inner == oldInner {
		t.Fatal("did not go in again")
	}
	if _, cmd := c.Update(late.Of(inGen, oldInner.loadMsgForTest())); cmd != nil {
		t.Error("a stale message of the screen was handled")
	}
}

// loadMsgForTest is a message the repository's screen would take (a window size, which
// it would draw).
func (m *Model) loadMsgForTest() tea.Msg { return dataTickLike{} }

type dataTickLike struct{}

func TestCrossAttackEscWhileSending(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	crossPress(c, "home", "enter")
	if c.inner == nil {
		t.Fatal("did not go in")
	}
	c.inner.sending = true
	crossPress(c, "esc")
	if c.inner == nil {
		t.Fatal("esc went back while sending")
	}
	if !strings.Contains(crossScreen(c), "送っています") {
		t.Errorf("no word about sending:\n%s", crossScreen(c))
	}
	c.inner.sending = false
	crossPress(c, "esc")
	if c.inner != nil {
		t.Error("esc did not go back after sending")
	}
}

func TestCrossAttackNoKeysWhileMigrating(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	c.way.line, c.way.migrating = "repo を移しています…", true
	for _, k := range []string{"q", "ctrl+c", "a", "g", "enter", "esc", "y"} {
		if _, cmd := c.Update(keyMsg(k)); cmd != nil {
			if _, ok := cmd().(tea.QuitMsg); ok {
				t.Errorf("%s quit while migrating", k)
			}
		}
	}
	if c.inner != nil || c.pick != nil || c.confirm != nil {
		t.Error("a key took effect while migrating")
	}
}

// Going in waits for the view's work: with a reading running, nothing is opened until it
// ended; its late result does not change the rows.
func TestCrossAttackEnterWaitsForPeeks(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	webKey := filepath.Join(cf.folder, "web")
	c.peeking[webKey] = true
	_, cmd := c.Update(keyMsg("home"))
	_ = cmd
	_, cmd = c.Update(keyMsg("enter"))
	if cmd != nil {
		pump(c, cmd, time.Second)
	}
	if c.inner != nil || c.way.wait == nil {
		t.Fatalf("went in with a reading running (inner=%v waitIn=%v)", c.inner != nil, c.way.wait != nil)
	}
	// The reading ends (on the gen it was started on, now old).
	_, cmd = c.Update(peekOf{name: webKey, repo: readmodel.CrossRepo{Status: readmodel.CrossNoData}}.at(c.ticket() - 1))
	pump(c, cmd, 5*time.Second)
	if c.inner == nil {
		t.Fatalf("did not go in once the reading ended:\n%s", crossScreen(c))
	}
}

// The way in after the store was deleted: the view says why, makes nothing.
func TestCrossAttackEnterDeletedStore(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	if err := os.RemoveAll(filepath.Join(cf.f.repo.Dir, ".git", "yugao")); err != nil {
		t.Fatal(err)
	}
	crossPress(c, "home", "enter")
	if c.inner != nil {
		t.Fatal("went into a deleted store")
	}
	if _, err := os.Lstat(filepath.Join(cf.f.repo.Dir, ".git", "yugao")); !os.IsNotExist(err) {
		t.Errorf(".git/yugao made: %v", err)
	}
	if !strings.Contains(crossScreen(c), "データがありません") {
		t.Errorf("screen:\n%s", crossScreen(c))
	}
}

// The migration's confirmation, then the version moved to the current one by another
// process: y does not migrate, and no copy is made.
func TestCrossAttackMigrateAfterVersionMoved(t *testing.T) {
	t.Parallel()
	for _, moved := range []int{wire.StoreVersion(), wire.StoreVersion() - 2} {
		cf := newCrossFolder(t)
		want := wire.StoreVersion()
		cf.setVersion(t, want-1)
		os.RemoveAll(filepath.Join(cf.f.repo.Dir, ".git", "yugao", "backups"))
		cf.register(t, "repo")
		c := newCrossAll(context.Background(), cf.options())
		pump(c, c.loadReg(), 5*time.Second)
		crossPress(c, "enter")
		if c.mig == nil {
			t.Fatalf("no confirmation:\n%s", crossScreen(c))
		}
		cf.setVersion(t, moved)
		before := sumFile(t, cf.dbPath())
		crossPress(c, "y")
		if c.inner != nil {
			c.Close()
			t.Fatalf("moved=%d: went in", moved)
		}
		if sumFile(t, cf.dbPath()) != before {
			t.Errorf("moved=%d: the store changed", moved)
		}
		if es, err := os.ReadDir(filepath.Join(cf.f.repo.Dir, ".git", "yugao", "backups")); err == nil && len(es) > 0 {
			t.Errorf("moved=%d: a copy was made", moved)
		}
		if strings.Contains(crossScreen(c), cf.folder) {
			t.Errorf("an absolute path on the screen:\n%s", crossScreen(c))
		}
		c.Close()
	}
}

// Control characters in a repository's name (a folder name) do not reach the screen.
func TestCrossAttackControlCharsInNames(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	c.reg.Repos[0].Name = "re\x1b]0;pwn\x07po‮"
	c.repos["re\x1b]0;pwn\x07po‮"] = readmodel.CrossRepo{Status: readmodel.CrossNoData}
	c.opt.Folder = "/x/fo\x1b[2Jld\u009b"
	raw := c.View().Content
	for _, bad := range []string{"\x1b]0;", "\x07", "‮", "\u009b", "\x1b[2J"} {
		if strings.Contains(raw, bad) {
			t.Errorf("the screen has %q", bad)
		}
	}
	// The line shown while going in is made from the name.
	_, _ = c.Update(keyMsg("home"))
	c.enter(enterReq{name: "re\x1b]0;pwn\x07po"})
	if strings.Contains(c.View().Content, "\x1b]0;") {
		t.Error("opening line has an escape")
	}
}
