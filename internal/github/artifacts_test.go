package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The REST API is GitHub's host of the GraphQL API, and no other (pr-artifacts design.md 7 章).
func TestRESTBaseIsEndpointsHost(t *testing.T) {
	t.Parallel()
	e, err := url.Parse(Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	r, err := url.Parse(RESTBase)
	if err != nil {
		t.Fatal(err)
	}
	if r.Scheme != "https" || r.Host != "api.github.com" || r.Host != e.Host || r.Path != "" || Endpoint != RESTBase+"/graphql" {
		t.Errorf("RESTBase = %q, Endpoint = %q", RESTBase, Endpoint)
	}
	c, err := New(secret)
	if err != nil {
		t.Fatal(err)
	}
	if c.rest != RESTBase {
		t.Errorf("a new client's REST base = %q", c.rest)
	}
}

func artifactsFake(t *testing.T) (*Client, *fakegithub.Server, *fakegithub.Pulls) {
	t.Helper()
	f := fakegithub.New(t)
	p := f.ServePulls("octo", "hello")
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	return newClient(t, f.URL+"/graphql", f.Client()), f, p
}

// The list is read with the token, the version and commit_oid=all, and each artifact comes
// with its fields.
func TestListArtifacts(t *testing.T) {
	t.Parallel()
	c, f, p := artifactsFake(t)
	oid := strings.Repeat("ab", 20)
	at := time.Date(2026, 12, 2, 3, 4, 5, 0, time.UTC)
	p.AddArtifact(1, fakegithub.Artifact{Name: "test-report", Body: "# ok\r\n", CommitOID: oid})
	p.AddArtifact(1, fakegithub.Artifact{Name: "Coverage 報告", Type: "embedded_html", Body: "<script>x</script>",
		Creator: "rev", CreatorID: 7, Updater: "other", UpdaterID: 8, CreatedAt: at, UpdatedAt: at.Add(time.Hour)})
	got, err := c.ListArtifacts(context.Background(), "octo", "hello", 1, 50, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || got.Count != 2 || got.Skipped != 0 || got.Next {
		t.Fatalf("%+v", got)
	}
	a, b := got.Items[0], got.Items[1]
	if a.Number != 1 || a.Name != "test-report" || a.Type != "generic" || a.Body != "# ok\r\n" || a.CommitOID != oid ||
		a.Creator != "me" || a.CreatorID != p.ViewerDatabaseID() || a.Updater != "" || a.UpdaterID != 0 || a.ID <= 0 {
		t.Errorf("first = %+v", a)
	}
	if b.Number != 2 || b.Name != "Coverage 報告" || b.Type != "embedded_html" || b.CommitOID != "" || b.Creator != "rev" ||
		b.CreatorID != 7 || b.Updater != "other" || b.UpdaterID != 8 || !b.CreatedAt.Equal(at) || !b.UpdatedAt.Equal(at.Add(time.Hour)) {
		t.Errorf("second = %+v", b)
	}
	reqs := f.Requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %v", f.Paths())
	}
	r := reqs[0]
	if r.String() != "GET /repos/octo/hello/pulls/1/artifacts" || r.Query.Get("commit_oid") != "all" ||
		r.Query.Get("per_page") != "50" || r.Query.Get("page") != "1" {
		t.Errorf("asked %s %s", r.String(), r.URL)
	}
	if h := r.Header; h.Get("Authorization") != "Bearer "+secret || h.Get("X-GitHub-Api-Version") != "2026-03-10" ||
		h.Get("Accept") != "application/vnd.github+json" {
		t.Errorf("headers = %v", r.Header)
	}
}

// One not of its form is left out and counted; a key yugao does not know is dropped.
func TestListArtifactsChecksEachOne(t *testing.T) {
	t.Parallel()
	bad := map[string]fakegithub.Artifact{
		"a newline in the name":    {Name: "a\nb"},
		"a control in the name":    {Name: "a\x1b[31mb"},
		"a name starting with -":   {Name: "-a"},
		"an empty name":            {Name: "x", Extra: map[string]any{"name": ""}},
		"a long name":              {Name: strings.Repeat("a", 232)},
		"an id of zero":            {Name: "x", Extra: map[string]any{"id": 0}},
		"an id in a string":        {Name: "x", Extra: map[string]any{"id": "12"}},
		"a fraction for an id":     {Name: "x", Extra: map[string]any{"id": 1.5}},
		"a negative number":        {Name: "x", Extra: map[string]any{"number": -1}},
		"no body":                  {Name: "x", Omit: []string{"body"}},
		"a body that is null":      {Name: "x", Extra: map[string]any{"body": nil}},
		"a body that is a list":    {Name: "x", Extra: map[string]any{"body": []string{"a"}}},
		"no creator":               {Name: "x", Omit: []string{"creator"}},
		"a creator without id":     {Name: "x", Extra: map[string]any{"creator": map[string]any{"login": "me"}}},
		"a creator's id of zero":   {Name: "x", Extra: map[string]any{"creator": map[string]any{"login": "me", "id": 0}}},
		"an updater without id":    {Name: "x", Extra: map[string]any{"updated_by_actor": map[string]any{"login": "me"}}},
		"a short commit":           {Name: "x", Extra: map[string]any{"commit_oid": "abc123"}},
		"a commit not in hex":      {Name: "x", Extra: map[string]any{"commit_oid": strings.Repeat("z", 40)}},
		"a date that is not one":   {Name: "x", Extra: map[string]any{"created_at": "yesterday"}},
		"no updated_at":            {Name: "x", Omit: []string{"updated_at"}},
		"a type that is a number":  {Name: "x", Extra: map[string]any{"type": 3}},
		"an element not an object": {Name: "x", Extra: map[string]any{"id": []int{1}}},
	}
	for name, a := range bad {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, _, p := artifactsFake(t)
			p.AddArtifact(1, a)
			p.AddArtifact(1, fakegithub.Artifact{Name: "good", Body: "b", Extra: map[string]any{"preview_extra": map[string]any{"x": []int{1}}}})
			got, err := c.ListArtifacts(context.Background(), "octo", "hello", 1, 50, 1)
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Items) != 1 || got.Items[0].Name != "good" || got.Skipped != 1 || got.Count != 2 {
				t.Errorf("%+v", got)
			}
		})
	}
}

