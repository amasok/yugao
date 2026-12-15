package github

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// Attack tests of PullRequestForLink (#169 a): forms at their limits, a hostile title, the
// answers GitHub gives when it fails, and that it only reads.

func readLinkWith(t *testing.T, mod func(d, repo, pr map[string]any)) (LinkPull, error) {
	t.Helper()
	_, c := linkClient(t, linkAnswer(t, mod))
	return c.PullRequestForLink(context.Background(), "octo", "hello", 7)
}

func TestAttackPullRequestForLinkLimitsKept(t *testing.T) {
	for name, mod := range map[string]func(d, repo, pr map[string]any){
		"node id 100":     func(_, _, pr map[string]any) { pr["id"] = strings.Repeat("A", 100) },
		"branch 255":      func(_, _, pr map[string]any) { pr["headRefName"] = strings.Repeat("a", 255) },
		"oid 64":          func(_, _, pr map[string]any) { pr["headRefOid"] = strings.Repeat("a", 64) },
		"login 39":        func(_, _, pr map[string]any) { pr["author"] = map[string]any{"login": strings.Repeat("a", 39)} },
		"state closed":    func(_, _, pr map[string]any) { pr["state"] = "CLOSED" },
		"state merged":    func(_, _, pr map[string]any) { pr["state"] = "MERGED" },
		"zero commits":    func(_, _, pr map[string]any) { pr["commits"] = map[string]any{"totalCount": 0} },
		"cross":           func(_, _, pr map[string]any) { pr["isCrossRepository"] = true },
		"repo name 100":   func(_, repo, _ map[string]any) { repo["nameWithOwner"] = "octo/" + strings.Repeat("r", 100) },
		"bot viewer":      func(d, _, _ map[string]any) { d["viewer"] = map[string]any{"id": "U_x", "login": "app-bot"} },
		"title empty":     func(_, _, pr map[string]any) { pr["title"] = "" },
		"title only ws":   func(_, _, pr map[string]any) { pr["title"] = " \n\t " },
		"no rate limit":   func(d, _, _ map[string]any) { delete(d, "rateLimit") },
		"head with slash": func(_, _, pr map[string]any) { pr["headRefName"] = "a/b/c-d_e.f" },
	} {
		if _, err := readLinkWith(t, mod); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The number of commits is clamped, not trusted.
	got, err := readLinkWith(t, func(_, _, pr map[string]any) { pr["commits"] = map[string]any{"totalCount": 9_000_000_000} })
	if err != nil || got.Commits != 1_000_000_000 {
		t.Errorf("%+v %v", got, err)
	}
}

func TestAttackPullRequestForLinkRefusedForms(t *testing.T) {
	for name, mod := range map[string]func(d, repo, pr map[string]any){
		"node id 101":        func(_, _, pr map[string]any) { pr["id"] = strings.Repeat("A", 101) },
		"node id newline":    func(_, _, pr map[string]any) { pr["id"] = "PR_7\n" },
		"node id null":       func(_, _, pr map[string]any) { pr["id"] = nil },
		"node id number":     func(_, _, pr map[string]any) { pr["id"] = 7 },
		"number string":      func(_, _, pr map[string]any) { pr["number"] = "7" },
		"number zero":        func(_, _, pr map[string]any) { pr["number"] = 0 },
		"state lower":        func(_, _, pr map[string]any) { pr["state"] = "open" },
		"state empty":        func(_, _, pr map[string]any) { pr["state"] = "" },
		"state spaced":       func(_, _, pr map[string]any) { pr["state"] = "OPEN " },
		"state null":         func(_, _, pr map[string]any) { pr["state"] = nil },
		"branch 256":         func(_, _, pr map[string]any) { pr["headRefName"] = strings.Repeat("a", 256) },
		"head null":          func(_, _, pr map[string]any) { pr["headRefName"] = nil },
		"head bidi":          func(_, _, pr map[string]any) { pr["headRefName"] = "a\u202eb" },
		"head tag char":      func(_, _, pr map[string]any) { pr["headRefName"] = "a\U000e0041b" },
		"head zero width":    func(_, _, pr map[string]any) { pr["headRefName"] = "a\u200bb" },
		"head option":        func(_, _, pr map[string]any) { pr["headRefName"] = "--upload-pack=x" },
		"head space":         func(_, _, pr map[string]any) { pr["headRefName"] = "a b" },
		"head lock":          func(_, _, pr map[string]any) { pr["headRefName"] = "a.lock" },
		"base nul":           func(_, _, pr map[string]any) { pr["baseRefName"] = "a\x00b" },
		"base newline":       func(_, _, pr map[string]any) { pr["baseRefName"] = "main\nfoo" },
		"oid 41":             func(_, _, pr map[string]any) { pr["headRefOid"] = strings.Repeat("a", 41) },
		"oid 39":             func(_, _, pr map[string]any) { pr["headRefOid"] = strings.Repeat("a", 39) },
		"oid null":           func(_, _, pr map[string]any) { pr["headRefOid"] = nil },
		"oid empty":          func(_, _, pr map[string]any) { pr["headRefOid"] = "" },
		"oid newline":        func(_, _, pr map[string]any) { pr["headRefOid"] = strings.Repeat("a", 40) + "\n" },
		"oid non hex":        func(_, _, pr map[string]any) { pr["headRefOid"] = strings.Repeat("a", 39) + "g" },
		"login dash":         func(_, _, pr map[string]any) { pr["author"] = map[string]any{"login": "-a"} },
		"login empty":        func(_, _, pr map[string]any) { pr["author"] = map[string]any{"login": ""} },
		"login unicode":      func(_, _, pr map[string]any) { pr["author"] = map[string]any{"login": "octоcat"} },
		"login newline":      func(_, _, pr map[string]any) { pr["author"] = map[string]any{"login": "me\n"} },
		"commits null":       func(_, _, pr map[string]any) { pr["commits"] = "x" },
		"repo three parts":   func(_, repo, _ map[string]any) { repo["nameWithOwner"] = "octo/hello/x" },
		"repo empty":         func(_, repo, _ map[string]any) { repo["nameWithOwner"] = "" },
		"repo empty owner":   func(_, repo, _ map[string]any) { repo["nameWithOwner"] = "/hello" },
		"repo dotdot":        func(_, repo, _ map[string]any) { repo["nameWithOwner"] = "octo/.." },
		"repo newline":       func(_, repo, _ map[string]any) { repo["nameWithOwner"] = "octo/hello\n" },
		"repo bot owner":     func(_, repo, _ map[string]any) { repo["nameWithOwner"] = "app[bot]/hello" },
		"repo name 101":      func(_, repo, _ map[string]any) { repo["nameWithOwner"] = "octo/" + strings.Repeat("r", 101) },
		"viewer id empty":    func(d, _, _ map[string]any) { d["viewer"] = map[string]any{"id": "", "login": "me"} },
		"viewer login empty": func(d, _, _ map[string]any) { d["viewer"] = map[string]any{"id": "U_x", "login": ""} },
		"viewer null":        func(d, _, _ map[string]any) { d["viewer"] = nil },
		"viewer login 40": func(d, _, _ map[string]any) {
			d["viewer"] = map[string]any{"id": "U_x", "login": strings.Repeat("a", 40)}
		},
		"repository wrong type": func(d, _, _ map[string]any) { d["repository"] = "x" },
		"pr wrong type":         func(_, repo, _ map[string]any) { repo["pullRequest"] = []any{} },
	} {
		got, err := readLinkWith(t, mod)
		if err == nil {
			t.Errorf("%s: kept %+v", name, got)
			continue
		}
		if errors.Is(err, ErrNoPullRequest) && !strings.Contains(name, "repository") && name != "pr wrong type" {
			t.Errorf("%s: %v looks like not-found", name, err)
		}
		if got != (LinkPull{}) && got.Number != 0 {
			t.Errorf("%s: a value came with the error: %+v", name, got)
		}
	}
}

// The title: nothing a terminal acts on, one line, at most MaxTitle characters, cut at a
// character, whatever GitHub sends.
func TestAttackPullRequestForLinkTitles(t *testing.T) {
	for name, title := range map[string]string{
		"osc and bell":      "a\x1b]0;pwn\x07b",
		"csi clear":         "a\x1b[2Jb",
		"c1 csi":            "a\u009b2Jb",
		"bidi":              "a\u202eb\u2066c\u2069",
		"tags":              "a\U000e0041\U000e007fb",
		"nul":               "a\x00b",
		"del":               "a\x7fb",
		"newlines":          "a\r\nb\nc\rd\te\u2028f\u2029g\u0085h",
		"invalid utf8":      "a\xff\xfeb\xc3",
		"only invalid":      strings.Repeat("\xff", 5000),
		"long ascii":        strings.Repeat("x", 100_000),
		"long emoji":        strings.Repeat("😀", 1000),
		"long combining":    "e" + strings.Repeat("́", 1000),
		"zero width":        "a\u200b\u200d\ufeffb",
		"escape at cut":     strings.Repeat("a", MaxTitle-1) + "\x1b[31mred",
		"cut in the middle": strings.Repeat("あ", MaxTitle-1) + "😀😀",
	} {
		got, err := readLinkWith(t, func(_, _, pr map[string]any) { pr["title"] = title })
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !termsafe.Safe(got.Title) || strings.ContainsAny(got.Title, "\n\r\t\x1b\x07\x00\x7f") {
			t.Errorf("%s: %q", name, got.Title)
		}
		if n := len([]rune(got.Title)); n > MaxTitle {
			t.Errorf("%s: %d characters", name, n)
		}
		if got.Title != strings.TrimSpace(got.Title) || strings.Contains(got.Title, "  ") {
			t.Errorf("%s: spaces not folded: %q", name, got.Title)
		}
		for _, r := range got.Title {
			if r == 0xFFFD {
				continue
			}
			if r < 0x20 || (r >= 0x7f && r < 0xa0) || r == 0x2028 || r == 0x2029 {
				t.Errorf("%s: %U in %q", name, r, got.Title)
				break
			}
		}
	}
	// Exactly at the limit is kept whole; one more is cut by one.
	got, _ := readLinkWith(t, func(_, _, pr map[string]any) { pr["title"] = strings.Repeat("題", MaxTitle) })
	if len([]rune(got.Title)) != MaxTitle {
		t.Errorf("%d", len([]rune(got.Title)))
	}
	got, _ = readLinkWith(t, func(_, _, pr map[string]any) { pr["title"] = strings.Repeat("題", MaxTitle+1) })
	if len([]rune(got.Title)) != MaxTitle {
		t.Errorf("%d", len([]rune(got.Title)))
	}
}

// GitHub's failures are told apart: the token, the wait, a server error, an answer that is
// not JSON. None of them gives a pull request, and none sends a mutation.
func TestAttackPullRequestForLinkFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		check  func(error) bool
		what   string
	}{
		{http.StatusUnauthorized, func(err error) bool { return errors.Is(err, ErrUnauthorized) }, "ErrUnauthorized"},
		{http.StatusTooManyRequests, func(err error) bool { var r *RateLimitedError; return errors.As(err, &r) }, "RateLimitedError"},
		{http.StatusForbidden, func(err error) bool {
			var a *APIError
			var r *RateLimitedError
			return errors.As(err, &a) || errors.As(err, &r)
		}, "APIError or RateLimitedError"},
		{http.StatusInternalServerError, func(err error) bool { var a *APIError; return errors.As(err, &a) }, "APIError"},
		{http.StatusBadGateway, func(err error) bool { var a *APIError; return errors.As(err, &a) }, "APIError"},
		{http.StatusServiceUnavailable, func(err error) bool { var a *APIError; return errors.As(err, &a) }, "APIError"},
		{http.StatusNotFound, func(err error) bool { var a *APIError; return errors.As(err, &a) }, "APIError"},
	} {
		f, c := linkClient(t, linkAnswer(t, nil))
		f.Fail("LinkPR", tc.status, "boom \x1b[31m")
		got, err := c.PullRequestForLink(context.Background(), "octo", "hello", 7)
		if err == nil || !tc.check(err) || got.Number != 0 || got.NodeID != "" {
			t.Errorf("%d: want %s, got %+v %v", tc.status, tc.what, got, err)
		}
		if err != nil && strings.ContainsRune(err.Error(), 0x1b) {
			t.Errorf("%d: an escape in the error: %q", tc.status, err)
		}
		for _, q := range f.Queries() {
			if strings.Contains(q.Query, "mutation") {
				t.Errorf("%d: a mutation was sent", tc.status)
			}
		}
	}
}

