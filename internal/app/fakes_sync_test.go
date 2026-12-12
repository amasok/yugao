package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// The fixture of the sync's tests (#134, ADR 0006 の段 3 ②): a change published through
// the ports' fakes (pubFix) as pull request #1, and GitHub's side of it as ghsync's Importer
// gives it to the sync (review.PRRead: values already checked for their form). What the
// Importer itself does with GitHub's answer (paging, its bounds, pending reviews, ids given
// twice, threads with no comment, the size of a body) is tested in wire, through a fake
// GitHub.

var syncMCP = actor.AgentMCP("claude-code")

// ghReads is the reader of the sync's tests: fakeReader (FindOpenPRs, the calls), with a
// reading for each pull request number, read at GitHub's time (the fake's clock).
type ghReads struct {
	*fakeReader

	mu    sync.Mutex
	pulls map[int]*review.PRRead
	rate  review.GitHubRate
	err   error // every reading fails so
}

func (g *ghReads) ReadPR(_ context.Context, link review.PRLink) (review.PRRead, review.GitHubRate, error) {
	g.fakeReader.mu.Lock()
	g.fakeReader.calls++
	g.fakeReader.mu.Unlock()
	now := g.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.err != nil {
		return review.PRRead{}, g.rate, g.err
	}
	p, ok := g.pulls[link.Number]
	if !ok {
		return review.PRRead{}, g.rate, fmt.Errorf("no pull request #%d", link.Number)
	}
	read := *p
	read.Threads = append([]review.GHThreadRead(nil), p.Threads...)
	read.Conversation = append([]review.GHCommentRead(nil), p.Conversation...)
	read.ReadAt = now
	return read, g.rate, nil
}

// asked is how many times GitHub was read (ReadPR and FindOpenPRs).
func (g *ghReads) asked() int {
	g.fakeReader.mu.Lock()
	defer g.fakeReader.mu.Unlock()
	return g.fakeReader.calls
}

// fakeAgents counts the agents' syncs (approvalkey.AgentSyncs): left is what the hour
// still has.
type fakeAgents struct {
	mu   sync.Mutex
	left int
	took int
}

func (a *fakeAgents) Take() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.left <= 0 {
		return &AgentLimitError{Message: "the hour's syncs are used up", RetryAfter: 10 * time.Minute}
	}
	a.left--
	a.took++
	return nil
}

func (a *fakeAgents) taken() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.took
}

// syncFix is a change published as pull request #1 (its link signed), GitHub's side of
// it, and the TUI's and the MCP server's syncs on it.
type syncFix struct {
	*pubFix
	gh     *ghReads
	agents *fakeAgents
	sync   *Sync // the TUI's sync of the process the tests use (syncNew makes another)
}

func newSyncFix(t *testing.T) *syncFix {
	t.Helper()
	p := newPubFix(t)
	p.approve(t)
	if r := p.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	f := &syncFix{pubFix: p, gh: &ghReads{fakeReader: &fakeReader{clock: p.clock}, pulls: map[int]*review.PRRead{}},
		agents: &fakeAgents{left: 30}}
	f.gh.pulls[1] = f.pull(1, "feat/x")
	f.sync = f.tui()
	return f
}

// pull is pull request n of branch as GitHub has it with no review yet.
func (f *syncFix) pull(n int, branch string) *review.PRRead {
	return &review.PRRead{Complete: true, Snapshot: review.PRSnapshot{Number: n, NodeID: fmt.Sprintf("PR_%d", n),
		State: review.PROpen, HeadOID: f.git.oid(branch), BaseBranch: "main", ViewerID: "U_me", ViewerLogin: "me"}}
}

// tui is the TUI's sync of a new process (no memory of the last sync), as wire assembles
// it: the links' key signs and checks.
func (f *syncFix) tui() *Sync {
	return NewSync(testStore{f.st}, f.git, f.clock, f.gh, fakeLinks{}).WithSigner(fakeLinks{})
}

// mcp is the MCP server's sync of a new process: the links checked with verify, no
// signer, the agents' syncs counted.
func (f *syncFix) mcp(verify LinkVerifier) *Sync {
	return NewSync(testStore{f.st}, f.git, f.clock, f.gh, verify).WithAgentCounter(f.agents)
}

// mcpQuery is the MCP server's Query (links checked with verify).
func (f *syncFix) mcpQuery(verify LinkVerifier) *Query {
	_, q := New(testStore{f.st}, f.git, f.clock, verify)
	return q
}

