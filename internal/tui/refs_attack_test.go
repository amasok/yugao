package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// refsPress sends the keys the shared keyMsg does not know (up, down, shift+tab) as well.
func refsPress(m *Model, keys ...string) {
	for _, k := range keys {
		switch k {
		case "up":
			refsSend(m, tea.KeyPressMsg{Code: tea.KeyUp})
		case "down":
			refsSend(m, tea.KeyPressMsg{Code: tea.KeyDown})
		case "shift+tab":
			refsSend(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		default:
			refsSend(m, keyMsg(k))
		}
	}
}

func refsBand(t *testing.T, m *Model) *refsView {
	t.Helper()
	v, ok := topAs[*refsView](m)
	if !ok {
		t.Fatal("the band is not on top")
	}
	return v
}

// agentRefs is a change with two agent values and one of the user's.
func agentRefs(c *fakeChange) {
	c.ov.Refs = map[string]string{"asana": "A", "prj": "P", "zed": "Z"}
	c.ov.RefsBy = map[string]string{"asana": "agent", "prj": "agent", "zed": "user"}
}

// A paste a field cannot take is refused whole, the field and its earlier text unchanged.
func TestRefsAttackPasteRefusals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, paste string
		newKey      bool
	}{
		{name: "nul", paste: "a\x00b"},
		{name: "esc csi", paste: "\x1b[2Jx"},
		{name: "bidi override", paste: "a‮b"},
		{name: "bidi isolate", paste: "a⁦b"},
		{name: "zero width space", paste: "a​b"},
		{name: "bom", paste: "\xef\xbb\xbfab"},
		{name: "tag char", paste: "a\U000e0041"},
		{name: "full width", paste: "ａｂｃ"},
		{name: "full width space", paste: "a　b"},
		{name: "tab inside", paste: "a\tb"},
		{name: "c1 control", paste: "a\u009bb"},
		{name: "del", paste: "a\x7fb"},
		{name: "nbsp around", paste: " ab"},
		{name: "201 chars", paste: strings.Repeat("x", 201)},
		{name: "key upper", paste: "Abc", newKey: true},
		{name: "key symbol", paste: "a.b", newKey: true},
		{name: "key slash", paste: "a/b", newKey: true},
		{name: "key 33 chars", paste: strings.Repeat("k", 33), newKey: true},
		{name: "key space inside", paste: "a b", newKey: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := refsModel(t, threeRefs)
			refsKeys(m, "R", "ctrl+u", "o", "k")
			if tc.newKey {
				refsKeys(m, "tab", "tab", "tab", "a")
			}
			v := refsBand(t, m)
			before := *v.text()
			refsSend(m, tea.PasteMsg{Content: tc.paste})
			if after := *v.text(); after != before {
				t.Errorf("the field changed: %q -> %q", before, after)
			}
			if v.err == "" {
				t.Error("no error shown")
			}
			// Nothing was written either.
			if n := calls(m); n != 0 {
				t.Errorf("wrote %d times", n)
			}
		})
	}
}

