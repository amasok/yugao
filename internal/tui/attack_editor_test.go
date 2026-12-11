package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// editorModel is a model with the whole-change input open and an editor that does edit.
func editorModel(t *testing.T, tmp string, edit func(path string) error) *Model {
	t.Helper()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.opt.TempDir = tmp
	m.opt.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
		return func() tea.Msg { return done(edit(path)) }
	}
	m.Update(keyMsg("C"))
	if m.input == nil {
		t.Fatal("no input")
	}
	return m
}

// runEditor presses ctrl+e and feeds the editor's end back, as Bubble Tea would.
func runEditor(m *Model) {
	cmd := m.openEditor()
	if cmd == nil {
		return
	}
	m.Update(cmd())
}

func leftIn(t *testing.T, tmp string) {
	t.Helper()
	if ents, _ := os.ReadDir(tmp); len(ents) != 0 {
		t.Errorf("left behind in the temporary folder: %v", ents)
	}
}

// What the editor wrote over the limit is not cut quietly and not sent: the text is
// kept (to be shortened), the use case's limit is shown, and saving is refused. The file
// and the folder are gone.
func TestEditorOverLimit(t *testing.T) {
	t.Parallel()
	for _, n := range []int{review.MaxCommentBytes + 1, review.MaxCommentBytes + 2, 5 * review.MaxCommentBytes} {
		tmp := t.TempDir()
		m := editorModel(t, tmp, func(p string) error {
			return os.WriteFile(p, []byte(strings.Repeat("a", n)), 0o600)
		})
		runEditor(m)
		if !m.isErr || !strings.Contains(m.status, "長すぎます") {
			t.Errorf("n=%d: status %q (err %v)", n, m.status, m.isErr)
		}
		if got := len(m.input.ta.Value()); got > review.MaxCommentBytes+1 {
			t.Errorf("n=%d: read back %d bytes, more than the limit + 1", n, got)
		}
		if cmd := m.save(); cmd != nil {
			t.Errorf("n=%d: an over-long body was sent", n)
		}
		leftIn(t, tmp)
	}
}

// Exactly the limit is taken whole, and no error is shown.
func TestEditorAtLimit(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	m := editorModel(t, tmp, func(p string) error {
		return os.WriteFile(p, []byte(strings.Repeat("a", review.MaxCommentBytes)), 0o600)
	})
	runEditor(m)
	if m.isErr || len(m.input.ta.Value()) != review.MaxCommentBytes {
		t.Errorf("status %q (err %v), %d bytes", m.status, m.isErr, len(m.input.ta.Value()))
	}
	leftIn(t, tmp)
}

// The editor failing keeps what was written and says so; the folder is removed; the
// input takes keys again.
func TestEditorFails(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	m := editorModel(t, tmp, func(string) error { return errors.New("exit status 1 \x1b[2J") })
	m.input.ta.SetValue("書きかけ")
	runEditor(m)
	if !m.isErr || !strings.Contains(m.status, "エディターが失敗しました") || strings.Contains(m.status, "\x1b") {
		t.Errorf("status %q", m.status)
	}
	if m.input == nil || m.input.editing || m.input.ta.Value() != "書きかけ" {
		t.Errorf("input after the failure: %+v", m.input)
	}
	m.Update(keyMsg("x"))
	if m.input.ta.Value() != "書きかけx" {
		t.Errorf("the input does not take keys: %q", m.input.ta.Value())
	}
	leftIn(t, tmp)
}

// The editor removing the file, or turning it into a folder, is an error and not a
// crash, and nothing stays behind.
func TestEditorRemovesFile(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	m := editorModel(t, tmp, func(p string) error { return os.Remove(p) })
	runEditor(m)
	if !m.isErr || m.input.editing {
		t.Errorf("status %q editing %v", m.status, m.input.editing)
	}
	leftIn(t, tmp)

	m = editorModel(t, tmp, func(p string) error {
		if err := os.Remove(p); err != nil {
			return err
		}
		return os.Mkdir(p, 0o700)
	})
	runEditor(m)
	if !m.isErr || m.input.editing {
		t.Errorf("a folder: status %q editing %v", m.status, m.input.editing)
	}
	leftIn(t, tmp)
}

// A temporary folder that cannot be made is an error in the footer; the input stays
// usable and no editor runs.
func TestEditorNoTempDir(t *testing.T) {
	t.Parallel()
	ran := false
	m := editorModel(t, filepath.Join(t.TempDir(), "missing", "dir"), func(string) error { ran = true; return nil })
	m.input.ta.SetValue("x")
	runEditor(m)
	if ran || !m.isErr || m.input.editing {
		t.Errorf("ran %v status %q editing %v", ran, m.status, m.input.editing)
	}
	m.Update(keyMsg("y"))
	if m.input.ta.Value() != "xy" {
		t.Errorf("the input is stuck: %q", m.input.ta.Value())
	}
}

// Bytes that are not UTF-8, and a body of only white space, do not get through to saving.
func TestEditorBadBytes(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	m := editorModel(t, tmp, func(p string) error { return os.WriteFile(p, []byte("a\xff\xfeb\x00c"), 0o600) })
	runEditor(m)
	v := m.input.ta.Value()
	if strings.ContainsAny(v, "\x00\xff") || !strings.Contains(v, "a") {
		t.Errorf("value %q", v)
	}
	// What the TUI would save is valid text.
	if err := review.ValidateCommentBody(v); err != nil {
		t.Errorf("the value %q is not saveable: %v", v, err)
	}
	leftIn(t, tmp)
}

// Keys during the editor's run are not taken (the input is on hold); and ctrl+e in the
// whole-change input of a model without an editor says so.
func TestEditorOnHold(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.Update(keyMsg("C"))
	m.Update(keyMsg("ctrl+e"))
	if !strings.Contains(m.status, "エディターが設定されていません") {
		t.Errorf("status %q", m.status)
	}
	m.input.editing = true
	m.Update(keyMsg("z"))
	m.Update(keyMsg("esc"))
	m.Update(keyMsg("ctrl+s"))
	if m.input == nil || m.input.ta.Value() != "" {
		t.Errorf("a key was taken while the editor ran: %+v", m.input)
	}
}

// The editor's end after the input is gone (the user could not, but a late message may
// come) removes the folder and does not crash.
func TestEditorDoneWithoutInput(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	dir, err := os.MkdirTemp(tmp, "yugao-edit-")
	if err != nil {
		t.Fatal(err)
	}
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.Update(editorDoneMsg{dir: dir, path: filepath.Join(dir, "comment.md")})
	leftIn(t, tmp)
}
