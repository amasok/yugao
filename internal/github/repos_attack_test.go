package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Attacks on the reading of an owner's repositories: a hostile GitHub, a bad network, a
// hostile owner string, a redirect (openspec/changes/archive/2026-12-14-ghq-anywhere/design-github.md 6 章).

func ownerNodesJSON(n int, owner string) string {
	var b strings.Builder
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"nameWithOwner":"%s/r%d"}`, owner, i)
	}
	return b.String()
}

func pageJSON(login string, total string, next bool, cursor, nodes, rate string) string {
	if rate == "" {
		rate = `"rateLimit":{"remaining":4000,"limit":5000,"cost":1,"resetAt":"2030-01-01T00:00:00Z"}`
	}
	return fmt.Sprintf(`{"data":{"repositoryOwner":{"__typename":"Organization","login":%q,"repositories":{"totalCount":%s,
"pageInfo":{"hasNextPage":%v,"endCursor":%q},"nodes":[%s]}},%s}}`, login, total, next, cursor, nodes, rate)
}

// A GitHub that answers the same cursor for ever stops the reading at the second page.
func TestAttackOwnerReposSameCursorForever(t *testing.T) {
	var n atomic.Int32
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		io.WriteString(w, pageJSON("acme", "100000", true, "same", ownerNodesJSON(100, "acme"), ""))
	})
	got, err := c.OwnerRepos(context.Background(), "acme", nil)
	if err != nil {
		t.Fatal(err)
	}
	if n.Load() > 2 || len(got.Repos) > 200 {
		t.Fatalf("%d queries, %d repos", n.Load(), len(got.Repos))
	}
}

// A GitHub that answers a new cursor for ever is read for ten pages, a thousand repositories.
func TestAttackOwnerReposEndlessCursors(t *testing.T) {
	var n atomic.Int32
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		k := n.Add(1)
		io.WriteString(w, pageJSON("acme", "5000000", true, fmt.Sprintf("cur%d", k), ownerNodesJSON(100, "acme"), ""))
	})
	got, err := c.OwnerRepos(context.Background(), "acme", nil)
	if err != nil {
		t.Fatal(err)
	}
	if n.Load() != 10 || len(got.Repos) != 1000 || got.Pages != 10 || !got.More {
		t.Fatalf("%d queries, %d repos, %d pages, more %v", n.Load(), len(got.Repos), got.Pages, got.More)
	}
}

// Without a rateLimit in the answers, the reading is still at most ten pages.
func TestAttackOwnerReposNoRateLimitBounded(t *testing.T) {
	var n atomic.Int32
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		k := n.Add(1)
		io.WriteString(w, strings.Replace(pageJSON("acme", "5000", true, fmt.Sprintf("c%d", k), ownerNodesJSON(100, "acme"), `"x":1`), `,"x":1`, "", 1))
	})
	got, err := c.OwnerRepos(context.Background(), "acme", nil)
	if err != nil {
		t.Fatal(err)
	}
	if n.Load() != 10 || got.Spent != 10 {
		t.Fatalf("%d queries, spent %d", n.Load(), got.Spent)
	}
}

// A different login on a later page is refused; what the first page gave comes with the error.
func TestAttackOwnerReposLoginChangesPerPage(t *testing.T) {
	var n atomic.Int32
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		k := n.Add(1)
		io.WriteString(w, pageJSON(fmt.Sprintf("acme%d", k), "300", true, fmt.Sprintf("c%d", k), ownerNodesJSON(100, "acme1"), ""))
	})
	got, err := c.OwnerRepos(context.Background(), "acme1", nil)
	if err == nil {
		t.Fatal("no error")
	}
	if n.Load() != 2 {
		t.Errorf("%d queries after the login changed", n.Load())
	}
	if len(got.Repos) != 100 {
		t.Errorf("the first page was lost: %d", len(got.Repos))
	}
}

// More than a hundred nodes in a page are cut at a hundred.
func TestAttackOwnerReposNodesOverAHundred(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, pageJSON("acme", "5", false, "", ownerNodesJSON(5000, "acme"), ""))
	})
	got, err := c.OwnerRepos(context.Background(), "acme", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != OwnerReposFirst {
		t.Fatalf("%d repos", len(got.Repos))
	}
}

// A totalCount that is huge, negative or not an integer never gives a negative Total nor a panic.
func TestAttackOwnerReposOddTotal(t *testing.T) {
	for _, total := range []string{"9223372036854775807", "-9223372036854775808", "-1", "0", "1e30", "1.5", `"7"`, "null"} {
		t.Run(total, func(t *testing.T) {
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, pageJSON("acme", total, false, "", ownerNodesJSON(2, "acme"), ""))
			})
			got, err := c.OwnerRepos(context.Background(), "acme", nil)
			if err != nil {
				return // refusing an odd answer is fine
			}
			if got.Total < 0 || len(got.Repos) != 2 {
				t.Errorf("total %d, repos %d", got.Total, len(got.Repos))
			}
		})
	}
}

// The next page is read at 100 points left, and not at 99.
func TestAttackOwnerReposLowBoundary(t *testing.T) {
	for _, tc := range []struct {
		remaining int
		pages     int
		low       bool
	}{{101, 2, false}, {100, 2, false}, {99, 1, true}, {0, 1, true}, {-5, 1, true}} {
		t.Run(fmt.Sprint(tc.remaining), func(t *testing.T) {
			var n atomic.Int32
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				k := n.Add(1)
				rate := fmt.Sprintf(`"rateLimit":{"remaining":%d,"limit":5000,"cost":1,"resetAt":"2030-01-01T00:00:00Z"}`, tc.remaining)
				io.WriteString(w, pageJSON("acme", "150", k == 1, "c1", ownerNodesJSON(100, "acme"), rate))
			})
			got, err := c.OwnerRepos(context.Background(), "acme", nil)
			if err != nil {
				t.Fatal(err)
			}
			if got.Pages != tc.pages || got.Low != tc.low {
				t.Errorf("pages %d low %v", got.Pages, got.Low)
			}
		})
	}
}

// The points of a query are what GitHub said, at least one, at most a million.
func TestAttackOwnerReposCostClamped(t *testing.T) {
	for _, tc := range []struct {
		cost string
		want int
	}{{"-7", 1}, {"0", 1}, {"3", 3}, {"2000000000", 1_000_000}} {
		t.Run(tc.cost, func(t *testing.T) {
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				rate := fmt.Sprintf(`"rateLimit":{"remaining":4000,"limit":5000,"cost":%s,"resetAt":"2030-01-01T00:00:00Z"}`, tc.cost)
				io.WriteString(w, pageJSON("acme", "1", false, "", ownerNodesJSON(1, "acme"), rate))
			})
			got, err := c.OwnerRepos(context.Background(), "acme", nil)
			if err != nil {
				t.Fatal(err)
			}
			if got.Spent != tc.want {
				t.Errorf("spent %d, want %d", got.Spent, tc.want)
			}
		})
	}
}

// before's error stops the reading before the query, and what was read stays.
func TestAttackOwnerReposBeforeStops(t *testing.T) {
	var n atomic.Int32
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		k := n.Add(1)
		io.WriteString(w, pageJSON("acme", "300", true, fmt.Sprintf("c%d", k), ownerNodesJSON(100, "acme"), ""))
	})
	stop := errors.New("paused")
	calls := 0
	got, err := c.OwnerRepos(context.Background(), "acme", func(context.Context) error {
		calls++
		if calls == 2 {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) || n.Load() != 1 || len(got.Repos) != 100 || got.Spent != 1 {
		t.Fatalf("err %v, %d queries, %d repos, spent %d", err, n.Load(), len(got.Repos), got.Spent)
	}
}

// Failing answers on a page are errors, never with the token in them.
func TestAttackOwnerReposFailingAnswers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		hdr    map[string]string
		check  func(error) bool
	}{
		{"429", 429, `{"message":"slow down"}`, map[string]string{"Retry-After": "30"}, func(e error) bool { var r *RateLimitedError; return errors.As(e, &r) }},
		{"403 rate", 403, `{"message":"API rate limit exceeded for ` + secret + `"}`, nil, func(e error) bool { var r *RateLimitedError; return errors.As(e, &r) }},
		{"401", 401, `{"message":"Bad credentials ` + secret + `"}`, nil, func(e error) bool { return errors.Is(e, ErrUnauthorized) }},
		{"500", 500, `{"message":"boom ` + secret + `"}`, nil, func(e error) bool { var a *APIError; return errors.As(e, &a) && a.Status == 500 }},
		{"502 html", 502, `<html>` + secret + `</html>`, nil, func(e error) bool { return e != nil }},
		{"503 empty", 503, ``, nil, func(e error) bool { return e != nil }},
		{"200 not json", 200, `not json ` + secret, nil, func(e error) bool { return e != nil }},
		{"200 empty object", 200, `{}`, nil, func(e error) bool { return e != nil }},
		{"200 data null", 200, `{"data":null}`, nil, func(e error) bool { return e != nil }},
		{"200 owner a string", 200, `{"data":{"repositoryOwner":"x"}}`, nil, func(e error) bool { return e != nil }},
		{"200 repositories null", 200, `{"data":{"repositoryOwner":{"__typename":"User","login":"acme","repositories":null}}}`, nil, func(e error) bool { return e != nil }},
		{"200 nodes a string", 200, `{"data":{"repositoryOwner":{"__typename":"User","login":"acme","repositories":{"nodes":"x"}}}}`, nil, func(e error) bool { return e != nil }},
		{"200 RATE_LIMITED", 200, `{"data":null,"errors":[{"type":"RATE_LIMITED","message":"x"}]}`, nil, func(e error) bool { var r *RateLimitedError; return errors.As(e, &r) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				for k, v := range tc.hdr {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			_, err := c.OwnerRepos(context.Background(), "acme", nil)
			if err == nil || !tc.check(err) {
				t.Fatalf("err %v", err)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("token in error: %v", err)
			}
			if _, _, err := c.OneRepo(context.Background(), "acme", "api"); err == nil {
				t.Errorf("OneRepo: no error")
			}
		})
	}
}

// An answer over the size limit is refused whatever page it is.
func TestAttackOwnerReposTooLarge(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"repositoryOwner":{"__typename":"User","login":"acme","repositories":{"totalCount":1,"nodes":[{"nameWithOwner":"`)
		io.WriteString(w, strings.Repeat("a", MaxResponse+10))
		io.WriteString(w, `"}]}}}}`)
	})
	if _, err := c.OwnerRepos(context.Background(), "acme", nil); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err %v", err)
	}
}

