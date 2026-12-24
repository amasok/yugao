package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
)

// What a write or a start behind the screen ended with is told on the screen on show then,
// and what was read for another change is not taken (#347).

// writesTold are writes of the view itself, each ending with err.
func writesTold(err error) map[string]func(c *CrossModel) tea.Cmd {
	return map[string]func(c *CrossModel) tea.Cmd{
		"the folder's place": func(c *CrossModel) tea.Cmd {
			c.opt.Cross = &writeCross{err: err}
			return c.writePlace("", "written")
		},
		"register": func(c *CrossModel) tea.Cmd {
			c.opt.Repos = &writeRepos{err: err}
			return c.writeRegister(&getPlan{}, false)
		},
	}
}

// A write of the view that failed is told wherever the user is by then: in the repository
// gone into, once it is open while it was being opened, or back on the view.
func TestViewWriteFailureIsTold(t *testing.T) {
	t.Parallel()
	const word = "disk full"
	for name := range writesTold(nil) {
		for _, tc := range []struct {
			where string
			move  func(c *CrossModel) (then func()) // then: after the write's message
			in    bool
			also  string // what is told with it
		}{
			{"on the view", func(*CrossModel) func() { return nil }, false, ""},
			{"gone in", func(c *CrossModel) func() { goIn(t, c, "", enterReq{}); return nil }, true, ""},
			{"gone in and back", func(c *CrossModel) func() { goIn(t, c, "", enterReq{}); c.leave(); return nil }, false, ""},
			{"being opened", func(c *CrossModel) func() { return opening(c, nil) }, true, ""},
			{"not opened", func(c *CrossModel) func() { return opening(c, errors.New("no such store")) }, false, "no such store"},
		} {
			for _, fail := range []bool{true, false} {
				var err error
				if fail {
					err = errors.New(word)
				}
				c := backModel(t)
				cmd := writesTold(err)[name](c)
				then := tc.move(c)
				c.Update(cmd())
				if then != nil {
					then()
				}
				if (c.inner != nil) != tc.in {
					t.Fatalf("%s, %s: inside %v", name, tc.where, !tc.in)
				}
				got, isErr := c.status, c.isErr
				if tc.in {
					got, isErr = c.inner.status, c.inner.isErr
				}
				if told := isErr && strings.Contains(got, word); told != fail || !strings.Contains(got, tc.also) {
					t.Errorf("%s, %s, fail %v: said %q", name, tc.where, fail, got)
				}
			}
		}
	}
}

// opening goes into api, whose opening ends with err at what it gives back.
func opening(c *CrossModel, err error) func() {
	c.opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		return Options{Poll: -1, SyncPoll: -1}, nil, err
	}
	cmd := c.enter(enterReq{name: "api"})
	return func() { c.Update(cmd()) }
}

// A failure told for one going in is not told again at the next.
func TestViewWriteFailureIsToldOnce(t *testing.T) {
	t.Parallel()
	c := backModel(t)
	cmd := writesTold(errors.New("disk full"))["register"](c)
	then := opening(c, nil)
	c.Update(cmd())
	then()
	c.leave()
	opening(c, nil)()
	if c.inner == nil || c.inner.status != "" {
		t.Errorf("told again: %+v", c.inner)
	}
}

// ctxRepos is a registration whose write fails when its context was stopped.
type ctxRepos struct {
	fakeRepoReg
	err error
}

func (w *ctxRepos) RegisterRepos(ctx context.Context, _ []app.RepoAdd, _ bool) error {
	w.err = ctx.Err()
	return w.err
}

// The registration goes on being written once the user went into a repository: going in
// stops the view's readings alone.
func TestRegisterIsNotStoppedByGoingIn(t *testing.T) {
	t.Parallel()
	c := backModel(t)
	w := &ctxRepos{}
	c.opt.Repos = w
	cmd := c.writeRegister(&getPlan{}, false)
	opening(c, nil)
	cmd()
	if w.err != nil {
		t.Errorf("stopped: %v", w.err)
	}
}