// The edges of the length: 200 in a value and 32 in a key go, one more does not.
func TestRefsAttackPasteLengthEdges(t *testing.T) {
	t.Parallel()
	t.Run("value 200", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, "R", "ctrl+u")
		refsSend(m, tea.PasteMsg{Content: strings.Repeat("x", 200)})
		v := refsBand(t, m)
		if len(v.rows[0].value) != 200 || v.err != "" {
			t.Fatalf("len %d err %q", len(v.rows[0].value), v.err)
		}
		// One more typed or pasted is refused.
		refsKeys(m, "y")
		refsSend(m, tea.PasteMsg{Content: "y"})
		if len(v.rows[0].value) != 200 || v.err == "" {
			t.Errorf("len %d err %q", len(v.rows[0].value), v.err)
		}
		refsKeys(m, "enter")
		if x, _ := refsOf(t, m).Get("asana"); len(x.Value) != 200 {
			t.Errorf("saved len %d", len(x.Value))
		}
	})
	t.Run("paste on top of text", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, "R", "ctrl+u")
		refsSend(m, tea.PasteMsg{Content: strings.Repeat("x", 199)})
		refsSend(m, tea.PasteMsg{Content: "yy"})
		v := refsBand(t, m)
		if len(v.rows[0].value) != 199 || v.err == "" {
			t.Errorf("len %d err %q", len(v.rows[0].value), v.err)
		}
	})
	t.Run("key 32", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, "R", "tab", "tab", "tab")
		refsSend(m, tea.PasteMsg{Content: strings.Repeat("k", 32)})
		v := refsBand(t, m)
		if len(v.newKey) != 32 || v.err != "" {
			t.Fatalf("len %d err %q", len(v.newKey), v.err)
		}
		refsKeys(m, "k")
		if len(v.newKey) != 32 {
			t.Errorf("a 33rd was typed: %d", len(v.newKey))
		}
		refsKeys(m, "enter")
		if _, ok := refsOf(t, m).Get(strings.Repeat("k", 32)); !ok {
			t.Error("the 32 character key was not saved")
		}
	})
}

// A good paste after a refused one clears the error; trimmed whitespace alone does nothing.
func TestRefsAttackPasteRecovers(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R", "ctrl+u")
	refsSend(m, tea.PasteMsg{Content: "a b"})
	v := refsBand(t, m)
	if v.err == "" {
		t.Fatal("no error")
	}
	refsSend(m, tea.PasteMsg{Content: " \r\n\t "})
	if v.rows[0].value != "" {
		t.Errorf("value %q", v.rows[0].value)
	}
	refsSend(m, tea.PasteMsg{Content: "\n ok \n"})
	if v.rows[0].value != "ok" || v.err != "" {
		t.Errorf("value %q err %q", v.rows[0].value, v.err)
	}
}

// A paste outside the band does not reach it (the overview takes none), and a paste in a
// row being deleted brings it back.
func TestRefsAttackPasteUndoesForget(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R", "ctrl+d")
	v := refsBand(t, m)
	if !v.rows[0].forget {
		t.Fatal("not marked")
	}
	refsSend(m, tea.PasteMsg{Content: "z"})
	if v.rows[0].forget {
		t.Error("still deleted after a paste")
	}
	refsKeys(m, "enter")
	if x, ok := refsOf(t, m).Get("asana"); !ok || !strings.HasSuffix(x.Value, "z") {
		t.Errorf("asana %+v %v", x, ok)
	}
}

// Typing: the key's field takes a-z 0-9 _ - only, to 32; the value's printable ASCII
// without a space, to 200; multi-rune text and controls are not taken.
func TestRefsAttackTyping(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R", "tab", "tab", "tab")
	for _, k := range []string{"A", "Z", ".", "/", " ", "あ", "!", "@", "~"} {
		refsKeys(m, k)
	}
	refsSend(m, tea.KeyPressMsg{Code: 'a', Text: "ab"}) // two characters, one of them fine
	refsSend(m, tea.KeyPressMsg{Code: 'a', Text: "a\x1b"})
	if v, ok := topAs[*refsView](m); ok && v.newKey != "ab" {
		t.Errorf("key %q", v.newKey)
	}
}

func TestRefsAttackTypingValue(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R", "ctrl+u")
	for _, k := range []string{"!", "~", "A", "z", "0", "\\", "\"", " ", "\t", "あ", "é"} {
		refsSend(m, tea.KeyPressMsg{Code: []rune(k)[0], Text: k})
	}
	v := refsBand(t, m)
	if v.rows[0].value != "!~Az0\\\"" {
		t.Errorf("value %q", v.rows[0].value)
	}
	// Up to 200 and no more.
	for i := 0; i < 300; i++ {
		refsKeys(m, "x")
	}
	if len(v.rows[0].value) != 200 {
		t.Errorf("len %d", len(v.rows[0].value))
	}
	// A backspace makes room again.
	refsKeys(m, "backspace", "y")
	if len(v.rows[0].value) != 200 || !strings.HasSuffix(v.rows[0].value, "y") {
		t.Errorf("value tail %q len %d", v.rows[0].value[len(v.rows[0].value)-3:], len(v.rows[0].value))
	}
	// Many backspaces on an empty field are harmless.
	refsKeys(m, "ctrl+u", "backspace", "backspace")
	if v.rows[0].value != "" {
		t.Errorf("value %q", v.rows[0].value)
	}
}

