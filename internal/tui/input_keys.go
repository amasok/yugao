package tui

import (
	"reflect"
	"slices"
	"strings"

	bkey "charm.land/bubbles/v2/key"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/settings"
)

// The keys of the inputs [keys] may change (Issue #218, openspec/changes/archive/2026-12-18-input-keys
// design.md 3〜5 章).

var (
	tInputKeySave = i18n.New("%s 下書きとして保存", "%s save as a draft")
	// tInputKeySay is tInputKeySave where the agent sees what is saved at once (Model.saysNow).
	tInputKeySay = i18n.New("%s 会話に置く (すぐ見えます)", "%s tell the agent now")
	// tInputKeyAccept is tInputKeySave where saving accepts an agent's proposal as edited
	// (Model.saveAccepts).
	tInputKeyAccept = i18n.New("%s 保存して受け入れる", "%s save and accept")
	// tInputKeyArtifact is tInputKeySave for the proposal of an artifact (inArtifact).
	tInputKeyArtifact = i18n.New("%s 案として置く", "%s put as a proposal")
	tInputKeyEditor   = i18n.New("%s $EDITOR", "%s $EDITOR")
	tInputKeyPreview  = i18n.New("%s 整形の確認", "%s see it formatted")
	tInputKeyBack     = i18n.New("%s 入力に戻る", "%s back to typing")
	tInputKeyCancel   = i18n.New("esc やめる", "esc cancel")
	// tInputPreviewHead follows the heading while the input is shown formatted;
	// tInputPreviewHeadEsc when no key of input_preview is left to go back with.
	tInputPreviewHead    = i18n.New(" ─ 整形の確認 (%s で入力に戻る)", " ─ formatted (%s goes back to typing)")
	tInputPreviewHeadEsc = i18n.New(" ─ 整形の確認 (esc でやめる)", " ─ formatted (esc cancels)")

	tInputKeyConflict = i18n.New("[keys] %s と %s が同じキー「%s」です (先に並ぶ %s だけが動きます)",
		"[keys] %s and %s have the same key %q (only %s, listed first, works)")
	tInputKeyTextarea = i18n.New("[keys] %s の「%s」は入力欄がもともと使うキーです (設定の %s が効きます)",
		"[keys] %s's %q is a key the input uses (the setting's %s works)")
	tInputKeyNote     = i18n.New("注意: %s", "Note: %s")
	tInputKeyNoteJoin = i18n.New("。", "; ")
)

// inputKeyTable is each input action's keys: the settings' over the defaults
// (Options.InputKeys). A nil table, or an action without keys, is the defaults.
type inputKeyTable map[string][]string

// newInputKeys is the table of bindings (the actions [keys] wrote) over the defaults. A key
// CheckKey refuses is dropped (the settings were checked on starting; a caller that did not
// check does not put a key that is not one in the screens' text); an action left with no
// key keeps its defaults.
func newInputKeys(bindings map[string][]string) inputKeyTable {
	t := inputKeyTable{}
	for _, a := range settings.InputKeyActions {
		var keys []string
		for _, k := range bindings[a] {
			if settings.CheckKey(k) == nil && !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			keys = settings.DefaultInputKeys[a]
		}
		t[a] = keys
	}
	return t
}

// keys are action a's keys.
func (t inputKeyTable) keys(a string) []string {
	if ks := t[a]; len(ks) > 0 {
		return ks
	}
	return settings.DefaultInputKeys[a]
}

// action is the action key s works for ("" none): the first in settings.InputKeyActions
// that has it.
func (t inputKeyTable) action(s string) string {
	for _, a := range settings.InputKeyActions {
		if slices.Contains(t.keys(a), s) {
			return a
		}
	}
	return ""
}

// working are action a's keys that work: those no action before it took.
func (t inputKeyTable) working(a string) []string {
	var out []string
	for _, k := range t.keys(a) {
		if t.action(k) == a {
			out = append(out, k)
		}
	}
	return out
}

// shown is the key of action a to show (the first that works; "" none).
func (t inputKeyTable) shown(a string) string {
	if w := t.working(a); len(w) > 0 {
		return w[0]
	}
	return ""
}

// inputAction is the action of the inputs key s works for ("" none).
func (m *Model) inputAction(s string) string { return m.inKeys.action(s) }

