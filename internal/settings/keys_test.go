package settings

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// [keys] (openspec/changes/archive/2026-12-18-input-keys design.md 2 章).

func TestKeyBindingsNone(t *testing.T) {
	got, err := Default().KeyBindings()
	if err != nil || got != nil {
		t.Errorf("no [keys]: %v, %v", got, err)
	}
}

func TestKeyBindingsWritten(t *testing.T) {
	c := Config{Keys: map[string]any{
		InputSave:    "ctrl+x",
		InputPreview: []any{"ctrl+o", "f2", "ctrl+o"},
	}}
	got, err := c.KeyBindings()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{InputSave: {"ctrl+x"}, InputPreview: {"ctrl+o", "f2"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("KeyBindings = %v, want %v (the action not written is not returned, repeats are one)", got, want)
	}
}

func TestKeyBindingsMistakes(t *testing.T) {
	for _, tc := range []struct {
		keys map[string]any
		want string
	}{
		{map[string]any{"save": "ctrl+x"}, `keys."save": unknown action (want input_save, input_editor or input_preview)`},
		{map[string]any{"sa\x1b[31mve": "ctrl+x"}, `keys."sa[31mve": unknown action`},
		{map[string]any{InputSave: int64(1)}, "keys.input_save: want a key or a list of keys"},
		{map[string]any{InputSave: []any{"ctrl+x", int64(2)}}, "keys.input_save: want a key or a list of keys"},
		{map[string]any{InputSave: []any{}}, "keys.input_save: no key"},
		{map[string]any{InputSave: "Ctrl+X"}, `keys.input_save: "Ctrl+X" is not a key (like "ctrl+x", "alt+s" or "f2")`},
		{map[string]any{InputSave: "ctrl+\x1b]x"}, `keys.input_save: "ctrl+]x" is not a key`},
		{map[string]any{InputSave: "esc"}, `keys.input_save: "esc" cannot be used (esc, ctrl+c, enter`},
		{map[string]any{InputSave: "g"}, `keys.input_save: "g" cannot be used`},
		{map[string]any{InputSave: "ctrl+m"}, `keys.input_save: "ctrl+m" cannot be used`},
	} {
		_, err := Config{Keys: tc.keys}.KeyBindings()
		if err == nil || !strings.HasPrefix(err.Error(), tc.want) {
			t.Errorf("%q: %v, want %s…", tc.keys, err, tc.want)
		}
		if err != nil && strings.ContainsRune(err.Error(), 0x1b) {
			t.Errorf("%q: a control character in %q", tc.keys, err)
		}
	}
}

// The mistakes are looked at in the order of the actions' names, the unknown names after:
// the same one is said every time.
func TestKeyBindingsMistakeOrder(t *testing.T) {
	c := Config{Keys: map[string]any{
		"zzz":        "ctrl+x",
		"aaa":        "ctrl+x",
		InputSave:    "esc",
		InputPreview: "g",
	}}
	for range 20 {
		_, err := c.KeyBindings()
		if err == nil || !strings.HasPrefix(err.Error(), `keys.input_preview: "g"`) {
			t.Fatalf("%v, want input_preview's first", err)
		}
	}
	c.Keys[InputPreview], c.Keys[InputSave] = "f2", "f3"
	for range 20 {
		_, err := c.KeyBindings()
		if err == nil || !strings.HasPrefix(err.Error(), `keys."aaa"`) {
			t.Fatalf("%v, want aaa's", err)
		}
	}
}

func TestCheckKey(t *testing.T) {
	for _, k := range []string{"ctrl+x", "alt+s", "f2", "f12", "alt+shift+f1", "shift+tab", "ctrl+left",
		"shift+up", "alt+enter", "home", "ctrl+alt+x", "ctrl+]", "ctrl+/", "ctrl+1", "ctrl+space", "ctrl+g"} {
		if err := CheckKey(k); err != nil {
			t.Errorf("CheckKey(%q) = %v, want accepted", k, err)
		}
	}
	for _, k := range []string{"shift+a", "ctrl+A", "A", "ctrl+x+y", "Ctrl+X", "", "ctrl+", "ctrl++", "ctrl+ ",
		"alt+ctrl+x", "shift+ctrl+x", "ctrl+ctrl+x", "f13", "f0", "ctrl+é", "pageup", "ctrl+xy"} {
		if err := CheckKey(k); !errors.Is(err, ErrKeyForm) {
			t.Errorf("CheckKey(%q) = %v, want ErrKeyForm", k, err)
		}
	}
	for _, k := range []string{"esc", "ctrl+c", "enter", "tab", "backspace", "up", "down", "left", "right",
		"ctrl+h", "ctrl+i", "ctrl+m", "ctrl+[", "g", "1", "/", "space", "shift+space"} {
		if err := CheckKey(k); !errors.Is(err, ErrKeyKept) {
			t.Errorf("CheckKey(%q) = %v, want ErrKeyKept", k, err)
		}
	}
}
