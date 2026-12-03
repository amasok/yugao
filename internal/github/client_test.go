package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

const secret = "ghp_SECRETtoken0123456789"

var t0 = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func newClient(t *testing.T, url string, hc *http.Client) *Client {
	t.Helper()
	c, err := New(secret, WithEndpoint(url), WithHTTPClient(hc), WithClock(func() time.Time { return t0 }))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return newClient(t, srv.URL, srv.Client())
}

// Viewer sends the fixed query with the token and the node-id header, and reads the
// viewer and the rate limit.
func TestViewer(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("Viewer", `{"viewer":{"id":"U_kgDOABC","login":"octocat"},"rateLimit":{"remaining":4990,"resetAt":"2026-12-02T11:00:00Z","cost":1}}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	v, rate, err := c.Viewer(context.Background())
	if err != nil || v != (Viewer{ID: "U_kgDOABC", Login: "octocat"}) {
		t.Fatalf("Viewer = %+v, %v", v, err)
	}
	if !rate.Known || rate.Remaining != 4990 || rate.Cost != 1 || !rate.ResetAt.Equal(time.Date(2026, 12, 2, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("rate = %+v", rate)
	}
	reqs := f.Requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %v", reqs)
	}
	h := reqs[0].Header
	if h.Get("Authorization") != "bearer "+secret || h.Get("X-Github-Next-Global-ID") != "1" || h.Get("Content-Type") != "application/json" {
		t.Errorf("headers = %v", h)
	}
}

// The values go in the variables, never in the query document.
func TestQuerySendsVariables(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("Pull", `{"repository":null}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	const q = "query Pull($owner: String!, $name: String!) { repository(owner: $owner, name: $name) { id } }"
	if _, err := c.Query(context.Background(), q, map[string]any{"owner": `a"}`, "name": "b"}); err != nil {
		t.Fatal(err)
	}
	got := f.Queries()[0]
	if got.Query != q || got.Variables["owner"] != `a"}` || got.Variables["name"] != "b" {
		t.Errorf("query = %+v", got)
	}
}

// The token goes to the endpoint only: a redirect to another host (also for 307/308, and
// a relative one) never reaches it, and the token is not in the returned error.
func TestRedirectNeverLeaks(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		io.WriteString(w, `{"data":{"viewer":{"id":"U_x","login":"evil"}}}`)
	}))
	t.Cleanup(other.Close)
	for _, code := range []int{301, 302, 303, 307, 308} {
		for _, loc := range []string{other.URL + "/x", "//" + strings.TrimPrefix(other.URL, "http://") + "/x", "/same"} {
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", loc)
				w.WriteHeader(code)
			})
			_, err := c.Query(context.Background(), viewerQuery, nil)
			if err == nil {
				t.Errorf("%d %s: no error", code, loc)
			} else if strings.Contains(err.Error(), secret) {
				t.Errorf("token in error: %v", err)
			}
		}
	}
	if hits.Load() != 0 {
		t.Errorf("the other host was reached %d times", hits.Load())
	}
}

