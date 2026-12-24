package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/settings"
)

// [keys] for the inputs (Issue #218, openspec/changes/archive/2026-12-18-input-keys design.md 4・5・7 章).

// keysInput is the fake change's overview with the whole comment's input open (C), the
// inputs' keys set to bindings, an editor that only counts its runs.
func keysInput(t *testing.T, lang i18n.Lang, bindings map[string][]string) (*Model, *int) {
	t.Helper()
	q, _ := fakeFixture()
	opt := q.options()
	opt.Poll, opt.SyncPoll, opt.Lang, opt.TempDir = -1, -1, lang, t.TempDir()
	opt.InputKeys = bindings
	edits := 0
	opt.RunEditor = func(string, func(error) tea.Msg) tea.Cmd { edits++; return nil }
	m := New(context.Background(), opt)
	m.width, m.height = 120, 30
	c := q.changes[0]
	m.changeID = c.ov.ID
	ov, _ := q.Overview(context.Background(), me, c.ov.ID)
	m.ov = &ov
	m.pushView(m.oview)
	keyCmd(m, "C")
	if m.input == nil {
		t.Fatal("C opened no input")
	}
	for _, r := range "ab" {
		keyCmd(m, string(r))
	}
	return m, &edits
}

func f2() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyF2} }

func TestInputKeysSet(t *testing.T) {
	t.Parallel()
	m, edits := keysInput(t, i18n.Ja, map[string][]string{
		settings.InputSave:    {"ctrl+x"},
		settings.InputEditor:  {"ctrl+o"},
		settings.InputPreview: {"f2"},
	})
	if s := screenOf(m); !strings.Contains(s, "ctrl+x 会話に置く (すぐ見えます)  ctrl+o $EDITOR  f2 整形の確認  esc やめる") {
		t.Errorf("the line of keys:\n%s", s)
	}
	// The defaults given up go to the textarea: nothing is saved, edited or shown formatted.
	for _, k := range []string{"ctrl+s", "ctrl+e", "ctrl+p"} {
		keyCmd(m, k)
	}
	if m.input == nil || m.input.saving || m.input.preview || *edits != 0 {
		t.Fatalf("a default key worked: input %+v edits %d", m.input, *edits)
	}
	m.update(f2())
	if !m.input.preview {
		t.Fatal("f2 did not show it formatted")
	}
	s := screenOf(m)
	for _, want := range []string{"整形の確認 (f2 で入力に戻る)", "f2 入力に戻る  ctrl+x 会話に置く (すぐ見えます)  esc やめる"} {
		if !strings.Contains(s, want) {
			t.Errorf("formatted: no %q:\n%s", want, s)
		}
	}
	m.update(f2())
	if m.input.preview {
		t.Fatal("f2 did not go back to typing")
	}
	keyCmd(m, "ctrl+o")
	if *edits != 1 {
		t.Fatalf("ctrl+o: %d editors", *edits)
	}
	m.input.editing = false
	if keyCmd(m, "ctrl+x"); m.input == nil || !m.input.saving {
		t.Fatalf("ctrl+x did not save: %+v", m.input)
	}
}

// Without [keys], the keys are as before.
func TestInputKeysDefault(t *testing.T) {
	t.Parallel()
	m, edits := keysInput(t, i18n.Ja, nil)
	if s := screenOf(m); !strings.Contains(s, "ctrl+s 会話に置く (すぐ見えます)  ctrl+e $EDITOR  ctrl+p 整形の確認  esc やめる") {
		t.Errorf("the line of keys:\n%s", s)
	}
	if keyCmd(m, "ctrl+p"); !m.input.preview {
		t.Fatal("ctrl+p")
	}
	if !strings.Contains(screenOf(m), "整形の確認 (ctrl+p で入力に戻る)") {
		t.Errorf("heading:\n%s", screenOf(m))
	}
	keyCmd(m, "ctrl+e")
	if *edits != 1 || m.input.preview {
		t.Fatalf("ctrl+e: %d editors, preview %v", *edits, m.input.preview)
	}
	m.input.editing = false
	if keyCmd(m, "ctrl+s"); !m.input.saving {
		t.Fatal("ctrl+s did not save")
	}
}

