package wire

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The sync end to end (openspec/changes/archive/2026-12-04-review-response design.md 2 章): a change
// published through the fake GitHub, reviewed there, synced by the TUI and by the MCP
// server.

// published is a pubFixture whose change was published (pull request #1, its link signed):
// a copy of one built once (pubsnap_test.go).
func published(t *testing.T) *pubFixture {
	t.Helper()
	return pubFrom(t, "published", buildPublished)
}

// buildPublished builds what published copies.
func buildPublished(t *testing.T) *pubFixture {
	t.Helper()
	// The agents' syncs are counted per test (they are counted across processes): in the
	// fixture's stateDir.
	f := buildPubFixture(t)
	f.approve(t)
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	return f
}

// openMCP opens the MCP server's services on the repository.
func (f *pubFixture) openMCP(t *testing.T) *Services {
	t.Helper()
	s, err := OpenMCP(ctx, f.repo.Dir, append([]Option{WithEnv(tenv(t)), f.client(), func(o *options) { o.stateDir = f.stateDir }},
		f.opts...)...)

	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// reviewed puts a review on pull request #1: a line thread on a.go:2 by a member, a review
// body asking for changes, and a comment of the conversation by a bot (the last of the
// conversation: it waits for no answer).
func (f *pubFixture) reviewed(t *testing.T) {
	t.Helper()
	head := f.repo.OID("feat/x")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.HeadOID = head
		r.ReviewDecision = "CHANGES_REQUESTED"
		r.ChecksState = "FAILURE"
		r.Checks = []fakegithub.Check{{Name: "test", Conclusion: "FAILURE"}}
		r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 2,
			Comments: []fakegithub.Comment{{Author: "rev", Association: "MEMBER", Body: "two より 2 のほうが\x1b]52;c;aGk=\x07よい"}}})
		r.Reviews = append(r.Reviews, fakegithub.Review{Author: "rev", Association: "MEMBER", State: "CHANGES_REQUESTED", Body: "直してください"})
		r.Comments = append(r.Comments, fakegithub.Comment{Author: "ci-bot", AuthorType: "Bot", Body: "coverage 80%"})
	})
}

func TestSyncCopiesTheReview(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	res, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh || !res.Complete || res.NewThreads != 1 || res.NewComments != 3 || res.PR == nil || res.PR.State != "OPEN" ||
		res.PR.ReviewDecision != "CHANGES_REQUESTED" || res.PR.Checks.State != "FAILURE" || len(res.PR.Checks.Failing) != 1 {
		t.Fatalf("sync = %+v (pr %+v)", res, res.PR)
	}
	// The user sees the GitHub threads (the line one and the conversation), the comments
	// cleaned and new.
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	var line, conv *readmodel.Thread
	for i := range ov.Threads {
		th := &ov.Threads[i]
		if !th.IsGitHub() {
			continue
		}
		switch th.GitHub.Subject {
		case string(review.SubjectLine):
			line = th
		case string(review.SubjectConversation):
			conv = th
		}
	}
	if line == nil || conv == nil {
		t.Fatalf("threads = %+v", ov.Threads)
	}
	if line.Anchor == nil || line.Anchor.Path != "a.go" || line.Anchor.Line != 2 || len(line.Comments) != 1 {
		t.Errorf("line thread = %+v", line)
	}
	c := line.Comments[0]
	if strings.ContainsAny(string(c.Body), "\x1b\x07") || !c.External || !c.New || c.GitHub == nil || !c.GitHub.Insider ||
		c.Author != "github:rev" || !strings.HasPrefix(string(c.GitHub.URL), "https://github.com/octo/hello/pull/1#discussion_r") {
		t.Errorf("comment = %+v (%+v)", c, c.GitHub)
	}
	if len(conv.Comments) != 2 {
		t.Errorf("conversation = %+v", conv.Comments)
	}
	if ov.GH == nil || ov.GH.State != "OPEN" || ov.GH.Threads != 2 || ov.GH.Awaiting != 1 || ov.GH.New != 2 {
		t.Errorf("board = %+v", ov.GH)
	}
	if ov.PR == nil || ov.PR.NotHanded != 2 {
		t.Errorf("pr = %+v", ov.PR)
	}
	// The local counts do not count GitHub's threads.
	if ov.Unresolved != 0 || ov.NeedsAgent != 0 {
		t.Errorf("local counts = %d unresolved, %d needs agent", ov.Unresolved, ov.NeedsAgent)
	}
	// Agents see none of it: nothing was handed off.
	for _, by := range []actor.Actor{agent, mcp} {
		ths, err := f.s.Query.Threads(ctx, by, f.change, app.ThreadFilter{State: "all"})
		if err != nil {
			t.Fatal(err)
		}
		if len(ths) != 0 {
			t.Errorf("%s sees %+v", by, ths)
		}
	}
	// A second sync changes nothing.
	f.s = f.open(t)
	res, err = f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{})
	if err != nil || res.NewThreads != 0 || res.NewComments != 0 {
		t.Fatalf("again = %+v, %v", res, err)
	}
}