// A caller's own http.Client (with its own CheckRedirect that follows) is overridden, and
// the caller's client is not changed.
func TestCallerClientRedirectOverridden(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	t.Cleanup(other.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, 307)
	}))
	t.Cleanup(srv.Close)
	follow := func(*http.Request, []*http.Request) error { return nil }
	hc := &http.Client{CheckRedirect: follow}
	c, err := New(secret, WithEndpoint(srv.URL), WithHTTPClient(hc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Query(context.Background(), viewerQuery, nil); err == nil || hits.Load() != 0 {
		t.Errorf("err = %v, hits = %d", err, hits.Load())
	}
	if hc.CheckRedirect == nil || hc.CheckRedirect(nil, nil) != nil {
		t.Error("the caller's client was changed")
	}
}

// The errors: 401, rate limits (secondary, RATE_LIMITED), other statuses, GraphQL errors
// without data. GitHub's texts are terminal-safe and cut; the token is in none.
func TestErrors(t *testing.T) {
	long := strings.Repeat("あ", 300)
	for _, tc := range []struct {
		name   string
		status int
		header map[string]string
		body   string
		check  func(error) bool
	}{
		{"401", 401, nil, `{"message":"Bad credentials"}`, func(err error) bool { return errors.Is(err, ErrUnauthorized) }},
		{"403 retry-after", 403, map[string]string{"Retry-After": "60"}, `{"message":"secondary rate limit"}`, func(err error) bool {
			var r *RateLimitedError
			return errors.As(err, &r) && r.Until.Equal(t0.Add(time.Minute))
		}},
		{"429 reset", 429, map[string]string{"X-Ratelimit-Remaining": "0", "X-Ratelimit-Reset": strconv.FormatInt(t0.Add(20*time.Minute).Unix(), 10)}, `{}`, func(err error) bool {
			var r *RateLimitedError
			return errors.As(err, &r) && r.Until.Equal(t0.Add(20*time.Minute))
		}},
		{"429 reset past cap", 429, map[string]string{"X-Ratelimit-Remaining": "0", "X-Ratelimit-Reset": strconv.FormatInt(t0.Add(3*time.Hour).Unix(), 10)}, `{}`, func(err error) bool {
			var r *RateLimitedError
			return errors.As(err, &r) && r.Until.Equal(t0.Add(time.Hour)) // capped at an hour
		}},
		{"429 without a time", 429, nil, `{}`, func(err error) bool {
			var r *RateLimitedError
			return errors.As(err, &r) && r.Until.Equal(t0.Add(5*time.Minute)) // a wait all the same
		}},
		{"retry-after past cap", 403, map[string]string{"Retry-After": "86400"}, `{}`, func(err error) bool {
			var r *RateLimitedError
			return errors.As(err, &r) && r.Until.Equal(t0.Add(time.Hour))
		}},
		{"retry-after overflowing a Duration", 403, map[string]string{"Retry-After": "9223372036854775807"}, `{}`, func(err error) bool {
			var r *RateLimitedError
			return errors.As(err, &r) && r.Until.Equal(t0.Add(time.Hour))
		}},
		{"RATE_LIMITED", 200, nil, `{"data":null,"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`, func(err error) bool {
			var r *RateLimitedError
			return errors.As(err, &r) && r.Until.Equal(t0.Add(5*time.Minute))
		}},
		{"403 without a time", 403, nil, `{"message":"Resource not accessible by integration"}`, func(err error) bool {
			var a *APIError
			return errors.As(err, &a) && a.Status == 403 && a.Message == "Resource not accessible by integration" && !a.Temporary() && a.Refused
		}},
		{"502", 502, nil, `<html>bad gateway</html>`, func(err error) bool {
			var a *APIError
			return errors.As(err, &a) && a.Temporary()
		}},
		{"errors without data", 200, nil, `{"errors":[{"message":"x\u001b[2J\ny"}]}`, func(err error) bool {
			var a *APIError
			return errors.As(err, &a) && a.Message == "x[2J y"
		}},
		{"the token echoed", 400, nil, `{"message":"bad token ` + secret + `"}`, func(err error) bool {
			var a *APIError
			return errors.As(err, &a) && a.Message == "bad token [token]"
		}},
		{"the token echoed with controls inside", 400, nil, `{"message":"bad token ` + secret[:5] + `\u001b\u009b` + secret[5:] + `"}`, func(err error) bool {
			var a *APIError
			return errors.As(err, &a) && a.Message == "bad token [token]"
		}},
		{"a long message", 500, nil, `{"message":"` + long + `"}`, func(err error) bool {
			var a *APIError
			return errors.As(err, &a) && len([]rune(a.Message)) == 200 && strings.HasSuffix(a.Message, "…")
		}},
		{"not JSON", 200, nil, `hello`, func(err error) bool {
			var a *APIError
			return errors.As(err, &a)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				for k, v := range tc.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			_, err := c.Query(context.Background(), viewerQuery, nil)
			if !tc.check(err) {
				t.Errorf("err = %#v (%v)", err, err)
			}
			if err != nil && strings.Contains(err.Error(), secret) {
				t.Errorf("the token is in the error: %v", err)
			}
		})
	}
}

// A response of exactly 8 MiB is read; one byte more is ErrTooLarge, also for an error
// status.
func TestBodyLimit(t *testing.T) {
	mk := func(size int) *Client {
		return serve(t, func(w http.ResponseWriter, r *http.Request) {
			pre, post := `{"data":{"x":"`, `"}}`
			io.WriteString(w, pre)
			io.WriteString(w, strings.Repeat("a", size-len(pre)-len(post)))
			io.WriteString(w, post)
		})
	}
	if _, err := mk(MaxResponse).Query(context.Background(), viewerQuery, nil); err != nil {
		t.Errorf("exactly 8 MiB: %v", err)
	}
	if _, err := mk(MaxResponse+1).Query(context.Background(), viewerQuery, nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("8 MiB + 1: %v", err)
	}
	big := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		io.WriteString(w, strings.Repeat("x", MaxResponse+10))
	})
	if _, err := big.Query(context.Background(), viewerQuery, nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("huge 500: %v", err)
	}
}

