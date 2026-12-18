package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// On a short screen the field typed in and the error stay in sight (the notes and the rows
// far from the field go first).
func TestRefsBandShortScreen(t *testing.T) {
	t.Parallel()
	m := refsModel(t, func(c *fakeChange) {
		c.ov.Refs, c.ov.RefsBy = map[string]string{}, map[string]string{}
		for _, k := range []string{"a", "b", "c", "d", "e", "f", "g"} {
			c.ov.Refs[k], c.ov.RefsBy[k] = "v", "agent"
		}
	})
	m.height = 12
	// The new row's value alone: refused with the band open.
	refsKeys(m, "R", "shift+tab", "x", "enter")
	s := screenOf(m)
	for _, w := range []string{"新しい行", "キーを入れてください"} {
		if !strings.Contains(s, w) {
			t.Errorf("a short screen lacks %q:\n%s", w, s)
		}
	}
}

// refsKeys presses keys on m and runs the writes they start (the band's save), as Bubble
// Tea would.
func refsKeys(m *Model, keys ...string) {
	for _, k := range keys {
		refsSend(m, keyMsg(k))
	}
}

// refsSend sends msg to m and runs what it gives back, the write's message included.
func refsSend(m *Model, msg tea.Msg) {
	_, cmd := m.Update(msg)
	if cmd == nil {
		return
	}
	// Only the band's write is run (the reads it starts again are left out: the tests
	// read the fake).
	if out, ok := cmd().(trackedMsg); ok {
		m.Update(out)
	}
}

// refsOf is the fake change's references as written.
func refsOf(t *testing.T, m *Model) review.Refs {
	t.Helper()
	q := m.opt.Review.(*fakeReview).q
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(m.changeID)
	if err != nil {
		t.Fatal(err)
	}
	return c.change().Refs
}

// calls is how many times the band wrote.
func calls(m *Model) int {
	q := m.opt.Review.(*fakeReview).q
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.refsCalls
}

// threeRefs is a change with an agent's value, the user's value and a key the user cleared.
func threeRefs(c *fakeChange) {
	c.ov.Refs = map[string]string{"asana": "https://x/2", "prj": "prj-sec"}
	c.ov.RefsBy = map[string]string{"asana": "agent", "prj": "user", "jira": "user"}
}

func refsOpen(m *Model) bool { return onTop[*refsView](m) }

// R opens the band; changing a value and saving writes that row only, as the user's.
func TestRefsBandSavesTheRowChanged(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R")
	if !refsOpen(m) {
		t.Fatal("R did not open the band")
	}
	s := screenOf(m)
	for _, w := range []string{"参照 (↑↓・Tab で移る", "asana", "エージェント", "あなたが空にした", "新しい行"} {
		if !strings.Contains(s, w) {
			t.Errorf("band lacks %q:\n%s", w, s)
		}
	}
	// asana is the first field: its value emptied and typed again.
	refsKeys(m, "ctrl+u", "n", "e", "w")
	refsKeys(m, "enter")
	if refsOpen(m) {
		t.Fatalf("the band stayed open: %s", screenOf(m))
	}
	got := refsOf(t, m)
	if x, _ := got.Get("asana"); x.Value != "new" || x.By != actor.KindUser {
		t.Errorf("asana %+v", x)
	}
	if x, _ := got.Get("prj"); x.Value != "prj-sec" || x.By != actor.KindUser {
		t.Errorf("prj %+v", x)
	}
	if x, ok := got.Get("jira"); !ok || x.Value != "" {
		t.Errorf("jira %+v", x)
	}
	if !strings.Contains(m.status, "参照を保存しました") {
		t.Errorf("status %q", m.status)
	}
}

// Opening and closing, or saving without a change, writes nothing.
func TestRefsBandWritesNothingUnchanged(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]string{{"R", "esc"}, {"R", "enter"}, {"R", "x", "backspace", "enter"}, {"R", "ctrl+d", "ctrl+d", "enter"}} {
		m := refsModel(t, threeRefs)
		refsKeys(m, keys...)
		if n := calls(m); n != 0 {
			t.Errorf("%v wrote %d times", keys, n)
		}
		if refsOpen(m) {
			t.Errorf("%v left the band open", keys)
		}
	}
}

