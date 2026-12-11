package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// get_status (openspec/changes/archive/2026-12-05-status-jsondesign.md 6a 章): the shape of `yugao status
// --json`, the server's repository only, read only and not counted as a write.
func TestGetStatus(t *testing.T) {
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.Status = s.Status
	cs := connect(t, f.srv, "claude-code")

	var st readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{}, &st)
	if st.SchemaVersion != 1 || st.Mode != readmodel.StatusRepo || len(st.Repos) != 1 || len(st.Repos[0].Rows) != 1 ||
		st.Repos[0].Rows[0].ChangeID != id {
		t.Fatalf("status = %+v", st)
	}
	direct, err := s.Status.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	direct.ReadAt, direct.Repos[0].ReadAt = st.ReadAt, st.Repos[0].ReadAt
	a, _ := json.Marshal(st)
	b, _ := json.Marshal(direct)
	if string(a) != string(b) {
		t.Errorf("get_status = %s\nstatus = %s", a, b)
	}

	// An argument is refused (it takes no change, path or folder).
	if res := call(t, cs, "get_status", map[string]any{"folder": ".."}, nil); !res.IsError {
		t.Errorf("get_status with folder = %s", text(res))
	}

	// More calls than the hour's writes: none refused, and the store does not change.
	db := filepath.Join(f.repo.Dir, ".git", "yugao", "yugao.db")
	before := fileSum(t, db)
	for i := range writesPerHour + 100 {
		if res := call(t, cs, "get_status", map[string]any{}, nil); res.IsError {
			t.Fatalf("call %d: %s", i, text(res))
		}
	}
	if fileSum(t, db) != before {
		t.Error("yugao.db changed")
	}
	// The writes are all still there.
	mustCall(t, cs, "update_description", map[string]any{"change": id, "title": "書ける"}, nil)
}

// get_status {reviews: true} (openspec/changes/archive/2026-12-08-status-reviews design.md 1・2 章): only then
// are the reviews there; a repository the user did not register asks GitHub nothing.
func TestGetStatusReviewsUnregistered(t *testing.T) {
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	f.start(t)
	clients := 0
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		clients++
		return nil, errors.New("no GitHub in this test")
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.Status = s.Status
	cs := connect(t, f.srv, "claude-code")

	var raw map[string]json.RawMessage
	mustCall(t, cs, "get_status", map[string]any{}, &raw)
	if _, ok := raw["reviews"]; ok {
		t.Errorf("reviews without asking: %s", raw["reviews"])
	}
	mustCall(t, cs, "get_status", map[string]any{"reviews": false}, &raw)
	if _, ok := raw["reviews"]; ok {
		t.Errorf("reviews: false gave reviews: %s", raw["reviews"])
	}

	var st readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{"reviews": true}, &st)
	if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable || !st.Reviews.External ||
		st.Reviews.PRs == nil || len(st.Reviews.PRs) != 0 || len(st.Repos) != 1 || len(st.Repos[0].Rows) != 1 {
		t.Fatalf("status = %+v, reviews = %+v", st, st.Reviews)
	}
	if clients != 0 {
		t.Errorf("a GitHub client was made %d times", clients)
	}
	if res := call(t, cs, "get_status", map[string]any{"reviews": "yes"}, nil); !res.IsError {
		t.Errorf("reviews: \"yes\" = %s", text(res))
	}
}

// A server without a status says so.
func TestGetStatusWithoutStatus(t *testing.T) {
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	if res := call(t, f.cs, "get_status", map[string]any{}, nil); !res.IsError {
		t.Errorf("get_status = %s", text(res))
	}
}

// fileSum is the SHA-256 of the store p and its -wal (a write in WAL mode goes there).
func fileSum(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	wal, _ := os.ReadFile(p + "-wal")
	return fmt.Sprintf("%x %x", sha256.Sum256(b), sha256.Sum256(wal))
}

func TestGetStatusToolDescription(t *testing.T) {
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	res, err := f.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, tool := range res.Tools {
		if tool.Name != "get_status" {
			continue
		}
		found = true
		if !strings.Contains(tool.Description, "登録と取ってくるのは利用者が行います") {
			t.Errorf("get_status description = %q, missing user registration note", tool.Description)
		}
	}
	if !found {
		t.Error("get_status tool not found")
	}
}

func TestGetStatusReviewsRegisteredBareWorktree(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	b := gitfixture.NewBare(t, gitfixture.FormDotBare)
	fake := fakegithub.New(t)
	fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{
		Number: 11, Title: "Bare PR", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
	})
	clientOpt := wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	})

	reg := workspace.NewRegistry(xdg.ConfigDir(env.OS()), os.Getenv("HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
		t.Fatal(err)
	}

	s, err := wire.OpenMCP(context.Background(), b.Feature.Dir, clientOpt)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	f.srv.Status = s.Status
	cs := connect(t, f.srv, "claude-code")

	var st readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{"reviews": true}, &st)
	if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsOK || len(st.Reviews.PRs) != 1 || st.Reviews.PRs[0].Number != 11 {
		t.Fatalf("get_status reviews = %+v", st.Reviews)
	}
}