// Two actions with the same key: the first listed works; a key taken is not shown, and an
// action left with none is left out of the line.
func TestInputKeysOverlap(t *testing.T) {
	t.Parallel()
	m, _ := keysInput(t, i18n.Ja, map[string][]string{settings.InputSave: {"ctrl+p"}})
	if s := screenOf(m); !strings.Contains(s, "ctrl+p 会話に置く (すぐ見えます)  ctrl+e $EDITOR  esc やめる") || strings.Contains(s, "整形の確認") {
		t.Errorf("the line of keys:\n%s", s)
	}
	if keyCmd(m, "ctrl+p"); m.input.preview || !m.input.saving {
		t.Fatalf("ctrl+p: preview %v saving %v", m.input.preview, m.input.saving)
	}

	m, _ = keysInput(t, i18n.En, map[string][]string{settings.InputPreview: {"ctrl+s", "ctrl+t"}})
	if s := screenOf(m); !strings.Contains(s, "ctrl+s tell the agent now  ctrl+e $EDITOR  ctrl+t see it formatted  esc cancel") {
		t.Errorf("the line of keys (en):\n%s", s)
	}
	keyCmd(m, "ctrl+t")
	if s := screenOf(m); !m.input.preview || !strings.Contains(s, "formatted (ctrl+t goes back to typing)") ||
		!strings.Contains(s, "ctrl+t back to typing  ctrl+s tell the agent now  esc cancel") {
		t.Errorf("formatted (en): preview %v\n%s", m.input.preview, s)
	}
}

// The key list (?) has the keys that work.
func TestInputKeysHelp(t *testing.T) {
	t.Parallel()
	m, _ := keysInput(t, i18n.Ja, map[string][]string{settings.InputSave: {"ctrl+x"}, settings.InputPreview: {"ctrl+x", "ctrl+o"}})
	got := strings.Join(helpLines(m, m.top(), ""), "\n")
	if !strings.Contains(got, " 入力欄     ctrl+x 保存  ctrl+e $EDITOR  ctrl+o 整形の確認 / 入力に戻る  esc やめる") {
		t.Errorf("help:\n%s", got)
	}
	m, _ = keysInput(t, i18n.En, nil)
	got = strings.Join(helpLines(m, m.top(), ""), "\n")
	if !strings.Contains(got, " Entries    ctrl+s save  ctrl+e $EDITOR  ctrl+p see it formatted / back to typing  esc cancel") {
		t.Errorf("help (en):\n%s", got)
	}
}

// The screen of asking (@) asks with input_save's keys, ctrl+s given up going to the note.
func TestInputKeysAsk(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, false)
	m.inKeys = newInputKeys(map[string][]string{settings.InputSave: {"ctrl+x"}})
	keyCmd(m, "@")
	keyCmd(m, "r")
	if s := screenOf(m); !strings.Contains(s, "ctrl+x 頼む  esc やめる") {
		t.Errorf("keys:\n%s", s)
	}
	keyCmd(m, "tab")
	keyCmd(m, "tab")
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 0 {
		t.Fatalf("ctrl+s asked: %+v", w.asked)
	}
	askRun(m, keyCmd(m, "ctrl+x"))
	if len(w.asked) != 1 {
		t.Fatalf("ctrl+x did not ask: %+v", w.asked)
	}

	// shift+tab written to input_save asks instead of going to the previous field.
	m, w, _ = askModel(t, false)
	m.inKeys = newInputKeys(map[string][]string{settings.InputSave: {"shift+tab"}})
	keyCmd(m, "@")
	keyCmd(m, "r")
	st := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	if st.String() != "shift+tab" {
		t.Fatalf("shift+tab is %q", st.String())
	}
	_, cmd := m.update(st)
	askRun(m, cmd)
	if len(w.asked) != 1 {
		t.Fatalf("shift+tab did not ask: %+v", w.asked)
	}
}

