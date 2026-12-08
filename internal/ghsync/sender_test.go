package ghsync

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

func TestMain(m *testing.M) { testguard.Main(m) }

var ctx = context.Background()

const tok, otherTok = "abcdefghijABCDEFGHIJ01", "abcdefghijABCDEFGHIJ02"

func sender(t *testing.T) (*Sender, *fakegithub.Pulls) {
	t.Helper()
	f := fakegithub.New(t)
	p := f.ServePulls("octo", "hello")
	s := New(nil, WithClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
	}))
	return s, p
}

func createOp() outbox.Op {
	return outbox.Op{Kind: outbox.KindCreatePR, Marker: tok, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Create: &outbox.CreatePayload{Owner: "octo", Name: "hello", RepoID: "R_1", Base: "main", Head: "feat/x"}}
}

// The look takes only a pull request of the viewer, from the branch into the base, whose
// body ends with one of the change's markers; the oldest when there are two.
func TestFind(t *testing.T) {
	s, p := sender(t)
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: "made in the browser"})
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: "x\n\n" + outbox.Marker(tok), AuthorID: "U_other", AuthorLogin: "other", State: "CLOSED"})
	p.Add(fakegithub.PR{Head: "feat/x", Base: "dev", Body: outbox.Marker(tok), State: "CLOSED"})
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: "<!-- yugao:op=" + tok + " --> then more", State: "CLOSED"})
	got := s.Find(ctx, createOp(), []string{tok}, time.Time{})
	if got.Found != nil || got.Other != 1 || !got.Complete || got.Failed != nil {
		t.Fatalf("find = %+v", got)
	}
	a := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: "y\n\n" + outbox.Marker(otherTok), State: "CLOSED"})
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: outbox.Marker(tok), State: "CLOSED"})
	got = s.Find(ctx, createOp(), []string{tok, otherTok}, time.Time{})
	if got.Found == nil || got.Found.Number != a.Number || !strings.Contains(got.Found.Warning, "2 つ以上") {
		t.Fatalf("find = %+v", got)
	}
}

// Another repository's node id (not its name) is another repository.
func TestFindOtherRepository(t *testing.T) {
	s, _ := sender(t)
	o := createOp()
	o.Create.RepoID = "R_other"
	if got := s.Find(ctx, o, []string{tok}, time.Time{}); !got.Moved {
		t.Errorf("find = %+v", got)
	}
}

// More pull requests than one look reads: the look is still complete when the oldest it
// read is older than the create's first send.
func TestFindManyPullRequests(t *testing.T) {
	s, p := sender(t)
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 25; i++ {
		p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: "n", State: "CLOSED", CreatedAt: old.Add(time.Duration(i) * time.Hour)})
	}
	// The look reads the newest 20 (from 5 h): a create first sent at 2 h may be older.
	if got := s.Find(ctx, createOp(), []string{tok}, old.Add(2*time.Hour)); got.Complete {
		t.Errorf("sent before the oldest read: %+v", got)
	}
	if got := s.Find(ctx, createOp(), []string{tok}, old.Add(30*time.Hour)); !got.Complete {
		t.Errorf("sent after the oldest read: %+v", got)
	}
}

// The newest 20 of the head's name are all from forks: none is kept, yet they are older
// than the first send, so every pull request made since was read.
func TestFindForksFillThePage(t *testing.T) {
	s, p := sender(t)
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 25; i++ {
		p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: "n", Cross: true, CreatedAt: old.Add(time.Duration(i) * time.Hour)})
	}
	if got := s.Find(ctx, createOp(), []string{tok}, old.Add(30*time.Hour)); !got.Complete || got.Found != nil {
		t.Errorf("forks only: %+v", got)
	}
	if got := s.Find(ctx, createOp(), []string{tok}, old.Add(2*time.Hour)); got.Complete {
		t.Errorf("sent before the oldest read: %+v", got)
	}
}

func TestLoginErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want error
	}{
		{github.ErrGHNotFound, outbox.ErrNoGH},
		{&github.GHError{Message: "not logged in"}, outbox.ErrNotLoggedIn},
		{github.ErrUnauthorized, outbox.ErrNotLoggedIn},
		{&github.TransportError{Err: errors.New("dial")}, outbox.ErrOffline},
	} {
		s := New(nil, WithClient(func(context.Context) (*github.Client, error) { return nil, tc.err }))
		if _, err := s.Viewer(ctx); !errors.Is(err, tc.want) {
			t.Errorf("%v: %v", tc.err, err)
		}
	}
}

// A token GitHub refused is asked of gh again next time.
func TestForgetsRefusedToken(t *testing.T) {
	f := fakegithub.New(t)
	made := 0
	s := New(nil, WithClient(func(context.Context) (*github.Client, error) {
		made++
		return github.New("gho_test", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
	}))
	f.Fail("Viewer", 401, "Bad credentials")
	if _, err := s.Viewer(ctx); !errors.Is(err, outbox.ErrNotLoggedIn) {
		t.Fatalf("viewer = %v", err)
	}
	f.Answer("Viewer", `{"viewer":{"id":"U_me","login":"me"}}`)
	if v, err := s.Viewer(ctx); err != nil || v.Login != "me" || made != 2 {
		t.Errorf("viewer = %+v %v (made %d)", v, err, made)
	}
}

// #43 の 1: the account is asked of gh again each time it is checked (the screen, before
// each send), so that one switched with `gh auth switch` meanwhile is the one compared,
// and written as.
func TestViewerFollowsTheSwitchedAccount(t *testing.T) {
	a, b := fakegithub.New(t), fakegithub.New(t)
	a.Answer("Viewer", `{"viewer":{"id":"U_me","login":"me"}}`)
	b.Answer("Viewer", `{"viewer":{"id":"U_other","login":"other"}}`)
	fakes := []*fakegithub.Server{a, b}
	made := 0
	s := New(nil, WithClient(func(context.Context) (*github.Client, error) {
		f := fakes[min(made, 1)]
		made++
		return github.New("gho_test", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
	}))
	if v, err := s.Viewer(ctx); err != nil || v.Login != "me" {
		t.Fatalf("viewer = %+v %v", v, err)
	}
	if v, err := s.Viewer(ctx); err != nil || v.ID != "U_other" {
		t.Errorf("after the switch: viewer = %+v %v (made %d)", v, err, made)
	}
	// What is written after the check goes with the client of the account checked.
	if c, err := s.gh(ctx); err != nil || c == nil || made != 2 {
		t.Errorf("client after the check: made %d, %v", made, err)
	}
}

// GitHub's time runs on from its last answer.
func TestNowIsGitHubs(t *testing.T) {
	s := New(nil)
	d := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	s.saw(d)
	if n := s.Now(); n.Before(d) || n.Sub(d) > time.Minute {
		t.Errorf("now = %v", n)
	}
}

func TestClip(t *testing.T) {
	got := clip("a\x1b[31m\nb " + strings.Repeat("x", 300))
	if strings.ContainsRune(got, 0x1b) || strings.Contains(got, "\n") || len([]rune(got)) != outbox.MaxMessage {
		t.Errorf("clip = %q", got)
	}
}