// A login not of its form is ghost; a type yugao does not know is kept as GitHub's word;
// names with spaces, capitals and other scripts are names.
func TestListArtifactsKeepsWhatItCan(t *testing.T) {
	t.Parallel()
	c, _, p := artifactsFake(t)
	p.AddArtifact(1, fakegithub.Artifact{Name: "Test Report", Creator: "bad login\x1b", CreatorID: 9, Type: "video"})
	p.AddArtifact(1, fakegithub.Artifact{Name: "test report"})
	p.AddArtifact(1, fakegithub.Artifact{Name: "報告_1.v2"})
	got, err := c.ListArtifacts(context.Background(), "octo", "hello", 1, 50, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 3 || got.Items[0].Creator != "ghost" || got.Items[0].CreatorID != 9 || got.Items[0].Type != "video" ||
		got.Items[1].Name != "test report" || got.Items[2].Name != "報告_1.v2" {
		t.Errorf("%+v", got)
	}
}

// What is not the list yugao knows is ErrArtifactsChanged.
func TestListArtifactsNotAList(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"an object":            `{"artifacts":[]}`,
		"null":                 `null`,
		"a string":             `"x"`,
		"not JSON":             `<html>`,
		"cut short":            `[{"id":1`,
		"two values":           `[] []`,
		"a key twice":          `[{"id":1,"id":2,"number":1,"name":"a","type":"generic","body":"","creator":{"login":"me","id":1},"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}]`,
		"a nested key twice":   `[{"id":1,"number":1,"name":"a","type":"generic","body":"","creator":{"login":"me","id":1,"id":2},"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}]`,
		"nested without end":   strings.Repeat("[", 100) + strings.Repeat("]", 100),
		"an unknown key twice": `[{"x":1,"x":2}]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, _, p := artifactsFake(t)
			p.FailArtifacts(1, &fakegithub.ArtifactsFault{Body: body})
			if _, err := c.ListArtifacts(context.Background(), "octo", "hello", 1, 50, 1); !errors.Is(err, ErrArtifactsChanged) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

// The same key in two objects is not a key twice.
func TestNoKeyTwice(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{`[]`, `[{"a":1},{"a":2}]`, `{"a":{"a":[{"a":1}]},"b":[1,[2,{"a":3}]]}`, ` 1 `, `"x"`, `[{"a":[]},{"a":{}}]`} {
		if err := noKeyTwice([]byte(ok)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{`{"a":1,"a":2}`, `[{"a":{"b":1,"b":2}}]`, `[1] 2`, `[`, ``, `{"a":[{"k":1,"k":1}]}`} {
		if err := noKeyTwice([]byte(bad)); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

// GitHub's refusals are the errors of every other reading: a 401, a wait, a status.
func TestListArtifactsErrors(t *testing.T) {
	t.Parallel()
	list := func(t *testing.T, f fakegithub.ArtifactsFault) error {
		c, _, p := artifactsFake(t)
		p.FailArtifacts(1, &f)
		_, err := c.ListArtifacts(context.Background(), "octo", "hello", 1, 50, 1)
		return err
	}
	if err := list(t, fakegithub.ArtifactsFault{Status: 401, Message: "Bad credentials"}); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("401: %v", err)
	}
	var rl *RateLimitedError
	if err := list(t, fakegithub.ArtifactsFault{Status: 429, Header: map[string]string{"Retry-After": "120"}}); !errors.As(err, &rl) || !rl.Until.Equal(t0.Add(2*time.Minute)) {
		t.Errorf("429: %v", err)
	}
	if err := list(t, fakegithub.ArtifactsFault{Status: 403, Message: "You have exceeded a secondary rate limit"}); !errors.As(err, &rl) {
		t.Errorf("403 secondary: %v", err)
	}
	for _, status := range []int{403, 404, 422, 500, 503} {
		var ae *APIError
		err := list(t, fakegithub.ArtifactsFault{Status: status, Message: "no \x1b[31m" + secret + strings.Repeat("x", 500)})
		if !errors.As(err, &ae) || ae.Status != status || ae.Refused != (status < 500) {
			t.Errorf("%d: %v", status, err)
			continue
		}
		if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "\x1b") || len(ae.Message) > 3*maxMessage {
			t.Errorf("%d: message %q", status, err.Error())
		}
	}
	if err := list(t, fakegithub.ArtifactsFault{LargeOver: 1}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("large: %v", err)
	}
}

// A redirect is not followed, and the token reaches no other host.
func TestListArtifactsFollowsNoRedirect(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte(`[]`))
	}))
	t.Cleanup(other.Close)
	c, f, p := artifactsFake(t)
	p.FailArtifacts(1, &fakegithub.ArtifactsFault{Redirect: other.URL + "/repos/octo/hello/pulls/1/artifacts"})
	_, err := c.ListArtifacts(context.Background(), "octo", "hello", 1, 50, 1)
	var te *TransportError
	if !errors.As(err, &te) {
		t.Errorf("err = %v", err)
	}
	if hits.Load() != 0 || len(f.Requests()) != 1 {
		t.Errorf("the other host was asked %d times, the fake %d", hits.Load(), len(f.Requests()))
	}
}

// The pages: a Link with rel="next" says there is one more, and its URL is not used.
func TestListArtifactsPages(t *testing.T) {
	t.Parallel()
	c, f, p := artifactsFake(t)
	for _, n := range []string{"a", "b", "c"} {
		p.AddArtifact(1, fakegithub.Artifact{Name: n})
	}
	first, err := c.ListArtifacts(context.Background(), "octo", "hello", 1, 2, 1)
	if err != nil || len(first.Items) != 2 || !first.Next {
		t.Fatalf("%+v, %v", first, err)
	}
	second, err := c.ListArtifacts(context.Background(), "octo", "hello", 1, 2, 2)
	if err != nil || len(second.Items) != 1 || second.Next || second.Items[0].Name != "c" {
		t.Fatalf("%+v, %v", second, err)
	}
	if got := f.Requests()[1].Query.Get("page"); got != "2" {
		t.Errorf("page = %q", got)
	}
	for _, h := range []string{`<https://evil.example/x>; rel="next"`, `<a>; rel="prev", <b>; rel=next`} {
		if !hasNextLink(http.Header{"Link": {h}}) {
			t.Errorf("%s: no next", h)
		}
	}
	for _, h := range []string{``, `<a>; rel="prev"`, `<a?rel=next>; rel="last"`} {
		if hasNextLink(http.Header{"Link": {h}}) {
			t.Errorf("%s: next", h)
		}
	}
}

// Values not of a repository's or a page's form ask nothing.
func TestListArtifactsRefusesBadArguments(t *testing.T) {
	t.Parallel()
	c, f, _ := artifactsFake(t)
	for _, a := range []struct {
		owner, name       string
		number, per, page int
	}{
		{"oc/to", "hello", 1, 50, 1}, {"octo", "he/llo", 1, 50, 1}, {"octo", "..", 0, 50, 1}, {"octo", "hello", 0, 50, 1},
		{"octo", "hello", 1, 0, 1}, {"octo", "hello", 1, 101, 1}, {"octo", "hello", 1, 50, 0}, {"", "hello", 1, 50, 1},
		{"octo", "hello?x=1", 1, 50, 1},
	} {
		if _, err := c.ListArtifacts(context.Background(), a.owner, a.name, a.number, a.per, a.page); err == nil {
			t.Errorf("%+v: no error", a)
		}
	}
	if n := len(f.Requests()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// The sync's reading of a pull request gives the viewer's database id (0 when GitHub gives
// none).
func TestPullRequestReviewViewerDatabaseID(t *testing.T) {
	t.Parallel()
	c, _, p := artifactsFake(t)
	p.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("a", 40) })
	got, err := c.PullRequestReview(context.Background(), "octo", "hello", 1)
	if err != nil || got.Viewer.DatabaseID != 1001 {
		t.Fatalf("viewer = %+v, %v", got.Viewer, err)
	}
	p.SetViewerDatabaseID(0)
	got, err = c.PullRequestReview(context.Background(), "octo", "hello", 1)
	if err != nil || got.Viewer.DatabaseID != 0 || got.Viewer.Login != "me" {
		t.Fatalf("viewer = %+v, %v", got.Viewer, err)
	}
	for v, want := range map[any]int64{float64(5): 5, float64(0): 0, float64(-1): 0, 1.5: 0, "5": 0, nil: 0, float64(1 << 60): 0} {
		if got := databaseID(v); got != want {
			t.Errorf("databaseID(%v) = %d, want %d", v, got, want)
		}
	}
}
