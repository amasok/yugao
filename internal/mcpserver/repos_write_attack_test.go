package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on the tools' repo, the writing and waiting tools (openspec/changes/archive/2026-12-15-mcp-repos
// design-mcp.md 4 章, 段 b): the limits are the server's, a refused repo makes no store,
// a thread of one repository is not another's, nothing of this computer in an error.

// startApi starts a change in the home (acme/api) and returns its id.
func (f *reposFix) startApi(t *testing.T) string {
	t.Helper()
	c, err := f.home.Agent().Review.StartReview(context.Background(), actor.AgentMCP("setup"),
		app.StartInput{Head: "feat/x", Title: "api change"})
	if err != nil {
		t.Fatal(err)
	}
	return string(c.ID)
}

// 300 writes to acme/api and 300 to acme/web are the server's 600: the 601st is refused
// on either, and the reads still work.
func TestReposAttackWriteLimitIsOne(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/api", "acme/web"`)
	apiID := f.startApi(t)
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")
	write := func(repo, id string, i int) string {
		res := call(t, cs, "update_description", map[string]any{"repo": repo, "change": id, "title": fmt.Sprintf("t%d", i)}, nil)
		if res.IsError {
			return text(res)
		}
		return ""
	}
	for i := 0; i < 300; i++ {
		if msg := write("acme/api", apiID, i); msg != "" {
			t.Fatalf("api write %d refused: %s", i, msg)
		}
		if msg := write("acme/web", f.webID, i); msg != "" {
			t.Fatalf("web write %d refused: %s", i, msg)
		}
	}
	for _, c := range []struct{ repo, id string }{{"acme/api", apiID}, {"acme/web", f.webID}, {"ACME/Web", f.webID}} {
		if msg := write(c.repo, c.id, 999); msg != errTooManyWrites.Error() {
			t.Errorf("601st write to %s = %q", c.repo, msg)
		}
	}
	// Without repo (the home) and a refused repo do not make room.
	if res := call(t, cs, "update_description", map[string]any{"change": apiID, "title": "home"}, nil); !res.IsError {
		t.Error("a write without repo passed the limit")
	}
	mustCall(t, cs, "get_review", map[string]any{"repo": "acme/web", "change": f.webID}, nil)
}

// seats waits until n waits (wait_for_review and the like) are running.
func seats(t *testing.T, s *Server, n int) {
	t.Helper()
	await.Until(t, fmt.Sprintf("%d waits running", n), func() bool {
		s.busy.mu.Lock()
		defer s.busy.mu.Unlock()
		return s.busy.n[waitsKey] == n
	})
}

// waits waits until a call waits in fn (of app), between two looks: what is written now
// comes in the middle of its wait. Only for a test that runs alone (not t.Parallel): it may
// be any test's call.
func waits(t *testing.T, fn string) {
	t.Helper()
	await.Until(t, "a call waiting in "+fn, func() bool { return await.Blocked("[select", fn) })
}

// Two waits on each of two repositories hold the server's four seats: the fifth is
// refused, on either repository.
func TestReposAttackWaitSeatsAreOne(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/api", "acme/web"`)
	apiID := f.startApi(t)
	srv := f.server(t, f.book(t, f.home))
	cs := connect(t, srv, "c")
	var wg sync.WaitGroup
	for _, c := range []struct{ repo, id string }{{"acme/api", apiID}, {"acme/api", apiID}, {"acme/web", f.webID}, {"acme/web", f.webID}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			call(t, cs, "wait_for_review", map[string]any{"repo": c.repo, "change": c.id, "timeout_sec": 3}, nil)
		}()
	}
	seats(t, srv, 4)
	for _, c := range []struct{ repo, id string }{{"acme/api", apiID}, {"acme/web", f.webID}} {
		res := call(t, cs, "wait_for_review", map[string]any{"repo": c.repo, "change": c.id, "timeout_sec": 1}, nil)
		if !res.IsError || text(res) != errTooManyWaits.Error() {
			t.Errorf("fifth wait on %s = %q", c.repo, text(res))
		}
	}
	wg.Wait()
	seats(t, srv, 0)
	// The seats come back.
	mustCall(t, cs, "wait_for_review", map[string]any{"repo": "acme/web", "change": f.webID, "timeout_sec": 1}, nil)
}

