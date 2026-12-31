package webui

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
	down atomic.Bool // it is not reached at all

	mu    sync.Mutex
	until []time.Time // the deadline each request was made with (zero: none)
}

// deadlines are those of the requests since it was asked last.
func (s *silent) deadlines() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.until
	s.until = nil
	return out
}

func (s *silent) RoundTrip(r *http.Request) (*http.Response, error) {
	until, _ := r.Context().Deadline()
	s.mu.Lock()
	s.until = append(s.until, until)
	s.mu.Unlock()
	if s.down.Load() {
		return nil, &net.OpError{Op: "dial", Err: errors.New("no route")}
	}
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
func silentFixture(t *testing.T, opts ...func(*Options)) (*fixture, *silent) {
	t.Helper()
	s := &silent{}
	var f *fixture // (GitHub is asked only once the screens are read)
	f = newFixtureOf(t, []wire.Option{wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		s.next = f.fake.Client().Transport
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(&http.Client{Transport: s}))
	})}, opts...)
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

// Why the list ran out of time is in the server's log, once for the screens it is the same
// for, without the words of the network.
func TestScreensLateLogged(t *testing.T) {
	t.Parallel()
	var buf syncBuf
	f, s := silentFixture(t, func(o *Options) { o.Log = &buf })
	f.screens()
	if got := buf.String(); strings.Contains(got, "時間が足りず") {
		t.Errorf("in time: logged %q", got)
	}
	for _, late := range []int32{1, 2} {
		s.n.Store(late)
		f.now.add(RefreshGap)
		before := len(buf.String())
		if code, body := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
			t.Fatalf("refresh = %d %s", code, body)
		}
		got := buf.String()[before:]
		if strings.Count(got, "時間が足りず、画面を作れません") != 1 || !strings.HasSuffix(got, "): context deadline exceeded\n") || strings.Contains(got, "http") {
			t.Errorf("%d late: logged %q", late, got)
		}
	}
}

// realRepo is a section over real use cases.
type realRepo struct {
	*fakeRepo
	pub Publisher
}

func (r realRepo) Publisher() Publisher { return r.pub }

// realSource is the sections of repos, in the order of scopes.
type realSource struct {
	scopes []string
	repos  map[string]realRepo
}

func (s realSource) Sections(context.Context) (SectionList, error) {
	var l SectionList
	for _, x := range s.scopes {
		l.Sections = append(l.Sections, SectionIn{Scope: x, Status: readmodel.CrossOK, Approvals: 1})
	}
	return l, nil
}

func (s realSource) Open(_ context.Context, scope string) (Repo, error) { return s.repos[scope], nil }

// GitHub does not answer in time while the first of two sections is read: what is read after
// it, of either, ends at the same moment.
func TestScreensOfSectionsShareTheWait(t *testing.T) {
	t.Parallel()
	a, sa := silentFixture(t)
	b, sb := silentFixture(t)
	src := realSource{scopes: []string{"acme/api", "acme/web"}, repos: map[string]realRepo{
		"acme/api": {&fakeRepo{}, a.s.Publish}, "acme/web": {&fakeRepo{}, b.s.Publish}}}
	f := &fixture{t: t, now: a.now, key: a.key, creds: a.creds}
	f.srv = f.start(Options{Repos: src, Credentials: f.creds, Now: f.now.Now})
	f.hc, f.csrf = f.login(f.srv)
	for _, x := range src.scopes {
		if code, body := f.post("/api/repos/open", map[string]string{"scope": x}); code != http.StatusOK {
			t.Fatalf("open = %d %s", code, body)
		}
	}
	refresh := func() (first, second []time.Time) {
		t.Helper()
		sa.deadlines()
		sb.deadlines()
		f.now.add(RefreshGap)
		if code, body := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
			t.Fatalf("refresh = %d %s", code, body)
		}
		return sa.deadlines(), sb.deadlines()
	}
	sa.n.Store(1)
	first, second := refresh()
	if len(first) < 2 || !first[0].IsZero() || first[1].IsZero() || len(second) == 0 {
		t.Fatalf("read until %v, then %v", first, second)
	}
	for _, at := range append(first[1:], second...) {
		if !at.Equal(first[1]) {
			t.Errorf("read until %v, want %v", at, first[1])
		}
	}
	// (the next list waits anew)
	first, second = refresh()
	for _, at := range append(first, second...) {
		if !at.IsZero() {
			t.Errorf("read until %v, with GitHub answering", at)
		}
	}
}
