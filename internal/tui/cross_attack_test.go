package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// Attacks on the cross-repo view's way in and back, driving the model by hand so that the
// order of the messages is the test's.

// pump runs cmd and gives what comes back to c, until nothing is left or d passed
// (commands that wait, such as timers, are dropped).
func pump(c *CrossModel, cmd tea.Cmd, d time.Duration) {
	deadline := time.Now().Add(d)
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 && time.Now().Before(deadline) {
		cmd := queue[0]
		queue = queue[1:]
		if cmd == nil {
			continue
		}
		ch := make(chan tea.Msg, 1)
		go func() { ch <- cmd() }()
		var msg tea.Msg
		select {
		case msg = <-ch:
		case <-time.After(300 * time.Millisecond):
			continue
		}
		if msg == nil {
			continue
		}
		if b, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, b...)
			continue
		}
		switch msg.(type) {
		case tea.QuitMsg:
			continue
		}
		_, next := c.Update(msg)
		queue = append(queue, next)
	}
}

func readyCross(t *testing.T, cf *crossFolder) *CrossModel {
	t.Helper()
	cf.register(t, "repo", "web")
	c := NewCross(context.Background(), cf.options())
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

func TestCrossAttackStaleMessagesAfterBack(t *testing.T) {
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	crossPress(c, "home", "enter")
	if c.inner == nil {
		t.Fatalf("did not go in:\n%s", crossScreen(c))
	}
	inGen := c.gen
	oldInner := c.inner
	crossPress(c, "esc", "esc")
	if c.inner != nil {
		t.Fatalf("did not come back:\n%s", crossScreen(c))
	}
	before := crossScreen(c)
	rows := len(c.repos)
	// Late messages of the repository's screen and of the view's work before going in.
	for _, m := range []tea.Msg{
		innerMsg{gen: inGen, msg: oldInner.loadMsgForTest()},
		peekMsg{gen: inGen - 1, name: cf.f.repo.Dir, repo: readmodel.CrossRepo{Status: readmodel.CrossNoData}},
		othersMsg{gen: inGen - 1, others: readmodel.Others{}},
		crossSyncMsg{gen: inGen - 1},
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
	if _, cmd := c.Update(innerMsg{gen: inGen, msg: oldInner.loadMsgForTest()}); cmd != nil {
		t.Error("a stale message of the screen was handled")
	}
}

// loadMsgForTest is a message the repository's screen would take (a window size, which
// it would draw).
func (m *Model) loadMsgForTest() tea.Msg { return dataTickLike{} }

type dataTickLike struct{}

func TestCrossAttackEscWhileSending(t *testing.T) {
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	crossPress(c, "home", "enter")
	if c.inner == nil {
		t.Fatal("did not go in")
	}
	crossPress(c, "esc") // the overview to the list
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
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	c.opening, c.migrating = "repo を移しています…", true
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
	if c.inner != nil || c.waitIn == nil {
		t.Fatalf("went in with a reading running (inner=%v waitIn=%v)", c.inner != nil, c.waitIn != nil)
	}
	// The reading ends (on the gen it was started on, now old).
	_, cmd = c.Update(peekMsg{gen: c.gen - 1, name: webKey, repo: readmodel.CrossRepo{Status: readmodel.CrossNoData}})
	pump(c, cmd, 5*time.Second)
	if c.inner == nil {
		t.Fatalf("did not go in once the reading ended:\n%s", crossScreen(c))
	}
}

// The way in after the store was deleted: the view says why, makes nothing.
func TestCrossAttackEnterDeletedStore(t *testing.T) {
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
	for _, moved := range []int{wire.StoreVersion(), wire.StoreVersion() - 2} {
		cf := newCrossFolder(t)
		want := wire.StoreVersion()
		cf.setVersion(t, want-1)
		os.RemoveAll(filepath.Join(cf.f.repo.Dir, ".git", "yugao", "backups"))
		cf.register(t, "repo")
		c := NewCross(context.Background(), cf.options())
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
