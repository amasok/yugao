package tui

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// slowEnd is work that goes on after it was canceled: it writes into dir only once the test
// it is of cleans up (or, when nothing waits for it, is over).
type slowEnd struct {
	dir    string
	began  chan struct{}
	over   chan struct{} // closed once the test it is of is over
	wrote  atomic.Bool
	failed atomic.Value // why the write failed, a string
}

func (s *slowEnd) run(ctx context.Context) {
	close(s.began)
	<-ctx.Done()
	await.Poll(func() bool {
		select {
		case <-s.over:
			return true
		default:
			return await.Blocked("await.(*Program).WaitGone")
		}
	})
	if err := os.WriteFile(filepath.Join(s.dir, "late"), nil, 0o600); err != nil {
		s.failed.Store(err.Error())
	}
	s.wrote.Store(true)
}

func (s *slowEnd) Peek(ctx context.Context, name string) (readmodel.CrossRepo, error) {
	s.run(ctx)
	return readmodel.CrossRepo{Name: name, Status: readmodel.CrossNoData}, nil
}

// A test's cleanup comes back only once all that its program began has ended, so that nothing
// is written into the temporary folders while they are removed (#127): a command, one in a
// batch, and a reading that app.Cross left behind when it was canceled.
func TestCleanupWaitsForTheProgram(t *testing.T) {
	t.Parallel()
	cross := func(t *testing.T, p app.Peeker) *crossRun {
		return startDash(t, CrossOptions{Cross: app.NewCross(tuiFixedFolders{repos: []app.RegisteredRepo{{Key: "/f/api", Name: "api", Path: "/f/api"}}},
			p, nil, nil, app.SystemClock{}), Folder: t.TempDir(), Auto: -1, Poll: -1, PlannedPoll: -1})
	}
	// late sends the program of r's test a command that ends late.
	late := func(tm interface{ Send(tea.Msg) }, s *slowEnd, ctx func(*Model) context.Context) {
		tm.Send(onModel(func(m *Model) tea.Cmd {
			c := ctx(m)
			return tea.Batch(tea.Tick(time.Hour, nil), func() tea.Msg { s.run(c); return nil })
		}))
	}
	for name, start := range map[string]func(t *testing.T, s *slowEnd){
		"a reading left behind": func(t *testing.T, s *slowEnd) { cross(t, s) },
		"a command in a batch": func(t *testing.T, s *slowEnd) {
			q, _ := fakeFixture()
			late(start(t, q.options()).tm, s, func(m *Model) context.Context { return m.ctx })
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := &slowEnd{began: make(chan struct{}), over: make(chan struct{})}
			t.Run("run", func(t *testing.T) {
				s.dir = t.TempDir()
				start(t, s)
				await.Closed(t, "the work begun", s.began)
			})
			wrote := s.wrote.Load()
			close(s.over)
			if !wrote {
				t.Error("the test was over with the program's work still going on")
			}
			await.Until(t, "the work's end", s.wrote.Load)
			if why := s.failed.Load(); why != nil {
				t.Errorf("written once the folder was gone: %v", why)
			}
		})
	}
}