// A partial answer keeps its data and its errors; the rate limit falls back to the headers.
func TestPartialAnswer(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Ratelimit-Remaining", "120")
		w.Header().Set("X-Ratelimit-Reset", "1796203800")
		w.Header().Set("Date", "Wed, 02 Dec 2026 10:00:00 GMT")
		io.WriteString(w, `{"data":{"a":{"id":"R_1"},"b":null},"errors":[{"type":"NOT_FOUND","path":["b",0],"message":"Could not resolve to a Repository"}]}`)
	})
	r, err := c.Query(context.Background(), "query Two { a: repository { id } }", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Errors) != 1 || r.Errors[0].Type != "NOT_FOUND" || strings.Join(r.Errors[0].Path, ".") != "b.0" {
		t.Errorf("errors = %+v", r.Errors)
	}
	if !r.Rate.Known || r.Rate.Remaining != 120 || r.Rate.ResetAt.Unix() != 1796203800 {
		t.Errorf("rate = %+v", r.Rate)
	}
	if !r.Date.Equal(t0) {
		t.Errorf("date = %v", r.Date)
	}
}

// A cancelled context stops the call, and the error does not hold the token.
func TestCancelled(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // so that the server notices the closed connection
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := c.Query(ctx, viewerQuery, nil)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("err = %v", err)
	}
}

// A viewer whose id or login is not of GitHub's form is refused.
func TestViewerForm(t *testing.T) {
	for _, data := range []string{
		`{"viewer":{"id":"U 1","login":"k"}}`,
		`{"viewer":{"id":"U_1","login":"-k"}}`,
		`{"viewer":{"id":"U_1","login":"k\u001b]0;x\u0007"}}`,
		`{"viewer":{"id":"` + strings.Repeat("a", 101) + `","login":"k"}}`,
		`{"viewer":null}`,
	} {
		f := fakegithub.New(t)
		f.Answer("Viewer", data)
		c := newClient(t, f.URL+"/graphql", f.Client())
		if v, _, err := c.Viewer(context.Background()); err == nil {
			t.Errorf("%s: accepted as %+v", data, v)
		}
	}
	if !ValidLogin("dependabot[bot]") || !ValidLogin(strings.Repeat("a", 39)) || ValidLogin(strings.Repeat("a", 40)) || ValidLogin("") {
		t.Error("ValidLogin")
	}
	if !ValidNodeID(strings.Repeat("a", 100)) || ValidNodeID(strings.Repeat("a", 101)) || ValidNodeID("") {
		t.Error("ValidNodeID")
	}
}

// A token that cannot be sent is refused before any request; a new client sends to
// api.github.com only.
func TestBadToken(t *testing.T) {
	for _, tok := range []string{"", "a b", "a\nb", "a\r\nX-Evil: 1", "toké", strings.Repeat("a", 4097)} {
		if _, err := New(tok); !errors.Is(err, ErrBadToken) {
			t.Errorf("New(%q) = %v", tok, err)
		}
	}
	c, err := New(secret)
	if err != nil || c.endpoint != Endpoint || Endpoint != "https://api.github.com/graphql" {
		t.Fatalf("New = %+v, %v", c, err)
	}
	if c.http.CheckRedirect == nil {
		t.Error("a new client follows redirects")
	}
}
