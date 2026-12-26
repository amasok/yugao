package webui

import (
	"context"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/wire"
)

// silent is GitHub while it takes requests and does not answer the next n of them in time.
type silent struct {
	next http.RoundTripper
	n    atomic.Int32
}

func (s *silent) RoundTrip(r *http.Request) (*http.Response, error) {
	if s.n.Add(-1) < 0 {
		return s.next.RoundTrip(r)
	}
	// (written: it is not that GitHub could not be reached)
	if tr := httptrace.ContextClientTrace(r.Context()); tr != nil && tr.WroteRequest != nil {
		tr.WroteRequest(httptrace.WroteRequestInfo{})
	}
	return nil, context.DeadlineExceeded
}

// silentFixture is newFixture with a second change on main, over a silent GitHub.
func silentFixture(t *testing.T) (*fixture, *silent) {
	t.Helper()
	s := &silent{}
	var f *fixture // (GitHub is asked only once the screens are read)
	f = newFixtureOf(t, []wire.Option{wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		s.next = f.fake.Client().Transport
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(&http.Client{Transport: s}))
	})})
	f.repo.Feature("feat/w", "w.go", "x\n")
	f.repo.Git("checkout", "-q", "main")
	if _, err := f.s.Review.StartReview(bg, actor.AgentCLI, app.StartInput{Head: "feat/w", Title: "w の題", Body: "本文"}); err != nil {
		t.Fatal(err)
	}
	return f, s
}

// GitHub does not answer one screen in time: that one does not open, and the others are on
// the page. Read again, it opens.
func TestScreensWhenGitHubIsSilentOnce(t *testing.T) {
	t.Parallel()
	f, s := silentFixture(t)
	list := func(want int) {
		t.Helper()
		sj := f.screens()
		n := 0
		for _, sc := range sj.Screens {
			switch {
			case sc.Screen.Kind != readmodel.ScreenPublish:
			case sc.Screen.Opens:
				n++
			case !slices.ContainsFunc(sc.Screen.WhyNot, func(w termsafe.Text) bool { return strings.Contains(w.String(), "時間が足りず") }):
				t.Errorf("why not = %q", sc.Screen.WhyNot)
			}
		}
		if len(sj.Screens) != 2 || n != want {
			t.Errorf("%d of %d open, want %d", n, len(sj.Screens), want)
		}
	}
	refresh := func() {
		t.Helper()
		f.now.add(RefreshGap)
		if code, body := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
			t.Errorf("refresh = %d %s", code, body)
		}
	}
	list(2)
	s.n.Store(1)
	refresh()
	list(1)
	refresh()
	list(2)
}
