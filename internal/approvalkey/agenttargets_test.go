//go:build unix

package approvalkey

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The chosen screens (#433, openspec/changes/archive/2026-12-26-agent-nudge design.md 4.2).

func newTargets(t *testing.T) (*AgentTargets, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "state", AgentTargetsFile)
	return NewAgentTargets(p, NoRepo()), p
}

func changeID(n int) string { return fmt.Sprintf("chg_01JGZ3K7W2QX5N8R4T6V9Y%04d", n) }

func aTarget(n int) AgentTarget {
	return AgentTarget{Change: changeID(n), Kind: "herdr", Socket: "/run/h.sock", Terminal: "term_1", Pane: "w1:p1",
		Agent: "claude", Folder: "/src/api", Group: 42, At: watchT0.Add(time.Duration(n) * time.Second)}
}

func TestAgentTargets(t *testing.T) {
	t.Parallel()
	a, p := newTargets(t)
	if _, ok, _ := a.Target(changeID(1)); ok {
		t.Error("a target of no file")
	}
	if err := a.Forget(changeID(1)); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(filepath.Dir(p)); !os.IsNotExist(err) {
		t.Errorf("forgetting nothing made a folder: %v", err)
	}
	one, two := aTarget(1), aTarget(2)
	for _, x := range []AgentTarget{one, two} {
		if err := a.Set(x); err != nil {
			t.Fatal(err)
		}
	}
	if fi, err := os.Lstat(p); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("file: %v %v", fi, err)
	}
	one.Pane, one.Group = "w2:p7", 43
	if err := a.Set(one); err != nil {
		t.Fatal(err)
	}
	if got, ok, _ := a.Target(changeID(1)); !ok || got != one {
		t.Errorf("target = %+v, %v", got, ok)
	}
	if got, ok, _ := a.Target(changeID(2)); !ok || got != two {
		t.Errorf("another change's = %+v, %v", got, ok)
	}
	if err := a.Forget(changeID(1)); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := a.Target(changeID(1)); ok {
		t.Error("still there after it was forgotten")
	}
}

func TestAgentTargetsKeepsTheNewest(t *testing.T) {
	t.Parallel()
	a, p := newTargets(t)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	var d targetsDoc
	d.V = 1
	for n := range MaxAgentTargets {
		x := aTarget(n)
		d.Targets = append(d.Targets, targetLine{Change: x.Change, Kind: x.Kind, Socket: x.Socket, Terminal: x.Terminal,
			Pane: x.Pane, Agent: x.Agent, Folder: x.Folder, Group: x.Group, At: x.At.Format(time.RFC3339Nano)})
	}
	b, _ := json.Marshal(d)
	mustWrite(t, p, b, 0o600)
	if err := a.Set(aTarget(MaxAgentTargets)); err != nil {
		t.Fatal(err)
	}
	if n := len(a.All()); n != MaxAgentTargets {
		t.Errorf("%d targets, want %d", n, MaxAgentTargets)
	}
	if _, ok, _ := a.Target(changeID(0)); ok {
		t.Error("the oldest is still there")
	}
	for _, n := range []int{1, MaxAgentTargets} {
		if _, ok, _ := a.Target(changeID(n)); !ok {
			t.Errorf("target %d is gone", n)
		}
	}
	// Long folders: the file stays within its bound, the newest in it.
	for n := range 80 {
		x := aTarget(1000 + n)
		x.Folder = "/" + strings.Repeat("f", maxTargetFolder-1)
		if err := a.Set(x); err != nil {
			t.Fatal(err)
		}
	}
	if fi, err := os.Lstat(p); err != nil || fi.Size() > maxAgentTargetsDoc {
		t.Errorf("file: %v %v", fi, err)
	}
	if _, ok, _ := a.Target(changeID(1079)); !ok {
		t.Error("the newest is gone")
	}
}