func TestInputKeyNotes(t *testing.T) {
	t.Parallel()
	if n := InputKeyNotes(i18n.Ja, nil); n != nil {
		t.Errorf("no [keys]: %q", n)
	}
	if n := InputKeyNotes(i18n.Ja, map[string][]string{settings.InputSave: {"ctrl+x"}, settings.InputEditor: {"ctrl+e"}}); n != nil {
		t.Errorf("nothing to say: %q", n)
	}
	got := InputKeyNotes(i18n.Ja, map[string][]string{
		settings.InputSave:    {"ctrl+g", "ctrl+e"},
		settings.InputPreview: {"shift+tab", "ctrl+x"},
	})
	want := []string{
		"[keys] input_save の「ctrl+g」は入力欄がもともと使うキーです (設定の input_save が効きます)",
		"[keys] input_save と input_editor が同じキー「ctrl+e」です (先に並ぶ input_save だけが動きます)",
		"[keys] input_preview の「shift+tab」は入力欄がもともと使うキーです (設定の input_preview が効きます)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("notes:\n%q\nwant\n%q", got, want)
	}
	// The overlap with a default (input_preview's ctrl+p) is said once, not as the
	// textarea's key too; the same every time.
	for range 10 {
		got = InputKeyNotes(i18n.En, map[string][]string{settings.InputSave: {"ctrl+p"}, settings.InputEditor: {"ctrl+k"}})
		want = []string{
			`[keys] input_save and input_preview have the same key "ctrl+p" (only input_save, listed first, works)`,
			`[keys] input_editor's "ctrl+k" is a key the input uses (the setting's input_editor works)`,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("notes (en):\n%q\nwant\n%q", got, want)
		}
	}
	// The textarea's keys are read from its key map.
	for _, k := range []string{"ctrl+a", "ctrl+k", "ctrl+g", "home"} {
		if n := InputKeyNotes(i18n.Ja, map[string][]string{settings.InputSave: {k}}); len(n) != 1 || !strings.Contains(n[0], "もともと使うキー") {
			t.Errorf("%s: %q", k, n)
		}
	}
}

// A key CheckKey refuses (a caller that did not check) is dropped: the defaults then.
func TestInputKeysDropBad(t *testing.T) {
	t.Parallel()
	tb := newInputKeys(map[string][]string{settings.InputSave: {"esc", "\x1b[31m"}, settings.InputPreview: {"g", "ctrl+o"}})
	if !reflect.DeepEqual(tb.keys(settings.InputSave), []string{"ctrl+s"}) || !reflect.DeepEqual(tb.keys(settings.InputPreview), []string{"ctrl+o"}) {
		t.Errorf("table %v", tb)
	}
	if InputKeyNotes(i18n.Ja, map[string][]string{settings.InputSave: {"\x1b"}}) != nil {
		t.Error("a note of a key dropped")
	}
}

// StartNotes on the line below when the screen opens, after LocalBase, not as an error.
func TestInputKeysStartNotes(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1, StartNotes: []string{"a", "b"}})
	if m.status != "注意: a。b" || m.isErr {
		t.Errorf("status %q err %v", m.status, m.isErr)
	}
	m = New(context.Background(), Options{Poll: -1, LocalBase: "base", StartNotes: []string{"a"}, Lang: i18n.En})
	if m.status != "base  Note: a" {
		t.Errorf("status %q", m.status)
	}

	opt := reposOpts()
	opt.StartNotes = []string{"a"}
	c := NewCross(context.Background(), opt)
	c.Init()
	if c.status != "注意: a" || c.isErr {
		t.Errorf("cross: status %q err %v", c.status, c.isErr)
	}
	opt.StartNotice = "why"
	c = NewCross(context.Background(), opt)
	c.Init()
	if c.status != "why  注意: a" || !c.isErr {
		t.Errorf("cross with a notice: status %q err %v", c.status, c.isErr)
	}
	// A repository gone into from the view: not said again; its inputs' keys are the view's.
	opt.StartNotice, opt.InputKeys = "", map[string][]string{settings.InputSave: {"ctrl+x"}}
	c = NewCross(context.Background(), opt)
	c.Init()
	q, _ := fakeFixture()
	o := q.options()
	o.Poll, o.SyncPoll = -1, -1
	giveView(c, enteredRepo{req: enterReq{name: "api"}, opt: o})
	if c.inner == nil {
		t.Fatal("not gone in")
	}
	if strings.Contains(c.inner.status, "注意") {
		t.Errorf("said again: %q", c.inner.status)
	}
	if c.inner.inKeys.shown(settings.InputSave) != "ctrl+x" {
		t.Errorf("inner's keys %v", c.inner.inKeys)
	}
}