// textareaKeys are the keys the inputs' textarea uses, read from its key map (so that a
// newer bubbles' keys are counted too).
func textareaKeys() []string {
	km := reflect.ValueOf(newTextarea().KeyMap)
	var out []string
	for i := range km.NumField() {
		if !km.Field(i).CanInterface() {
			continue // (a field a newer bubbles does not export)
		}
		if b, ok := km.Field(i).Interface().(bkey.Binding); ok {
			out = append(out, b.Keys()...)
		}
	}
	return out
}

// askOwnKeys are the keys of the screen of asking an agent that [keys] may take.
var askOwnKeys = []string{"shift+tab"}

// InputKeyNotes are the notes to show on starting for bindings (the actions [keys] wrote,
// checked): two actions with the same key (design.md 3 章 1), and a key written that the
// input or the screen of asking already uses (2; not one already said in 1). In the order
// of the actions, then of the keys written. None when nothing is written.
func InputKeyNotes(l i18n.Lang, bindings map[string][]string) []string {
	if len(bindings) == 0 {
		return nil
	}
	t := newInputKeys(bindings)
	acts := settings.InputKeyActions
	written := func(a string) bool { _, ok := bindings[a]; return ok }
	defaults := map[string]bool{}
	for _, ks := range settings.DefaultInputKeys {
		for _, k := range ks {
			defaults[k] = true
		}
	}
	own := append(textareaKeys(), askOwnKeys...)
	var notes []string
	for i, a := range acts {
		for _, k := range t.keys(a) {
			shared := false
			for j, b := range acts {
				if j == i || !slices.Contains(t.keys(b), k) {
					continue
				}
				shared = true
				// Said by the action the key works for (the first that has it).
				if j > i && t.action(k) == a && (written(a) || written(b)) {
					notes = append(notes, tInputKeyConflict.F(l, a, b, k, a))
				}
			}
			if !shared && written(a) && !defaults[k] && slices.Contains(own, k) {
				notes = append(notes, tInputKeyTextarea.F(l, a, k, a))
			}
		}
	}
	return notes
}

// startNotesText is notes on one line, to show when a screen opens ("" none).
func startNotesText(l i18n.Lang, notes []string) string {
	if len(notes) == 0 {
		return ""
	}
	return tInputKeyNote.F(l, strings.Join(notes, tInputKeyNoteJoin.In(l)))
}

// withStartNotes is status with the notes after it (two spaces between).
func withStartNotes(l i18n.Lang, status string, notes []string) string {
	n := startNotesText(l, notes)
	switch {
	case n == "":
		return status
	case status == "":
		return n
	}
	return status + "  " + n
}

// inputKeysLine is the input's line of keys: the keys that work of each action.
func (m *Model) inputKeysLine(preview bool) string {
	l, t := m.lang, m.inKeys
	var parts []string
	add := func(tr i18n.Text, a string) {
		if k := t.shown(a); k != "" {
			parts = append(parts, tr.F(l, k))
		}
	}
	save := tInputKeySave
	switch {
	case m.input == nil:
	case m.saysNow(m.input.kind):
		save = tInputKeySay
	case m.saveAccepts(m.input):
		save = tInputKeyAccept
	case m.input.kind == inArtifact:
		save = tInputKeyArtifact
	}
	if preview {
		add(tInputKeyBack, settings.InputPreview)
		add(save, settings.InputSave)
	} else {
		add(save, settings.InputSave)
		if m.opt.RunEditor != nil {
			add(tInputKeyEditor, settings.InputEditor)
		}
		add(tInputKeyPreview, settings.InputPreview)
	}
	parts = append(parts, tInputKeyCancel.In(l))
	return strings.Join(parts, "  ")
}

// previewHead follows the heading of the input shown formatted.
func (m *Model) previewHead() string {
	if k := m.inKeys.shown(settings.InputPreview); k != "" {
		return tInputPreviewHead.F(m.lang, k)
	}
	return tInputPreviewHeadEsc.In(m.lang)
}

// keyOrDash is the key of action a to show in the key list ("-" none works).
func (m *Model) keyOrDash(a string) string {
	if k := m.inKeys.shown(a); k != "" {
		return k
	}
	return "-"
}
