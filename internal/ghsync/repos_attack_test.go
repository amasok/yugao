package ghsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the checks of an owner's repositories (design-github.md 1・6 章).

func hasBad(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || (r >= 0x202a && r <= 0x202e) ||
			(r >= 0x2066 && r <= 0x2069) || (r >= 0xe0000 && r <= 0xe007f) || r == 0x200e || r == 0x200f {
			return true
		}
	}
	return false
}

// Names of a form the registration refuses are dropped and counted; the good ones stay.
func TestAttackOwnerReposNameForms(t *testing.T) {
	imp, _, owners := ownerImporter(t)
	bad := []string{"acme/api/x", "acme/ api", "acme/a‮b", "acme/", "/x", "ａcme/x", "acme/é", "acme/x.git", "acme/x.Git", "acme/.git",
		"acme/a\nb", "acme/a\x00", "acme/a;b", "other/x", "acme-x/x", "acmé/x", "acme/" + strings.Repeat("a", 101), "acme//x", " acme/x", "acme/x ", "acme/аpi"}
	var repos []fakegithub.Repo
	for _, b := range bad {
		repos = append(repos, fakegithub.Repo{NameWithOwner: b})
	}
	repos = append(repos, fakegithub.Repo{NameWithOwner: "acme/.github"}, fakegithub.Repo{NameWithOwner: "ACME/Up_per.1"},
		fakegithub.Repo{NameWithOwner: "acme/gitx"}, fakegithub.Repo{NameWithOwner: "acme/git"})
	owners.Owner("acme", "Organization", repos...)
	got, _, err := imp.OwnerRepos(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range got.Repos {
		names = append(names, r.GitHub)
	}
	if strings.Join(names, " ") != "acme/.github ACME/Up_per.1 acme/gitx acme/git" || got.Dropped != len(bad) || got.Read != len(repos) {
		t.Fatalf("repos %v dropped %d read %d", names, got.Dropped, got.Read)
	}
}

// The same repository twice, in another case, is given once; the second is dropped.
func TestAttackOwnerReposDuplicates(t *testing.T) {
	imp, _, owners := ownerImporter(t)
	owners.Owner("acme", "Organization",
		fakegithub.Repo{NameWithOwner: "acme/API"}, fakegithub.Repo{NameWithOwner: "acme/api"}, fakegithub.Repo{NameWithOwner: "ACME/Api"},
		fakegithub.Repo{NameWithOwner: "acme/off", Disabled: true}, fakegithub.Repo{NameWithOwner: "acme/OFF"})
	got, _, err := imp.OwnerRepos(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 1 || got.Repos[0].GitHub != "acme/API" || got.Dropped != 3 || got.Hidden != 1 {
		t.Fatalf("%+v", got)
	}
}

// A default branch with controls, bidi marks, tag characters or a huge length is made safe
// and cut at 128 characters, still valid UTF-8; a null one is empty.
func TestAttackOwnerReposDefaultBranch(t *testing.T) {
	imp, _, owners := ownerImporter(t)
	long := strings.Repeat("日", 5000)
	owners.Owner("acme", "User",
		fakegithub.Repo{NameWithOwner: "acme/a", DefaultBranch: "m\x1b[2Jain‮⁦x\U000e0041\x07"},
		fakegithub.Repo{NameWithOwner: "acme/b", DefaultBranch: long},
		fakegithub.Repo{NameWithOwner: "acme/c", DefaultBranch: "-"},
		fakegithub.Repo{NameWithOwner: "acme/d", DefaultBranch: strings.Repeat("x", 127) + "日日日"},
		fakegithub.Repo{NameWithOwner: "acme/e", DefaultBranch: "line1\nline2\r\ttab"})
	got, _, err := imp.OwnerRepos(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got.Repos {
		if hasBad(r.DefaultBranch) || !utf8.ValidString(r.DefaultBranch) || utf8.RuneCountInString(r.DefaultBranch) > maxDefaultBranch {
			t.Errorf("%s: %q", r.GitHub, r.DefaultBranch)
		}
		if strings.ContainsAny(r.DefaultBranch, "\n\r") {
			t.Errorf("%s: a line break is left: %q", r.GitHub, r.DefaultBranch)
		}
	}
	if got.Repos[2].DefaultBranch != "" {
		t.Errorf("null branch: %q", got.Repos[2].DefaultBranch)
	}
}

// A huge or negative totalCount never gives a negative or enormous More.
func TestAttackOwnerReposHugeTotal(t *testing.T) {
	for _, total := range []int{1 << 62, 1 << 40, -3} {
		imp, _, owners := ownerImporter(t)
		owners.Many("acme", 150)
		owners.Total("acme", total)
		got, _, err := imp.OwnerRepos(context.Background(), "acme")
		if err != nil {
			t.Fatalf("%d: %v", total, err)
		}
		if got.Total < 0 || got.Total > 1_000_000_000 || got.More < 0 || got.More > 1_000_000_000 || got.Read != 150 {
			t.Errorf("total %d: %+v", total, got)
		}
	}
}

// An answer for another owner, of another kind, or of a login that is not a login is refused.
func TestAttackOwnerReposWrongOwnerAnswers(t *testing.T) {
	for _, tc := range []struct{ typ, login string }{
		{"Organization", "acme2"}, {"Organization", "acm"}, {"Bot", "acme"}, {"", "acme"}, {"User", ""}, {"User", "ac me"}, {"User", "acme\n"},
		{"User", "ａcme"}, {"User", strings.Repeat("a", 40)},
	} {
		imp, fake, _ := ownerImporter(t)
		fake.Answer("OwnerRepos", fmt.Sprintf(`{"repositoryOwner":{"__typename":%q,"login":%q,"repositories":{"totalCount":1,
"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[{"nameWithOwner":"acme/x"}]}}}`, tc.typ, tc.login))
		got, _, err := imp.OwnerRepos(context.Background(), "acme")
		if err == nil || len(got.Repos) != 0 {
			t.Errorf("%+v: err %v, %d repos", tc, err, len(got.Repos))
		}
	}
}

// A login that differs in case only is the owner; its Owner is GitHub's spelling.
func TestAttackOwnerReposLoginCase(t *testing.T) {
	imp, _, owners := ownerImporter(t)
	owners.Owner("AcMe", "User", fakegithub.Repo{NameWithOwner: "AcMe/x"})
	got, _, err := imp.OwnerRepos(context.Background(), "aCmE")
	if err != nil || got.Owner != "AcMe" || len(got.Repos) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

// Failing statuses become the right errors, with the points of what was read kept.
func TestAttackOwnerReposFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		check  func(error) bool
	}{
		{429, func(e error) bool { var r *review.RateLimitedError; return errors.As(e, &r) }},
		{500, func(e error) bool { return e != nil }},
		{502, func(e error) bool { return e != nil }},
		{401, func(e error) bool { return e != nil }},
	} {
		imp, fake, owners := ownerImporter(t)
		owners.Many("acme", 5)
		fake.Fail("OwnerRepos", tc.status, "bad \x1b[31m"+strings.Repeat("x", 3000))
		fake.Fail("OneRepo", tc.status, "bad \x1b[31m"+strings.Repeat("x", 3000))
		_, _, err := imp.OwnerRepos(context.Background(), "acme")
		if !tc.check(err) {
			t.Errorf("%d: %v", tc.status, err)
			continue
		}
		if msg := err.Error(); hasBad(msg) || len(msg) > 2000 {
			t.Errorf("%d: error text %q", tc.status, msg)
		}
		if _, _, err := imp.OneRepo(context.Background(), "acme", "r0000"); !tc.check(err) {
			t.Errorf("one %d: %v", tc.status, err)
		}
	}
}

// The before-query gate (the pause) stops a reading before its first query.
func TestAttackOwnerReposBeforeQueryGate(t *testing.T) {
	fake := fakegithub.New(t)
	owners := fake.ServeOwnerRepos()
	owners.Many("acme", 250)
	stop := errors.New("paused")
	imp := NewImporter(ImportWith(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	}), ImportWithBeforeQuery(func(context.Context) error { return stop }))
	if _, _, err := imp.OwnerRepos(context.Background(), "acme"); !errors.Is(err, stop) {
		t.Errorf("owner: %v", err)
	}
	if _, _, err := imp.OneRepo(context.Background(), "acme", "r0000"); !errors.Is(err, stop) {
		t.Errorf("one: %v", err)
	}
	if n := len(fake.Queries()); n != 0 {
		t.Errorf("%d queries during the pause", n)
	}
}

// A single repository answer that is another repository's, or a bad name, is dropped.
func TestAttackOneRepoWrongAnswers(t *testing.T) {
	for _, nwo := range []string{"evil/api", "acme/other/x", "acme/x.git", "acme/a\x1b", "", "acme", "acme/.."} {
		imp, fake, _ := ownerImporter(t)
		q, _ := json.Marshal(nwo)
		fake.Answer("OneRepo", fmt.Sprintf(`{"repository":{"nameWithOwner":%s,"visibility":"PUBLIC"}}`, q))
		got, _, err := imp.OneRepo(context.Background(), "acme", "api")
		if err != nil || len(got.Repos) != 0 || got.Dropped != 1 {
			t.Errorf("%q: %+v %v", nwo, got, err)
		}
	}
	imp, _, _ := ownerImporter(t)
	for _, name := range []string{"x.GIT", "x.git", "a/b", "a\n"} {
		if _, _, err := imp.OneRepo(context.Background(), "acme", name); err == nil {
			t.Errorf("%q: no error", name)
		}
	}
}

// Text a hostile GitHub puts in the answer to a refused owner stays out of the error.
func TestAttackOwnerReposSSOWording(t *testing.T) {
	imp, fake, _ := ownerImporter(t)
	fake.Answer("OwnerRepos", `{"repositoryOwner":null}`)
	var oe *review.OwnerReadError
	if _, _, err := imp.OwnerRepos(context.Background(), "acme"); !errors.As(err, &oe) || oe.Name != "acme" {
		t.Fatalf("%v", err)
	}
}
