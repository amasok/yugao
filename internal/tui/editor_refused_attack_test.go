package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
)

const refusedText = "設定ファイルをほかの人が書けるので [ui] editor を使いません"

// The reason is on the status line as the editor opens, in every input that has ctrl+e.
func TestEditorRefusedStatusAtOpen(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.opt.TempDir = t.TempDir()
	m.opt.EditorRefused = refusedText
	ran := 0
	m.opt.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
		ran++
		return nil
	}
	m.Update(keyMsg("C"))
	m.Update(keyMsg("ctrl+e"))
	if ran != 1 {
		t.Fatalf("the editor ran %d times", ran)
	}
	if m.status != refusedText || m.isErr {
		t.Errorf("status %q (err %v)", m.status, m.isErr)
	}
}

// Without a refusal there is no such line; without an editor there is only the
// "not set" line, not the reason.
func TestEditorNotRefusedNoReason(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.opt.TempDir = t.TempDir()
	m.opt.RunEditor = func(string, func(error) tea.Msg) tea.Cmd { return nil }
	m.Update(keyMsg("C"))
	m.Update(keyMsg("ctrl+e"))
	if strings.Contains(m.status, "[ui] editor") {
		t.Errorf("status %q", m.status)
	}

	m2 := diffModel([]readmodel.DiffFile{sampleFile()})
	m2.opt.EditorRefused = refusedText
	m2.Update(keyMsg("C"))
	m2.Update(keyMsg("ctrl+e"))
	if strings.Contains(m2.status, "[ui] editor") || !strings.Contains(m2.status, "エディターが設定されていません") {
		t.Errorf("status without a runner %q", m2.status)
	}
}

// The editor failing does not hide the reason: both are on the status line (issue #83).
func TestEditorRefusedKeptWhenTheEditorFails(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.opt.TempDir = t.TempDir()
	m.opt.EditorRefused = refusedText
	var done func(error) tea.Msg
	m.opt.RunEditor = func(_ string, d func(error) tea.Msg) tea.Cmd { done = d; return nil }
	m.Update(keyMsg("C"))
	m.Update(keyMsg("ctrl+e"))
	if done == nil {
		t.Fatal("the editor did not run")
	}
	m.Update(done(errors.New("exec: \"vi\": not found")))
	if !strings.Contains(m.status, refusedText) || !strings.Contains(m.status, "エディターが失敗しました") || !m.isErr {
		t.Errorf("status %q (err %v)", m.status, m.isErr)
	}
}

// Every ctrl+e says it again (the status line is cleared by other keys in between).
func TestEditorRefusedSaysItEachTime(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.opt.TempDir = t.TempDir()
	m.opt.EditorRefused = refusedText
	m.opt.RunEditor = func(string, func(error) tea.Msg) tea.Cmd { return nil }
	m.Update(keyMsg("C"))
	for i := 0; i < 3; i++ {
		m.setStatus("")
		m.input.editing = false
		m.Update(keyMsg("ctrl+e"))
		if m.status != refusedText {
			t.Errorf("round %d: status %q", i, m.status)
		}
	}
}
