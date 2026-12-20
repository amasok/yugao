package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
)

// The cross-repo view's sync of the user's own pull requests (#139, ADR 0006 の段 3 ⑤;
// openspec/changes/archive/2026-12-05-cross-repo-view design.md 5.4) on the real stores:
// each registered repository is a syncFix (a change published as pull request #1 of
// octo/hello), read as wire's peeker reads it (the store opened only to read) and synced
// as wire's syncers do (a new Sync on the store, no git, the link checked). What wire
// itself does (the registration's files, the store's folders and versions, a store a
// sandbox spoiled, GitHub's answer through ghsync) is tested in wire.

// storePeeker reads a repository's store only to read, as wire's peeker does.
type storePeeker struct{ fixes map[string]*syncFix }

func (p storePeeker) Peek(ctx context.Context, key string) (readmodel.CrossRepo, error) {
	out := readmodel.CrossRepo{Key: key, Name: key, ReadAt: time.Now()}
	f, ok := p.fixes[key]
	if !ok {
		out.Status = readmodel.CrossMissing
		return out, nil
	}
	common, _ := repopath.FoundCommon(filepath.Dir(filepath.Dir(f.st.Path())))
	ro, err := store.OpenReadOnly(ctx, common)
	if err != nil {
		out.Status, out.Reason = readmodel.CrossUnreadable, termsafe.Text(err.Error())
		return out, nil
	}
	defer ro.Close()
	sum, err := ro.CrossSummary(ctx)
	if err != nil {
		out.Status, out.Reason = readmodel.CrossUnreadable, termsafe.Text(err.Error())
		return out, nil
	}
	out.Status = readmodel.CrossOK
	for _, c := range sum.Changes {
		row := readmodel.CrossRowOf(out.Name, c)
		row.Key = key
		out.Rows = append(out.Rows, row)
	}
	readmodel.SortCrossRows(out.Rows)
	return out, nil
}

// storeSyncers open a new Sync on a repository's store, as wire's syncers do: no git (the
// threads are not placed), the links checked with the key, before (when set) run after
// GitHub was read and before the write.
type storeSyncers struct {
	fixes  map[string]*syncFix
	before func()

	mu     sync.Mutex
	opened []string
}

func (s *storeSyncers) Open(_ context.Context, key, _ string) (*Sync, func(), error) {
	s.mu.Lock()
	s.opened = append(s.opened, key)
	s.mu.Unlock()
	f, ok := s.fixes[key]
	if !ok {
		return nil, nil, errors.New("データなし")
	}
	sy := NewSync(testStore{f.st}, NoGit{}, f.clock, f.gh, fakeLinks{})
	if s.before != nil {
		sy = sy.WithBeforeApplyForTests(s.before)
	}
	return sy, func() {}, nil
}

// crossSync is the cross-repo view over repositories (each a syncFix, registered as
// octo/hello under its name).
type crossSync struct {
	cross   *Cross
	fixes   map[string]*syncFix
	others  *fakeOthers
	syncers *storeSyncers
	reg     *fakeFolders
}

func newCrossSync(t *testing.T, names ...string) *crossSync {
	t.Helper()
	c := &crossSync{fixes: map[string]*syncFix{}, others: &fakeOthers{}, reg: &fakeFolders{}}
	var clock *fakeClock
	for _, n := range names {
		f := newSyncFix(t)
		if clock == nil {
			clock = f.clock
		}
		c.fixes[n] = f
		c.reg.reg.Repos = append(c.reg.reg.Repos, RegisteredRepo{Name: n, GitHub: "octo/hello"})
	}
	c.syncers = &storeSyncers{fixes: c.fixes}
	// The view's waits grow with the stores' (store.SlowForTests in app_test.go's init), #127.
	c.cross = NewCross(c.reg, storePeeker{c.fixes}, c.others, c.syncers, clock).WithWaitsForTests(raceSlow)
	return c
}

