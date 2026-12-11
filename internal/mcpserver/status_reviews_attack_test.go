package mcpserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// get_status {reviews: true} on a registered repository through a fake GitHub
// (openspec/changes/archive/2026-12-08-status-reviews design.md 1・3.3 章).
func TestAttackGetStatusReviewsRegistered(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	fake := fakegithub.New(t)
	others := fake.ServeOthers("me")
	others.Repo("octo", "hello",
		fakegithub.OtherPR{Number: 7, Title: "見て\x1b[2J", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now()},
		fakegithub.OtherPR{Number: 8, Title: "no ask", Author: "bob", UpdatedAt: time.Now().Add(-time.Hour)})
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

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if tl.Name == "get_status" {
			if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint || tl.Annotations.OpenWorldHint == nil || !*tl.Annotations.OpenWorldHint {
				t.Errorf("get_status annotations = %+v", tl.Annotations)
			}
		}
	}

	// Not asked: nothing reaches GitHub, whatever the calls.
	var raw map[string]json.RawMessage
	mustCall(t, cs, "get_status", map[string]any{}, &raw)
	mustCall(t, cs, "get_status", map[string]any{"reviews": false}, &raw)
	if _, ok := raw["reviews"]; ok || len(fake.Queries()) != 0 {
		t.Fatalf("reviews = %s, queries = %d", raw["reviews"], len(fake.Queries()))
	}

	var st readmodel.Status
	res := call(t, cs, "get_status", map[string]any{"reviews": true}, nil)
	if res.IsError {
		t.Fatal(text(res))
	}
	if strings.ContainsAny(text(res), "\x1b") {
		t.Errorf("escape in %s", text(res))
	}
	if err := json.Unmarshal([]byte(text(res)), &st); err != nil {
		t.Fatal(err)
	}
	if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsOK || len(st.Reviews.PRs) != 2 ||
		st.Reviews.PRs[0].Ask != "direct" || st.Reviews.Counts.Direct != 1 || st.Reviews.Counts.None != 1 || !st.Reviews.External {
		t.Fatalf("reviews = %+v", st.Reviews)
	}
	var top map[string]json.RawMessage
	json.Unmarshal([]byte(text(res)), &top)
	var rv map[string]json.RawMessage
	if err := json.Unmarshal(top["reviews"], &rv); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range rv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := "counts,direct_more,direct_note,direct_note_kind,external,mine,mine_notes,more,notes,prs,read_at,reason,retry_after_sec,state,team_more,team_note,team_note_kind,viewer_teams_known"
	if strings.Join(keys, ",") != want {
		t.Errorf("keys = %v", keys)
	}
	n := len(fake.Queries())
	if n == 0 {
		t.Fatal("GitHub was not asked")
	}

	// Again at once: wait, GitHub is not asked, and the changes are still there.
	var again readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{"reviews": true}, &again)
	if again.Reviews == nil || again.Reviews.State != readmodel.ReviewsWait || again.Reviews.RetryAfterSec < 1 ||
		again.Reviews.RetryAfterSec > 60 || len(again.Reviews.PRs) != 0 || len(again.Repos) != 1 {
		t.Fatalf("second = %+v", again.Reviews)
	}
	if len(fake.Queries()) != n {
		t.Errorf("GitHub was asked again")
	}
	// Reviews are not a write: the writes still go.
	mustCall(t, cs, "update_description", map[string]any{"change": id, "title": "x"}, nil)
}