// A wait on a repository whose registration's path is moved to another repository while
// it waits: nothing breaks and the seat comes back (the seats are counted by the server,
// not by what the repository was).
func TestReposAttackWaitWhilePathMoved(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/api", "acme/web"`)
	apiID := f.startApi(t)
	srv := f.server(t, f.book(t, f.home))
	cs := connect(t, srv, "c")
	done := make(chan *string, 1)
	go func() {
		res := call(t, cs, "wait_for_review", map[string]any{"repo": "acme/web", "change": f.webID, "timeout_sec": 2}, nil)
		s := text(res)
		if !res.IsError {
			s = ""
		}
		done <- &s
	}()
	seats(t, srv, 1)
	reg := workspace.NewRegistry(xdg.ConfigDir(f.e), env.Get(f.e, "HOME"))
	if err := reg.Remove("acme/web", false); err != nil {
		t.Fatal(err)
	}
	if err := reg.Add(workspace.Entry{GitHub: "acme/web", Path: filepath.Join(f.api.Dir)}, false); err == nil {
		// api is already registered under another name: either way is fine; the next calls decide.
		_ = err
	}
	select {
	case s := <-done:
		if strings.Contains(*s, f.web.Dir) || strings.Contains(*s, f.api.Dir) {
			t.Errorf("a path in %q", *s)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the wait never came back")
	}
	seats(t, srv, 0)
	// The four seats are all there, and the other repository works.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			call(t, cs, "wait_for_review", map[string]any{"repo": "acme/api", "change": apiID, "timeout_sec": 1}, nil)
		}()
	}
	wg.Wait()
	seats(t, srv, 0)
	mustCall(t, cs, "get_review", map[string]any{"repo": "acme/api", "change": apiID}, nil)
	// A web change is not in api's store, whatever the registration says now.
	if res := call(t, cs, "add_comment", map[string]any{"repo": "acme/web", "change": f.webID, "body": "x"}, nil); !res.IsError {
		if cs := f.changesOf(t, f.api.Dir); len(cs) != 1 {
			t.Errorf("api's changes = %+v", cs)
		}
	}
}

// The writer is agent:mcp:<client> for the first comment of add_comment and for
// every writing tool that takes a thread, with repo.
func TestReposAttackWritersWithRepo(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, f.server(t, f.book(t, f.home)), "my-agent")
	var th readmodel.ThreadResult
	mustCall(t, cs, "add_comment", map[string]any{"repo": "acme/web", "change": f.webID, "body": "見て", "path": "a.go", "line": 3}, &th)
	var cm readmodel.CommentResult
	mustCall(t, cs, "reply", map[string]any{"repo": "acme/web", "thread": th.Thread.ID, "body": "返信"}, &cm)
	want := string(actor.AgentMCP("my-agent"))
	if got := cm.Comment.Author.String(); got != want {
		t.Errorf("reply's writer = %q", got)
	}
	web, err := wire.Open(context.Background(), f.web.Dir, wire.WithEnv(f.e))
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close()
	got, err := web.Agent().Query.Thread(context.Background(), actor.UserTUI, th.Thread.ID)
	if err != nil || len(got.Comments) != 2 {
		t.Fatalf("thread = %+v, %v", got, err)
	}
	for i, c := range got.Comments {
		if c.Author.String() != want {
			t.Errorf("comment %d's writer = %q", i, c.Author)
		}
	}
}

// A thread of the home's, named with another repository: not found, not the home's.
func TestReposAttackThreadOfAnotherRepo(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/api", "acme/web"`)
	apiID := f.startApi(t)
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")
	var th readmodel.ThreadResult
	mustCall(t, cs, "add_comment", map[string]any{"change": apiID, "body": "home's", "path": "a.go", "line": 3}, &th)
	for _, tool := range []string{"reply", "mark_addressed", "draft_reply"} {
		res := call(t, cs, tool, map[string]any{"repo": "acme/web", "thread": th.Thread.ID, "body": "取り違え"}, nil)
		if !res.IsError {
			t.Errorf("%s: the home's thread found in web: %s", tool, text(res))
		}
	}
	web, err := wire.Open(context.Background(), f.web.Dir, wire.WithEnv(f.e))
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close()
	if th, err := web.Agent().Query.Thread(context.Background(), actor.UserTUI, th.Thread.ID); err == nil {
		t.Errorf("the home's thread is in web's store: %+v", th)
	}
	got, err := f.home.Agent().Query.Thread(context.Background(), actor.UserTUI, th.Thread.ID)
	if err != nil || len(got.Comments) != 1 {
		t.Errorf("the home's thread was written: %+v, %v", got, err)
	}
}

