package approvalkey

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// The layout's file (openspec/changes/archive/2026-12-23-overview-split design.md 3 章).

func layoutPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "yugao", TUILayoutFile)
}

// layoutFile puts body in the layout's file with the permissions perm.
func layoutFile(t *testing.T, body string, perm os.FileMode) string {
	t.Helper()
	p := layoutPath(t)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, perm); err != nil {
		t.Fatal(err)
	}
	return p
}

func setLeft(t *testing.T, l *TUILayout, pct int) {
	t.Helper()
	l.SetOverviewLeft(pct)
	if err := l.Save(); err != nil {
		t.Fatal(err)
	}
}

func TestTUILayoutKept(t *testing.T) {
	t.Parallel()
	p := layoutPath(t)
	l := NewTUILayout(p, nil)
	if got := l.OverviewLeft(); got != 40 {
		t.Fatalf("no file: %d", got)
	}
	if err := l.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("written with nothing set: %v", err)
	}
	setLeft(t, l, 55)
	b, err := os.ReadFile(p)
	if err != nil || string(b) != `{"version":1,"overview_left":55}` {
		t.Fatalf("%s %v", b, err)
	}
	if fi, _ := os.Lstat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("file %v", fi.Mode())
	}
	if got := NewTUILayout(p, nil).OverviewLeft(); got != 55 {
		t.Errorf("read again: %d", got)
	}
	for _, bad := range []int{0, 15, 85, 52, -5} {
		if l.SetOverviewLeft(bad); l.OverviewLeft() != 55 {
			t.Errorf("%d was taken", bad)
		}
	}
	if es, _ := os.ReadDir(filepath.Dir(p)); len(es) != 1 {
		t.Errorf("left in the folder: %v", es)
	}
}

// What cannot be used is the default, and the next change writes the file anew.
func TestTUILayoutBrokenFile(t *testing.T) {
	t.Parallel()
	const good = `{"version":1,"overview_left":55}`
	for name, tc := range map[string]struct {
		body string
		perm os.FileMode
	}{
		"empty":          {"", 0o600},
		"not json":       {"{", 0o600},
		"after it":       {good + "x", 0o600},
		"version":        {`{"version":2,"overview_left":55}`, 0o600},
		"no version":     {`{"overview_left":55}`, 0o600},
		"no number":      {`{"version":1}`, 0o600},
		"large":          {`{"version":1,"overview_left":500}`, 0o600},
		"huge":           {`{"version":1,"overview_left":99999999999999999999}`, 0o600},
		"negative":       {`{"version":1,"overview_left":-40}`, 0o600},
		"between":        {`{"version":1,"overview_left":52}`, 0o600},
		"words":          {`{"version":1,"overview_left":"55"}`, 0o600},
		"too large":      {good + strings.Repeat(" ", 4<<10), 0o600},
		"others read":    {good, 0o644},
		"others write":   {good, 0o622},
		"the group's to": {good, 0o660},
	} {
		t.Run(name, func(t *testing.T) {
			p := layoutFile(t, tc.body, tc.perm)
			l := NewTUILayout(p, nil)
			if got := l.OverviewLeft(); got != 40 {
				t.Fatalf("used: %d", got)
			}
			setLeft(t, l, 60)
			if got := NewTUILayout(p, nil).OverviewLeft(); got != 60 {
				t.Errorf("not written anew: %d", got)
			}
		})
	}
	if got := NewTUILayout(layoutFile(t, good+strings.Repeat(" ", 4<<10-len(good)), 0o600), nil).OverviewLeft(); got != 55 {
		t.Errorf("4 KiB: %d", got)
	}
}

