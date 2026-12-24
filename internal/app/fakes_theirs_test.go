package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// The fixture of the tests of another person's pull request (#137, ADR 0006 の段 3 ④):
// theirsFix (pull request #2 of octocat's on the hub) with the refs a fetch writes
// (refs/yugao/pr/<n>/head, base and keep/), the readings of GitHub counted, and the MCP
// server's sync (the agents' count, the registration of folders.toml). What git does of a
// fetch (the temporary bare repository, git's settings, the check-out never moved, a ref
// written from a sandbox and fetched over) and what ghsync checks of GitHub's answer (the
// oids' and the branches' forms, viewerDidAuthor) are tested in wire.

// refsGit is hubGit with the refs of other people's pull requests, fetched as gitrepo's
// FetchPR does: the repository's settings checked first (one of the repository's own needs
// the user's confirmation, and a confirmation of other settings is refused), then the head
// and the base GitHub gave written, when the history has them (else GitHub's head moved
// meanwhile: FFRemoteMoved).
type refsGit struct {
	*hubGit

	rmu     sync.Mutex
	heads   map[int]string          // refs/yugao/pr/<n>/head
	bases   map[int]string          // refs/yugao/pr/<n>/base
	keeps   map[int]map[string]bool // refs/yugao/pr/<n>/keep/<oid>
	runs    []outbox.PushRun        // the repository's settings (PRFetchRuns)
	onFetch func(req outbox.PRFetchRequest) error
	fetches []outbox.PRFetchRequest // every fetch asked, the stopped ones too
}

func newRefsGit(g *hubGit) *refsGit {
	return &refsGit{hubGit: g, heads: map[int]string{}, bases: map[int]string{}, keeps: map[int]map[string]bool{}}
}

// inRepoSetting is a setting of the repository's own .git/config a fetch would use
// (core.sshCommand): the user confirms it before a fetch uses it.
var inRepoSetting = outbox.PushRun{Kind: outbox.RunConfig, Name: "core.sshCommand", Value: "touch ran-marker #",
	Scope: "local", Origin: "file:.git/config", InRepo: true}

func (g *refsGit) PRFetchRuns(context.Context) ([]outbox.PushRun, error) {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	return append([]outbox.PushRun(nil), g.runs...), nil
}

// has reports whether the history has the commit oid.
func (g *refsGit) has(oid string) bool {
	g.fakeGit.mu.Lock()
	defer g.fakeGit.mu.Unlock()
	_, ok := g.commits[oid]
	return ok
}

func (g *refsGit) FetchPR(_ context.Context, req outbox.PRFetchRequest) error {
	g.rmu.Lock()
	g.fetches = append(g.fetches, req)
	runs, hook := g.runs, g.onFetch
	g.rmu.Unlock()
	if all, _ := outbox.FFStopped(runs); all != "" {
		return &outbox.FFStop{Reason: outbox.FFSettings, Detail: all}
	}
	if req.Confirmed {
		if outbox.PushRunsDigest(runs) != outbox.PushRunsDigest(req.Runs) {
			return &outbox.FFStop{Reason: outbox.FFRunsChanged}
		}
	} else if in := outbox.InRepoPins(runs); len(in) > 0 {
		k, _, _ := strings.Cut(in[0], "=")
		return &outbox.FFStop{Reason: outbox.FFNeedsConfirm, Detail: k}
	}
	if hook != nil {
		if err := hook(req); err != nil {
			return err
		}
	}
	if !g.has(req.HeadOID) || !g.has(req.BaseOID) {
		return &outbox.FFStop{Reason: outbox.FFRemoteMoved}
	}
	g.rmu.Lock()
	defer g.rmu.Unlock()
	g.heads[req.Number], g.bases[req.Number] = req.HeadOID, req.BaseOID
	return nil
}

// KeepPRRefs makes refs/yugao/pr/<n>/keep/ be oids, as gitrepo's (the others removed).
func (g *refsGit) KeepPRRefs(_ context.Context, number int, oids []string) error {
	if !review.ValidPRNumber(number) {
		return fmt.Errorf("keep: pull request %d", number)
	}
	keep := map[string]bool{}
	for _, o := range oids {
		if !review.ValidOID(o) {
			return fmt.Errorf("keep: oid %q", o)
		}
		keep[o] = true
	}
	g.rmu.Lock()
	defer g.rmu.Unlock()
	g.keeps[number] = keep
	return nil
}

