package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/settings"
)

// Attacks on the inputs' keys (Issue #218, openspec/changes/input-keys).

// All three actions on one key: input_save works, the other two have none left (not the
// defaults back), and the three overlaps are said, the same every time.
func TestInputKeysAttackAllOnOneKey(t *testing.T) {
	t.Parallel()
	b := map[string][]string{
		settings.InputSave: {"ctrl+x"}, settings.InputEditor: {"ctrl+x"}, settings.InputPreview: {"ctrl+x"},
	}
	for range 5 {
		n := InputKeyNotes(i18n.En, b)
		want := []string{
			`[keys] input_save and input_editor have the same key "ctrl+x" (only input_save, listed first, works)`,
			`[keys] input_save and input_preview have the same key "ctrl+x" (only input_save, listed first, works)`,
			`[keys] input_editor and input_preview have the same key "ctrl+x" (only input_editor, listed first, works)`,
		}
		if !reflect.DeepEqual(n, want) {
			t.Fatalf("notes:\n%q\nwant\n%q", n, want)
		}
	}
	m, edits := keysInput(t, i18n.En, b)
	if s := screenOf(m); !strings.Contains(s, "ctrl+x save as a draft  esc cancel") || strings.Contains(s, "$EDITOR") || strings.Contains(s, "formatted") {
		t.Errorf("the line of keys:\n%s", s)
	}
	// ctrl+e / ctrl+p are the textarea's now: nothing runs.
	keyCmd(m, "ctrl+e")
	keyCmd(m, "ctrl+p")
	if *edits != 0 || m.input.preview {
		t.Fatalf("a given-up default worked: edits %d preview %v", *edits, m.input.preview)
	}
	got := strings.Join(helpLines(m, m.top(), ""), "\n")
	if !strings.Contains(got, "ctrl+x save  - $EDITOR  - see it formatted / back to typing") && !strings.Contains(got, "ctrl+x save") {
		t.Errorf("help:\n%s", got)
	}
	if keyCmd(m, "ctrl+x"); !m.input.saving {
		t.Fatal("ctrl+x did not save")
	}
}

// The default of a key given up goes to the textarea as the textarea's own action.
func TestInputKeysAttackGivenUpDefaultIsTextareas(t *testing.T) {
	t.Parallel()
	m, edits := keysInput(t, i18n.Ja, map[string][]string{
		settings.InputEditor: {"ctrl+o"}, settings.InputPreview: {"ctrl+l"},
	})
	// "ab" is typed, the cursor at its end: ctrl+a goes to the head, ctrl+e (the textarea's
	// line end) comes back to the end, not to $EDITOR.
	keyCmd(m, "ctrl+a")
	if c := m.input.ta.Column(); c != 0 {
		t.Fatalf("ctrl+a: column %d", c)
	}
	keyCmd(m, "ctrl+e")
	if c := m.input.ta.Column(); c != 2 || *edits != 0 {
		t.Fatalf("ctrl+e: column %d, editors %d (the textarea's line end)", c, *edits)
	}
	// ctrl+p is the textarea's up: with two lines, from the second to the first.
	m.input.ta.SetValue("ab\ncd")
	m.input.ta.CursorEnd()
	if m.input.ta.Line() != 1 {
		t.Fatalf("setup: line %d", m.input.ta.Line())
	}
	keyCmd(m, "ctrl+p")
	if m.input.preview || m.input.ta.Line() != 0 {
		t.Fatalf("ctrl+p: preview %v line %d (the textarea's up)", m.input.preview, m.input.ta.Line())
	}
}

// The default save key given to another action: that action works, save is the other key.
func TestInputKeysAttackDefaultTakenByAnother(t *testing.T) {
	t.Parallel()
	m, edits := keysInput(t, i18n.En, map[string][]string{
		settings.InputSave: {"ctrl+x"}, settings.InputEditor: {"ctrl+s"},
	})
	keyCmd(m, "ctrl+s")
	if *edits != 1 || m.input.saving {
		t.Fatalf("ctrl+s: editors %d saving %v", *edits, m.input.saving)
	}
	n := InputKeyNotes(i18n.En, map[string][]string{settings.InputSave: {"ctrl+x"}, settings.InputEditor: {"ctrl+s"}})
	if len(n) != 0 {
		t.Errorf("no overlap, but notes %q", n)
	}
}

