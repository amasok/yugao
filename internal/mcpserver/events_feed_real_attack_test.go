package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/xdg"
)

// list_events {reviews: true} through the real reading of get_status (a fake GitHub,
// #215, openspec/changes/archive/2026-12-18-hub-feed tasks.md 3.4): the interval and the hourly limit are
// shared with get_status, a wait asks GitHub nothing, [mcp] repos keeps one list per repo.

type realFeed struct {
	*reposFix
	fake   *fakegithub.Server
	others *fakegithub.Others
	cs     *mcp.ClientSession
	gap    string
}

func newRealFeed(t *testing.T) *realFeed {
	t.Helper()
	f := &realFeed{reposFix: newReposFix(t, `"acme/api", "acme/web"`)}
	f.fake = fakegithub.New(t)
	f.others = f.fake.ServeOthers("me")
	f.others.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Title: "api old", Author: "alice", UpdatedAt: time.Now()})
	f.others.Repo("acme", "web", fakegithub.OtherPR{Number: 1, Title: "web old", Author: "alice", UpdatedAt: time.Now()})
	client := wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	})
	home, err := wire.OpenMCP(context.Background(), f.api.Dir, wire.WithEnv(f.e), client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { home.Close() })
	m := wire.NewMCPRepos(context.Background(), home, wire.WithEnv(f.e), client)
	t.Cleanup(m.Close)
	f.cs = connect(t, &Server{Agent: home.Agent(), Status: home.Status, Events: home.Events, Approval: home.Approval,
		ApprovalList: home.ApprovalList, Version: "test", Repos: testBook{m}}, "c")
	f.gap = filepath.Join(xdg.StateDir(f.e), approvalkey.OthersReadFile)
	return f
}

// addPR puts a pull request asking me on acme/web.
func (f *realFeed) addPR(number int, title string) {
	f.others.Edit("acme", "web", func(r *fakegithub.OtherRepo) {
		r.PRs = append(r.PRs, fakegithub.OtherPR{Number: number, Title: title, Author: "bob", Users: []string{"me"}, UpdatedAt: time.Now()})
	})
}

func (f *realFeed) events(t *testing.T, args map[string]any) readmodel.EventList {
	t.Helper()
	var l readmodel.EventList
	mustCall(t, f.cs, "list_events", args, &l)
	return l
}

// gap, then a request is review_requested; at once again is a wait, GitHub is not asked
// and the store's lines still come.
func TestAttackListEventsRealGapNewsWait(t *testing.T) {
	t.Parallel()
	f := newRealFeed(t)
	first := f.events(t, map[string]any{"repo": "acme/web", "reviews": true})
	if kindsOf(first) != "gap" || !first.Events[0].GitHub {
		t.Fatalf("first = %+v", first.Events)
	}
	if len(f.fake.Queries()) == 0 {
		t.Fatal("GitHub was not asked")
	}
	f.addPR(2, "Fix login")
	os.Remove(f.gap) // the 60 seconds' interval
	second := f.events(t, map[string]any{"repo": "acme/web", "reviews": true, "since": first.Cursor})
	if kindsOf(second) != "review_requested" || second.Events[0].Number != 2 || second.Events[0].Repo != "acme/web" {
		t.Fatalf("second = %+v", second.Events)
	}
	// The hourly limit's "between": at once again.
	evmPut(t, f.web.Dir, evmQueued(f.webID, evmT))
	n := len(f.fake.Queries())
	third := f.events(t, map[string]any{"repo": "acme/web", "reviews": true, "since": second.Cursor})
	if !strings.HasPrefix(kindsOf(third), "wait,approval_queued") || third.Events[0].RetryAfterSec < 1 || third.Events[0].RetryAfterSec > 60 {
		t.Fatalf("third = %+v", third.Events)
	}
	if len(f.fake.Queries()) != n {
		t.Errorf("a wait asked GitHub %d times", len(f.fake.Queries())-n)
	}
	if ghOf(t, third.Cursor) != ghOf(t, second.Cursor) {
		t.Errorf("a wait changed the GitHub part: %q -> %q", second.Cursor, third.Cursor)
	}
}

// get_status {reviews: true} and list_events {reviews: true} share the interval: either
// one right after the other is a wait, whichever came first.
func TestAttackListEventsRealSharesIntervalWithGetStatus(t *testing.T) {
	t.Parallel()
	f := newRealFeed(t)
	var st readmodel.Status
	mustCall(t, f.cs, "get_status", map[string]any{"repo": "acme/web", "reviews": true}, &st)
	if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsOK {
		t.Fatalf("status = %+v", st.Reviews)
	}
	n := len(f.fake.Queries())
	l := f.events(t, map[string]any{"repo": "acme/web", "reviews": true})
	if kindsOf(l) != "wait" {
		t.Errorf("events after get_status = %+v", l.Events)
	}
	if len(f.fake.Queries()) != n {
		t.Errorf("GitHub asked in the interval")
	}
	// The other way round.
	os.Remove(f.gap)
	l = f.events(t, map[string]any{"repo": "acme/web", "reviews": true})
	if kindsOf(l) != "gap" {
		t.Fatalf("events = %+v", l.Events)
	}
	n = len(f.fake.Queries())
	mustCall(t, f.cs, "get_status", map[string]any{"repo": "acme/web", "reviews": true}, &st)
	if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsWait || len(f.fake.Queries()) != n {
		t.Errorf("status after events = %+v, queries +%d", st.Reviews, len(f.fake.Queries())-n)
	}
}

