package tui

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// ctrl+e writes the comment to a file only the user can read, in a directory only the
// user can open, reads back what the editor wrote through termsafe, and removes both.
func TestEditor(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	tmp := t.TempDir()
	var seen string
	opt := q.writeOptions()
	opt.TempDir = tmp
	opt.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
		return func() tea.Msg {
			if runtime.GOOS != "windows" {
				fi, err := os.Stat(path)
				if err != nil || fi.Mode().Perm() != 0o600 {
					t.Errorf("the file is %v, %v", fi.Mode(), err)
				}
				di, err := os.Stat(filepath.Dir(path))
				if err != nil || di.Mode().Perm() != 0o700 {
					t.Errorf("the directory is %v, %v", di.Mode(), err)
				}
			}
			b, _ := os.ReadFile(path)
			seen = string(b)
			if err := os.WriteFile(path, []byte("エディターで\x1b]52;c;aGk=\x07書いた"), 0o600); err != nil {
				t.Error(err)
			}
			return done(nil)
		}
	}
	r := start(t, opt)
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("C 全体のコメント")
	r.key("C")
	r.waitFor("全体のコメント")
	r.typeText("下書き")
	r.key("ctrl+e")
	r.waitFor("エディターで]52;c;aGk=書いた")
	if seen != "下書き" {
		t.Errorf("the editor got %q", seen)
	}
	if strings.Contains(r.raw(), "\x1b]52") {
		t.Error("the escape the editor wrote reached the screen")
	}
	if ents, _ := os.ReadDir(tmp); len(ents) != 0 {
		t.Errorf("left behind: %v", ents)
	}
	r.key("ctrl+s")
	r.waitFor("会話に置きました") // (one's own change: a talk with the agent)
	ths := q.fakeThreads(c.ov.ID)
	q.mu.Lock()
	msgs := append([]readmodel.Message{}, c.msgs...)
	q.mu.Unlock()
	if len(ths) != 1 || ths[0].Anchor != nil || len(ths[0].Comments) != 0 || len(msgs) != 1 ||
		msgs[0].Thread != ths[0].ID || msgs[0].Body.String() != "エディターで]52;c;aGk=書いた" {
		t.Fatalf("threads = %+v, messages %+v", ths, msgs)
	}
}

// When [ui] editor was refused (config.toml writable by others), the editor still opens
// ($VISUAL / $EDITOR) and the status line says why the setting was not used.
func TestEditorRefusedSaysWhy(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	opt := q.writeOptions()
	opt.TempDir = t.TempDir()
	opt.EditorRefused = "設定ファイルをほかの人が書けるので [ui] editor を使いません"
	opt.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
		return func() tea.Msg {
			if err := os.WriteFile(path, []byte("書いた"), 0o600); err != nil {
				t.Error(err)
			}
			return done(nil)
		}
	}
	r := start(t, opt)
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("C 全体のコメント")
	r.key("C")
	r.waitFor("全体のコメント")
	r.key("ctrl+e")
	r.waitFor("書いた")
	r.waitFor("[ui] editor を使いません")
}

// esc with something written asks before dropping it; with nothing, it just closes.
func TestInputEscAsks(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.Update(keyMsg("C"))
	if m.input == nil {
		t.Fatal("C did not open the input")
	}
	m.Update(keyMsg("esc"))
	if m.input != nil {
		t.Fatal("esc with nothing written did not close")
	}
	m.Update(keyMsg("C"))
	m.Update(keyMsg("a"))
	m.Update(keyMsg("esc"))
	if m.input == nil || !m.input.asking || !strings.Contains(screenOf(m), "書きかけを捨てますか (y/N)") {
		t.Fatalf("esc did not ask:\n%s", screenOf(m))
	}
	m.Update(keyMsg("n"))
	if m.input == nil || m.input.ta.Value() != "a" {
		t.Fatal("n dropped what was written")
	}
	m.Update(keyMsg("esc"))
	m.Update(keyMsg("y"))
	if m.input != nil {
		t.Fatal("y did not drop it")
	}
}

// A body over the limit is refused before the use case, and the input stays open.
func TestInputTooLong(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.Update(keyMsg("C"))
	m.input.ta.SetValue(strings.Repeat("a", review.MaxCommentBytes+1))
	if cmd := m.save(); cmd != nil || m.input == nil || !m.isErr {
		t.Fatalf("a long body was sent (status %q)", m.status)
	}
}

// The thread screen edits and deletes the user's draft through the use cases.
func TestThreadDraftEditDelete(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	ctx := context.Background()
	if _, err := q.writes().AddComment(ctx, me, app.CommentInput{Change: c.ov.ID, Body: "最初の文"}); err != nil {
		t.Fatal(err)
	}
	r := start(t, q.writeOptions())
	r.waitFor("下書き 1")
	r.key("enter")
	r.waitFor("スレッド (未解決 0 / 全 1)")
	r.key("t")
	r.waitFor("スレッド (1)")
	r.key("enter")
	r.waitFor("e 下書きを直す")
	r.key("e")
	r.waitFor("下書きを直す (")
	r.key("ctrl+a") // the textarea's start of line
	r.typeText("直した")
	r.key("ctrl+s")
	r.waitFor("下書きを直しました")
	r.waitFor("直した最初の文")
	r.key("D")
	r.waitFor("下書きを消します。よろしいですか (y/N)")
	r.key("y")
	r.waitFor("下書きを消しました")
	r.waitFor("スレッド (0)")
	if ths := q.fakeThreads(c.ov.ID); len(ths) != 0 {
		t.Fatalf("threads = %+v", ths)
	}
}