// writingCalls is every writing tool's arguments for repo, with a good change and thread.
func writingCalls(repo, change string) map[string]map[string]any {
	return map[string]map[string]any{
		"start_review":       {"repo": repo, "head": "feat/x", "title": "t"},
		"add_comment":        {"repo": repo, "change": change, "body": "x"},
		"reply":              {"repo": repo, "thread": "x", "body": "x"},
		"mark_addressed":     {"repo": repo, "thread": "x", "body": "x"},
		"request_review":     {"repo": repo, "change": change},
		"update_description": {"repo": repo, "change": change, "title": "x"},
		"draft_reply":        {"repo": repo, "thread": "x", "body": "x"},
		"propose_reviewers":  {"repo": repo, "change": change, "reviewers": []string{"octocat"}},
		"sync_reviews":       {"repo": repo, "change": change},
		"open_in_tui":        {"repo": repo, "web": true, "target": "acme/web:" + change},
		"wait_for_review":    {"repo": repo, "change": change, "timeout_sec": 1},
	}
}

// A repository not allowed (registered or not) or a repo of a bad form, given to every
// writing tool: no .git/yugao is made there, git is not run for it, and the words do
// not hold the value.
func TestReposAttackRefusedRepoMakesNoStore(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	priv := gitfixture.Prepared(t, "mcpserver.repos:priv", func(r *gitfixture.Repo) {
		r.Write("a.go", "1\n2\n3\n")
		r.Commit("base")
		r.Feature("feat/x", "a.go", "1\n2\nthree\n")
	})
	reg := workspace.NewRegistry(xdg.ConfigDir(f.e), env.Get(f.e, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/priv", Path: priv.Dir}, false); err != nil {
		t.Fatal(err)
	}
	srv := f.server(t, f.book(t, f.home))
	spy := &pageSpy{}
	srv.OpenPage = spy.open
	cs := connect(t, srv, "c")
	defer func() {
		if got := spy.got(); len(got) != 0 {
			t.Errorf("a page was asked for a refused repo: %q", got)
		}
	}()
	notAllowed := i18n.Message(i18n.Ja, wire.ErrRepoNotAllowed)
	badForm := i18n.Message(i18n.Ja, ErrRepoArg)
	cases := map[string]string{
		"acme/priv":                             notAllowed,
		"ACME/PRIV":                             notAllowed,
		"acme/ghost":                            notAllowed,
		"../x":                                  badForm,
		"acme/*":                                badForm,
		strings.Repeat("a", 257):                badForm,
		"acme/priv\x1b[2J":                      badForm,
		"acme/priv\n":                           badForm,
		priv.Dir:                                badForm,
		"acme/priv/../web":                      badForm,
		"acme/priv\x00":                         badForm,
		"/" + strings.TrimPrefix(priv.Dir, "/"): badForm,
	}
	for repo, want := range cases {
		for tool, args := range writingCalls(repo, f.webID) {
			res := call(t, cs, tool, args, nil)
			got := text(res)
			if !res.IsError {
				t.Errorf("%s repo=%q succeeded", tool, repo)
				continue
			}
			if got != want {
				t.Errorf("%s repo=%q = %q, want %q", tool, repo, got, want)
			}
			if repo != "" && strings.Contains(got, strings.TrimSpace(repo)) && len(repo) > 1 && repo != "../x" {
				t.Errorf("%s: the value is in %q", tool, got)
			}
		}
	}
	notThere(t, priv.Dir)
	// The prompt too.
	for repo := range cases {
		_, err := cs.GetPrompt(context.Background(), promptParams(repo, f.webID))
		if err == nil {
			t.Errorf("prompt took repo %q", repo)
		} else if strings.Contains(err.Error(), "acme/priv") {
			t.Errorf("prompt error holds the value: %v", err)
		}
	}
	notThere(t, priv.Dir)
}

// A bad input to an allowed repository with no store makes no store.
func TestReposAttackBadInputMakesNoStore(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	fresh := gitfixture.Prepared(t, "mcpserver.repos:fresh2", func(r *gitfixture.Repo) {
		r.Write("a.go", "1\n2\n3\n")
		r.Commit("base")
		r.Feature("feat/x", "a.go", "1\n2\nthree\n")
	})
	f.allowMore(t, "acme/fresh", fresh.Dir, `"acme/web", "acme/fresh"`)
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")
	bad := map[string]map[string]any{
		"start_review no title":        {"head": "feat/x"},
		"start_review empty title":     {"head": "feat/x", "title": ""},
		"start_review head and pr":     {"head": "feat/x", "title": "t", "pr": 3},
		"start_review unknown field":   {"head": "feat/x", "title": "t", "zzz": 1},
		"start_review pr negative":     {"pr": -1},
		"start_review title is number": {"head": "feat/x", "title": 3},
	}
	for name, args := range bad {
		args["repo"] = "acme/fresh"
		res := call(t, cs, "start_review", args, nil)
		if !res.IsError {
			t.Logf("%s: no error", name)
		}
		if _, err := os.Lstat(filepath.Join(fresh.Dir, ".git", "yugao")); err == nil {
			t.Errorf("a store was made for %q (%s)", name, text(res))
			if err := os.RemoveAll(filepath.Join(fresh.Dir, ".git", "yugao")); err != nil {
				t.Fatal(err)
			}
		}
	}
	other := map[string]struct {
		tool string
		args map[string]any
	}{
		"discard and title": {"update_description", map[string]any{"change": f.webID, "discard": true, "title": "x"}},
		"discard and body":  {"update_description", map[string]any{"change": f.webID, "discard": true, "body": "x"}},
		"wait timeout 0":    {"wait_for_review", map[string]any{"change": f.webID, "timeout_sec": 0}},
		"wait timeout big":  {"wait_for_review", map[string]any{"change": f.webID, "timeout_sec": 99999}},
	}
	for name, c := range other {
		c.args["repo"] = "acme/fresh"
		if res := call(t, cs, c.tool, c.args, nil); !res.IsError {
			t.Errorf("%s: no error", name)
		}
		notThere(t, fresh.Dir)
	}
	// discard and title to the web is refused with the same words as without repo and
	// does not change web's change.
	res := call(t, cs, "update_description", map[string]any{"repo": "acme/web", "change": f.webID, "discard": true, "title": "x"}, nil)
	if !res.IsError {
		t.Error("discard with a title taken")
	}
	if cs := f.changesOf(t, f.web.Dir); len(cs) != 1 || cs[0].Title != "web change" {
		t.Errorf("web's changes = %+v", cs)
	}
}

// The errors of the writing tools hold nothing of this computer.
func TestReposAttackWriteErrorsHoldNoPath(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"plain", "broken store", "folder gone"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f := newReposFix(t, `"acme/web"`)
			forbidden := []string{
				env.Get(f.e, "HOME"), filepath.Dir(f.web.Dir), f.web.Dir, f.api.Dir, f.web.CommonDir(), f.api.CommonDir(),
				xdg.ConfigDir(f.e), xdg.StateDir(f.e),
			}
			switch how {
			case "broken store":
				if err := os.WriteFile(filepath.Join(f.web.Dir, ".git", "yugao", "yugao.db"), []byte("garbage "+f.web.Dir), 0o600); err != nil {
					t.Fatal(err)
				}
			case "folder gone":
				if err := os.Rename(f.web.Dir, f.web.Dir+"-moved"); err != nil {
					t.Fatal(err)
				}
			}
			cs := connect(t, f.server(t, f.book(t, f.home)), "c")
			out := connect(t, &Server{Version: "test", Repos: f.book(t, nil), OpenPage: (&pageSpy{}).open}, "c")
			for _, sess := range []struct {
				name string
				run  func(tool string, args map[string]any) string
			}{
				{"home", func(tool string, args map[string]any) string { return text(call(t, cs, tool, args, nil)) }},
				{"outside", func(tool string, args map[string]any) string { return text(call(t, out, tool, args, nil)) }},
			} {
				for _, repo := range []string{"acme/web", "acme/none", "acme/web/../x", "ACME/WEB"} {
					for tool, args := range writingCalls(repo, f.webID) {
						got := sess.run(tool, args)
						for _, p := range forbidden {
							if p != "" && strings.Contains(got, p) {
								t.Errorf("%s %s repo=%q holds %q:\n%s", sess.name, tool, repo, p, got)
							}
						}
					}
				}
			}
		})
	}
}