func (g *refsGit) DropPRRefs(_ context.Context, number int) error {
	if !review.ValidPRNumber(number) {
		return fmt.Errorf("drop: pull request %d", number)
	}
	g.rmu.Lock()
	defer g.rmu.Unlock()
	delete(g.heads, number)
	delete(g.bases, number)
	delete(g.keeps, number)
	return nil
}

func (g *refsGit) PRRefNumbers(context.Context) ([]int, error) {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	seen := map[int]bool{}
	var out []int
	add := func(n int) {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for n := range g.heads {
		add(n)
	}
	for n := range g.bases {
		add(n)
	}
	for n, k := range g.keeps {
		if len(k) > 0 {
			add(n)
		}
	}
	return out, nil
}

// PRRefOIDs are refs/yugao/pr/<n>/head and base, as gitrepo's (an error when one is
// missing).
func (g *refsGit) PRRefOIDs(_ context.Context, number int) (string, string, error) {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	head, base := g.heads[number], g.bases[number]
	if head == "" || base == "" {
		return "", "", fmt.Errorf("refs of pull request %d: missing", number)
	}
	return head, base, nil
}

// head is refs/yugao/pr/<n>/head ("" when there is none).
func (g *refsGit) head(n int) string {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	return g.heads[n]
}

func (g *refsGit) base(n int) string {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	return g.bases[n]
}

// kept reports whether refs/yugao/pr/<n>/keep/<oid> is there.
func (g *refsGit) kept(n int, oid string) bool {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	return g.keeps[n][oid]
}

// refsOf reports whether any ref of pull request n is there.
func (g *refsGit) refsOf(n int) bool {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	return g.heads[n] != "" || g.bases[n] != "" || len(g.keeps[n]) > 0
}

// anyRefs reports whether any ref is under refs/yugao/pr/.
func (g *refsGit) anyRefs() bool {
	nums, _ := g.PRRefNumbers(context.Background())
	return len(nums) > 0
}

// lie writes refs/yugao/pr/<n>/head and base as a sandbox may ("" leaves one as it is).
func (g *refsGit) lie(n int, head, base string) {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	if head != "" {
		g.heads[n] = head
	}
	if base != "" {
		g.bases[n] = base
	}
}

// unkeep removes refs/yugao/pr/<n>/keep/<oid>.
func (g *refsGit) unkeep(n int, oid string) {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	delete(g.keeps[n], oid)
}

func (g *refsGit) setRuns(runs ...outbox.PushRun) {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	g.runs = runs
}

func (g *refsGit) fetched() int {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	return len(g.fetches)
}

// theirsReads is hubReader counting the readings: before runs ahead of each reading of
// another person's pull request (another process meanwhile), edit changes each reading of
// one (what ghsync would have read), and asked keeps the owner/names read.
type theirsReads struct {
	hubReader

	mu     sync.Mutex
	reads  int
	asked  []string
	before func()
	edit   func(r *review.PRRead)
}

func (r *theirsReads) hooks() (func(), func(*review.PRRead)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads++
	return r.before, r.edit
}

func (r *theirsReads) ReadTheirs(ctx context.Context, owner, name string, number int) (review.PRRead, review.GitHubRate, error) {
	before, edit := r.hooks()
	r.mu.Lock()
	r.asked = append(r.asked, owner+"/"+name)
	r.mu.Unlock()
	if before != nil {
		before()
	}
	read, rate, err := r.hubReader.ReadTheirs(ctx, owner, name, number)
	if err == nil && edit != nil {
		edit(&read)
	}
	return read, rate, err
}

func (r *theirsReads) ReadPR(ctx context.Context, link review.PRLink) (review.PRRead, review.GitHubRate, error) {
	_, edit := r.hooks()
	read, rate, err := r.hubReader.ReadPR(ctx, link)
	if err == nil && edit != nil && link.Theirs {
		edit(&read)
	}
	return read, rate, err
}

func (r *theirsReads) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reads
}

func (r *theirsReads) setEdit(fn func(r *review.PRRead)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.edit = fn
}

// regBox is the registration of folders.toml as wire reads it at every start: the
// owner/name the user registered for the repository ("" none).
type regBox struct {
	mu   sync.Mutex
	repo string
}

func (r *regBox) RegisteredRepo(context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.repo, nil
}

func (r *regBox) set(repo string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.repo = repo
}

// noTheirsKey is the MCP server's link key before the TUI made it: it signs nothing.
type noTheirsKey struct{ fakeLinks }

func (noTheirsKey) SignTheirs([]byte) (string, error) { return "", ErrNoKey }

