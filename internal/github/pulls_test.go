package github

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// githubDate is the Date the fake GitHub answers with.
var githubDate = time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)

func fakePulls(t *testing.T) (*fakegithub.Server, *fakegithub.Pulls, *Client) {
	t.Helper()
	f := fakegithub.New(t)
	f.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Date", githubDate.Format(http.TimeFormat))
			next.ServeHTTP(w, r)
		})
	})
	p := f.ServePulls("octo", "hello")
	return f, p, newClient(t, f.URL+"/graphql", f.Client())
}

func newPR() NewPullRequest {
	return NewPullRequest{Owner: "octo", Name: "hello", RepositoryID: "R_1", Base: "main", Head: "feat/x",
		Title: "Add x", Body: "body\n\n<!-- yugao:op=aaaaaaaaaaaaaaaaaaaaaa -->"}
}

// A create sends the fixed mutation with every value as a variable, and reads the pull
// request made with GitHub's time of the answer.
func TestCreatePullRequest(t *testing.T) {
	for _, draft := range []bool{false, true} {
		f, p, c := fakePulls(t)
		in := newPR()
		in.Draft = draft
		got, err := c.CreatePullRequest(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		want := CreatedPullRequest{ID: "PR_1", Number: 1, URL: "https://github.com/octo/hello/pull/1", Date: githubDate}
		if got != want {
			t.Errorf("draft %v: made %+v, want %+v", draft, got, want)
		}
		cr := p.Creates()
		if len(cr) != 1 || cr[0].Draft != draft || cr[0].Base != "main" || cr[0].Head != "feat/x" || cr[0].Title != "Add x" || cr[0].Body != in.Body {
			t.Errorf("draft %v: asked %+v", draft, cr)
		}
		q := f.Queries()
		if len(q) != 1 || strings.Contains(q[0].Query, "feat/x") || strings.Contains(q[0].Query, "Add x") {
			t.Errorf("the values are not only in the variables: %+v", q)
		}
	}
}

// What each failure of a create says of whether the pull request may have been made.
func TestCreatePullRequestFailures(t *testing.T) {
	ctx := context.Background()
	t.Run("already exists", func(t *testing.T) {
		_, p, c := fakePulls(t)
		p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
		_, err := c.CreatePullRequest(ctx, newPR())
		if !IsPullRequestExists(err) || DeliveryOf(err) != Refused || IsDraftUnsupported(err) {
			t.Errorf("err = %v (%v)", err, DeliveryOf(err))
		}
	})
	t.Run("a closed one does not count", func(t *testing.T) {
		_, p, c := fakePulls(t)
		p.Add(fakegithub.PR{Head: "feat/x", Base: "main", State: "CLOSED"})
		if _, err := c.CreatePullRequest(ctx, newPR()); err != nil {
			t.Error(err)
		}
	})
	t.Run("no drafts", func(t *testing.T) {
		_, p, c := fakePulls(t)
		p.NoDrafts(true)
		in := newPR()
		in.Draft = true
		_, err := c.CreatePullRequest(ctx, in)
		if !IsDraftUnsupported(err) || DeliveryOf(err) != Refused || IsPullRequestExists(err) {
			t.Errorf("err = %v", err)
		}
		if len(p.List()) != 0 {
			t.Error("made a pull request")
		}
	})
	t.Run("answer lost after it was made", func(t *testing.T) {
		f, p, c := fakePulls(t)
		f.CutAfter("CreatePullRequest", 1)
		_, err := c.CreatePullRequest(ctx, newPR())
		var te *TransportError
		if !errors.As(err, &te) || !te.Sent || DeliveryOf(err) != Unknown {
			t.Errorf("err = %#v (%v)", err, DeliveryOf(err))
		}
		if len(p.List()) != 1 {
			t.Errorf("pulls = %+v", p.List())
		}
	})
	t.Run("not connected", func(t *testing.T) {
		f, p, c := fakePulls(t)
		f.Close()
		_, err := c.CreatePullRequest(ctx, newPR())
		if DeliveryOf(err) != NotReached {
			t.Errorf("err = %v (%v)", err, DeliveryOf(err))
		}
		if len(p.Creates()) != 0 {
			t.Error("the create arrived")
		}
	})
	t.Run("cancelled before sending", func(t *testing.T) {
		_, p, c := fakePulls(t)
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		_, err := c.CreatePullRequest(cctx, newPR())
		if DeliveryOf(err) != NotReached || len(p.Creates()) != 0 {
			t.Errorf("err = %v (%v)", err, DeliveryOf(err))
		}
	})
	for _, tc := range []struct {
		name    string
		status  int
		message string
		want    Delivery
	}{
		{"untyped error in a 200", http.StatusOK, "Something went wrong while executing your query.", Unknown},
		{"untyped 'already exists' in a 200", http.StatusOK, "A pull request already exists for octo:feat/x.", Refused},
		{"5xx", http.StatusBadGateway, "bad gateway", Unknown},
		{"4xx", http.StatusUnprocessableEntity, "Validation failed", Refused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, c := fakePulls(t)
			f.Fail("CreatePullRequest", tc.status, tc.message)
			_, err := c.CreatePullRequest(ctx, newPR())
			if err == nil || DeliveryOf(err) != tc.want {
				t.Errorf("err = %v (%v), want %v", err, DeliveryOf(err), tc.want)
			}
		})
	}
	t.Run("rate limited", func(t *testing.T) {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusForbidden)
		})
		_, err := c.CreatePullRequest(ctx, newPR())
		if DeliveryOf(err) != NotReached {
			t.Errorf("err = %v (%v)", err, DeliveryOf(err))
		}
	})
	t.Run("answer not of its form", func(t *testing.T) {
		for _, data := range []string{
			`{"createPullRequest":{"pullRequest":{"id":"PR_1","number":1,"url":"https://evil.example/octo/hello/pull/1"}}}`,
			`{"createPullRequest":{"pullRequest":{"id":"PR_1","number":1,"url":"https://github.com/octo/other/pull/1/files"}}}`,
			`{"createPullRequest":{"pullRequest":{"id":"PR_1","number":1,"url":"https://github.com/-x/hello/pull/1"}}}`,
			`{"createPullRequest":{"pullRequest":{"id":"PR_1","number":2,"url":"https://github.com/octo/hello/pull/1"}}}`,
			`{"createPullRequest":{"pullRequest":{"id":"PR 1","number":1,"url":"https://github.com/octo/hello/pull/1"}}}`,
			`{"createPullRequest":{"pullRequest":null}}`,
			`{"createPullRequest":null}`,
		} {
			f, _, c := fakePulls(t)
			f.Answer("CreatePullRequest", data)
			_, err := c.CreatePullRequest(ctx, newPR())
			if err == nil || DeliveryOf(err) != Unknown {
				t.Errorf("%s: err = %v (%v)", data, err, DeliveryOf(err))
			}
		}
	})
}

