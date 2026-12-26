package tui

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Random ! and esc/H with the messages of the screens delivered late and out of order, and
// the change read otherwise meanwhile.

type waitsFuzz struct {
	v     *waitsView
	q     waitsReads
	rnd   *rand.Rand
	queue []tea.Cmd
	log   []string
}

// take puts what cmd brings back in the queue, to be delivered later.
func (f *waitsFuzz) take(cmd tea.Cmd) {
	if cmd != nil {
		f.queue = append(f.queue, cmd)
	}
}

func (f *waitsFuzz) deliver(i int) {
	cmd := f.queue[i]
	f.queue = slices.Delete(f.queue, i, i+1)
	// A write of a random key is refused by noWrites with a panic: it is dropped.
	msg := func() (msg tea.Msg) {
		defer func() {
			s := string(debug.Stack())
			if r := recover(); r != nil && !strings.Contains(s, "(*noWrites)") && !strings.Contains(s, "(*hereCross)") {
				panic(r)
			}
		}()
		return cmd()
	}()
	switch msg := msg.(type) {
	case nil, tea.QuitMsg:
		return
	case tea.BatchMsg:
		for _, c := range msg {
			f.take(c)
		}
		return
	}
	if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == cmdType {
		for n := range v.Len() {
			f.take(v.Index(n).Interface().(tea.Cmd))
		}
		return
	}
	if reflect.TypeOf(msg).PkgPath() == teaPkg {
		return
	}
	_, next := f.v.c.Update(msg)
	f.v.c.View()
	f.take(next)
}

func (f *waitsFuzz) drain() {
	for n := 0; len(f.queue) > 0 && n < 2000; n++ {
		f.deliver(0)
	}
}

func (f *waitsFuzz) press(k string) {
	f.log = append(f.log, k)
	_, cmd := f.v.c.Update(keyMsg(k))
	f.v.c.View()
	if f.v.c.inner != nil && f.v.c.inner.mo.prefix != "" {
		return // the first letter's timer
	}
	f.take(cmd)
}

// mutate is the change read otherwise from now on.
func (f *waitsFuzz) mutate() {
	what := f.rnd.IntN(5)
	f.log = append(f.log, fmt.Sprintf("mutate%d", what))
	f.q.write(waitsChange, func(c *fakeChange) {
		switch what {
		case 0:
			c.ov.Threads = nil
		case 1: // (waitsReads takes the first file of another range: one stays)
			c.diff.Files = c.diff.Files[:1]
		case 2:
			c.diff.Files = c.diff.Files[len(c.diff.Files)-1:]
		case 3:
			c.msgs = nil
		case 4:
			c.arts.Items = nil
		}
	})
}

// Keys that write nothing (noWrites panics on a write) and start no timer.
var waitsFuzzKeys = []string{
	"!", "!", "!", "!", "esc", "esc", "esc", "H", "H", "L",
	"1", "2", "3", "4", "5", "j", "j", "j", "k", "enter", "enter", "d", "d", "p", "f", "c", "a",
	"R", "n", "A", "h", "l", "tab", "ctrl+d", "ctrl+u", "G", "s", "w", "F", "}", "{", "?", "/", ":", "q", "@", "S", "z",
}

// ! again as soon as the screen is back, before anything of it is read, loses nothing: the
// next esc shows the screen as it was first.
func TestWaitsAgainBeforeRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		keys []string
	}{
		{"overview, down", []string{"j", "ctrl+d"}},
		{"comments", []string{"2", "j"}},
		{"diff, a line", []string{"d", "j", "j", "j", "j", "j"}},
		{"diff, another file", []string{"d", "n", "j", "j"}},
		{"preview", []string{"d", "n", "p", "j", "j"}},
		{"openspec, a file", []string{"4", "j", "j", "enter", "j", "j"}},
		{"thread", []string{"2", "j", "enter"}},
		{"title and body", []string{"c"}},
		{"artifacts", []string{"a", "j"}},
	} {
		for _, here := range []bool{false, true} {
			q := waitsQuery()
			if tc.name == "artifacts" {
				q.changes[0].ov.State, q.changes[0].ov.PRNumber = "published", 7
			}
			v := waitsCross(t, q, here, false)
			v.c.height = 18
			v.into(t)
			v.c.inner.syncNav()
			waitsKeys(v.c, tc.keys...)
			before := crossScreen(v.c)
			waitsKeys(v.c, "!")
			f := &waitsFuzz{v: v, q: q}
			f.press("esc")
			for v.c.inner == nil && len(f.queue) > 0 {
				f.deliver(0)
			}
			if v.c.inner == nil {
				t.Fatalf("%s: not back: %q", tc.name, v.c.status)
			}
			f.queue = nil // (nothing of it is read)
			waitsKeys(v.c, "!")
			v.onSec4(t)
			waitsKeys(v.c, "esc")
			if v.c.inner == nil {
				t.Fatalf("%s: not back the second time: %q", tc.name, v.c.status)
			}
			if after := crossScreen(v.c); after != before {
				t.Errorf("%s (here %v): before\n%s\nafter\n%s", tc.name, here, before, after)
			}
		}
	}
}