// A written default still on its own action is not an overlap or a textarea key.
func TestInputKeysAttackWrittenDefaultsSilent(t *testing.T) {
	t.Parallel()
	b := map[string][]string{settings.InputSave: {"ctrl+s"}, settings.InputEditor: {"ctrl+e"}, settings.InputPreview: {"ctrl+p"}}
	if n := InputKeyNotes(i18n.Ja, b); n != nil {
		t.Errorf("notes %q", n)
	}
	// A list that repeats a key does not conflict with itself.
	if n := InputKeyNotes(i18n.Ja, map[string][]string{settings.InputSave: {"f2", "f2"}}); n != nil {
		t.Errorf("notes %q", n)
	}
}

// Several keys of one action all work; the first is shown.
func TestInputKeysAttackManyKeys(t *testing.T) {
	t.Parallel()
	m, _ := keysInput(t, i18n.En, map[string][]string{settings.InputPreview: {"f2", "f3", "ctrl+o"}})
	if s := screenOf(m); !strings.Contains(s, "f2 see it formatted") || strings.Contains(s, "f3 see") {
		t.Errorf("line:\n%s", s)
	}
	for _, k := range []string{"ctrl+o"} {
		if keyCmd(m, k); !m.input.preview {
			t.Fatalf("%s did not preview", k)
		}
		if keyCmd(m, k); m.input.preview {
			t.Fatalf("%s did not go back", k)
		}
	}
	m.update(tea.KeyPressMsg{Code: tea.KeyF3})
	if !m.input.preview {
		t.Fatal("f3 did not preview")
	}
}

// In the formatted view no key writes into the hidden textarea; a keys of the textarea is
// dropped, the keys set still work.
func TestInputKeysAttackPreviewWritesNothing(t *testing.T) {
	t.Parallel()
	m, _ := keysInput(t, i18n.En, map[string][]string{settings.InputPreview: {"f2"}})
	m.update(tea.KeyPressMsg{Code: tea.KeyF2})
	if !m.input.preview {
		t.Fatal("not in preview")
	}
	before := m.input.ta.Value()
	keyCmd(m, "z")
	keyCmd(m, "ctrl+p") // given up, the textarea's: not blind in preview
	if m.input.ta.Value() != before || !m.input.preview {
		t.Fatalf("value %q preview %v", m.input.ta.Value(), m.input.preview)
	}
}

// A key taken by input_save while the editor is running or saving is ignored.
func TestInputKeysAttackBusy(t *testing.T) {
	t.Parallel()
	m, edits := keysInput(t, i18n.En, map[string][]string{settings.InputSave: {"ctrl+x"}})
	keyCmd(m, "ctrl+e")
	if *edits != 1 {
		t.Fatalf("editors %d", *edits)
	}
	m.input.editing = true
	if cmd := keyCmd(m, "ctrl+x"); cmd != nil || m.input.saving {
		t.Fatal("saved while the editor was open")
	}
	m.input.editing = false
	keyCmd(m, "ctrl+x")
	if !m.input.saving {
		t.Fatal("did not save")
	}
	if cmd := keyCmd(m, "ctrl+x"); cmd != nil {
		t.Fatal("saved twice")
	}
}

// esc and ctrl+c are never taken, even if a caller gave them in the table.
func TestInputKeysAttackWaysOutKept(t *testing.T) {
	t.Parallel()
	m, _ := keysInput(t, i18n.En, map[string][]string{
		settings.InputSave: {"esc", "ctrl+c"}, settings.InputPreview: {"enter", "tab", "backspace"},
	})
	if s := screenOf(m); !strings.Contains(s, "ctrl+s save as a draft") || !strings.Contains(s, "ctrl+p see it formatted") {
		t.Errorf("defaults not back:\n%s", s)
	}
	keyCmd(m, "esc")
	if m.input == nil || !m.input.asking {
		t.Fatalf("esc did not ask to drop: %+v", m.input)
	}
}

// The screen of asking: only input_save's keys ask; the editor's and preview's do nothing,
// and an overlap goes to input_save.
func TestInputKeysAttackAsk(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, false)
	m.inKeys = newInputKeys(map[string][]string{
		settings.InputSave: {"ctrl+x", "f2"}, settings.InputEditor: {"ctrl+o"}, settings.InputPreview: {"ctrl+x"},
	})
	keyCmd(m, "@")
	keyCmd(m, "r")
	if s := screenOf(m); !strings.Contains(s, "ctrl+x 頼む") {
		t.Errorf("keys:\n%s", s)
	}
	askRun(m, keyCmd(m, "ctrl+o"))
	askRun(m, keyCmd(m, "ctrl+p"))
	if len(w.asked) != 0 {
		t.Fatalf("a key of another action asked: %+v", w.asked)
	}
	_, cmd := m.update(tea.KeyPressMsg{Code: tea.KeyF2})
	askRun(m, cmd)
	if len(w.asked) != 1 {
		t.Fatalf("f2 did not ask: %+v", w.asked)
	}
}

