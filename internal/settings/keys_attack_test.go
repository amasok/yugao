package settings

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Attacks on [keys] (openspec/changes/archive/2026-12-18-input-keys design.md 2 章).

// keyCodes are the named keys of CheckKey and the code Bubble Tea gives each.
var keyCodes = map[string]rune{
	"home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
	"delete": tea.KeyDelete, "insert": tea.KeyInsert, "space": tea.KeySpace, "esc": tea.KeyEscape,
	"enter": tea.KeyEnter, "tab": tea.KeyTab, "backspace": tea.KeyBackspace,
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
}

// Every key CheckKey takes is written as Bubble Tea writes a key pressed: a key that no
// KeyPressMsg ever has the String() of would be accepted and never work.
func TestCheckKeyAcceptedIsWhatTeaWrites(t *testing.T) {
	var bases []string
	for n := range keyCodes {
		bases = append(bases, n)
	}
	for i := 1; i <= 12; i++ {
		bases = append(bases, fmt.Sprintf("f%d", i))
	}
	for c := byte(0x20); c < 0x7f; c++ {
		bases = append(bases, string(c))
	}
	bases = append(bases, "é", "", "F1", "f13")
	mods := []string{"", "ctrl+", "alt+", "shift+", "ctrl+alt+", "ctrl+shift+", "alt+shift+", "ctrl+alt+shift+",
		"alt+ctrl+", "shift+alt+", "shift+ctrl+", "ctrl+ctrl+"}
	for _, mod := range mods {
		for _, base := range bases {
			k := mod + base
			if CheckKey(k) != nil {
				continue
			}
			var m tea.KeyMod
			if strings.Contains(mod, "ctrl") {
				m |= tea.ModCtrl
			}
			if strings.Contains(mod, "alt") {
				m |= tea.ModAlt
			}
			if strings.Contains(mod, "shift") {
				m |= tea.ModShift
			}
			var code rune
			switch {
			case keyCodes[base] != 0:
				code = keyCodes[base]
			case len(base) > 1 && base[0] == 'f':
				var n int
				_, _ = fmt.Sscanf(base[1:], "%d", &n)
				code = tea.KeyF1 + rune(n-1)
			default:
				code = rune(base[0])
			}
			if got := (tea.KeyPressMsg{Code: code, Mod: m}).String(); got != k {
				t.Errorf("CheckKey(%q) accepts it, but the key pressed is written %q", k, got)
			}
		}
	}
}

// What Bubble Tea writes for the keys a terminal cannot tell from a kept key is refused
// whichever way it is written.
func TestCheckKeyKeptEquivalents(t *testing.T) {
	for _, k := range []string{"ctrl+h", "ctrl+i", "ctrl+m", "ctrl+[", "ctrl+c", "esc", "tab", "enter", "backspace"} {
		if err := CheckKey(k); !errors.Is(err, ErrKeyKept) {
			t.Errorf("CheckKey(%q) = %v, want ErrKeyKept", k, err)
		}
	}
	// A letter typed is not a key to take, with or without shift (shift+x is X).
	for _, k := range []string{"a", "z", "0", "9", "-", "=", "[", "~", "!", "@"} {
		if err := CheckKey(k); !errors.Is(err, ErrKeyKept) {
			t.Errorf("CheckKey(%q) = %v, want ErrKeyKept", k, err)
		}
	}
}

// Whatever is written, CheckKey does not panic and only ever says one of its two
// refusals; a key with a control character, a space, a NUL or a non-ASCII byte is never
// accepted.
func TestCheckKeyHostileInput(t *testing.T) {
	for _, k := range []string{"\x00", "ctrl+\x00", "ctrl+\x7f", "ctrl+\n", "ctrl+\t", "ctrl+x\n", "\nctrl+x", " ctrl+x", "ctrl+x ",
		"ctrl+ x", "ctrl +x", "ctrl+‮x", "ctrl+\u0000", "\x1b[31m", "ctrl+\xff", "ctrl+x\x00", "ctrl+✓", "𝒳", "ctrl+𝒳",
		"alt+f1\x1b", strings.Repeat("ctrl+", 1000) + "x", strings.Repeat("x", 100000)} {
		err := CheckKey(k)
		if err == nil {
			t.Errorf("CheckKey(%q) accepted", k)
			continue
		}
		if !errors.Is(err, ErrKeyForm) && !errors.Is(err, ErrKeyKept) {
			t.Errorf("CheckKey(%q) = %v, neither refusal", k, err)
		}
	}
}