// Emptying a value and saving leaves the key cleared by the user (an agent may not put it).
func TestRefsBandEmptyValueClears(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R", "ctrl+u", "enter")
	x, ok := refsOf(t, m).Get("asana")
	if !ok || x.Value != "" || x.By != actor.KindUser {
		t.Fatalf("asana %+v %v", x, ok)
	}
	if _, err := review.PlanRefs(refsOf(t, m), actor.KindAgent, review.RefsInput{{Key: "asana", Op: review.RefSet, Value: "v"}}); err == nil {
		t.Error("an agent put a key the user cleared")
	}
}

// ctrl+d deletes a row (an agent may put it then); again undoes it.
func TestRefsBandForget(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	// asana, jira, prj: jira is the second field.
	refsKeys(m, "R", "tab", "ctrl+d")
	if s := screenOf(m); !strings.Contains(s, "消す") {
		t.Errorf("no mark of deleting:\n%s", s)
	}
	refsKeys(m, "enter")
	got := refsOf(t, m)
	if _, ok := got.Get("jira"); ok {
		t.Fatalf("jira kept: %+v", got)
	}
	if _, err := review.PlanRefs(got, actor.KindAgent, review.RefsInput{{Key: "jira", Op: review.RefSet, Value: "J-1"}}); err != nil {
		t.Errorf("an agent may not put jira after deleting: %v", err)
	}
}

// The new row: a key alone makes a key cleared by the user; a value alone and a key there
// already are refused with the band open; a key and a value put it.
func TestRefsBandNewRow(t *testing.T) {
	t.Parallel()
	// asana, jira, prj, then the new key (4th field) and value (5th).
	toKey := []string{"R", "tab", "tab", "tab"}
	t.Run("key alone", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, append(toKey, "d", "e", "s", "k", "enter")...)
		if x, ok := refsOf(t, m).Get("desk"); !ok || x.Value != "" || x.By != actor.KindUser {
			t.Errorf("desk %+v %v", x, ok)
		}
	})
	t.Run("key and value", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, append(toKey, "d", "tab", "v", "1", "enter")...)
		if x, _ := refsOf(t, m).Get("d"); x.Value != "v1" || x.By != actor.KindUser {
			t.Errorf("d %+v", x)
		}
	})
	for _, tc := range []struct {
		name string
		keys []string
		want string
	}{
		{"value alone", append(append([]string{}, toKey...), "tab", "v", "enter"), "キーを入れてください"},
		{"same key", append(append([]string{}, toKey...), "p", "r", "j", "enter"), "同じキーがあります"},
		{"bad key", append(append([]string{}, toKey...), "1", "a", "enter"), i18n.Message(i18n.Ja, review.ErrBadRefKey)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := refsModel(t, threeRefs)
			refsKeys(m, tc.keys...)
			if !refsOpen(m) {
				t.Fatal("the band closed")
			}
			if s := screenOf(m); !strings.Contains(s, tc.want) {
				t.Errorf("no %q:\n%s", tc.want, s)
			}
			if x, ok := refsOf(t, m).Get("asana"); !ok || x.Value != "https://x/2" {
				t.Errorf("asana changed: %+v", x)
			}
		})
	}
}

// Eight rows (the cleared ones counted) leave no new row.
func TestRefsBandEightRows(t *testing.T) {
	t.Parallel()
	m := refsModel(t, func(c *fakeChange) {
		c.ov.Refs, c.ov.RefsBy = map[string]string{}, map[string]string{}
		for _, k := range []string{"a", "b", "c", "d", "e", "f", "g"} {
			c.ov.Refs[k], c.ov.RefsBy[k] = "v", "agent"
		}
		c.ov.RefsBy["h"] = "user" // cleared
	})
	refsKeys(m, "R")
	if s := screenOf(m); strings.Contains(s, "新しい行") {
		t.Errorf("a new row with 8 rows:\n%s", s)
	}
	// 8 fields: tab 8 times comes back to the first.
	refsKeys(m, strings.Split(strings.Repeat("tab,", 8)+"x", ",")...)
	refsKeys(m, "enter")
	if x, _ := refsOf(t, m).Get("a"); x.Value != "vx" {
		t.Errorf("a %+v", x)
	}
}

// ctrl+s does nothing on the band.
func TestRefsBandCtrlS(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R", "ctrl+s")
	if !refsOpen(m) || calls(m) != 0 {
		t.Errorf("ctrl+s: open %v, calls %d", refsOpen(m), calls(m))
	}
	if v, _ := topAs[*refsView](m); v.rows[0].value != "https://x/2" {
		t.Errorf("value %q", v.rows[0].value)
	}
}

