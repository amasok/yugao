package wire

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/workspace"
)

// More of design.md 10 章 (openspec/changes/archive/2026-12-08-status-reviews): the token is not borrowed when
// there is nowhere to read, the teams' search failing, the MCP's and the CLI's reviews being
// the same, and another folder being another scope. "Status" is in the names so that the
// one folders.toml is not shared by two tests at once.

// A repository that is not registered, or has no owner/name, borrows no token: the
// client's function is not called (10 章 5・10).
func TestAttackStatusReviewsNoTokenBorrowedWithoutAPlace(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{Number: 7, Author: "alice", Users: []string{"me"}})
	folder := filepath.Dir(f.repo.Dir)
	state := filepath.Join(t.TempDir(), "yugao")
	borrowed := 0
	opts := []Option{WithStatusReviews(), WithGitHubClient(func(context.Context) (*github.Client, error) {
		borrowed++
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	}), func(o *options) { o.stateDir = state }}
	read := func(dir string) readmodel.StatusReviews {
		t.Helper()
		s, err := OpenStatus(ctx, dir, append([]Option{WithEnv(tenv(t))}, opts...)...)
		if err != nil {
			t.Fatal(err)
		}
		st, err := s.ReadWith(ctx, askReviews)
		if err != nil || st.Reviews == nil {
			t.Fatalf("%+v, %v", st.Reviews, err)
		}
		return *st.Reviews
	}
	// Nothing registered: in the repository and in the folder.
	for _, dir := range []string{f.repo.Dir, folder} {
		if r := read(dir); r.State != readmodel.ReviewsUnavailable {
			t.Errorf("%s: %+v", dir, r)
		}
	}
	// Registered without an owner/name.
	fo := registration(t, folder)
	if err := fo.Add([]workspace.Repo{{Name: filepath.Base(f.repo.Dir)}}); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{f.repo.Dir, folder} {
		if r := read(dir); r.State != readmodel.ReviewsUnavailable {
			t.Errorf("no owner/name, %s: %+v", dir, r)
		}
	}
	if borrowed != 0 {
		t.Errorf("the token was borrowed %d times", borrowed)
	}
}

// The search of the teams failing with a permission error: the PR the team was asked
// about is "none" with team_unsure and the note, and the state is still ok (10 章 6).
func TestAttackStatusReviewsTeamSearchForbidden(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	x.others.Repo("octo", "hello",
		fakegithub.OtherPR{Number: 7, Title: "direct", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now()},
		fakegithub.OtherPR{Number: 9, Title: "for the team", Author: "carol", Teams: []string{"octo/frontend"}, UpdatedAt: time.Now().Add(-time.Minute)},
		fakegithub.OtherPR{Number: 8, Title: "no ask", Author: "bob", UpdatedAt: time.Now().Add(-time.Hour)})
	x.others.InTeams("octo/frontend")

	// Control: the search works, so #9 is the team's.
	r := x.read(t, x.folder, x.state(t))
	if r.State != readmodel.ReviewsOK || r.Counts.Team != 1 {
		t.Fatalf("control = %+v", r)
	}

	x.others.FailSearch("any", "FORBIDDEN")
	r = x.read(t, x.folder, x.state(t))
	if r.State != readmodel.ReviewsOK {
		t.Fatalf("state = %q (%s)", r.State, r.Reason)
	}
	by := map[int]readmodel.ReviewPR{}
	for _, p := range r.PRs {
		by[p.Number] = p
	}
	if len(by) != 3 || by[7].Ask != "direct" || by[9].Ask != "none" || !by[9].TeamUnsure || by[8].Ask != "none" || by[8].TeamUnsure {
		t.Errorf("prs = %+v", r.PRs)
	}
	if r.TeamNote == "" || r.Counts.Team != 0 {
		t.Errorf("team_note = %q, counts = %+v", r.TeamNote, r.Counts)
	}
	if r.DirectNote != "" {
		t.Errorf("direct_note = %q", r.DirectNote)
	}
	if hostile(r.TeamNote.String()) {
		t.Errorf("team_note = %q", r.TeamNote)
	}
}

