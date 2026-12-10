package ghsync

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on organization teams in OthersPRs (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 6・7 章).

func TestAttackOthersHostileOrgTeamSlugsDropped(t *testing.T) {
	imp, fake, o := othersImporter(t)
	evil := []string{
		"acme/bad\x1b[2J",
		"acme/rtl\u202e",
		"acme/line\nbreak",
		"acme/space here",
		"no-slash",
		"?",
		"acme/" + strings.Repeat("a", 120),
	}
	o.InTeams("acme/good")
	// Inject hostile slugs directly into org.teams and PR reviewRequests.
	o.OrgTeams("acme", append(evil, "acme/good")...)
	o.Repo("acme", "api", fakegithub.OtherPR{
		Number:    1,
		Title:     "t\x1b[2J\u202e",
		Author:    "bob\x1b[31m",
		Teams:     append(evil, "acme/good"),
		UpdatedAt: ago(1),
	})

	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(read.PRs) != 1 {
		t.Fatalf("prs = %+v", read.PRs)
	}
	p := read.PRs[0]
	if unsafeText(p.Title) || unsafeText(p.Author) || p.Author != "?" {
		t.Errorf("unsafe pr = %+v", p)
	}
	for _, tm := range p.Teams {
		if unsafeText(tm) {
			t.Errorf("unsafe team in Teams: %q", tm)
		}
	}
	if len(p.ViewerTeams) != 1 || p.ViewerTeams[0] != "acme/good" {
		t.Errorf("ViewerTeams = %v, want [acme/good]", p.ViewerTeams)
	}
	noMutation(t, fake)
}

func TestAttackOthersBotViewerSkipsOrg(t *testing.T) {
	fake := fakegithub.New(t)
	o := fake.ServeOthers("app[bot]")
	fake.Answer("Viewer", `{"viewer":{"id":"U_bot","login":"app[bot]"}}`)
	o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob", UpdatedAt: ago(1)})
	imp := NewImporter(ImportWith(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	}))
	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if read.TeamsKnown {
		t.Errorf("bot read TeamsKnown = true: %+v", read)
	}
	for _, q := range fake.Queries() {
		if q.Operation == "OthersSearch" && strings.Contains(q.Query, "org:") {
			t.Errorf("bot asked org: %s", q.Query)
		}
	}
}