func (c *crossSync) row(t *testing.T, name string) readmodel.CrossRow {
	t.Helper()
	repos, _, err := c.cross.Rows(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range repos {
		if r.Name == name && len(r.Rows) == 1 {
			return r.Rows[0]
		}
	}
	t.Fatalf("no row of %s in %+v", name, repos)
	return readmodel.CrossRow{}
}

func (c *crossSync) sync(t *testing.T) readmodel.CrossSync {
	t.Helper()
	wrote := c.wrote()
	res, err := c.cross.SyncOwn(context.Background(), actor.UserTUI, true)
	if err != nil {
		t.Fatal(err)
	}
	if c.wrote() != wrote {
		t.Errorf("the sync wrote to GitHub or the remote %d times", c.wrote()-wrote)
	}
	return res
}

// asked is how many times GitHub was read, of every repository.
func (c *crossSync) asked() int {
	n := 0
	for _, f := range c.fixes {
		n += f.gh.asked()
	}
	return n
}

// wrote is how many writes reached GitHub or the remote after the publish.
func (c *crossSync) wrote() int {
	n := 0
	for _, f := range c.fixes {
		n += f.remote.writes()
	}
	return n
}

// The user's pull request is synced once; synced just now, neither the next round nor g
// asks again, and the repository's own view sees what was synced.
func TestCrossSyncsTheUsersPullRequest(t *testing.T) {
	t.Parallel()
	c := newCrossSync(t, "repo")
	f := c.fixes["repo"]
	f.reviewed()
	if before := c.row(t, "repo"); before.Awaiting != 0 || !before.SyncedAt.IsZero() {
		t.Fatalf("before = %+v", before)
	}
	wrote := c.wrote()
	res := c.sync(t)
	if res.Tried != 1 || res.Synced != 1 {
		t.Fatalf("sync = %+v", res)
	}
	after := c.row(t, "repo")
	if after.Awaiting != 1 || after.SyncedAt.IsZero() || after.ReviewDecision != "CHANGES_REQUESTED" {
		t.Errorf("after = %+v", after)
	}
	if c.wrote() != wrote {
		t.Errorf("%d writes", c.wrote()-wrote)
	}
	asked := c.asked()
	for _, force := range []bool{false, true} {
		if res, err := c.cross.SyncOwn(context.Background(), actor.UserTUI, force); err != nil || res.Tried != 0 {
			t.Errorf("again (force %v) = %+v, %v", force, res, err)
		}
	}
	if c.asked() != asked {
		t.Errorf("GitHub asked %d times again", c.asked()-asked)
	}
	ov, err := f.query.Overview(context.Background(), pubUser, f.change)
	if err != nil || ov.GH == nil || ov.GH.Awaiting != 1 {
		t.Errorf("overview = %+v, %v", ov.GH, err)
	}
}

// A registration whose owner/name is not the change's: GitHub is not asked of it, and the
// note says so.
func TestCrossSyncRefusesAnotherRepository(t *testing.T) {
	t.Parallel()
	c := newCrossSync(t, "repo")
	c.reg.reg.Repos[0].GitHub = "octo/other"
	if res := c.sync(t); res.Synced != 0 {
		t.Fatalf("sync = %+v", res)
	}
	if c.asked() != 0 {
		t.Errorf("GitHub asked %d times", c.asked())
	}
	notes := c.cross.SyncNotes()
	if len(notes) != 1 || !strings.Contains(notes[0].Text.String(), ErrRepoMismatch.Error()) || notes[0].ChangeID == "" {
		t.Errorf("notes = %+v", notes)
	}
}

// The store's repository changed (from a sandbox) after GitHub was read and before the
// write: nothing is written.
func TestCrossSyncChecksTheRepositoryInTheWrite(t *testing.T) {
	t.Parallel()
	c := newCrossSync(t, "repo")
	f := c.fixes["repo"]
	f.reviewed()
	// (The hook runs in the sync's goroutine: no t.Fatal there.)
	c.syncers.before = func() {
		if _, err := f.db(t).Exec(`UPDATE repo_meta SET owner = 'evil', name = 'other'`); err != nil {
			t.Error(err)
		}
	}
	if res := c.sync(t); res.Tried != 1 || res.Synced != 0 {
		t.Fatalf("sync = %+v", res)
	}
	if n := f.count(t, `SELECT count(*) FROM pr_snapshots`); n != 0 {
		t.Errorf("pr_snapshots = %d", n)
	}
	// Refused for the repository: the link (signed with the owner/name) no longer checks
	// out in the write, or the owner/name is not the registered one.
	unlinked := tSyncUnlinked.F(i18n.Default(), "repo")
	if notes := c.cross.SyncNotes(); len(notes) != 1 || notes[0].ChangeID == "" ||
		(notes[0].Text.String() != unlinked && !strings.Contains(notes[0].Text.String(), ErrRepoMismatch.Error())) {
		t.Errorf("notes = %+v", notes)
	}
}

// GitHub's rate limit on the sync pauses the readings of the others' pull requests too.
func TestCrossSyncRateLimitPausesTheOthers(t *testing.T) {
	t.Parallel()
	c := newCrossSync(t, "repo")
	f := c.fixes["repo"]
	f.gh.err = &review.RateLimitedError{Until: f.clock.Now().Add(time.Minute)}
	c.sync(t)
	var w *WaitError
	if _, err := c.cross.Others(context.Background()); !errors.As(err, &w) || c.others.calls != 0 {
		t.Errorf("others = %v (read %d times)", err, c.others.calls)
	}
}

// A change whose repo_meta is not the registered owner/name is not asked of GitHub; the
// owner/name are compared ignoring case only.
func TestAttackCrossRepoMetaMismatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, sql string
		synced    bool
	}{
		{"other owner", `UPDATE repo_meta SET owner = 'evil'`, false},
		{"other name", `UPDATE repo_meta SET name = 'other'`, false},
		{"null owner", `UPDATE repo_meta SET owner = NULL`, false},
		{"empty", `UPDATE repo_meta SET owner = '', name = ''`, false},
		{"slash in name", `UPDATE repo_meta SET owner = 'octo/hello', name = ''`, false},
		{"case only", `UPDATE repo_meta SET owner = 'OCTO', name = 'HELLO'`, true},
		{"trailing space", `UPDATE repo_meta SET name = 'hello '`, false},
		{"no repo_meta row", `DELETE FROM repo_meta`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newCrossSync(t, "repo")
			f := c.fixes["repo"]
			f.reviewed()
			f.sqlExec(t, tc.sql)
			res := c.sync(t)
			if tc.synced != (res.Synced == 1) || tc.synced != (c.asked() > 0) {
				t.Errorf("synced = %d, asked %d, notes %+v", res.Synced, c.asked(), c.cross.SyncNotes())
			}
		})
	}
}