// The movement wraps both ways, with and without the new row.
func TestRefsAttackMovement(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs) // 3 rows + key + value = 5 fields
	refsPress(m, "R")
	v := refsBand(t, m)
	refsPress(m, "up")
	if v.field != 4 {
		t.Errorf("up from 0: %d", v.field)
	}
	refsPress(m, "down")
	if v.field != 0 {
		t.Errorf("down from 4: %d", v.field)
	}
	refsPress(m, "shift+tab", "shift+tab")
	if v.field != 3 {
		t.Errorf("shift+tab x2: %d", v.field)
	}
	for i := 0; i < 5; i++ {
		refsPress(m, "tab")
	}
	if v.field != 3 {
		t.Errorf("5 tabs: %d", v.field)
	}
}

// Only the rows changed are written: an agent's row left alone stays the agent's.
func TestRefsAttackOnlyChangedRows(t *testing.T) {
	t.Parallel()
	m := refsModel(t, agentRefs)
	// asana, prj, zed.
	refsKeys(m, "R", "tab", "tab", "ctrl+u", "n", "e", "w", "enter") // only zed
	got := refsOf(t, m)
	if x, _ := got.Get("zed"); x.Value != "new" || x.By != actor.KindUser {
		t.Errorf("zed %+v", x)
	}
	for _, k := range []string{"asana", "prj"} {
		if x, _ := got.Get(k); x.By != actor.KindAgent {
			t.Errorf("%s was taken over: %+v", k, x)
		}
	}
}

// What the band built as the input, without writing.
func TestRefsAttackInput(t *testing.T) {
	t.Parallel()
	m := refsModel(t, agentRefs)
	refsKeys(m, "R")
	v := refsBand(t, m)
	if in, _, ok := v.input(); !ok || len(in) != 0 {
		t.Fatalf("untouched: %v %v", in, ok)
	}
	v.rows[0].value = "A2"
	v.rows[1].value = ""
	v.rows[2].forget = true
	v.newKey, v.newVal = "nk", "nv"
	in, _, ok := v.input()
	if !ok || len(in) != 4 {
		t.Fatalf("input %v %v", in, ok)
	}
	want := []review.RefEdit{
		{Key: "asana", Op: review.RefSet, Value: "A2"},
		{Key: "prj", Op: review.RefUnset},
		{Key: "zed", Op: review.RefForget},
		{Key: "nk", Op: review.RefSet, Value: "nv"},
	}
	for i := range want {
		if in[i] != want[i] {
			t.Errorf("edit %d: %+v, want %+v", i, in[i], want[i])
		}
	}
}