// Where it may not write it does not, says why once with no whole path, and the number
// holds in memory.
func TestTUILayoutRefuses(t *testing.T) {
	t.Parallel()
	const kept = `{"version":1,"overview_left":70}`
	other := func(t *testing.T) string {
		p := filepath.Join(t.TempDir(), "other.json")
		if err := os.WriteFile(p, []byte(kept), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for name, tc := range map[string]struct {
		make func(t *testing.T) (path, untouched string)
		uid  int // added to the user's
	}{
		"link": {make: func(t *testing.T) (string, string) {
			o, p := other(t), layoutFile(t, "", 0o600)
			if err := errors.Join(os.Remove(p), os.Symlink(o, p)); err != nil {
				t.Fatal(err)
			}
			return p, o
		}},
		"link to nothing": {make: func(t *testing.T) (string, string) {
			p := layoutFile(t, "", 0o600)
			if err := errors.Join(os.Remove(p), os.Symlink(filepath.Join(t.TempDir(), "none"), p)); err != nil {
				t.Fatal(err)
			}
			return p, ""
		}},
		"linked folder": {make: func(t *testing.T) (string, string) {
			o := layoutFile(t, kept, 0o600)
			dir := filepath.Join(t.TempDir(), "yugao")
			if err := os.Symlink(filepath.Dir(o), dir); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(dir, TUILayoutFile), o
		}},
		"folder others write": {make: func(t *testing.T) (string, string) {
			p := layoutFile(t, kept, 0o600)
			if err := os.Chmod(filepath.Dir(p), 0o777); err != nil {
				t.Fatal(err)
			}
			return p, p
		}},
		"a folder": {make: func(t *testing.T) (string, string) {
			p := layoutPath(t)
			if err := os.MkdirAll(p, 0o700); err != nil {
				t.Fatal(err)
			}
			return p, ""
		}},
		"FIFO": {make: func(t *testing.T) (string, string) {
			p := layoutFile(t, "", 0o600)
			if err := errors.Join(os.Remove(p), mkfifo(p)); err != nil {
				t.Skip(err)
			}
			return p, ""
		}},
		"another user's": {uid: 1, make: func(t *testing.T) (string, string) {
			p := layoutFile(t, kept, 0o600)
			return p, p
		}},
	} {
		t.Run(name, func(t *testing.T) {
			p, untouched := tc.make(t)
			before, _ := os.Lstat(p)
			l := &TUILayout{path: p, uid: os.Getuid() + tc.uid}
			read := make(chan tuiLayout, 1)
			go func() { got, _ := l.read(); read <- got }()
			select {
			case l.now = <-read:
			case <-time.After(10 * time.Second):
				t.Fatal("the read hangs")
			}
			if l.OverviewLeft() != 40 {
				t.Fatalf("used: %d", l.OverviewLeft())
			}
			l.SetOverviewLeft(55)
			err := l.Save()
			if err == nil {
				t.Fatal("written")
			}
			for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
				if s := i18n.Message(lang, err); strings.Contains(s, filepath.Dir(filepath.Dir(p))) {
					t.Errorf("the whole path: %q", s)
				}
			}
			if err := l.Save(); err != nil {
				t.Errorf("said twice: %v", err)
			}
			if l.OverviewLeft() != 55 {
				t.Error("not held in memory")
			}
			if after, _ := os.Lstat(p); after.Mode() != before.Mode() {
				t.Errorf("%v became %v", before.Mode(), after.Mode())
			}
			if untouched != "" {
				if b, _ := os.ReadFile(untouched); string(b) != kept {
					t.Errorf("written over: %s", b)
				}
			}
		})
	}
	t.Run("no folder made", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "yugao"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		l := NewTUILayout(filepath.Join(dir, "yugao", TUILayoutFile), nil)
		l.SetOverviewLeft(55)
		if err := l.Save(); err == nil || strings.Contains(err.Error(), dir) {
			t.Errorf("%v", err)
		}
	})
	t.Run("no place", func(t *testing.T) {
		why := errors.New("no home")
		l := NewTUILayout(TUILayoutFile, why)
		l.SetOverviewLeft(55)
		if err := l.Save(); !errors.Is(err, why) || l.OverviewLeft() != 55 {
			t.Errorf("%v, %d", err, l.OverviewLeft())
		}
	})
}

// Once the place is good, what failed is written by the next Save.
func TestTUILayoutTriesAgain(t *testing.T) {
	t.Parallel()
	p := layoutFile(t, "", 0o600)
	os.Chmod(filepath.Dir(p), 0o777)
	l := NewTUILayout(p, nil)
	l.SetOverviewLeft(55)
	if l.Save() == nil {
		t.Fatal("written")
	}
	os.Chmod(filepath.Dir(p), 0o700)
	if err := l.Save(); err != nil {
		t.Fatal(err)
	}
	if got := NewTUILayout(p, nil).OverviewLeft(); got != 55 {
		t.Errorf("%d", got)
	}
}

// Keys pressed fast: whatever order the writes run in, the last number is the file's.
func TestTUILayoutLastWins(t *testing.T) {
	t.Parallel()
	p := layoutPath(t)
	l := NewTUILayout(p, nil)
	for range 20 {
		var wg sync.WaitGroup
		for _, pct := range []int{45, 50, 55, 60, 65, 70} {
			l.SetOverviewLeft(pct)
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := l.Save(); err != nil {
					t.Error(err)
				}
				l.OverviewLeft()
			}()
		}
		wg.Wait()
		if got := NewTUILayout(p, nil).OverviewLeft(); got != 70 {
			t.Fatalf("%d", got)
		}
	}
}

// Two TUIs: the last write stays, and the one not touched writes nothing on closing.
func TestTUILayoutTwoTUIs(t *testing.T) {
	t.Parallel()
	p := layoutPath(t)
	a, b := NewTUILayout(p, nil), NewTUILayout(p, nil)
	setLeft(t, a, 55)
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	if got := NewTUILayout(p, nil).OverviewLeft(); got != 55 || b.OverviewLeft() != 40 {
		t.Fatalf("file %d, the other %d", got, b.OverviewLeft())
	}
	setLeft(t, b, 30)
	if err := a.Save(); err != nil { // (written already)
		t.Fatal(err)
	}
	if got := NewTUILayout(p, nil).OverviewLeft(); got != 30 {
		t.Errorf("file %d", got)
	}
}