// The search of the viewer's own requests failing: the lists decide the direct rows, the
// reason is in direct_note, and the state is still ok (design.md 8 章).
func TestAttackStatusReviewsDirectSearchFails(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	x.others.FailSearch("direct", "FORBIDDEN")
	r := x.read(t, x.folder, x.state(t))
	if r.State != readmodel.ReviewsOK || r.DirectNote == "" {
		t.Fatalf("reviews = %+v", r)
	}
	if len(r.PRs) != 2 || r.PRs[0].Number != 7 || r.PRs[0].Ask != "direct" || r.Counts.Direct != 1 {
		t.Errorf("prs = %+v", r.PRs)
	}
}

// get_status {reviews: true} (MCP) and `status --json --reviews` (CLI) give the same keys
// and values but the times (10 章 9). They are two scopes, so both are ok in a row.
func TestAttackStatusReviewsMCPAndCLISaid(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	f := x.f
	cli, err := OpenStatus(ctx, f.repo.Dir, append([]Option{WithEnv(tenv(t))}, x.opts(f.stateDir, WithStatusReviews())...)...)
	if err != nil {
		t.Fatal(err)
	}
	a, err := cli.ReadWith(ctx, askReviews)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.openMCP(t).Status.ReadWith(ctx, askReviews)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range []readmodel.Status{a, b} {
		if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsOK || !st.Reviews.External || len(st.Reviews.PRs) != 2 {
			t.Fatalf("reviews = %+v", st.Reviews)
		}
	}
	same := func(st readmodel.Status) string {
		st.ReadAt = time.Time{}
		for i := range st.Repos {
			st.Repos[i].ReadAt = time.Time{}
		}
		rv := *st.Reviews
		rv.ReadAt = time.Time{}
		st.Reviews = &rv
		j, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		return string(j)
	}
	if same(a) != same(b) {
		t.Errorf("CLI = %s\nMCP = %s", same(a), same(b))
	}
}

// Global registration shares the scope across launch folders; adding another repository
// widens the scope so a read asks for all registered repositories, and then the first
// folder sees the minute wait.
func TestAttackStatusReviewsOtherFolderIsRead(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	state := x.state(t)
	if r := x.read(t, x.folder, state); r.State != readmodel.ReviewsOK {
		t.Fatalf("first = %+v", r)
	}
	if r := x.read(t, x.folder, state); r.State != readmodel.ReviewsWait {
		t.Fatalf("again = %+v", r)
	}
	// A second folder with a copy of the repository, registered as another owner/name.
	other := filepath.Join(t.TempDir(), "other-folder")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-a", x.f.repo.Dir, filepath.Join(other, "repo")).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	fo := registration(t, other)
	if err := fo.Add([]workspace.Repo{{Name: "repo", GitHub: "octo/other"}}); err != nil {
		t.Fatal(err)
	}
	x.others.Repo("octo", "other", fakegithub.OtherPR{Number: 3, Title: "elsewhere", Author: "dave", Users: []string{"me"}, UpdatedAt: time.Now()})
	n0 := x.asked()
	r := x.read(t, other, state)
	if r.State != readmodel.ReviewsOK || len(r.PRs) != 3 || x.asked() == n0 {
		t.Errorf("other folder = %+v", r)
	}
	// And the first folder now hits the global wait.
	if r := x.read(t, x.folder, state); r.State != readmodel.ReviewsWait {
		t.Errorf("first folder again = %+v", r)
	}
}

// MCP, without reviews: neither agent-sync.json nor others-read.json is made, and the
// token is not borrowed (10 章 9).
func TestAttackStatusReviewsMCPWithoutReviewsMakesNoFile(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	f := x.f
	borrowed := 0
	s, err := OpenMCP(ctx, f.repo.Dir, WithEnv(tenv(t)), WithGitHubClient(func(context.Context) (*github.Client, error) {
		borrowed++
		return nil, errors.New("not here")
	}), func(o *options) { o.stateDir = f.stateDir })

	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	n0 := x.asked()
	for range 3 {
		if st, err := s.Status.Read(ctx); err != nil || st.Reviews != nil {
			t.Fatalf("%+v, %v", st.Reviews, err)
		}
	}
	for _, name := range []string{approvalkey.AgentSyncFile, approvalkey.OthersReadFile} {
		if _, err := os.Lstat(filepath.Join(f.stateDir, name)); !os.IsNotExist(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if borrowed != 0 || x.asked() != n0 {
		t.Errorf("borrowed %d, asked %d", borrowed, x.asked()-n0)
	}
}
