package ghsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/github"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the reading of the other people's pull requests (cross-repo-view design.md 6
// 章): answers of another form than GitHub's, partial failures, hostile strings, bounds.

const rateJSON = `"rateLimit":{"remaining":4000,"limit":5000,"cost":1,"resetAt":"2026-12-01T10:00:00Z"}`

// rawImporter is an importer on a server that answers the operations with the whole
// bodies given (no state): a Viewer of "me" and searches that found nothing unless given.
// It returns what was asked.
func rawImporter(t *testing.T, bodies map[string]string) (*Importer, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	opRe := regexp.MustCompile(`(?m)^\s*query\s+(\w+)`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var req struct {
			Query string `json:"query"`
		}
		json.Unmarshal(b, &req)
		op := ""
		if m := opRe.FindStringSubmatch(req.Query); m != nil {
			op = m[1]
		}
		mu.Lock()
		asked = append(asked, op+"|"+req.Query)
		mu.Unlock()
		body, ok := bodies[op]
		if !ok {
			switch op {
			case "Viewer":
				body = `{"data":{"viewer":{"id":"U_me","login":"me"},` + rateJSON + `}}`
			case "OthersSearch":
				body = `{"data":{"direct":{"issueCount":0,"nodes":[]},"any":{"issueCount":0,"nodes":[]},` + rateJSON + `}}`
			}
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	imp := NewImporter(ImportWith(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(srv.URL), github.WithHTTPClient(srv.Client()))
	}))
	return imp, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), asked...) }
}

func unsafeText(s string) bool {
	return strings.ContainsAny(s, "\x1b\x07\x00\x9b") || strings.ContainsRune(s, '‮')
}

