package settings

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/termsafe"
)

// The actions of the TUI's inputs whose keys [keys] may change (Issue #218,
// openspec/changes/archive/2026-12-18-input-keys design.md 1 章).
const (
	// InputSave saves an input (and asks, on the screen of asking an agent).
	InputSave = "input_save"
	// InputEditor opens the input in the editor.
	InputEditor = "input_editor"
	// InputPreview shows the input formatted, and goes back to typing.
	InputPreview = "input_preview"
)

// InputKeyActions are the actions in the order they are looked at: when two have the same
// key, the one first here works.
var InputKeyActions = []string{InputSave, InputEditor, InputPreview}

// DefaultInputKeys are each action's keys when [keys] does not set them.
var DefaultInputKeys = map[string][]string{
	InputSave:    {"ctrl+s"},
	InputEditor:  {"ctrl+e"},
	InputPreview: {"ctrl+p"},
}

// The refusals of CheckKey.
var (
	// ErrKeyForm is a key not written as Bubble Tea writes a key pressed.
	ErrKeyForm = errors.New("not a key")
	// ErrKeyKept is a key [keys] may not take: one an input needs, or a way out.
	ErrKeyKept = errors.New("cannot be used")
)

// keyNames are the keys with a name (design.md 2.1).
var keyNames = map[string]bool{
	"home": true, "end": true, "pgup": true, "pgdown": true, "delete": true, "insert": true,
	"space": true, "esc": true, "enter": true, "tab": true, "backspace": true,
	"up": true, "down": true, "left": true, "right": true,
}

// keptKeys are the keys refused even written right (design.md 2.2): the ways out, the keys
// an input needs, and the keys a terminal may send as one of them.
var keptKeys = map[string]bool{
	"esc": true, "ctrl+c": true,
	"enter": true, "tab": true, "backspace": true, "up": true, "down": true, "left": true, "right": true,
	"ctrl+h": true, "ctrl+i": true, "ctrl+m": true, "ctrl+[": true,
	"space": true, "shift+space": true,
}

// CheckKey checks k is a key as Bubble Tea's KeyPressMsg.String() writes it
// ([ctrl+][alt+][shift+]<base>, design.md 2.1; ErrKeyForm otherwise), and one [keys] may
// take (2.2; ErrKeyKept otherwise).
func CheckKey(k string) error {
	rest := k
	var ctrl, alt, shift bool
	ctrl, rest = cutMod(rest, "ctrl+")
	alt, rest = cutMod(rest, "alt+")
	shift, rest = cutMod(rest, "shift+")
	switch {
	case keyNames[rest] || fKey(rest):
	case len(rest) == 1 && oneChar(rest[0]):
		if shift {
			return ErrKeyForm // a terminal sends shift+a as A
		}
		if !ctrl && !alt {
			return ErrKeyKept // a letter typed
		}
	default:
		return ErrKeyForm
	}
	if keptKeys[k] {
		return ErrKeyKept
	}
	return nil
}

// cutMod takes the modifier mod off the start of s.
func cutMod(s, mod string) (bool, string) {
	if rest, ok := strings.CutPrefix(s, mod); ok {
		return true, rest
	}
	return false, s
}

// fKey reports whether s is f1 to f12.
func fKey(s string) bool {
	for i := 1; i <= 12; i++ {
		if s == fmt.Sprintf("f%d", i) {
			return true
		}
	}
	return false
}

// oneChar reports whether c may be a key of one character: a small letter, a digit or an
// ASCII sign other than + and the space.
func oneChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		return true
	case c == '+' || c == ' ':
		return false
	}
	return c > ' ' && c < 0x7f && !(c >= 'A' && c <= 'Z')
}

// KeyBindings are the keys [keys] sets, by action: only the actions written, each one's
// keys in the order written without repeats. An error says the first mistake (design.md
// 2 章), the actions looked at in the order of their names, the unknown ones after.
func (c Config) KeyBindings() (map[string][]string, error) {
	if len(c.Keys) == 0 {
		return nil, nil
	}
	var known, unknown []string
	for name := range c.Keys {
		if slices.Contains(InputKeyActions, name) {
			known = append(known, name)
		} else {
			unknown = append(unknown, name)
		}
	}
	slices.Sort(known)
	slices.Sort(unknown)
	out := map[string][]string{}
	for _, name := range known {
		keys, err := keyList(name, c.Keys[name])
		if err != nil {
			return nil, err
		}
		out[name] = keys
	}
	if len(unknown) > 0 {
		return nil, unknownAction(unknown[0])
	}
	return out, nil
}

func unknownAction(name string) error {
	return fmt.Errorf("keys.%q: unknown action (want %s, %s or %s)", termsafe.String(name), InputSave, InputEditor, InputPreview)
}

// keyList is the keys of action name, as config.toml has them (a string or a list of
// strings), checked.
func keyList(name string, v any) ([]string, error) {
	var raw []any
	switch v := v.(type) {
	case string:
		raw = []any{v}
	case []any:
		raw = v
	case []string:
		for _, s := range v {
			raw = append(raw, s)
		}
	default:
		return nil, fmt.Errorf("keys.%s: want a key or a list of keys", name)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("keys.%s: no key", name)
	}
	var keys []string
	for _, r := range raw {
		k, ok := r.(string)
		if !ok {
			return nil, fmt.Errorf("keys.%s: want a key or a list of keys", name)
		}
		switch err := CheckKey(k); {
		case errors.Is(err, ErrKeyForm):
			return nil, fmt.Errorf(`keys.%s: %q is not a key (like "ctrl+x", "alt+s" or "f2")`, name, termsafe.String(k))
		case errors.Is(err, ErrKeyKept):
			return nil, fmt.Errorf("keys.%s: %q cannot be used (esc, ctrl+c, enter, tab, backspace, the arrows, keys a terminal may send as one of them, and a key without ctrl or alt are kept)", name, termsafe.String(k))
		}
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys, nil
}