// A pull request not of its form is refused before anything is sent.
func TestCreatePullRequestRefusesBadInput(t *testing.T) {
	for name, change := range map[string]func(*NewPullRequest){
		"head like an option":  func(p *NewPullRequest) { p.Head = "--upload-pack=x" },
		"base like an option":  func(p *NewPullRequest) { p.Base = "-main" },
		"head with ..":         func(p *NewPullRequest) { p.Head = "a..b" },
		"head with a space":    func(p *NewPullRequest) { p.Head = "a b" },
		"head with bidi":       func(p *NewPullRequest) { p.Head = "feat/‮x" },
		"same branches":        func(p *NewPullRequest) { p.Head = "main" },
		"empty title":          func(p *NewPullRequest) { p.Title = " " },
		"two-line title":       func(p *NewPullRequest) { p.Title = "a\nb" },
		"title with ESC":       func(p *NewPullRequest) { p.Title = "a\x1b]0;x\x07" },
		"long title":           func(p *NewPullRequest) { p.Title = strings.Repeat("あ", 257) },
		"long body":            func(p *NewPullRequest) { p.Body = strings.Repeat("a", MaxBody+1) },
		"body not UTF-8":       func(p *NewPullRequest) { p.Body = "\xff" },
		"repository id":        func(p *NewPullRequest) { p.RepositoryID = "R 1" },
		"owner":                func(p *NewPullRequest) { p.Owner = "-octo" },
		"name":                 func(p *NewPullRequest) { p.Name = ".." },
		"name with a slash":    func(p *NewPullRequest) { p.Name = "a/b" },
		"part starting with .": func(p *NewPullRequest) { p.Head = "feat/.x" },
	} {
		f, p, c := fakePulls(t)
		in := newPR()
		change(&in)
		_, err := c.CreatePullRequest(context.Background(), in)
		if !errors.Is(err, ErrInvalid) || DeliveryOf(err) != Refused {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(f.Queries()) != 0 || len(p.Creates()) != 0 {
			t.Errorf("%s: sent", name)
		}
	}
	// The bounds themselves are taken.
	_, _, c := fakePulls(t)
	in := newPR()
	in.Title = strings.Repeat("あ", MaxTitle)
	in.Body = strings.Repeat("a", MaxBody)
	if _, err := c.CreatePullRequest(context.Background(), in); err != nil {
		t.Errorf("at the bounds: %v", err)
	}
}

// A look reads the pull requests from head into base, oldest first, with the viewer;
// a fork's branch of the same name is left out, and the texts are terminal-safe.
func TestFindPullRequests(t *testing.T) {
	f, p, c := fakePulls(t)
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: "first\x1b]52;c;aGk=\x07 <!-- yugao:op=aaaaaaaaaaaaaaaaaaaaaa -->", State: "CLOSED"})
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Cross: true, AuthorID: "U_other", AuthorLogin: "other"})
	p.Add(fakegithub.PR{Head: "feat/x", Base: "develop"})
	p.Add(fakegithub.PR{Head: "feat/y", Base: "main"})
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "t‮", AuthorID: "U_other", AuthorLogin: "other"})
	got, err := c.FindPullRequests(context.Background(), "octo", "hello", "feat/x", "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Viewer != (Viewer{ID: "U_me", Login: "me"}) || !got.Complete || !got.Date.Equal(githubDate) {
		t.Errorf("found %+v", got)
	}
	if len(got.Pulls) != 2 {
		t.Fatalf("pulls = %+v", got.Pulls)
	}
	a, b := got.Pulls[0], got.Pulls[1]
	if a.Number != 1 || a.State != "CLOSED" || a.AuthorID != "U_me" || a.AuthorLogin != "me" ||
		a.Body != "first]52;c;aGk= <!-- yugao:op=aaaaaaaaaaaaaaaaaaaaaa -->" || a.URL != "https://github.com/octo/hello/pull/1" {
		t.Errorf("first = %+v", a)
	}
	if b.Number != 5 || b.AuthorID != "U_other" || b.Title != "t" || b.State != "OPEN" {
		t.Errorf("second = %+v", b)
	}
	q := f.Queries()
	if v := q[len(q)-1].Variables; v["head"] != "feat/x" || v["base"] != "main" || v["o"] != "octo" || v["n"] != "hello" {
		t.Errorf("variables = %v", v)
	}
}