// ctrl+d then typing in the same row cancels the deleting; ctrl+d on the new row's fields
// does nothing; ctrl+d and typing in another row keep the deleting.
func TestRefsAttackForgetCombos(t *testing.T) {
	t.Parallel()
	t.Run("then edit", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, "R", "ctrl+d", "x", "enter")
		got := refsOf(t, m)
		if x, ok := got.Get("asana"); !ok || !strings.HasSuffix(x.Value, "x") {
			t.Errorf("asana %+v %v", x, ok)
		}
	})
	t.Run("then backspace", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, "R", "ctrl+d", "backspace", "enter")
		if x, ok := refsOf(t, m).Get("asana"); !ok || x.Value != "https://x/" {
			t.Errorf("asana %+v %v", x, ok)
		}
	})
	t.Run("then ctrl+u", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, "R", "ctrl+d", "ctrl+u", "enter")
		if x, ok := refsOf(t, m).Get("asana"); !ok || x.Value != "" || x.By != actor.KindUser {
			t.Errorf("asana %+v %v", x, ok)
		}
	})
	t.Run("other row edited", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, "R", "ctrl+d", "tab", "tab", "z", "enter")
		got := refsOf(t, m)
		if _, ok := got.Get("asana"); ok {
			t.Error("asana kept")
		}
		if x, _ := got.Get("prj"); !strings.HasSuffix(x.Value, "z") {
			t.Errorf("prj %+v", x)
		}
	})
	t.Run("on the new row", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, "R", "tab", "tab", "tab", "ctrl+d", "tab", "ctrl+d", "enter")
		if n := calls(m); n != 0 {
			t.Errorf("wrote %d times", n)
		}
	})
	t.Run("all rows deleted", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, "R", "ctrl+d", "tab", "ctrl+d", "tab", "ctrl+d", "enter")
		if got := refsOf(t, m); len(got) != 0 {
			t.Errorf("left %+v", got)
		}
	})
	t.Run("delete and add the same key", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		// jira is the 2nd row: deleted, and its key put in the new row.
		refsKeys(m, "R", "tab", "ctrl+d", "tab", "tab", "j", "i", "r", "a", "enter")
		if !refsOpen(m) || calls(m) != 0 {
			t.Errorf("open %v calls %d", refsOpen(m), calls(m))
		}
	})
}

// The new row.
func TestRefsAttackNewRow(t *testing.T) {
	t.Parallel()
	toKey := []string{"R", "tab", "tab", "tab"}
	t.Run("value then key typed later", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, append(append([]string{}, toKey...), "tab", "v", "enter")...)
		if !refsOpen(m) || calls(m) != 0 {
			t.Fatalf("open %v calls %d", refsOpen(m), calls(m))
		}
		refsPress(m, "shift+tab", "k", "enter")
		if x, _ := refsOf(t, m).Get("k"); x.Value != "v" {
			t.Errorf("k %+v", x)
		}
	})
	t.Run("error goes when typing", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, append(append([]string{}, toKey...), "tab", "v", "enter")...)
		v := refsBand(t, m)
		if v.err == "" {
			t.Fatal("no error")
		}
		refsKeys(m, "x")
		if v.err != "" {
			t.Errorf("error stayed: %q", v.err)
		}
	})
	t.Run("same key as cleared row", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, append(append([]string{}, toKey...), "j", "i", "r", "a", "enter")...)
		if s := screenOf(m); !strings.Contains(s, "同じキーがあります") {
			t.Errorf("no error:\n%s", s)
		}
		if calls(m) != 0 {
			t.Error("wrote")
		}
	})
	t.Run("value alone does not drop other edits", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, "R", "x")
		refsKeys(m, "tab", "tab", "tab", "tab", "v", "enter")
		if calls(m) != 0 {
			t.Error("wrote")
		}
		v := refsBand(t, m)
		if !strings.HasSuffix(v.rows[0].value, "x") || v.newVal != "v" {
			t.Errorf("rows[0] %q newVal %q", v.rows[0].value, v.newVal)
		}
	})
	t.Run("new row with edits writes both", func(t *testing.T) {
		m := refsModel(t, threeRefs)
		refsKeys(m, "R", "ctrl+u", "q", "tab", "tab", "tab", "n", "tab", "m", "enter")
		got := refsOf(t, m)
		if x, _ := got.Get("asana"); x.Value != "q" {
			t.Errorf("asana %+v", x)
		}
		if x, _ := got.Get("n"); x.Value != "m" {
			t.Errorf("n %+v", x)
		}
		if calls(m) != 1 {
			t.Errorf("%d writes, want 1", calls(m))
		}
	})
}