// q, y, ? and R are typed in a value (the help does not open); a key's field takes its
// characters only.
func TestRefsBandTypesKeysOfScreens(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R", "ctrl+u", "q", "y", "?", "R", " ", "あ")
	if m.help || !refsOpen(m) {
		t.Fatalf("help %v, open %v", m.help, refsOpen(m))
	}
	v, _ := topAs[*refsView](m)
	if v.rows[0].value != "qy?R" {
		t.Errorf("value %q", v.rows[0].value)
	}
	refsKeys(m, "tab", "tab", "tab", "q", "?", "R", "Y", "-", "_", "1")
	if v.newKey != "q-_1" {
		t.Errorf("key %q", v.newKey)
	}
}

// A paste drops the spaces and line breaks around it; a character the field cannot take
// refuses all of it, the field unchanged.
func TestRefsBandPaste(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, paste string
		newKey      bool
		want        string
		refused     bool
	}{
		{name: "url", paste: "https://app.asana.com/0/1/2?a=b&c#d", want: "https://app.asana.com/0/1/2?a=b&c#d"},
		{name: "line breaks around", paste: "\n  prj-x \r\n", want: "prj-x"},
		{name: "space inside", paste: "a b", refused: true},
		{name: "esc", paste: "a\x1b[31mb", refused: true},
		{name: "full width", paste: "あ", refused: true},
		{name: "line break inside", paste: "a\nb", refused: true},
		{name: "upper key", paste: "Prj", newKey: true, refused: true},
		{name: "key", paste: " prj_2 ", newKey: true, want: "prj_2"},
		{name: "too long", paste: strings.Repeat("x", 201), refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := refsModel(t, threeRefs)
			refsKeys(m, "R", "ctrl+u")
			if tc.newKey {
				refsKeys(m, "tab", "tab", "tab")
			}
			refsSend(m, tea.PasteMsg{Content: tc.paste})
			v, _ := topAs[*refsView](m)
			got := v.rows[0].value
			if tc.newKey {
				got = v.newKey
			}
			if tc.refused {
				if got != "" || v.err == "" {
					t.Errorf("not refused: %q err %q", got, v.err)
				}
				return
			}
			if got != tc.want || v.err != "" {
				t.Errorf("%q err %q", got, v.err)
			}
		})
	}
}

// Another person's PR's change and a closed change open the band too.
func TestRefsBandAnyChange(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(c *fakeChange){
		"theirs": func(c *fakeChange) { c.ov.Role = string(review.RoleTheirs) },
		"closed": func(c *fakeChange) { c.ov.State = string(review.StateClosed) },
	} {
		t.Run(name, func(t *testing.T) {
			m := refsModel(t, set)
			// No rows: the new key is the first field.
			refsKeys(m, "R", "k", "tab", "v", "enter")
			if x, _ := refsOf(t, m).Get("k"); x.Value != "v" {
				t.Errorf("k %+v (status %q)", x, m.status)
			}
		})
	}
}

// An error of the write stays under the band, which stays open.
func TestRefsBandWriteError(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R")
	// The references change behind the band: an agent puts a key, the user's band adds
	// the same key alone -- the plan is the user's, so the fake writes; check the other
	// error, ErrTooManyRefs, with rows filled meanwhile.
	q := m.opt.Review.(*fakeReview).q
	q.mu.Lock()
	c, _ := q.find(m.changeID)
	ch := c.change()
	for _, k := range []string{"b1", "b2", "b3", "b4", "b5"} {
		ch.Refs = append(ch.Refs, review.Ref{Key: k, Value: "v", By: actor.KindAgent})
	}
	ch.Refs = review.RefsOf(ch.Refs)
	q.mu.Unlock()
	refsKeys(m, "tab", "tab", "tab", "z", "enter")
	if !refsOpen(m) {
		t.Fatal("the band closed")
	}
	if s := screenOf(m); !strings.Contains(s, "8 つまで") {
		t.Errorf("no error:\n%s", s)
	}
}

// The overview's keys work as before with the band closed.
func TestRefsBandLeavesOverviewKeys(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R", "esc", "?")
	if !m.help {
		t.Error("? did not open the help after the band")
	}
	if s := screenOf(m); !strings.Contains(s, "R 参照 (外のキーと値)") {
		t.Errorf("the help lacks R:\n%s", s)
	}
}