// A GraphQL error with control characters, a long text or the token never reaches the error raw.
func TestAttackOwnerReposErrorTextsClipped(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"repositoryOwner":null},"errors":[{"type":"WEIRD","message":"\u001b[31mred‮ `+strings.Repeat("x", 5000)+`"}]}`)
	})
	_, err := c.OwnerRepos(context.Background(), "acme", nil)
	if err == nil {
		t.Fatal("no error")
	}
	if strings.ContainsAny(err.Error(), "\x1b‮") || len(err.Error()) > 1000 {
		t.Errorf("error %q", err)
	}
}

// A cancelled context ends the reading with an error, not a hang.
func TestAttackOwnerReposCancelled(t *testing.T) {
	block := make(chan struct{})
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(block) })
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := c.OwnerRepos(ctx, "acme", nil); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the reading hung")
	}
}

// The token never goes where a redirect points, for every kind of redirect, from both readings.
func TestAttackOwnerReposRedirectsNeverLeak(t *testing.T) {
	for _, status := range []int{301, 302, 303, 307, 308} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var hits atomic.Int32
			var leaked atomic.Bool
			other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if strings.Contains(r.Header.Get("Authorization"), secret) {
					leaked.Store(true)
				}
				io.WriteString(w, pageJSON("acme", "1", false, "", ownerNodesJSON(1, "acme"), ""))
			}))
			t.Cleanup(other.Close)
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, other.URL+"/graphql", status)
			})
			if got, err := c.OwnerRepos(context.Background(), "acme", nil); err == nil || len(got.Repos) != 0 {
				t.Errorf("OwnerRepos followed the redirect: %v %d", err, len(got.Repos))
			}
			if _, _, err := c.OneRepo(context.Background(), "acme", "api"); err == nil {
				t.Errorf("OneRepo followed the redirect")
			}
			if hits.Load() != 0 || leaked.Load() {
				t.Errorf("the other host was reached (%d), leaked %v", hits.Load(), leaked.Load())
			}
		})
	}
}

// An owner or a name that is not of GitHub's form never makes a query.
func TestAttackOwnerReposHostileNames(t *testing.T) {
	var n atomic.Int32
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { n.Add(1) })
	for _, bad := range []string{"ａcme", "acme\n", "acme\x00", "ac me", "acme/", "/acme", "acme;", `acme"`, "acme}", "..", "acme‮", "a%0a", "é", "acme[bot]", strings.Repeat("a", 40)} {
		if _, err := c.OwnerRepos(context.Background(), bad, nil); !errors.Is(err, ErrNotOwner) {
			t.Errorf("owner %q: %v", bad, err)
		}
		if _, _, err := c.OneRepo(context.Background(), bad, "api"); !errors.Is(err, ErrNotOwner) {
			t.Errorf("one owner %q: %v", bad, err)
		}
	}
	for _, bad := range []string{"a\x00", "a\nb", "a/b", "ａ", "a b", "a‮", "a;b", "a'b", "a$b", "a*", "..", ".", strings.Repeat("a", 101)} {
		if _, _, err := c.OneRepo(context.Background(), "acme", bad); !errors.Is(err, ErrNotOwner) {
			t.Errorf("name %q: %v", bad, err)
		}
	}
	if n.Load() != 0 {
		t.Errorf("%d queries were made", n.Load())
	}
}

