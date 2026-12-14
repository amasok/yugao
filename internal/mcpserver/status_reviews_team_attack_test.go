package mcpserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on get_status {reviews: true} viewer teams and hostile team strings (design-read.md 7 章).

func TestAttackGetStatusReviewsViewerTeamsAndHostileTeams(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	fake := fakegithub.New(t)
	others := fake.ServeOthers("me")
	others.InTeams("octo/frontend")
	others.OrgTeams("octo", "octo/frontend", "octo/evil\x1b[2J\u202e")
	others.Repo("octo", "hello",
		fakegithub.OtherPR{
			Number:    9,
			Title:     "team\x1b[31m\u202e",
			Author:    "carol",
			Teams:     []string{"octo/frontend", "octo/evil\x1b[2J\u202e"},
			UpdatedAt: time.Now(),
		})
	ctx := context.Background()
	fo, err := workspace.New(xdg.ConfigDir(env.OS()), filepath.Dir(f.repo.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := fo.Add([]workspace.Repo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	s, err := wire.OpenMCP(ctx, f.repo.Dir, wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.Status = s.Status
	cs := connect(t, f.srv, "claude-code")

	res := call(t, cs, "get_status", map[string]any{"reviews": true}, nil)
	if res.IsError {
		t.Fatal(text(res))
	}
	raw := text(res)
	for _, r := range raw {
		if r == 0x1b || r == 0x07 || r == 0x202e || (r < 0x20 && r != '\n') {
			t.Fatalf("control %U in %s", r, raw)
		}
	}
	var st readmodel.Status
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatal(err)
	}
	if st.Reviews == nil || !st.Reviews.ViewerTeamsKnown || len(st.Reviews.PRs) != 1 {
		t.Fatalf("reviews = %+v", st.Reviews)
	}
	if !reflect.DeepEqual(st.Reviews.PRs[0].ViewerTeams, []termsafe.Text{"octo/frontend"}) {
		t.Errorf("viewer_teams = %v", st.Reviews.PRs[0].ViewerTeams)
	}
	if strings.Contains(raw, "evil") {
		t.Errorf("hostile team leaked in JSON: %s", raw)
	}
}