// More than a page: only the newest are read, and the look is not complete.
func TestFindPullRequestsNotComplete(t *testing.T) {
	_, p, c := fakePulls(t)
	for range FindPage + 1 {
		p.Add(fakegithub.PR{Head: "feat/x", Base: "main", State: "CLOSED"})
	}
	got, err := c.FindPullRequests(context.Background(), "octo", "hello", "feat/x", "main")
	if err != nil || got.Complete || len(got.Pulls) != FindPage || got.Pulls[0].Number != 2 {
		t.Errorf("found %d, complete %v, %v", len(got.Pulls), got.Complete, err)
	}
}

// A found pull request not of its form makes the look fail (it is tried again later), and
// so do a missing repository and an author that is not of its form is dropped.
func TestFindPullRequestsForm(t *testing.T) {
	const viewer = `"viewer":{"id":"U_me","login":"me"}`
	node := func(fields string) string {
		return `{` + viewer + `,"repository":{"id":"R_1","pullRequests":{"pageInfo":{"hasPreviousPage":false},"nodes":[{` + fields + `}]}}}`
	}
	const ok = `"id":"PR_1","number":1,"url":"https://github.com/octo/hello/pull/1","state":"OPEN","baseRefName":"main","headRefName":"feat/x"`
	for _, data := range []string{
		node(`"id":"PR_1","number":1,"url":"https://github.com.evil/octo/hello/pull/1","state":"OPEN","baseRefName":"main","headRefName":"feat/x"`),
		node(`"id":"PR_1","number":0,"url":"https://github.com/octo/hello/pull/0","state":"OPEN","baseRefName":"main","headRefName":"feat/x"`),
		node(`"id":"PR_1","number":1,"url":"https://github.com/octo/hello/pull/1","state":"DRAFT","baseRefName":"main","headRefName":"feat/x"`),
		`{` + viewer + `,"repository":null}`,
		`{"repository":{"pullRequests":{"nodes":[]}}}`, // no viewer
	} {
		f, _, c := fakePulls(t)
		f.Answer("FindPullRequests", data)
		if _, err := c.FindPullRequests(context.Background(), "octo", "hello", "feat/x", "main"); err == nil || DeliveryOf(err) == Refused {
			t.Errorf("%s: err = %v", data, err)
		}
	}
	f, _, c := fakePulls(t)
	f.Answer("FindPullRequests", node(ok+`,"author":{"id":"U 1","login":"-x"}`))
	got, err := c.FindPullRequests(context.Background(), "octo", "hello", "feat/x", "main")
	if err != nil || len(got.Pulls) != 1 || got.Pulls[0].AuthorID != "" || got.Pulls[0].AuthorLogin != "" {
		t.Errorf("found %+v, %v", got, err)
	}
	// Bad arguments are refused before sending.
	if _, err := c.FindPullRequests(context.Background(), "octo", "hello", "-x", "main"); !errors.Is(err, ErrInvalid) {
		t.Errorf("err = %v", err)
	}
}