func TestSyncFromTheMCPServer(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	m := f.openMCP(t)
	if m.Publish != nil {
		t.Fatal("the MCP server got Publish")
	}
	res, err := m.Sync.SyncPR(ctx, mcp, f.change, app.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh || res.NewThreads != 1 || res.NotHanded != 2 {
		t.Fatalf("sync = %+v", res)
	}
	// The result has numbers and the pull request's state: no one's text.
	b, _ := json.Marshal(res)
	for _, w := range []string{"直して", "coverage", "two より", `"rev"`, "github:rev", "ci-bot"} {
		if strings.Contains(string(b), w) {
			t.Errorf("result has %q: %s", w, b)
		}
	}
	// Within 60 seconds GitHub is not asked again.
	before := len(f.fake.Queries())
	res, err = m.Sync.SyncPR(ctx, mcp, f.change, app.SyncOptions{})
	if err != nil || res.Fresh || res.RetryAfterSec <= 0 || res.RetryAfterSec > 60 {
		t.Fatalf("again = %+v, %v", res, err)
	}
	if len(f.fake.Queries()) != before {
		t.Error("GitHub was asked again within 60 seconds")
	}
	// The CLI may not sync (Open gives its sync no agents' counter).
	if _, err := f.s.Sync.SyncPR(ctx, agent, f.change, app.SyncOptions{}); !errors.Is(err, actor.ErrNoSyncFromCLI) {
		t.Errorf("agent:cli: %v", err)
	}
	// The MCP server's sync cannot link (OpenMCP gives it no signer).
	cand := app.LinkCandidate{ChangeID: review.ChangeID(f.change), Repo: "octo/hello", PR: review.OpenPR{Number: 1, Head: "feat/x", Base: "main"}}
	if _, err := m.Sync.LinkPR(ctx, user, cand); !errors.Is(err, app.ErrNoSigner) {
		t.Errorf("link from the MCP server: %v", err)
	}
	// No mutation reached GitHub.
	for _, q := range f.fake.Queries() {
		if strings.Contains(q.Query, "mutation") && q.Operation != "CreatePullRequest" {
			t.Errorf("mutation %s", q.Operation)
		}
	}
}

// A link rewritten in the store (from a sandbox) is not synced, by anyone.
func TestSyncRefusesAnUnsignedLink(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.pulls.Add(fakegithub.PR{Head: "other", Base: "main"})
	db, err := sql.Open("sqlite", "file:"+f.s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE changes SET pr_number = 2 WHERE id = ?`, f.change); err != nil {
		t.Fatal(err)
	}
	before := len(f.fake.Queries())
	for _, s := range []*Services{f.s, f.openMCP(t)} {
		by := user
		if s.Publish == nil {
			by = mcp
		}
		if _, err := s.Sync.SyncPR(ctx, by, f.change, app.SyncOptions{}); !errors.Is(err, review.ErrLinkUnverified) {
			t.Errorf("%s: %v", by, err)
		}
	}
	if len(f.fake.Queries()) != before {
		t.Error("GitHub was asked for an unsigned link")
	}
	// Signed but not checking out: the list and the overview say so, and L may link the
	// change again (to pull request #1, of its branch).
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil || ov.GH == nil || !ov.GH.LinkUnverified {
		t.Fatalf("overview = %+v, %v", ov.GH, err)
	}
	found, err := f.s.Sync.FindLink(ctx, user, f.change)
	if err != nil || found.Choices[0].Candidate.PR.Number != 1 {
		t.Fatalf("B = %+v, %v", found, err)
	}
	if _, err := f.s.Sync.LinkPR(ctx, user, found.Choices[0].Candidate); err != nil {
		t.Fatal(err)
	}
	if ov, _ := f.s.Query.Overview(ctx, user, f.change); ov.GH == nil || ov.GH.LinkUnverified {
		t.Errorf("after L: %+v", ov.GH)
	}
}