// The owner goes as a variable only, never into the query text.
func TestAttackOwnerReposQueryIsFixed(t *testing.T) {
	c, fake, owners := ownerClient(t)
	owners.Many("acme-x9", 3)
	if _, err := c.OwnerRepos(context.Background(), "acme-x9", nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.OneRepo(context.Background(), "acme-x9", "r0000"); err != nil {
		t.Fatal(err)
	}
	for _, q := range fake.Queries() {
		if strings.Contains(q.Query, "acme-x9") || strings.Contains(q.Query, "r0000") {
			t.Errorf("a value is in the query text: %s", q.Query)
		}
	}
}

// diskUsage of any shape never panics, and is -1 unless a whole number of KiB.
func TestAttackOwnerReposDiskUsageShapes(t *testing.T) {
	for _, d := range []string{"1e30", "9223372036854775807", "99999999999999999999", `"5"`, "null", "true", "[]", "{}", "-0", "1e2", "12"} {
		t.Run(d, func(t *testing.T) {
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, pageJSON("acme", "1", false, "", `{"nameWithOwner":"acme/x","diskUsage":`+d+`}`, ""))
			})
			got, err := c.OwnerRepos(context.Background(), "acme", nil)
			if err != nil {
				return
			}
			if len(got.Repos) != 1 || got.Repos[0].DiskUsage < -1 {
				t.Errorf("%+v", got.Repos)
			}
		})
	}
}