// edit changes pull request n on GitHub.
func (f *syncFix) edit(n int, fn func(r *review.PRRead)) {
	f.gh.mu.Lock()
	defer f.gh.mu.Unlock()
	fn(f.gh.pulls[n])
}

// ghAt is a time on GitHub before the tests' clock (the comments were written then).
func ghAt(minute int) time.Time { return time.Date(2031, 5, 5, 11, minute, 0, 0, time.UTC) }

// ghComment is a comment of rev (a member) read from GitHub.
func ghComment(node, body string) review.GHCommentRead {
	return review.GHCommentRead{NodeID: node, Body: body, Author: "github:rev", AuthorType: "User", Insider: true,
		Kind: review.KindReviewComment, CreatedAt: ghAt(1),
		URL: "https://github.com/octo/hello/pull/1#discussion_r" + node}
}

// ghLine is a thread of the lines line of a.go on GitHub's head head.
func ghLine(node string, line int, head string, cs ...review.GHCommentRead) review.GHThreadRead {
	t := review.GHThreadRead{NodeID: node, Subject: review.SubjectLine,
		Anchor:   &anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: line, Line: line, CommitOID: head},
		HeadLine: line, HeadStart: line, CanReply: true, CanResolve: true, Comments: cs}
	if len(cs) > 0 {
		t.Starter, t.FirstCommentID = cs[0].Author, cs[0].NodeID
	}
	return t
}

// reviewed puts a review on pull request #1 (wire's reviewed, as the Importer reads it): a
// line thread on a.go:2 by a member, a review body asking for changes, and a comment of
// the conversation by a bot (the last of the conversation: it waits for no answer).
func (f *syncFix) reviewed() {
	head := f.git.oid("feat/x")
	f.edit(1, func(r *review.PRRead) {
		r.Snapshot.HeadOID = head
		r.Snapshot.ReviewDecision = "CHANGES_REQUESTED"
		r.Snapshot.Checks = review.Checks{State: "FAILURE", Items: []review.CheckItem{{Name: "test", State: "FAILURE"}}}
		r.Threads = append(r.Threads, ghLine("PRRT_line", 2, head, ghComment("PRRC_1", "two より 2 のほうが\x1b]52;c;aGk=\x07よい")))
		r.Conversation = append(r.Conversation,
			review.GHCommentRead{NodeID: "PRR_1", Body: "直してください", Author: "github:rev", AuthorType: "User", Insider: true,
				Kind: review.KindReviewBody, ReviewState: "CHANGES_REQUESTED", CreatedAt: ghAt(2)},
			review.GHCommentRead{NodeID: "IC_1", Body: "coverage 80%", Author: "github:ci-bot", AuthorType: "Bot",
				Kind: review.KindPRComment, CreatedAt: ghAt(3)})
	})
}

// syncNow is a sync by the user from a new process (no memory of the last sync).
func (f *syncFix) syncNow(t *testing.T) readmodel.SyncResult {
	t.Helper()
	f.sync = f.tui()
	res, err := f.sync.SyncPR(context.Background(), pubUser, f.change, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// ghThreads are the GitHub threads of the change, as the user sees them.
func (f *syncFix) ghThreads(t *testing.T) []readmodel.Thread {
	t.Helper()
	ths, err := f.query.Threads(context.Background(), pubUser, f.change, ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	var out []readmodel.Thread
	for _, th := range ths {
		if th.IsGitHub() {
			out = append(out, th)
		}
	}
	return out
}

// line is the GitHub line thread of the change.
func (f *syncFix) line(t *testing.T) readmodel.Thread {
	t.Helper()
	for _, th := range f.ghThreads(t) {
		if th.GitHub.Subject == string(review.SubjectLine) {
			return th
		}
	}
	t.Fatal("no line thread")
	return readmodel.Thread{}
}

// db is the store's file opened by SQL: what a sandbox can write.
func (f *syncFix) db(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+f.st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func (f *syncFix) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := f.db(t).QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// sqlExec runs q on the store's file (what a sandbox can write).
func (f *syncFix) sqlExec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.db(t).Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// execOn runs q on st's file by SQL (what a sandbox can write; from a hook too: it opens
// its own connection).
func execOn(t *testing.T, st *store.Store, q string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// reopen is another process's store and sync on the same file.
func (f *syncFix) reopen(t *testing.T) *Sync {
	t.Helper()
	s, err := store.Open(context.Background(), f.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return NewSync(testStore{s}, f.git, f.clock, f.gh, fakeLinks{}).WithSigner(fakeLinks{})
}

// isBusy reports whether err is SQLite's "the other writer holds the file".
func isBusy(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "locked") || strings.Contains(err.Error(), "busy"))
}