// promptParams is the ask_review prompt's call for repo and change.
func promptParams(repo, change string) *mcp.GetPromptParams {
	return &mcp.GetPromptParams{Name: askPromptName, Arguments: map[string]string{"question": "q", "repo": repo, "change": change}}
}

// get_status {reviews: true} and the reads of two repositories are the server's one
// agent-sync.json: its 30 an hour are shared, and the 31st reading is refused.
func TestReposAttackGitHubReadsAreSummed(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/api", "acme/web"`)
	fake := fakegithub.New(t)
	others := fake.ServeOthers("me")
	others.Repo("acme", "api",
		fakegithub.OtherPR{Number: 7, Title: "t", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now()})
	others.Repo("acme", "web",
		fakegithub.OtherPR{Number: 8, Title: "t", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now()})
	client := wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	})
	home, err := wire.OpenMCP(context.Background(), f.api.Dir, wire.WithEnv(f.e), client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { home.Close() })
	m := wire.NewMCPRepos(context.Background(), home, wire.WithEnv(f.e), client)
	t.Cleanup(m.Close)
	cs := connect(t, &Server{Agent: home.Agent(), Status: home.Status, Approval: home.Approval, ApprovalList: home.ApprovalList,
		Version: "test", Repos: testBook{m}}, "c")
	state := xdg.StateDir(f.e)
	count := func() int {
		b, err := os.ReadFile(filepath.Join(state, approvalkey.AgentSyncFile))
		if os.IsNotExist(err) {
			return 0
		}
		if err != nil {
			t.Fatal(err)
		}
		var d struct {
			Times []time.Time `json:"times"`
		}
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		return len(d.Times)
	}
	// The 60 seconds' gap is another gate: take it away to reach the 30 an hour.
	gap := filepath.Join(state, approvalkey.OthersReadFile)
	refused, readsOf := "", map[string]int{}
	for i := 0; i < 80 && refused == ""; i++ {
		repo := []string{"acme/api", "acme/web"}[i%2]
		os.Remove(gap)
		res := call(t, cs, "get_status", map[string]any{"repo": repo, "reviews": true}, nil)
		if res.IsError {
			t.Fatalf("get_status %s = %s", repo, text(res))
		}
		var st readmodel.Status
		if err := json.Unmarshal([]byte(text(res)), &st); err != nil {
			t.Fatal(err)
		}
		if st.Reviews != nil && st.Reviews.State == readmodel.ReviewsOK {
			readsOf[repo]++
		} else if st.Reviews != nil {
			refused = string(st.Reviews.State)
			t.Logf("call %d (%s): %+v, readings %d", i, repo, st.Reviews, count())
		}
	}
	if refused == "" {
		t.Fatalf("never refused: %d readings", count())
	}
	if n := count(); n > approvalkey.AgentSyncsPerHour {
		t.Errorf("agent-sync.json holds %d (> %d)", n, approvalkey.AgentSyncsPerHour)
	}
	if readsOf["acme/api"] == 0 || readsOf["acme/web"] == 0 {
		t.Errorf("reads = %v", readsOf)
	}
	// A reading of one query may still fit in the 30th; use it up, on either repository.
	for i := 0; i < 4 && count() < approvalkey.AgentSyncsPerHour; i++ {
		os.Remove(gap)
		call(t, cs, "get_status", map[string]any{"repo": "acme/api", "reviews": true}, nil)
	}
	if n := count(); n != approvalkey.AgentSyncsPerHour {
		t.Fatalf("agent-sync.json holds %d, want %d", n, approvalkey.AgentSyncsPerHour)
	}
	// Both are refused now, not just the one that took the last.
	asked, before := len(fake.Queries()), count()
	for _, repo := range []string{"acme/api", "acme/web"} {
		os.Remove(gap)
		var st readmodel.Status
		mustCall(t, cs, "get_status", map[string]any{"repo": repo, "reviews": true}, &st)
		if st.Reviews == nil || st.Reviews.State == readmodel.ReviewsOK {
			t.Errorf("%s still reads: %+v", repo, st.Reviews)
		}
	}
	if n := len(fake.Queries()); n != asked {
		t.Errorf("GitHub was asked %d more times after the limit", n-asked)
	}
	if n := count(); n != before {
		t.Errorf("agent-sync.json %d -> %d after the limit", before, n)
	}
}
