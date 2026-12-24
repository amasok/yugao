package tui

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// editorPeek is peekDash with an input open on the preview of #52 (e), whose editor writes
// text and is run by the program, as tea.ExecProcess: ended is what it tells then.
func editorPeek(t *testing.T, text string) (c *CrossModel, tmp string, ended *func(error) tea.Msg) {
	t.Helper()
	c, _, _ = peekDash(t, 120, 40)
	tmp, ended = t.TempDir(), new(func(error) tea.Msg)
	peek := c.opt.Peek
	c.opt.Peek = func(ctx context.Context, name string) (Options, func() error, error) {
		o, cl, err := peek(ctx, "api")
		o.TempDir = tmp
		o.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
			*ended = func(err error) tea.Msg {
				if werr := os.WriteFile(path, []byte(text), 0o600); werr != nil {
					t.Error(werr)
				}
				return done(err)
			}
			return tea.Exec(nil, *ended)
		}
		return o, cl, err
	}
	c.dash.tab = tabAgent
	peekPress(c, "k", "j", "e")
	if !c.peekTyping() {
		t.Fatalf("no input: %q", c.status)
	}
	return c, tmp, ended
}

// row52Gone reads the pull requests again: #52 is there no more, and the cursor is on web's
// #318, whose change is in its store.
func row52Gone(t *testing.T, c *CrossModel) {
	t.Helper()
	web := okRepo("web")
	web.Theirs = map[int]string{318: "chg_web00000000000000000001"}
	web.TheirsOpen = []readmodel.TheirsRow{{Number: 318, ChangeID: "chg_web00000000000000000001", Title: "Fix header layout"}}
	c.repos["web"] = web
	giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		{Key: "web", Repo: "web", Number: 318, Title: "Fix header layout", Author: "bob", Ask: "direct", UpdatedAt: reposNow.Add(-time.Hour)},
	}}})
	if r, ok := c.peekRow(); !ok || r.Number != 318 {
		t.Fatalf("on the row %+v (%v)", r, ok)
	}
}

// rested ends the wait of the cursor on its row.
func rested(c *CrossModel) tea.Cmd {
	_, cmd := c.Update(late.Of(peekWaitTicket(c.peek.seq), struct{}{}))
	return cmd
}

// The row picked goes away between ctrl+e and the editor's start: the input being written
// stays with its preview, the editor runs, and its folder is removed. The next row is read
// once the input is closed.
func TestDashPeekStaysWhileTyping(t *testing.T) {
	t.Parallel()
	for _, typing := range []bool{true, false} {
		c, tmp, ended := editorPeek(t, "written in the editor")
		if !typing {
			peekPress(c, "esc")
			peekPress(c, "y") // (the input's text is thrown away, when it is asked)
			if c.peekTyping() {
				t.Fatal("the input is still open")
			}
		}
		var editor tea.Cmd
		if typing {
			_, editor = c.Update(keyMsg("ctrl+e"))
			if es, _ := os.ReadDir(tmp); editor == nil || len(es) != 1 {
				t.Fatalf("the editor is not to be run: %d folders", len(es))
			}
		}
		pm := c.peek.m
		row52Gone(t, c)
		peekPump(c, rested(c), 0)
		if stays := c.peek.m == pm; stays != typing {
			t.Errorf("typing %v: the preview's screen stays %v", typing, stays)
		}
		if !typing {
			continue
		}
		ran := runEditors(c, editor, ended)
		if ran != 1 {
			t.Errorf("%d editors ran", ran)
		}
		if es, _ := os.ReadDir(tmp); len(es) != 0 {
			t.Errorf("%d folders of the editor left", len(es))
		}
		if in := pm.input; c.editorOpen || in == nil || in.body() != "written in the editor" {
			t.Errorf("the editor open %v, an input %v", c.editorOpen, in != nil)
		}
		peekPress(c, "esc", "y")
		if c.peekTyping() {
			t.Fatal("the input is still open")
		}
		peekPump(c, rested(c), 0)
		if c.peek.key != "web" {
			t.Errorf("the next row was not read: %q", c.peek.key)
		}
	}
}

// runEditors gives c what cmd brings as the program does: an editor it is asked to run
// tells ended.
func runEditors(c *CrossModel, cmd tea.Cmd, ended *func(error) tea.Msg) (ran int) {
	for _, msg := range msgsOf(cmd) {
		if ty := reflect.TypeOf(msg); ty != nil && ty.PkgPath() == teaPkg && ty.Name() == "execMsg" {
			ran++
			msg = (*ended)(nil)
		} else if _, ok := msg.(prevMsg); !ok {
			continue
		}
		_, next := c.Update(msg)
		ran += runEditors(c, next, ended)
	}
	return ran
}