func TestAttackAgentTargetsBadFiles(t *testing.T) {
	t.Parallel()
	good := func() []byte {
		x := aTarget(1)
		b, _ := json.Marshal(targetsDoc{V: 1, Targets: []targetLine{{Change: x.Change, Kind: x.Kind, Socket: x.Socket, Terminal: x.Terminal,
			Pane: x.Pane, Agent: x.Agent, Folder: x.Folder, Group: x.Group, At: x.At.Format(time.RFC3339Nano)}}})
		return b
	}
	for name, write := range map[string]func(t *testing.T, p string){
		"broken": func(t *testing.T, p string) { mustWrite(t, p, []byte("{nope"), 0o600) },
		"version 2": func(t *testing.T, p string) {
			mustWrite(t, p, []byte(strings.Replace(string(good()), `"v":1`, `"v":2`, 1)), 0o600)
		},
		"too large": func(t *testing.T, p string) {
			mustWrite(t, p, append(good(), []byte(strings.Repeat(" ", maxAgentTargetsDoc))...), 0o600)
		},
		"others may read it": func(t *testing.T, p string) { mustWrite(t, p, good(), 0o644) },
		"a link": func(t *testing.T, p string) {
			real := filepath.Join(filepath.Dir(p), "real")
			mustWrite(t, real, good(), 0o600)
			if err := os.Symlink(real, p); err != nil {
				t.Fatal(err)
			}
		},
		"an option": func(t *testing.T, p string) {
			mustWrite(t, p, []byte(strings.Replace(string(good()), "w1:p1", "--p1", 1)), 0o600)
		},
		"a relative socket": func(t *testing.T, p string) {
			mustWrite(t, p, []byte(strings.Replace(string(good()), "/run/h", "run/h", 1)), 0o600)
		},
		"another terminal": func(t *testing.T, p string) {
			mustWrite(t, p, []byte(strings.Replace(string(good()), `"herdr"`, `"tmux"`, 1)), 0o600)
		},
		"no group": func(t *testing.T, p string) {
			mustWrite(t, p, []byte(strings.Replace(string(good()), "42", "0", 1)), 0o600)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, p := newTargets(t)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			mustWrite(t, p, good(), 0o600)
			if _, ok, _ := a.Target(changeID(1)); !ok {
				t.Fatal("the good file is not read")
			}
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			write(t, p)
			// Only one line not of its form is as if it were not there: of the rest it is not
			// known what was chosen.
			line := map[string]bool{"an option": true, "a relative socket": true, "another terminal": true, "no group": true}[name]
			if got, ok, err := a.Target(changeID(1)); ok || (err == nil) != line {
				t.Errorf("read %+v, %v", got, err)
			}
			// It is written anew, a link replaced and not followed.
			if err := a.Set(aTarget(2)); err != nil {
				t.Fatal(err)
			}
			if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o600 {
				t.Errorf("file now: %v %v", fi, err)
			}
			if _, ok, _ := a.Target(changeID(2)); !ok {
				t.Error("not kept")
			}
		})
	}
}

func TestAttackAgentTargetsSetRefused(t *testing.T) {
	t.Parallel()
	a, p := newTargets(t)
	for name, change := range map[string]func(*AgentTarget){
		"change": func(x *AgentTarget) { x.Change = "../x" }, "pane": func(x *AgentTarget) { x.Pane = "-x" },
		"terminal": func(x *AgentTarget) { x.Terminal = "" }, "folder": func(x *AgentTarget) { x.Folder = "src" },
		"agent": func(x *AgentTarget) { x.Agent = "cl\x1baude" }, "group": func(x *AgentTarget) { x.Group = -1 },
	} {
		x := aTarget(1)
		change(&x)
		if err := a.Set(x); !errors.Is(err, ErrBadTarget) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Errorf("a file was made: %v", err)
	}
	// Inside a repository it is not written.
	top := t.TempDir()
	in := NewAgentTargets(filepath.Join(top, "state", AgentTargetsFile), []Inside{{Common: filepath.Join(top, ".git"), Top: top}})
	if err := in.Set(aTarget(1)); err == nil {
		t.Error("written inside a repository")
	}
	// Nor read, when one is there.
	if err := NewAgentTargets(in.path, NoRepo()).Set(aTarget(1)); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := in.Target(changeID(1)); ok || err == nil || len(in.All()) != 0 {
		t.Error("read inside a repository")
	}
}

// The targets are read whole while others write, and one forgotten meanwhile is gone.
func TestAgentTargetsReadWhileWritten(t *testing.T) {
	t.Parallel()
	a, p := newTargets(t)
	for n := range 8 {
		if err := a.Set(aTarget(n)); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for n := range 8 {
		mine := NewAgentTargets(p, NoRepo())
		wg.Go(func() {
			if err := mine.Set(aTarget(100 + n)); err != nil {
				t.Error(err)
			}
			if err := mine.Forget(changeID(n)); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			for range 50 {
				if len(NewAgentTargets(p, NoRepo()).All()) < 8 {
					t.Error("read as fewer than there are")
				}
			}
		})
	}
	wg.Wait()
	for n := range 8 {
		if _, ok, _ := a.Target(changeID(n)); ok {
			t.Errorf("%d is not forgotten", n)
		}
	}
	if n := len(a.All()); n != 8 {
		t.Errorf("%d targets, want 8", n)
	}
}

func TestAgentTargetsConcurrent(t *testing.T) {
	t.Parallel()
	_, p := newTargets(t)
	var wg sync.WaitGroup
	for n := range 8 {
		wg.Go(func() {
			if err := NewAgentTargets(p, NoRepo()).Set(aTarget(n)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := len(NewAgentTargets(p, NoRepo()).All()); n != 8 {
		t.Errorf("%d targets, want 8", n)
	}
}