// othersFix is theirsFix with the refs, the readings counted, and the MCP server's sync.
type othersFix struct {
	*theirsFix
	rgit   *refsGit
	reads  *theirsReads
	agents *fakeAgents
	reg    *regBox
}

func newOthersFix(t *testing.T) *othersFix {
	t.Helper()
	w := newTheirsFix(t)
	f := &othersFix{theirsFix: w, rgit: newRefsGit(w.hgit), reads: &theirsReads{hubReader: hubReader{h: w.hub}},
		agents: &fakeAgents{left: 30}, reg: &regBox{}}
	f.pubServices, f.sync = f.on(w.st)
	return f
}

// on are the TUI's use cases on st, as wire assembles them.
func (f *othersFix) on(st *store.Store) (pubServices, *Sync) {
	ts := testStore{st}
	links := fakeLinks{}
	rv, q := New(ts, f.rgit, f.clock, links)
	sy := NewSync(ts, f.rgit, f.clock, f.reads, links).WithSigner(links).WithTheirs(f.rgit, f.reads, links, f.lock)
	rv.WithPRRefs(f.rgit, f.lock)
	p := NewPublish(ts, f.rgit, f.clock, f.hub, f.hub, f.lock, f.signer).WithLinkSigner(links).WithResponding(sy)
	return pubServices{review: rv, query: q, publish: p}, sy
}

// mcp is the MCP server's sync, as wire assembles it: no signer of one's own links, the
// agents' readings counted, the registration read at every start; signer signs the links
// of other people's pull requests (the link key, noTheirsKey before the TUI made it).
func (f *othersFix) mcp(signer TheirsSigner) *Sync {
	return NewSync(testStore{f.st}, f.rgit, f.clock, f.reads, fakeLinks{}).WithAgentCounter(f.agents).
		WithTheirs(f.rgit, f.reads, signer, f.lock).WithRegisteredRepo(f.reg)
}

// mcpQuery is the MCP server's Query.
func (f *othersFix) mcpQuery() *Query {
	_, q := New(testStore{f.st}, f.rgit, f.clock, fakeLinks{})
	return q
}

// startC is the user's start of pull request #2 from the TUI.
func (f *othersFix) startC(t *testing.T) review.Change {
	t.Helper()
	c, _, err := f.sync.StartTheirs(context.Background(), pubUser, "", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// readyForMCP is the fixture whose key the TUI made: #2 started by the user, then closed.
func readyForMCP(t *testing.T) *othersFix {
	t.Helper()
	f := newOthersFix(t)
	f.startC(t)
	if err := f.review.Close(context.Background(), pubUser, "pr:2"); err != nil {
		t.Fatal(err)
	}
	return f
}

// syncTheirs syncs change id as the user (forced: no gap).
func (f *othersFix) syncTheirs(t *testing.T, id string) {
	t.Helper()
	if _, err := f.sync.SyncPR(context.Background(), pubUser, id, SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
}

// exec runs q on the store's file by SQL (what a sandbox can write).
func (f *othersFix) exec(t *testing.T, q string, args ...any) error {
	t.Helper()
	_, err := f.db(t).ExecContext(context.Background(), q, args...)
	return err
}

// wrote counts the writes that reached GitHub or the remote.
func (f *othersFix) wrote() int { return len(f.hub.writesOf()) + f.remote.writes() }

// lockFree fails the test when the send lock is still held, and lets go of it again.
func (f *othersFix) lockFree(t *testing.T, when string) {
	t.Helper()
	unlock, err := f.lock.LockSend(context.Background())
	if err != nil {
		t.Fatalf("the send lock is still held %s: %v", when, err)
	}
	unlock()
}

// fillTheirs writes n open changes of other people's pull requests straight into the
// store (numbers from 100 up, ids from first up), as another process would have.
func fillTheirs(t *testing.T, db *sql.DB, first, n int) {
	t.Helper()
	ts := time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	for i := first; i < first+n; i++ {
		id := fmt.Sprintf("chg_01J00000000000000000%06d", i)
		if _, err := db.Exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state,
 title, body, pr_number, pr_node_id, pr_url, created_by, created_at, updated_at, pr_link_sig)
 VALUES (?, 'theirs', 'main', 'x', ?, ?, ?, 'user', 1, 'open', 't', '', ?, 'PR_x', 'u', 'user:tui', ?, ?, 's')`,
			id, strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("a", 40), 100+i, ts, ts); err != nil {
			t.Fatalf("raw insert: %v", err)
		}
	}
}