// A change whose link signature is wrong is not asked of GitHub (a snapshot row that does
// not match is not needed: the control).
func TestAttackCrossUnsignedLink(t *testing.T) {
	t.Parallel()
	for name, stmt := range map[string]string{
		"empty sig":      `UPDATE changes SET pr_link_sig = ''`,
		"null sig":       `UPDATE changes SET pr_link_sig = NULL`,
		"other number":   `UPDATE changes SET pr_number = 2`,
		"other head":     `UPDATE changes SET head_branch = 'feat/other'`,
		"pr_snapshot no": `UPDATE pr_snapshots SET number = 1 WHERE 0`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCrossSync(t, "repo")
			f := c.fixes["repo"]
			f.reviewed()
			f.sqlExec(t, stmt)
			res := c.sync(t)
			if name == "pr_snapshot no" {
				if res.Synced != 1 {
					t.Errorf("control: not synced %+v", res)
				}
				return
			}
			if res.Synced != 0 || c.asked() != 0 {
				t.Errorf("synced %d, asked %d", res.Synced, c.asked())
			}
		})
	}
}

// NoPlace: a thread already there keeps its position and mark when GitHub's head is not
// the change's (placing it would need git); a new thread has no position, marked as
// changed locally.
func TestAttackCrossKeepsThePlaceOfAThread(t *testing.T) {
	t.Parallel()
	c := newCrossSync(t, "repo")
	f := c.fixes["repo"]
	f.reviewed()
	f.syncNow(t)
	state := func() string {
		var s string
		err := f.db(t).QueryRow(`SELECT ifnull(cur_path,'-')||':'||ifnull(cur_line,-1)||':'||gh_outdated_local||':'||outdated
FROM threads WHERE gh_node_id IS NOT NULL AND path = 'a.go'`).Scan(&s)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := state()
	if before != "a.go:2:0:0" {
		t.Fatalf("before = %s", before)
	}
	f.clock.add(time.Hour)
	other := strings.Repeat("ab", 20)
	f.edit(1, func(r *review.PRRead) {
		r.Snapshot.HeadOID = other
		r.Threads = append(r.Threads, ghLine("PRRT_new", 3, other, ghComment("PRRC_new", "new one")))
	})
	if res := c.sync(t); res.Synced != 1 {
		t.Fatalf("sync = %+v, notes %+v", res, c.cross.SyncNotes())
	}
	if after := state(); after != before {
		t.Errorf("the thread's place changed: %s → %s", before, after)
	}
	if n := f.count(t, `SELECT count(*) FROM threads WHERE gh_node_id = 'PRRT_new' AND cur_line IS NULL AND gh_outdated_local = 1`); n != 1 {
		t.Errorf("the new thread was placed or not marked (%d)", n)
	}
}

// One store's own pause (written by a sandbox) stops only its repository, and not the
// readings of the others' pull requests; a pause that is not a time pauses nothing.
func TestAttackCrossBackoffIsPerRepository(t *testing.T) {
	t.Parallel()
	for _, until := range []string{"in an hour", "9999-12-31T23:59:59Z", "not a time"} {
		t.Run(until, func(t *testing.T) {
			t.Parallel()
			c := newCrossSync(t, "repo", "other")
			f := c.fixes["repo"]
			at := until
			if until == "in an hour" {
				at = f.clock.Now().Add(time.Hour).UTC().Format("2006-01-02T15:04:05.000000000Z")
			}
			f.sqlExec(t, `DELETE FROM gh_backoff`)
			f.sqlExec(t, `INSERT INTO gh_backoff (id, until_at, backoff_sec) VALUES (1, ?, 900)`, at)
			want := 1
			if until == "not a time" {
				want = 2
			}
			if res := c.sync(t); res.Synced != want {
				t.Errorf("synced %d, want %d (notes %+v)", res.Synced, want, c.cross.SyncNotes())
			}
			if want == 1 && f.gh.asked() != 0 {
				t.Errorf("the paused repository was asked %d times", f.gh.asked())
			}
			if _, err := c.cross.Others(context.Background()); err != nil {
				t.Errorf("others after a store's pause = %v", err)
			}
		})
	}
}

// A rate limit on the first change stops the sync of the rest, the next sync and the
// others' readings.
func TestAttackCrossRateLimitStopsAll(t *testing.T) {
	t.Parallel()
	c := newCrossSync(t, "repo", "other")
	for _, f := range c.fixes {
		f.gh.err = &review.RateLimitedError{Until: f.clock.Now().Add(time.Minute)}
	}
	if res := c.sync(t); c.asked() != 1 || res.Synced != 0 || res.Tried != 1 {
		t.Errorf("asked %d times, sync %+v", c.asked(), res)
	}
	var w *WaitError
	if _, err := c.cross.SyncOwn(context.Background(), actor.UserTUI, true); !errors.As(err, &w) {
		t.Errorf("second sync = %v", err)
	}
	if _, err := c.cross.Others(context.Background()); !errors.As(err, &w) || c.others.calls != 0 {
		t.Errorf("others = %v (read %d times)", err, c.others.calls)
	}
}

// A store of another version (older or newer) is not a target: its store is not opened
// to sync, and the others' are.
func TestAttackCrossOtherVersionsNotSynced(t *testing.T) {
	t.Parallel()
	for _, status := range []string{readmodel.CrossOlder, readmodel.CrossNewer} {
		c, _, peek, _, syncers := crossFixture(2)
		peek.repos["r00"] = readmodel.CrossRepo{Name: "r00", Status: status, Version: 1}
		if _, err := c.SyncOwn(context.Background(), actor.UserTUI, true); err != nil {
			t.Fatal(err)
		}
		for _, name := range syncers.took() {
			if name == "r00" {
				t.Errorf("%s: the store was opened to sync", status)
			}
		}
		if len(syncers.took()) == 0 {
			t.Errorf("%s: the other repository was not synced", status)
		}
	}
}
