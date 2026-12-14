package ghsync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The repositories of an owner (openspec/changes/archive/2026-12-14-ghq-anywhere/design-github.md 1・6 章),
// read from the fake GitHub.

func ownerImporter(t *testing.T) (*Importer, *fakegithub.Server, *fakegithub.OwnerRepos) {
	t.Helper()
	fake := fakegithub.New(t)
	owners := fake.ServeOwnerRepos()
	imp := NewImporter(ImportWith(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	}))
	return imp, fake, owners
}

// Private, archived and fork repositories are given with their marks; disabled and locked
// ones are counted only; names of another owner, with control characters, "..", ending in
// .git, or twice are dropped and counted; the default branch is made safe and cut.
func TestOwnerReposChecks(t *testing.T) {
	imp, _, owners := ownerImporter(t)
	owners.Owner("Acme", "Organization",
		fakegithub.Repo{NameWithOwner: "Acme/api", Private: true, Visibility: "PRIVATE", DiskUsage: 42},
		fakegithub.Repo{NameWithOwner: "acme/old", Archived: true},
		fakegithub.Repo{NameWithOwner: "acme/fork", Fork: true, DefaultBranch: "ma\x1b[31min" + strings.Repeat("x", 200)},
		fakegithub.Repo{NameWithOwner: "acme/off", Disabled: true},
		fakegithub.Repo{NameWithOwner: "acme/shut", Locked: true},
		fakegithub.Repo{NameWithOwner: "evil/api"},
		fakegithub.Repo{NameWithOwner: "acme/a\x1b]0;x\x07"},
		fakegithub.Repo{NameWithOwner: "acme/.."},
		fakegithub.Repo{NameWithOwner: "acme/x.GIT"},
		fakegithub.Repo{NameWithOwner: "acme/API"},
		fakegithub.Repo{NameWithOwner: "acme/neg", DiskUsage: -5, Visibility: "SECRET"},
		fakegithub.Repo{NameWithOwner: "acme"},
	)
	got, rate, err := imp.OwnerRepos(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if !rate.Known {
		t.Errorf("rate %+v", rate)
	}
	var names []string
	for _, r := range got.Repos {
		names = append(names, r.GitHub)
	}
	if strings.Join(names, " ") != "Acme/api acme/old acme/fork acme/neg" {
		t.Fatalf("repos %v", names)
	}
	if got.Owner != "Acme" || got.Hidden != 2 || got.Dropped != 6 || got.Read != 12 || got.Total != 12 || got.More != 0 || got.Spent != 1 {
		t.Errorf("got %+v", got)
	}
	api, old, fork, neg := got.Repos[0], got.Repos[1], got.Repos[2], got.Repos[3]
	if !api.Private || api.Visibility != "PRIVATE" || api.DiskKiB != 42 || api.DefaultBranch != "main" {
		t.Errorf("api %+v", api)
	}
	if !old.Archived || !fork.Fork {
		t.Errorf("old %+v fork %+v", old, fork)
	}
	if strings.ContainsRune(fork.DefaultBranch, 0x1b) || len([]rune(fork.DefaultBranch)) > maxDefaultBranch {
		t.Errorf("default branch %q", fork.DefaultBranch)
	}
	if neg.DiskKiB != 0 || neg.Visibility != "" {
		t.Errorf("neg %+v", neg)
	}
}

func TestOwnerReposMore(t *testing.T) {
	imp, _, owners := ownerImporter(t)
	owners.Many("acme", 1200)
	got, _, err := imp.OwnerRepos(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 1000 || got.More != 200 || got.Spent != 10 {
		t.Fatalf("repos %d more %d spent %d", len(got.Repos), got.More, got.Spent)
	}
	owners.Many("low", 250)
	owners.Remaining(50, 1)
	got, _, err = imp.OwnerRepos(context.Background(), "low")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 100 || !got.Low || got.More != 150 {
		t.Fatalf("low: repos %d low %v more %d", len(got.Repos), got.Low, got.More)
	}
}

func TestOwnerReposErrors(t *testing.T) {
	imp, fake, owners := ownerImporter(t)
	owners.SSO("acme")
	var oe *review.OwnerReadError
	if _, _, err := imp.OwnerRepos(context.Background(), "acme"); !errors.As(err, &oe) || !oe.SSO || oe.Name != "acme" {
		t.Errorf("sso: %v", err)
	}
	if _, _, err := imp.OwnerRepos(context.Background(), "nobody"); !errors.As(err, &oe) || oe.SSO || oe.Name != "nobody" {
		t.Errorf("not found: %v", err)
	}
	if _, _, err := imp.OneRepo(context.Background(), "nobody", "x"); !errors.As(err, &oe) || oe.Name != "nobody/x" {
		t.Errorf("one not found: %v", err)
	}
	n := len(fake.Queries())
	for _, bad := range [][2]string{{"a b", ""}, {"acme", "x.git"}, {"acme", ".."}, {"x[bot]", "y"}} {
		if bad[1] == "" {
			if _, _, err := imp.OwnerRepos(context.Background(), bad[0]); err == nil {
				t.Errorf("%q: no error", bad[0])
			}
		} else if _, _, err := imp.OneRepo(context.Background(), bad[0], bad[1]); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
	if len(fake.Queries()) != n {
		t.Errorf("GitHub was asked of a bad owner or name")
	}
}

// An answer of another owner than asked is refused.
func TestOwnerReposOtherOwner(t *testing.T) {
	imp, fake, _ := ownerImporter(t)
	fake.Answer("OwnerRepos", `{"repositoryOwner":{"__typename":"User","login":"evil","repositories":{"totalCount":1,
"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[{"nameWithOwner":"evil/x"}]}}}`)
	if _, _, err := imp.OwnerRepos(context.Background(), "acme"); err == nil {
		t.Fatal("no error")
	}
}

func TestOneRepoChecks(t *testing.T) {
	imp, _, owners := ownerImporter(t)
	owners.Owner("acme", "Organization", fakegithub.Repo{NameWithOwner: "Acme/API", Archived: true},
		fakegithub.Repo{NameWithOwner: "acme/off", Disabled: true})
	got, _, err := imp.OneRepo(context.Background(), "acme", "api")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 1 || got.Repos[0].GitHub != "Acme/API" || got.Owner != "Acme" || !got.Repos[0].Archived {
		t.Fatalf("got %+v", got)
	}
	got, _, err = imp.OneRepo(context.Background(), "acme", "off")
	if err != nil || len(got.Repos) != 0 || got.Hidden != 1 {
		t.Fatalf("off: %+v %v", got, err)
	}
}

// The others' reading of 100 repositories asks for their lists in ten queries, and
// counts the points of every query.
func TestOthersRoundQueries(t *testing.T) {
	imp, fake, o := othersImporter(t)
	var repos []string
	for i := range 100 {
		o.Repo("acme", fmt.Sprintf("r%03d", i))
		repos = append(repos, fmt.Sprintf("acme/r%03d", i))
	}
	read, _, err := imp.OthersPRs(context.Background(), repos, false)
	if err != nil {
		t.Fatal(err)
	}
	lists := 0
	for _, q := range fake.Queries() {
		if q.Operation == "OthersPRs" {
			lists++
		}
	}
	if lists != 10 {
		t.Errorf("%d list queries", lists)
	}
	if read.Spent != len(fake.Queries()) {
		t.Errorf("spent %d of %d queries", read.Spent, len(fake.Queries()))
	}
}