// The hourly limit of the agent's reading is shared: a gap a reading each time ends in a
// wait or unavailable, never more than the limit, and the store's lines still come.
func TestAttackListEventsRealHourlyLimitShared(t *testing.T) {
	t.Parallel()
	f := newRealFeed(t)
	refused := ""
	for i := 0; i < 80 && refused == ""; i++ {
		os.Remove(f.gap)
		l := f.events(t, map[string]any{"repo": "acme/web", "reviews": true})
		if k := kindsOf(l); k != "gap" {
			refused = k
		}
	}
	if refused != "wait" && refused != "unavailable" {
		t.Fatalf("never refused: %q", refused)
	}
	b, err := os.ReadFile(filepath.Join(xdg.StateDir(f.e), approvalkey.AgentSyncFile))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(b), "T"); got > approvalkey.AgentSyncsPerHour*2 {
		t.Errorf("agent-sync.json = %s", b)
	}
	n := len(f.fake.Queries())
	os.Remove(f.gap)
	var st readmodel.Status
	mustCall(t, f.cs, "get_status", map[string]any{"repo": "acme/api", "reviews": true}, &st)
	if st.Reviews == nil || st.Reviews.State == readmodel.ReviewsOK || len(f.fake.Queries()) != n {
		t.Errorf("get_status after the limit = %+v", st.Reviews)
	}
}

// A repository with no registration for GitHub: unavailable, no sentence of the reason,
// GitHub not asked.
func TestAttackListEventsRealUnregisteredUnavailable(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	fake := fakegithub.New(t)
	fake.ServeOthers("me")
	ctx := context.Background()
	s, err := wire.OpenMCP(ctx, f.repo.Dir, wire.WithEnv(f.env), wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.Status = s.Status
	f.srv.Events = s.Events
	cs := connect(t, f.srv, "claude-code")
	res := call(t, cs, "list_events", map[string]any{"reviews": true}, nil)
	if res.IsError {
		t.Fatal(text(res))
	}
	var l readmodel.EventList
	mustCall(t, cs, "list_events", map[string]any{"reviews": true}, &l)
	if kindsOf(l) != "unavailable" || l.Events[0].Reason != readmodel.ReviewsUnavailable {
		t.Errorf("events = %+v", l.Events)
	}
	if strings.Contains(text(res), "owner/name") || strings.Contains(text(res), f.repo.Dir) {
		t.Errorf("the reason's sentence or a path: %s", text(res))
	}
	if len(fake.Queries()) != 0 {
		t.Errorf("GitHub asked %d times", len(fake.Queries()))
	}
}

// wait_sec does not read GitHub again: one call is one reading, however long it waits.
func TestAttackListEventsRealWaitReadsOnce(t *testing.T) {
	t.Parallel()
	f := newRealFeed(t)
	first := f.events(t, map[string]any{"repo": "acme/web", "reviews": true})
	os.Remove(f.gap)
	n := len(f.fake.Queries())
	// A reference reading's queries.
	ref := f.events(t, map[string]any{"repo": "acme/web", "reviews": true, "since": first.Cursor})
	one := len(f.fake.Queries()) - n
	if one == 0 || len(ref.Events) != 0 {
		t.Fatalf("reference: %d queries, events %+v", one, ref.Events)
	}
	os.Remove(f.gap)
	n = len(f.fake.Queries())
	start := time.Now()
	l := f.events(t, map[string]any{"repo": "acme/web", "reviews": true, "since": ref.Cursor, "wait_sec": 3})
	if time.Since(start) < 3*time.Second || len(l.Events) != 0 {
		t.Errorf("waited %v, events %+v", time.Since(start), l.Events)
	}
	if got := len(f.fake.Queries()) - n; got != one {
		t.Errorf("a waiting call asked GitHub %d times, one reading is %d", got, one)
	}
}

// [mcp] repos: a cursor of one repo's reading is a gap for another's; the case of repo
// does not make another range; a repo out of range is refused and asks GitHub nothing.
func TestAttackListEventsRealRepoScopes(t *testing.T) {
	t.Parallel()
	f := newRealFeed(t)
	web := f.events(t, map[string]any{"repo": "acme/web", "reviews": true})
	os.Remove(f.gap)
	api := f.events(t, map[string]any{"repo": "acme/api", "reviews": true, "since": web.Cursor})
	if kindsOf(api) != "gap" || !api.Events[0].GitHub {
		t.Errorf("web's cursor for api = %+v", api.Events)
	}
	// The same range in another case reads the list of the first.
	f.addPR(5, "Case")
	os.Remove(f.gap)
	up := f.events(t, map[string]any{"repo": "ACME/Web", "reviews": true, "since": web.Cursor})
	if kindsOf(up) != "review_requested" || up.Events[0].Number != 5 {
		t.Errorf("ACME/Web with web's cursor = %+v", up.Events)
	}
	// The api's own cursor still works for api.
	os.Remove(f.gap)
	again := f.events(t, map[string]any{"repo": "acme/api", "reviews": true, "since": api.Cursor})
	if len(again.Events) != 0 {
		t.Errorf("api again = %+v", again.Events)
	}
	// Out of range: refused as before, nothing asked.
	n := len(f.fake.Queries())
	os.Remove(f.gap)
	for _, repo := range []string{"acme/other", "other/web", "acme/web/../api"} {
		res := call(t, f.cs, "list_events", map[string]any{"repo": repo, "reviews": true}, nil)
		if !res.IsError {
			t.Errorf("repo %q taken: %s", repo, text(res))
		}
		plain := call(t, f.cs, "list_events", map[string]any{"repo": repo}, nil)
		if text(plain) != text(res) {
			t.Errorf("repo %q: with reviews %q, without %q", repo, text(res), text(plain))
		}
	}
	if len(f.fake.Queries()) != n {
		t.Errorf("a refused repo asked GitHub")
	}
}