func TestRepositoryID(t *testing.T) {
	_, _, c := fakePulls(t)
	id, err := c.RepositoryID(context.Background(), "octo", "hello")
	if err != nil || id != "R_1" {
		t.Errorf("id = %q, %v", id, err)
	}
	_, err = c.RepositoryID(context.Background(), "octo", "nope")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Type != "NOT_FOUND" || DeliveryOf(err) != Refused {
		t.Errorf("err = %v", err)
	}
	if _, err := c.RepositoryID(context.Background(), "octo", "a b"); !errors.Is(err, ErrInvalid) {
		t.Errorf("err = %v", err)
	}
}

// ViewerAt gives GitHub's time of the answer, and the viewer the fake says.
func TestViewerAt(t *testing.T) {
	_, p, c := fakePulls(t)
	v, date, err := c.ViewerAt(context.Background())
	if err != nil || v.Login != "me" || !date.Equal(githubDate) {
		t.Errorf("viewer %+v at %v, %v", v, date, err)
	}
	p.SetViewer("U_2", "someone")
	if v, _, _ := c.ViewerAt(context.Background()); v != (Viewer{ID: "U_2", Login: "someone"}) {
		t.Errorf("viewer = %+v", v)
	}
}

func TestValidRef(t *testing.T) {
	for _, s := range []string{"main", "feat/x", "a-b_c.d", "ユーザー/枝", "v1.2"} {
		if !ValidRef(s) {
			t.Errorf("ValidRef(%q) = false", s)
		}
	}
	for _, s := range []string{"", "-x", "@", "a..b", "a@{b", "a//b", "/a", "a/", "a.", "a.lock", "a/.b", ".a",
		"a b", "a\tb", "a~b", "a^b", "a:b", "a?b", "a*b", "a[b", `a\b`, "a\x7fb", "a‮b", "\xff", strings.Repeat("a", 256)} {
		if ValidRef(s) {
			t.Errorf("ValidRef(%q) = true", s)
		}
	}
}

func TestValidPullURL(t *testing.T) {
	if !ValidPullURL("https://github.com/Octo/Hello/pull/12", "octo", "hello", 12) {
		t.Error("names without case")
	}
	for _, u := range []string{
		"http://github.com/octo/hello/pull/12",
		"https://github.com.evil/octo/hello/pull/12",
		"https://github.com/octo/hello/pull/12/files",
		"https://github.com/octo/hello/issues/12",
		"https://github.com/octo/hello/pull/012",
		"https://github.com/octo/other/pull/12",
		"https://user@github.com/octo/hello/pull/12",
	} {
		if ValidPullURL(u, "octo", "hello", 12) {
			t.Errorf("ValidPullURL(%q) = true", u)
		}
	}
}

func TestDeliveryOf(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want Delivery
	}{
		{&TransportError{Sent: false, Err: errors.New("refused")}, NotReached},
		{&TransportError{Sent: true, Err: errors.New("EOF")}, Unknown},
		{&RateLimitedError{}, NotReached},
		{ErrUnauthorized, Refused},
		{ErrInvalid, Refused},
		{ErrTooLarge, Unknown},
		{&APIError{Status: 404, Refused: true}, Refused},
		{&APIError{Status: 502}, Unknown},
		{&APIError{Status: 200}, Unknown},
		{context.DeadlineExceeded, Unknown},
	} {
		if got := DeliveryOf(tc.err); got != tc.want {
			t.Errorf("DeliveryOf(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}