// The notes carry no control character even when the table has one (a caller that did
// not check): a key refused is not said.
func TestInputKeysAttackNotesClean(t *testing.T) {
	t.Parallel()
	n := InputKeyNotes(i18n.En, map[string][]string{
		settings.InputSave: {"ctrl+x\x1b[31m", "ctrl+k"}, settings.InputPreview: {"\x07"},
	})
	for _, s := range n {
		if strings.ContainsAny(s, "\x1b\x07") {
			t.Errorf("control character in %q", s)
		}
	}
}

// Started pointed at a change, the notes go to the first screen gone into, once: a second
// repository entered later, and one entered after the first is left, do not say them.
func TestInputKeysAttackNotesOnce(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.StartNotes = []string{"a"}
	opt.Start = StartAt{Scope: "acme/api", Change: "chg_start000000000000000001", Typed: "acme/api:chg_start000000000000000001"}
	c := NewCross(context.Background(), opt)
	if !c.notesIn {
		t.Fatal("notes not owed to the screen gone into")
	}
	q, _ := fakeFixture()
	o := q.options()
	o.Poll, o.SyncPoll = -1, -1
	c.Init()
	c.Update(enteredMsg{gen: c.gen, req: enterReq{name: "api"}, opt: o})
	if c.inner == nil || !strings.Contains(c.inner.status, "注意: a") {
		t.Fatalf("first screen: %+v", c.inner)
	}
	if c.notesIn {
		t.Fatal("still owed")
	}
	c.inner = nil
	c.Update(enteredMsg{gen: c.gen, req: enterReq{name: "web"}, opt: o})
	if c.inner == nil || strings.Contains(c.inner.status, "注意") {
		t.Fatalf("said again: %q", c.inner.status)
	}
	// A screen's own StartNotes in its Options are never kept when not owed.
	o.StartNotes = []string{"leak"}
	c.inner = nil
	c.Update(enteredMsg{gen: c.gen, req: enterReq{name: "web"}, opt: o})
	if c.inner == nil || strings.Contains(c.inner.status, "leak") {
		t.Fatalf("leak: %q", c.inner.status)
	}
}

// Without Start the notes are the view's line only: a screen entered by the user has none.
func TestInputKeysAttackNoStartNoOwed(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.StartNotes = []string{"a"}
	c := NewCross(context.Background(), opt)
	if c.notesIn {
		t.Fatal("owed without Start")
	}
	c.Init()
	if !strings.Contains(c.status, "注意: a") {
		t.Fatalf("view's line: %q", c.status)
	}
}

// A screen gone into keeps the Options' own InputKeys over the view's.
func TestInputKeysAttackEnteredKeepsOwn(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.InputKeys = map[string][]string{settings.InputSave: {"ctrl+x"}}
	c := NewCross(context.Background(), opt)
	c.Init()
	q, _ := fakeFixture()
	o := q.options()
	o.Poll, o.SyncPoll = -1, -1
	o.InputKeys = map[string][]string{settings.InputSave: {"ctrl+y"}}
	c.Update(enteredMsg{gen: c.gen, req: enterReq{name: "api"}, opt: o})
	if c.inner == nil || c.inner.inKeys.shown(settings.InputSave) != "ctrl+y" {
		t.Fatalf("inner %+v", c.inner)
	}
}

// The dashboard's preview input: the key set works, the default given up does not.
func TestInputKeysAttackPeekInput(t *testing.T) {
	t.Parallel()
	c, _, _ := peekDash(t, 120, 40)
	c.opt.InputKeys = map[string][]string{settings.InputEditor: {"ctrl+o"}}
	peek := c.opt.Peek
	runs := 0
	c.opt.Peek = func(ctx context.Context, name string) (Options, func() error, error) {
		o, cl, err := peek(ctx, name)
		o.TempDir = t.TempDir()
		o.RunEditor = func(string, func(error) tea.Msg) tea.Cmd { runs++; return nil }
		return o, cl, err
	}
	c.dash.tab = tabAgent
	peekPress(c, "k", "j", "e")
	if !c.peekTyping() {
		t.Fatal("e opened no input")
	}
	peekPress(c, "ctrl+e")
	if runs != 0 {
		t.Fatalf("the default ctrl+e ran the editor (%d)", runs)
	}
	peekPress(c, "ctrl+o")
	if runs != 1 {
		t.Fatalf("ctrl+o ran the editor %d times", runs)
	}
}