// A cursor that is not visible ASCII, too long, or empty ends the reading; it is never sent back.
func TestAttackOwnerReposBadCursorsNeverSentBack(t *testing.T) {
	for _, cur := range []string{"", "has space", "tab\t", "nl\n", "é", strings.Repeat("a", 300)} {
		t.Run(fmt.Sprintf("%q", cur[:min(len(cur), 8)]), func(t *testing.T) {
			var n atomic.Int32
			var sent atomic.Bool
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				b, _ := io.ReadAll(r.Body)
				if cur != "" && strings.Contains(string(b), `"after":"`) {
					sent.Store(true)
				}
				io.WriteString(w, pageJSON("acme", "300", true, cur, ownerNodesJSON(100, "acme"), ""))
			})
			got, err := c.OwnerRepos(context.Background(), "acme", nil)
			if err != nil {
				t.Fatal(err)
			}
			if n.Load() != 1 || sent.Load() || !got.More {
				t.Errorf("%d queries, sent %v, more %v", n.Load(), sent.Load(), got.More)
			}
		})
	}
}

// Readings at the same time on one client do not race.
func TestAttackOwnerReposConcurrent(t *testing.T) {
	c, _, owners := ownerClient(t)
	owners.Many("acme", 250)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := c.OwnerRepos(context.Background(), "acme", nil)
			if err != nil || len(got.Repos) != 250 {
				t.Errorf("%v %d", err, len(got.Repos))
			}
		}()
	}
	wg.Wait()
}