// The change gone from the store while section 4 was on show: esc and the keys after it
// break nothing, and no other change is shown.
func TestWaitsBackChangeGone(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]string{nil, {"d", "j", "j"}, {"2", "j", "enter"}, {"c"}, {"4"}, {"5"}, {"a"}, {"d", "n", "p"}} {
		for _, here := range []bool{false, true} {
			q := waitsQuery()
			q.changes[0].ov.State, q.changes[0].ov.PRNumber = "published", 7
			v := waitsCross(t, q, here, false)
			v.into(t)
			waitsKeys(v.c, keys...)
			waitsKeys(v.c, "!")
			q.mu.Lock()
			q.changes = q.changes[1:]
			q.version.Add(1)
			q.mu.Unlock()
			waitsKeys(v.c, "esc")
			waitsKeys(v.c, "j", "k", "d", "enter", "tab", "2", "3", "5", "1", "@")
			if v.c.inner != nil && v.c.inner.ov != nil {
				t.Errorf("%v (here %v): shows %q", keys, here, v.c.inner.ov.ID)
			}
			waitsKeys(v.c, "esc", "esc", "esc", "!")
		}
	}
}

// Random keys, the screens' messages late and out of order: nothing panics, every screen
// opened is closed once, and section 4's esc goes back to the change ! was pressed on.
func TestWaitsRandomKeys(t *testing.T) {
	t.Parallel()
	for seed := range uint64(100) {
		var f *waitsFuzz
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("seed %d: %v\nkeys %s\n%s", seed, r, strings.Join(f.log, " "), debug.Stack())
				}
			}()
			q := waitsQuery()
			if seed%4 < 2 {
				q.changes[0].ov.State, q.changes[0].ov.PRNumber = "published", 7
			}
			rnd := rand.New(rand.NewPCG(seed, 7))
			v := waitsCross(t, q, seed%2 == 0, false)
			f = &waitsFuzz{v: v, q: q, rnd: rnd}
			v.c.height = []int{10, 18, 40}[rnd.IntN(3)]
			v.into(t)
			for range 70 {
				switch n := rnd.IntN(100); {
				case n < 35 && len(f.queue) > 0:
					f.deliver(rnd.IntN(len(f.queue)))
				case n < 38:
					f.drain()
				case n == 38:
					f.mutate()
				case n == 39:
					v.err = errors.New("no such folder")
					f.log = append(f.log, "cannot-open")
				case n == 40:
					v.err = nil
				default:
					k := waitsFuzzKeys[rnd.IntN(len(waitsFuzzKeys))]
					c := v.c
					if (k == "esc" || k == "H") && c.inner == nil && c.onWaits() && c.way.line == "" && c.waits.back.at != nil &&
						!c.help && c.confirm == nil && !c.filtering && !c.dash.typing && c.wk == nil {
						want, name := c.waits.back.at.change, c.waits.back.repo
						f.press(k)
						if c.way.line != "" || c.inner != nil {
							f.drain()
							if c.inner != nil && c.inner.changeID != want {
								t.Fatalf("seed %d: back to %q of %s, want %q\nkeys %s", seed, c.inner.changeID, name, want, strings.Join(f.log, " "))
							}
						}
						continue
					}
					f.press(k)
				}
				if n := v.opened.Load() - v.closed.Load(); n < 0 || n > 1 {
					t.Fatalf("seed %d: opened %d, closed %d\nkeys %s", seed, v.opened.Load(), v.closed.Load(), strings.Join(f.log, " "))
				}
			}
			f.drain()
		}()
	}
}