// Eight rows: no new row, movement over 8 fields, ctrl+d frees nothing in the band, and
// the value field of the last row is not taken for the new value.
func TestRefsAttackEightRows(t *testing.T) {
	t.Parallel()
	m := refsModel(t, func(c *fakeChange) {
		c.ov.Refs, c.ov.RefsBy = map[string]string{}, map[string]string{}
		for _, k := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
			c.ov.Refs[k], c.ov.RefsBy[k] = "v", "agent"
		}
	})
	refsPress(m, "R", "up")
	v := refsBand(t, m)
	if v.field != 7 || v.onNewKey() || v.onNewVal() && len(v.rows) >= review.MaxRefs && v.field != len(v.rows)+1 {
		t.Fatalf("field %d", v.field)
	}
	if v.onNewVal() {
		t.Error("the last row's value is the new value")
	}
	refsKeys(m, "x", "enter")
	if x, _ := refsOf(t, m).Get("h"); x.Value != "vx" {
		t.Errorf("h %+v", x)
	}
	if n := len(refsOf(t, m)); n != 8 {
		t.Errorf("%d rows", n)
	}
}

// A refused write (too many rows behind the band's back) keeps the band open with the
// error; busy is off, the status has no "saved", and fixing and saving again goes.
func TestRefsAttackWriteErrorRetry(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R")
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
	v := refsBand(t, m)
	if v.busy {
		t.Error("still busy")
	}
	if v.err == "" || strings.Contains(m.status, "保存しました") {
		t.Errorf("err %q status %q", v.err, m.status)
	}
	// The error text is one clean line.
	if strings.ContainsAny(v.err, "\x1b\n\r") {
		t.Errorf("err %q", v.err)
	}
	// Empty the new key: only the first rows' edits are left to write (none): the band
	// closes without a write.
	n := calls(m)
	refsKeys(m, "backspace", "enter")
	if refsOpen(m) || calls(m) != n {
		t.Errorf("open %v calls %d (was %d)", refsOpen(m), calls(m), n)
	}
}

// While the write is on its way (busy) keys and pastes are taken and do nothing; the second
// enter does not write again.
func TestRefsAttackBusy(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R", "ctrl+u", "x")
	_, c1 := m.Update(keyMsg("enter"))
	if c1 == nil {
		t.Fatal("no write")
	}
	v := refsBand(t, m)
	if !v.busy {
		t.Fatal("not busy")
	}
	snap := v.rows[0].value
	for _, k := range []string{"esc", "enter", "y", "backspace", "ctrl+u", "ctrl+d", "tab", "q", "?", "R"} {
		_, c := m.Update(keyMsg(k))
		if c != nil {
			t.Errorf("%s started something", k)
		}
	}
	m.Update(tea.PasteMsg{Content: "zzz"})
	if v.rows[0].value != snap || v.field != 0 || !v.busy || !refsOpen(m) || m.help {
		t.Errorf("changed while busy: %q field %d busy %v open %v help %v", v.rows[0].value, v.field, v.busy, refsOpen(m), m.help)
	}
	if out, ok := c1().(trackedMsg); ok {
		m.Update(out)
	}
	if refsOpen(m) {
		t.Error("the band stayed open after the write")
	}
	if n := calls(m); n != 1 {
		t.Errorf("%d writes", n)
	}
}

// R is a refused thing without a writer (opt.Review nil), and without a change.
func TestRefsAttackNoWriter(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	m.opt.Review = nil
	refsKeys(m, "R")
	if refsOpen(m) {
		t.Fatal("the band opened without a writer")
	}
	if !strings.Contains(m.status, "変えられません") {
		t.Errorf("status %q", m.status)
	}
	// Opening it directly does not panic either.
	m2 := refsModel(t, threeRefs)
	m2.ov = nil
	if cmd := m2.openRefs(); cmd != nil || refsOpen(m2) {
		t.Error("opened without an overview")
	}
}