// 200 with GraphQL errors and no data, and 200 with data that is not an object.
func TestAttackPullRequestForLinkBadAnswers(t *testing.T) {
	for name, answer := range map[string]string{
		"empty object": `{}`,
		"null":         `null`,
		"array":        `[]`,
		"string":       `"x"`,
		"viewer only":  `{"viewer":{"id":"U_x","login":"me"}}`,
		"repo only":    `{"repository":{"nameWithOwner":"octo/hello"}}`,
	} {
		_, c := linkClient(t, answer)
		got, err := c.PullRequestForLink(context.Background(), "octo", "hello", 7)
		if err == nil {
			t.Errorf("%s: kept %+v", name, got)
		}
	}
	// A fake that does not answer in JSON at all.
	f, c := linkClient(t, linkAnswer(t, nil))
	f.Answer("LinkPR", `{"viewer":`) // cut off
	if _, err := c.PullRequestForLink(context.Background(), "octo", "hello", 7); err == nil {
		t.Error("a cut-off answer was kept")
	}
}

// What is asked is the three variables and nothing from the caller's text in the query.
func TestAttackPullRequestForLinkQueryIsFixed(t *testing.T) {
	f, c := linkClient(t, linkAnswer(t, nil))
	if _, err := c.PullRequestForLink(context.Background(), "octo", "hello", 7); err != nil {
		t.Fatal(err)
	}
	q := f.Queries()
	if len(q) != 1 || q[0].Query != linkPRQuery {
		t.Fatalf("%+v", q)
	}
	if len(q[0].Variables) != 3 {
		t.Errorf("variables %+v", q[0].Variables)
	}
	// Names that look like GraphQL or options never reach GitHub.
	for _, in := range [][2]string{{"octo", `hello") { x } #`}, {"octo\n", "hello"}, {"octo", "hello\n"}, {"", "hello"}, {"octo", ""}, {"octo/x", "hello"}, {"octo", "a/b"}, {"octo", "あ"}} {
		f2, c2 := linkClient(t, linkAnswer(t, nil))
		if _, err := c2.PullRequestForLink(context.Background(), in[0], in[1], 7); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", in, err)
		}
		if len(f2.Queries()) != 0 {
			t.Errorf("%q asked GitHub", in)
		}
	}
	for _, n := range []int{0, -1, -1 << 31, 1_000_000_001} {
		f2, c2 := linkClient(t, linkAnswer(t, nil))
		if _, err := c2.PullRequestForLink(context.Background(), "octo", "hello", n); !errors.Is(err, ErrInvalid) || len(f2.Queries()) != 0 {
			t.Errorf("number %d: %v", n, err)
		}
	}
	// The limits themselves are asked.
	for _, n := range []int{1, 1_000_000_000} {
		f2, c2 := linkClient(t, linkAnswer(t, func(_, _, pr map[string]any) { pr["number"] = n }))
		if _, err := c2.PullRequestForLink(context.Background(), "octo", "hello", n); err != nil || len(f2.Queries()) != 1 {
			t.Errorf("number %d: %v", n, err)
		}
	}
}

// The answer is for another pull request than was asked: refused (a node of another number).
func TestAttackPullRequestForLinkNumberMismatch(t *testing.T) {
	_, c := linkClient(t, linkAnswer(t, func(_, _, pr map[string]any) { pr["number"] = 8 }))
	if got, err := c.PullRequestForLink(context.Background(), "octo", "hello", 7); err == nil {
		t.Errorf("kept %+v", got)
	}
}

// The repository is the one GitHub names; a different owner in the answer is told to the
// caller (it is the caller that compares), and the case is kept as GitHub wrote it.
func TestAttackPullRequestForLinkRepoAsGitHubNamesIt(t *testing.T) {
	got, err := readLinkWith(t, func(_, repo, _ map[string]any) { repo["nameWithOwner"] = "Someone-Else/Renamed.repo" })
	if err != nil || got.Repo != "Someone-Else/Renamed.repo" {
		t.Errorf("%+v %v", got, err)
	}
}