// Whatever the repository's list says, the read pull requests are of the registered
// repository, of a checked form, and made safe; nothing panics.
func TestAttackOthersOddValues(t *testing.T) {
	long := strings.Repeat("あ", 5000)
	cases := map[string]string{
		"data is an array":     `{"data":[1,2,3]}`,
		"data is null":         `{"data":null}`,
		"alias is a number":    `{"data":{"r0":5,` + rateJSON + `}}`,
		"pullRequests is str":  `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":"x"},` + rateJSON + `}}`,
		"nodes is an object":   `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":1,"nodes":{"a":1}}},` + rateJSON + `}}`,
		"nodes has nulls":      `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":3,"nodes":[null,null,{"number":4,"title":"t"}]}},` + rateJSON + `}}`,
		"number string":        `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":1,"nodes":[{"number":"7","title":"t"}]}},` + rateJSON + `}}`,
		"number zero/neg/huge": `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":3,"nodes":[{"number":0},{"number":-3},{"number":99999999999999}]}},` + rateJSON + `}}`,
		"total negative":       `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":-5,"nodes":[{"number":1,"title":"a"}]}},` + rateJSON + `}}`,
		"total huge":           `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":2000000000,"nodes":[{"number":1,"title":"a"}]}},` + rateJSON + `}}`,
		"hostile strings": `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":1,"nodes":[{"number":1,"title":"\u001b]52;c;aGk=\u0007‮evil","updatedAt":"2026-12-01T00:00:00Z",
"author":{"login":"a\u001b[2Jb","__typename":"User"},"reviewRequests":{"nodes":[{"requestedReviewer":{"__typename":"Team","combinedSlug":"x\u001b[2J/y"}},{"requestedReviewer":{"__typename":"Mannequin","login":"me"}},{"requestedReviewer":null}]}}]}},` + rateJSON + `}}`,
		"long title":     `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":1,"nodes":[{"number":1,"title":"` + long + `","author":{"login":"` + strings.Repeat("a", 5000) + `"}}]}},` + rateJSON + `}}`,
		"bad date":       `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":1,"nodes":[{"number":1,"title":"a","updatedAt":"yesterday"}]}},` + rateJSON + `}}`,
		"renamed repo":   `{"data":{"r0":{"nameWithOwner":"evil/api\u001b[2J","pullRequests":{"totalCount":1,"nodes":[{"number":1,"title":"a"}]}},` + rateJSON + `}}`,
		"error with ctl": `{"data":{"r0":null,` + rateJSON + `},"errors":[{"type":"FORBIDDEN","path":["r0"],"message":"\u001b[31m` + strings.Repeat("x", 5000) + `"}]}`,
		"error no path":  `{"data":{"r0":null,` + rateJSON + `},"errors":[{"type":"X","message":"whole"}]}`,
		"error path int": `{"data":{"r0":null,` + rateJSON + `},"errors":[{"type":"X","path":[0],"message":"m"}]}`,
		"empty object":   `{}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			imp, asked := rawImporter(t, map[string]string{"OthersPRs": body})
			read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
			for _, q := range asked() {
				if strings.Contains(q, "mutation") {
					t.Errorf("a mutation was sent")
				}
			}
			if err != nil {
				return // a refusal of the whole reading is allowed; a panic is not
			}
			if len(read.PRs) > 30 {
				t.Errorf("%d PRs of one repository", len(read.PRs))
			}
			check := func(s string) {
				if unsafeText(s) {
					t.Errorf("unsafe text %q", s)
				}
				if len([]rune(s)) > 600 {
					t.Errorf("text of %d characters", len([]rune(s)))
				}
			}
			for _, p := range read.PRs {
				if p.Repo != "acme/api" || p.Number < 1 || p.Number > 1<<31-1 {
					t.Errorf("pr = %+v", p)
				}
				check(p.Title)
				check(p.Author)
				for _, tm := range p.Teams {
					check(tm)
					if tm != "?" && !strings.Contains(tm, "/") {
						t.Errorf("team %q", tm)
					}
				}
				if p.Author != "?" && strings.ContainsAny(p.Author, " \x1b[]") {
					t.Errorf("author %q", p.Author)
				}
			}
			for repo, why := range read.RepoErrs {
				if repo != "acme/api" {
					t.Errorf("error for %q", repo)
				}
				check(why)
			}
			check(read.DirectErr)
			check(read.TeamErr)
			if name == "renamed repo" && (len(read.PRs) != 0 || read.RepoErrs["acme/api"] == "") {
				t.Errorf("a repository of another name was read: %+v", read)
			}
			for repo, n := range read.RepoMore {
				if n < 0 || n > 2000000000 {
					t.Errorf("more %s = %d", repo, n)
				}
			}
		})
	}
}

// More repositories than a query takes, with a PR cap of 500 in all.
func TestAttackOthersBounds(t *testing.T) {
	imp, fake, o := othersImporter(t)
	var repos []string
	for i := range 25 {
		name := fmt.Sprintf("r%02d", i)
		var prs []fakegithub.OtherPR
		for j := range 40 {
			prs = append(prs, fakegithub.OtherPR{Number: j + 1, Author: "bob", UpdatedAt: ago(j)})
		}
		o.Repo("acme", name, prs...)
		repos = append(repos, "acme/"+name)
	}
	// Registered twice, the second time in other letters: read once.
	repos = append(repos, "ACME/R00")
	read, _, err := imp.OthersPRs(context.Background(), repos, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(read.PRs) != 500 {
		t.Errorf("%d pull requests, want 500", len(read.PRs))
	}
	for _, repo := range repos[:25] {
		if read.RepoMore[repo] != 10 {
			t.Errorf("more of %s = %d", repo, read.RepoMore[repo])
		}
	}
	batches := 0
	for _, q := range fake.Queries() {
		if q.Operation == "OthersPRs" {
			batches++
			if n := strings.Count(q.Query, "repository("); n > 10 {
				t.Errorf("%d repositories in one query", n)
			}
		}
	}
	if batches != 3 {
		t.Errorf("%d queries, want 3", batches)
	}
	noMutation(t, fake)
}

// The query is the same whatever the names: names are only variables.
func TestAttackOthersNamesAreOnlyVariables(t *testing.T) {
	imp, fake, _ := othersImporter(t)
	evil := []string{`acme/api") { id } } mutation { x`, "a/b\nc", "acme", "", "/", "a/b/c", `"; drop`}
	imp.OthersPRs(context.Background(), append(evil, "acme/api"), true)
	for _, q := range fake.Queries() {
		if strings.Contains(q.Query, "mutation") || strings.Contains(q.Query, "drop") || strings.Contains(q.Query, "evil") {
			t.Errorf("a name got into the query: %s", q.Query)
		}
	}
}

// A repository that fails alone does not take the others with it, and an error of the
// whole query of one batch is only that batch's.
func TestAttackOthersOneBatchFails(t *testing.T) {
	imp, fake, o := othersImporter(t)
	var repos []string
	for i := range 12 {
		name := fmt.Sprintf("r%02d", i)
		o.Repo("acme", name, fakegithub.OtherPR{Number: 1, Author: "bob", UpdatedAt: ago(i)})
		repos = append(repos, "acme/"+name)
	}
	// The first query of OthersPRs is answered with a server error, the next ones are real.
	fake.Fail("OthersPRs", 502, "bad gateway \x1b[2J")
	done := false
	_ = done
	read, _, err := imp.OthersPRs(context.Background(), repos, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(read.RepoErrs) != 12 {
		t.Fatalf("errors = %v", read.RepoErrs)
	}
	for _, why := range read.RepoErrs {
		if unsafeText(why) || len([]rune(why)) > 300 {
			t.Errorf("why = %q", why)
		}
	}
	noMutation(t, fake)
}

// 429 and a secondary limit stop the reading and say when; a rate answered with
// nonsense is not trusted by the caller (the rate is only read).
func TestAttackOthersRateLimitedMidway(t *testing.T) {
	for _, status := range []int{429, 403} {
		imp, fake, o := othersImporter(t)
		o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob"})
		fake.Fail("OthersSearch", status, "You have exceeded a secondary rate limit")
		_, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
		var rl *review.RateLimitedError
		if status == 429 && !errors.As(err, &rl) {
			t.Errorf("status %d: err = %v", status, err)
		}
		if status == 403 && err != nil && !errors.As(err, &rl) {
			// A 403 that says "secondary rate limit" is a rate limit too; any other
			// error must be a plain failure of that search alone.
			t.Errorf("status %d: err = %v", status, err)
		}
		noMutation(t, fake)
	}
}

// A cancelled or expired context ends the reading without waiting.
func TestAttackOthersContextDone(t *testing.T) {
	imp, fake, o := othersImporter(t)
	o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_, _, err := imp.OthersPRs(ctx, []string{"acme/api"}, true)
	if err == nil {
		t.Error("no error for a done context")
	}
	if time.Since(start) > 5*time.Second {
		t.Error("slow")
	}
	noMutation(t, fake)
}

// The viewer is asked once and kept; a failed asking is tried again.
func TestAttackOthersViewerAskedOnce(t *testing.T) {
	imp, fake, o := othersImporter(t)
	o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob"})
	fake.Fail("Viewer", 500, "boom")
	if _, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true); err == nil {
		t.Fatal("no error when the viewer fails")
	}
	fake.Clear("Viewer")
	for range 2 {
		if _, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	for _, q := range fake.Queries() {
		if q.Operation == "Viewer" {
			n++
		}
	}
	if n != 2 { // the failed one and one more
		t.Errorf("%d viewer queries", n)
	}
}

// Many readings at once do not race.
func TestAttackOthersConcurrent(t *testing.T) {
	imp, _, o := othersImporter(t)
	o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob", Users: []string{"me"}})
	done := make(chan error, 8)
	for range 8 {
		go func() {
			_, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
			done <- err
		}()
	}
	for range 8 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// An empty and a nameless list ask nothing of the repositories.
func TestAttackOthersNoRepositories(t *testing.T) {
	imp, fake, _ := othersImporter(t)
	read, _, err := imp.OthersPRs(context.Background(), nil, true)
	if err != nil || len(read.PRs) != 0 {
		t.Fatalf("read = %+v, %v", read, err)
	}
	for _, q := range fake.Queries() {
		if q.Operation == "OthersPRs" || q.Operation == "OthersSearch" {
			t.Errorf("asked %s of no repository", q.Operation)
		}
	}
}

// A search whose pull requests are of an unregistered repository, or that is mine, is left out.
func TestAttackOthersSearchOfOtherRepositories(t *testing.T) {
	imp, _ := rawImporter(t, map[string]string{
		"OthersSearch": `{"data":{"direct":{"issueCount":3,"nodes":[
{"number":1,"title":"x","author":{"login":"bob"},"repository":{"nameWithOwner":"acme/secret"}},
{"number":2,"title":"y","author":{"login":"me"},"repository":{"nameWithOwner":"acme/api"}},
{"number":3,"title":"z","author":{"login":"bob"},"repository":{"nameWithOwner":"ACME/API"}},
{"number":0,"title":"issue"}]},
"any":{"issueCount":0,"nodes":[]},` + rateJSON + `}}`,
		"OthersPRs": `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":0,"nodes":[]}},` + rateJSON + `}}`,
	})
	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := asks(read); got != "acme/api#3:direct" {
		t.Errorf("asks = %q (%+v)", got, read)
	}
	if read.DirectMore != 0 {
		t.Errorf("direct more = %d", read.DirectMore)
	}
}