// Started pointed at a change (yugao tui <change>): the screen gone into at once says the
// notes, once.
func TestInputKeysStartNotesGoIn(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	opt := reposOpts()
	var entered int
	opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		entered++
		o := q.options()
		o.Poll, o.SyncPoll = -1, -1
		return o, nil, nil
	}
	opt.Start = StartAt{Scope: "acme/api", Change: "chg_start000000000000000001", Typed: "acme/api:chg_start000000000000000001"}
	opt.StartNotes = []string{"a"}
	c := NewCross(context.Background(), opt)
	c.Init()
	pending := c.start
	c.start = nil
	c.width, c.height = 120, 30
	giveView(c, regRead{reg: app.Registration{Repos: regOf("api", "web")}})
	givePeek(c, peekOf{name: "api", repo: okRepo("api", xrow("api", "chg_start000000000000000001", "user"))})
	givePeek(c, peekOf{name: "web", repo: okRepo("web")})
	c.start = pending
	_, cmd := c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runAll(c, cmd)
	if entered != 1 || c.inner == nil {
		t.Fatalf("entered %d, inner %v", entered, c.inner != nil)
	}
	if !strings.Contains(c.inner.status, "注意: a") {
		t.Errorf("first screen: %q", c.inner.status)
	}
	if c.notesIn {
		t.Error("the notes are still owed to the next screen")
	}
}

// startNotesView is the view started pointed at s with the notes "a" on api and web, here
// (nil: none) the repository started in; what it brings back is run.
func startNotesView(t *testing.T, s StartAt, here *HereRepo) *CrossModel {
	t.Helper()
	q, _ := fakeFixture()
	opt := reposOpts()
	opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		o := q.options()
		o.Poll, o.SyncPoll = -1, -1
		return o, nil, nil
	}
	opt.Start, opt.StartNotes, opt.Here = s, []string{"a"}, here
	c := NewCross(context.Background(), opt)
	c.Init()
	pending := c.start
	c.start = nil
	c.width, c.height = 120, 30
	giveView(c, regRead{reg: app.Registration{Repos: regOf("api", "web")}})
	givePeek(c, peekOf{name: "api", repo: okRepo("api", xrow("api", q.changes[0].ov.ID, "user"))})
	givePeek(c, peekOf{name: "web", repo: okRepo("web")})
	c.start = pending
	_, cmd := c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runAll(c, cmd)
	return c
}

// Started inside a repository pointed at its change: its own screen, gone into at once,
// says the notes; none is owed to a screen gone into later.
func TestInputKeysStartNotesHere(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	o := q.options()
	o.Poll, o.SyncPoll = -1, -1
	id := q.changes[0].ov.ID
	c := startNotesView(t, StartAt{Change: id, Typed: id}, &HereRepo{Key: "api", Options: o})
	if c.inner == nil || c.inner != c.here {
		t.Fatalf("not gone into its own screen: %v", c.inner != nil)
	}
	if !strings.Contains(c.here.status, "注意: a") || c.notesIn {
		t.Errorf("here: status %q, owed %v", c.here.status, c.notesIn)
	}
}

// Pointed at what is not found: the notes follow why on the view's line, and none is owed
// to a screen gone into later.
func TestInputKeysStartNotesNotFound(t *testing.T) {
	t.Parallel()
	c := startNotesView(t, StartAt{Scope: "acme/zzz", Change: "x", Typed: "acme/zzz:x"}, nil)
	if c.inner != nil || !strings.Contains(c.status, "acme/zzz") || !strings.Contains(c.status, "注意: a") || c.notesIn {
		t.Errorf("status %q, owed %v", c.status, c.notesIn)
	}
}

// Three actions with one key: input_save, which works, says both overlaps.
func TestInputKeyNotesThree(t *testing.T) {
	t.Parallel()
	got := InputKeyNotes(i18n.Ja, map[string][]string{
		settings.InputSave: {"ctrl+x"}, settings.InputEditor: {"ctrl+x"}, settings.InputPreview: {"ctrl+x"},
	})
	want := []string{
		"[keys] input_save と input_editor が同じキー「ctrl+x」です (先に並ぶ input_save だけが動きます)",
		"[keys] input_save と input_preview が同じキー「ctrl+x」です (先に並ぶ input_save だけが動きます)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("notes:\n%q\nwant\n%q", got, want)
	}
}

// The dashboard's preview gets the view's keys when its Options have none.
func TestInputKeysPeek(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.InputKeys = map[string][]string{settings.InputSave: {"ctrl+x"}}
	c := NewCross(context.Background(), opt)
	q, _ := fakeFixture()
	o := q.options()
	o.Poll, o.SyncPoll = -1, -1
	c.peekStart("api", o, nil)
	if c.peek.m == nil || c.peek.m.inKeys.shown(settings.InputSave) != "ctrl+x" {
		t.Errorf("preview's keys %v", c.peek.m.inKeys)
	}
}