// The error does not carry a control character of the value or the name, in any of the
// ways a mistake is said.
func TestKeyBindingsNoControlCharacterInErrors(t *testing.T) {
	hostile := "\x1b[2J\x07‮\x00x"
	for name, keys := range map[string]map[string]any{
		"name":     {hostile: "ctrl+x"},
		"value":    {InputSave: hostile},
		"kept":     {InputSave: "esc" + hostile},
		"in list":  {InputEditor: []any{"ctrl+x", hostile}},
		"as slice": {InputPreview: []string{hostile}},
		"form":     {InputSave: "ctrl+" + hostile},
	} {
		_, err := Config{Keys: keys}.KeyBindings()
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		for _, r := range err.Error() {
			if r < 0x20 || r == 0x7f || r == 0x202e {
				t.Errorf("%s: control character %U in %q", name, r, err)
				break
			}
		}
	}
}

// The first mistake is the same one every time, whatever the map's order: the many unknown
// names and the many actions written wrong.
func TestKeyBindingsOrderManyKeys(t *testing.T) {
	keys := map[string]any{}
	for i := range 50 {
		keys[fmt.Sprintf("x%02d", i)] = "ctrl+x"
	}
	keys[InputEditor] = "esc"
	keys[InputSave] = int64(3)
	keys[InputPreview] = "g"
	for range 200 {
		_, err := Config{Keys: keys}.KeyBindings()
		if err == nil || !strings.HasPrefix(err.Error(), `keys.input_editor: "esc"`) {
			t.Fatalf("%v, want input_editor's (the first of the actions' names)", err)
		}
	}
	delete(keys, InputEditor)
	for range 200 {
		_, err := Config{Keys: keys}.KeyBindings()
		if err == nil || !strings.HasPrefix(err.Error(), `keys.input_preview: "g"`) {
			t.Fatalf("%v, want input_preview's", err)
		}
	}
	delete(keys, InputPreview)
	for range 200 {
		_, err := Config{Keys: keys}.KeyBindings()
		if err == nil || !strings.HasPrefix(err.Error(), "keys.input_save: want a key or a list") {
			t.Fatalf("%v, want input_save's", err)
		}
	}
	delete(keys, InputSave)
	for range 200 {
		_, err := Config{Keys: keys}.KeyBindings()
		if err == nil || !strings.HasPrefix(err.Error(), `keys."x00"`) {
			t.Fatalf("%v, want the first unknown name", err)
		}
	}
}

// A mistake gives no bindings: the half-checked are not returned.
func TestKeyBindingsErrorGivesNothing(t *testing.T) {
	got, err := Config{Keys: map[string]any{InputSave: "ctrl+x", InputEditor: "esc"}}.KeyBindings()
	if err == nil || got != nil {
		t.Errorf("got %v, %v", got, err)
	}
}

// Value shapes: a list repeats once, a one-element list is the key, a list of lists and
// a nil, a bool, a float and a table are refused, and the empty string is not a key.
func TestKeyBindingsShapes(t *testing.T) {
	got, err := Config{Keys: map[string]any{InputSave: []any{"ctrl+x"}, InputEditor: []string{"f2", "f3", "f2"}}}.KeyBindings()
	want := map[string][]string{InputSave: {"ctrl+x"}, InputEditor: {"f2", "f3"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, %v want %v", got, err, want)
	}
	for _, v := range []any{nil, true, 1.5, int64(0), map[string]any{"a": "ctrl+x"}, []any{[]any{"ctrl+x"}}, []any{nil}, []any{true}, []any{""}, "", " "} {
		_, err := Config{Keys: map[string]any{InputSave: v}}.KeyBindings()
		if err == nil {
			t.Errorf("%#v: accepted", v)
		}
	}
	// An empty [keys] table is no bindings, not an error.
	if got, err := (Config{Keys: map[string]any{}}).KeyBindings(); got != nil || err != nil {
		t.Errorf("empty [keys]: %v, %v", got, err)
	}
}

// The case of the names: the action's name is exact.
func TestKeyBindingsNameCase(t *testing.T) {
	for _, n := range []string{"Input_Save", "INPUT_SAVE", "input-save", "input_save ", " input_save", "inputsave", ""} {
		_, err := Config{Keys: map[string]any{n: "ctrl+x"}}.KeyBindings()
		if err == nil || !strings.Contains(err.Error(), "unknown action") {
			t.Errorf("%q: %v", n, err)
		}
	}
}