// A model whose writer is gone while the band is open: Enter does not panic or hang.
func TestRefsAttackWriterGoneWhileOpen(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R", "x")
	m.opt.Review = nil
	_, cmd := m.Update(keyMsg("enter"))
	if cmd != nil {
		t.Error("a write started")
	}
	if v := refsBand(t, m); v.busy {
		t.Error("busy with nothing to wait for")
	}
}

// Reopening: the band shows the references as they are now, and a closed band leaves no
// edits behind.
func TestRefsAttackReopenFresh(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R", "x", "ctrl+d", "esc", "R")
	v := refsBand(t, m)
	if v.rows[0].value != "https://x/2" || v.rows[0].forget || v.field != 0 {
		t.Errorf("row %+v field %d", v.rows[0], v.field)
	}
}

// The band's keys never reach the screen under it: the overview's keys do not act, the
// help stays shut, and a typed key of the overview (V, E, c, ...) does not open anything.
func TestRefsAttackGrab(t *testing.T) {
	t.Parallel()
	m := refsModel(t, threeRefs)
	refsKeys(m, "R")
	depth := len(m.stack)
	for _, k := range []string{"?", "q", "y", "V", "E", "c", "j", "k", "d", "W", "B", "A", "/", ":", "ctrl+c"} {
		refsKeys(m, k)
		if len(m.stack) != depth || m.help || m.input != nil || !refsOpen(m) {
			t.Fatalf("%q changed the screen: depth %d help %v open %v", k, len(m.stack), m.help, refsOpen(m))
		}
	}
}

// Drawing: any size, a long value, many rows, a cleared row: no panic, no line wider than
// the frame, and the band's end of the value and the caret on show.
func TestRefsAttackRenderSizes(t *testing.T) {
	t.Parallel()
	for _, rows := range []int{0, 3, 8} {
		for _, long := range []bool{false, true} {
			for w := 1; w <= 130; w += 3 {
				for h := 1; h <= 40; h += 3 {
					m := refsModel(t, func(c *fakeChange) {
						c.ov.Refs, c.ov.RefsBy = map[string]string{}, map[string]string{}
						for i := 0; i < rows; i++ {
							k := string(rune('a'+i)) + strings.Repeat("k", 31)
							c.ov.Refs[k], c.ov.RefsBy[k] = "v", "agent"
						}
					})
					m.width, m.height = w, h
					refsKeys(m, "R")
					if long {
						refsSend(m, tea.PasteMsg{Content: strings.Repeat("0123456789", 20)})
					}
					s := ansi.Strip(m.render())
					limit := max(w, 20)
					for _, ln := range strings.Split(s, "\n") {
						if cellWidth(ln) > limit {
							t.Fatalf("rows %d long %v %dx%d: a line of %d cells:\n%s", rows, long, w, h, cellWidth(ln), ln)
						}
					}
				}
			}
		}
	}
}

// A long value: the caret and the end of the value are on the screen.
func TestRefsAttackRenderLongValueTail(t *testing.T) {
	t.Parallel()
	for _, w := range []int{40, 60, 80, 120, 240} {
		m := refsModel(t, threeRefs)
		m.width, m.height = w, 30
		refsKeys(m, "R", "ctrl+u")
		refsSend(m, tea.PasteMsg{Content: strings.Repeat("a", 190) + "ENDMARK"})
		s := screenOf(m)
		if !strings.Contains(s, "ENDMARK"+gl().ThinBar) {
			t.Errorf("width %d: the tail and the caret are not on show:\n%s", w, s)
		}
	}
}

// The band with a very short screen still shows the keys and does not crash on every
// field.
func TestRefsAttackRenderEveryField(t *testing.T) {
	t.Parallel()
	for _, h := range []int{1, 2, 3, 5, 8, 12} {
		m := refsModel(t, threeRefs)
		m.width, m.height = 50, h
		refsKeys(m, "R")
		for i := 0; i < 6; i++ {
			refsSend(m, tea.PasteMsg{Content: "x"})
			_ = m.render()
			refsKeys(m, "tab")
		}
	}
}
