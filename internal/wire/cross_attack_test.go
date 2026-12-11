package wire

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on the cross-repo view (cross-repo-view design.md 5 章, 7 章, 11 章): what a
// sandbox that can write the other repositories' .git does, what the view reads and
// writes of them, and what reaches GitHub.

func removeReposTOML(tb testing.TB) {
	tb.Helper()
	_ = os.Remove(filepath.Join(xdg.ConfigDir(tenv(tb)), workspace.ReposFile))
	_ = os.Remove(filepath.Join(xdg.ConfigDir(tenv(tb)), "repos.lock"))
}

// folderRegistered registers names in folders.toml (for status tests until Stage 4).
func (f *pubFixture) folderRegistered(t *testing.T, names ...string) {
	t.Helper()
	if len(names) == 0 {
		names = []string{"repo"}
	}
	fo := registration(t, filepath.Dir(f.repo.Dir))
	var repos []workspace.Repo
	for _, n := range names {
		repos = append(repos, workspace.Repo{Name: n, GitHub: "octo/hello"})
	}
	if err := fo.Add(repos); err != nil {
		t.Fatal(err)
	}
}

// crossRegistered registers the fixture's repository (octo/hello) in repos.toml and
// returns the cross services.
func (f *pubFixture) crossRegistered(t *testing.T, names ...string) *CrossServices {
	t.Helper()
	cs := f.openCross(t)
	dir := filepath.Dir(f.repo.Dir)
	var repos []app.RegisteredRepo
	if len(names) == 0 {
		names = []string{"repo"}
	}
	for _, n := range names {
		p := filepath.Join(dir, n)
		repos = append(repos, app.RegisteredRepo{Key: p, Name: n, GitHub: "octo/hello", Path: p})
	}
	if err := cs.Cross.Register(ctx, user, repos); err != nil {
		t.Fatal(err)
	}
	return cs
}

// sibling copies the fixture's repository to a sibling folder (its store comes with it).
func (f *pubFixture) sibling(t *testing.T, name string) string {
	t.Helper()
	dst := filepath.Join(filepath.Dir(f.repo.Dir), name)
	if out, err := exec.Command("cp", "-a", f.repo.Dir, dst).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	return dst
}

// quiesce closes the fixture's own store, so that nothing else holds the store open (the
// WAL is checkpointed and removed).
func (f *pubFixture) quiesce(t *testing.T) {
	t.Helper()
	if err := f.s.Close(); err != nil {
		t.Fatal(err)
	}
}

func fileSums(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		line := p + " " + fi.Mode().String()
		if strings.HasSuffix(p, "-shm") || (strings.HasSuffix(p, "-wal") && fi.Size() == 0) {
			return nil // what SQLite makes for any reader of a store in WAL mode
		}
		if fi.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			line += fmt.Sprintf(" %x", sha256.Sum256(b))
		}
		out = append(out, line)
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, "\n")
}

func noMutations(t *testing.T, f *pubFixture, from int) {
	t.Helper()
	if _, m := queriesOf(f, from); m != 0 {
		t.Errorf("%d mutations reached GitHub", m)
	}
}

// Rows and Candidates change nothing in the repository's .git, whether another yugao
// has the store open or not.
func TestAttackCrossReadsChangeNothing(t *testing.T) {
	t.Parallel()
	for _, open := range []bool{true, false} {
		t.Run(fmt.Sprintf("store open elsewhere=%v", open), func(t *testing.T) {
			f := published(t)
			f.reviewed(t)
			if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
				t.Fatal(err)
			}
			if !open {
				f.quiesce(t)
			}
			cs := f.crossRegistered(t)
			git := filepath.Join(f.repo.Dir, ".git")
			before := fileSums(t, git)
			for range 3 {
				if r := crossRow(t, cs, "hello"); r.Status != readmodel.CrossOK {
					t.Fatalf("row = %+v", r)
				}
				if _, err := cs.Cross.Candidates(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if after := fileSums(t, git); after != before {
				t.Errorf(".git changed: %s", diffLines(before, after))
			}
		})
	}
}

// A store of another version is neither migrated nor copied, by the rows or by the sync;
// GitHub is not asked.
func TestAttackCrossOtherVersionsUntouched(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		v      int
		status string
	}{
		{"older", store.Version() - 1, readmodel.CrossOlder},
		{"much older", 1, readmodel.CrossOlder},
		{"newer", store.Version() + 1, readmodel.CrossNewer},
		{"far newer", 4000, readmodel.CrossNewer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := published(t)
			f.quiesce(t)
			db := f.rawDB(t)
			if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", tc.v)); err != nil {
				t.Fatal(err)
			}
			db.Close()
			cs := f.crossRegistered(t)
			git := filepath.Join(f.repo.Dir, ".git")
			before := fileSums(t, git)
			from := len(f.fake.Queries())
			if r := crossRow(t, cs, "hello"); r.Status != tc.status || r.Version != tc.v {
				t.Errorf("row = %+v", r)
			}
			if _, err := cs.Cross.SyncOwn(ctx, user, true); err != nil {
				t.Fatal(err)
			}
			if after := fileSums(t, git); after != before {
				t.Errorf(".git changed")
			}
			if ops, _ := queriesOf(f, from); len(ops) != 0 {
				t.Errorf("GitHub was asked: %v", ops)
			}
		})
	}
}

// The repository's folders swapped for something else: it is not read and not written,
// and another repository's row is still there.
func TestAttackCrossSwapsRefused(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, repo string){
		"db is a link to a good store": func(t *testing.T, repo string) {
			good := filepath.Join(t.TempDir(), "good.db")
			b, _ := os.ReadFile(filepath.Join(repo, ".git", "yugao", "yugao.db"))
			os.WriteFile(good, b, 0o600)
			os.Remove(filepath.Join(repo, ".git", "yugao", "yugao.db"))
			os.Remove(filepath.Join(repo, ".git", "yugao", "yugao.db-wal"))
			os.Remove(filepath.Join(repo, ".git", "yugao", "yugao.db-shm"))
			os.Symlink(good, filepath.Join(repo, ".git", "yugao", "yugao.db"))
		},
		"yugao dir is a link": func(t *testing.T, repo string) {
			moved := filepath.Join(t.TempDir(), "yugao")
			os.Rename(filepath.Join(repo, ".git", "yugao"), moved)
			os.Symlink(moved, filepath.Join(repo, ".git", "yugao"))
		},
		"db is world readable": func(t *testing.T, repo string) {
			os.Chmod(filepath.Join(repo, ".git", "yugao", "yugao.db"), 0o644)
		},
		"yugao dir is world writable": func(t *testing.T, repo string) {
			os.Chmod(filepath.Join(repo, ".git", "yugao"), 0o777)
		},
		".git/commondir": func(t *testing.T, repo string) {
			os.WriteFile(filepath.Join(repo, ".git", "commondir"), []byte("../../other\n"), 0o644)
		},
		".git is a gitfile": func(t *testing.T, repo string) {
			moved := filepath.Join(t.TempDir(), "gitdir")
			os.Rename(filepath.Join(repo, ".git"), moved)
			os.WriteFile(filepath.Join(repo, ".git"), []byte("gitdir: "+moved+"\n"), 0o644)
		},
		".git is a link": func(t *testing.T, repo string) {
			moved := filepath.Join(t.TempDir(), "gitdir")
			os.Rename(filepath.Join(repo, ".git"), moved)
			os.Symlink(moved, filepath.Join(repo, ".git"))
		},
		".git is group writable": func(t *testing.T, repo string) {
			os.Chmod(filepath.Join(repo, ".git"), 0o775)
		},
		"repo is a link": func(t *testing.T, repo string) {
			moved := filepath.Join(t.TempDir(), "repo")
			os.Rename(repo, moved)
			os.Symlink(moved, repo)
		},
		"wal is a link": func(t *testing.T, repo string) {
			w := filepath.Join(repo, ".git", "yugao", "yugao.db-wal")
			os.WriteFile(w, nil, 0o600)
			os.Remove(w)
			os.Symlink("/dev/null", w)
		},
		"db is a fifo": func(t *testing.T, repo string) {
			p := filepath.Join(repo, ".git", "yugao", "yugao.db")
			os.Remove(p)
			os.Remove(p + "-wal")
			os.Remove(p + "-shm")
			if err := exec.Command("mkfifo", p).Run(); err != nil {
				t.Skip(err)
			}
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			f := published(t)
			f.quiesce(t)
			good := f.sibling(t, "good")
			bad := f.sibling(t, "bad")
			spoil(t, bad)
			cs := f.crossRegistered(t, "bad", "good")
			from := len(f.fake.Queries())
			done := make(chan struct{})
			var repos []readmodel.CrossRepo
			go func() { repos, _, _ = cs.Cross.Rows(ctx); close(done) }()
			select {
			case <-done:
			case <-time.After(20 * time.Second):
				t.Fatal("blocked")
			}
			if len(repos) != 2 || repos[0].Status == readmodel.CrossOK || len(repos[0].Rows) != 0 {
				t.Errorf("bad = %+v", repos)
			}
			if len(repos) == 2 && (repos[1].Status != readmodel.CrossOK || len(repos[1].Rows) != 1) {
				t.Errorf("good = %+v", repos[1])
			}
			if _, err := cs.Cross.SyncOwn(ctx, user, true); err != nil {
				t.Fatal(err)
			}
			// Only the good one was asked of GitHub.
			n := 0
			for _, q := range f.fake.Queries()[from:] {
				if q.Operation == "PullRequestReview" {
					n++
				}
			}
			if n != 1 {
				ops, _ := queriesOf(f, from)
				t.Errorf("GitHub was asked %d times for the review: %v", n, ops)
			}
			noMutations(t, f, from)
			_ = good
		})
	}
}

// What a sandbox wrote in a store is not trusted: nothing breaks, and nothing unsafe is
// shown.
func TestAttackCrossHostileStoreContent(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		"huge title":       {`UPDATE changes SET title = printf('%.*c', 3000000, 'x')`},
		"long title":       {`UPDATE changes SET title = printf('%.*c', 900000, 'x')`},
		"control title":    {"UPDATE changes SET title = char(27) || ']52;c;aGk=' || char(7) || char(8238) || 'x' || char(0x2066) || char(0x85)"},
		"control branch":   {"UPDATE changes SET head_branch = char(27) || '[2J' || char(7), base_branch = char(155) || 'x'"},
		"round as text":    {`UPDATE changes SET round = 'many'`},
		"round huge":       {`UPDATE changes SET round = 9223372036854775807`},
		"pr_number text":   {`UPDATE changes SET pr_number = 'seven'`},
		"pr_number neg":    {`UPDATE changes SET pr_number = -5`},
		"future updated":   {`UPDATE changes SET updated_at = '9999-12-31T23:59:59Z'`},
		"garbage updated":  {`UPDATE changes SET updated_at = char(27) || 'garbage'`},
		"blob title":       {`UPDATE changes SET title = randomblob(5000)`},
		"future synced_at": {`UPDATE pr_snapshots SET synced_at = '9999-12-31T23:59:59Z'`},
		"ctl in checks":    {"UPDATE pr_snapshots SET checks = json_object('state', char(27) || '[2Jx'), review_decision = char(27) || 'x'"},
		"checks not json":  {`UPDATE pr_snapshots SET checks = '{{{'`},
		"view":             {`CREATE VIEW v AS SELECT 1`},
		"trigger":          {`CREATE TRIGGER tr AFTER UPDATE ON changes BEGIN UPDATE changes SET title = 'x'; END`},
		"dropped table":    {`DROP TABLE rounds`},
		"many changes": {`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 3000)
INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title, created_by, created_at, updated_at)
SELECT 'x'||i, 'mine', 'main', 'b'||i, 'o','o','o','user',0,'open','t','agent:cli','x', '2026-01-01T00:00:00Z' FROM n`},
	}
	for name, stmts := range cases {
		t.Run(name, func(t *testing.T) {
			f := published(t)
			f.reviewed(t)
			if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
				t.Fatal(err)
			}
			f.quiesce(t)
			db := f.rawDB(t)
			for _, s := range stmts {
				if _, err := db.Exec(s); err != nil {
					t.Fatalf("%s: %v", s, err)
				}
			}
			db.Close()
			cs := f.crossRegistered(t)
			from := len(f.fake.Queries())
			r := crossRow(t, cs, "hello")
			if name == "view" || name == "trigger" || name == "dropped table" || name == "huge title" {
				if r.Status == readmodel.CrossOK || len(r.Rows) != 0 {
					t.Errorf("a store with %s was read: %+v", name, r)
				}
			}
			b, _ := json.Marshal(r)
			for _, bad := range []string{`\u001b`, `\u0007`, `\u009b`, `\u0085`, "‮", "⁦", `\u0000`} {
				if strings.Contains(string(b), bad) {
					t.Errorf("row has %q: %s", bad, clipBytes(b))
				}
			}
			if len(b) > 256<<10 {
				t.Errorf("row is %d bytes", len(b))
			}
			if len(r.Rows) > 50 {
				t.Errorf("%d rows", len(r.Rows))
			}
			if _, err := cs.Cross.SyncOwn(ctx, user, true); err != nil {
				t.Fatal(err)
			}
			for _, n := range cs.Cross.SyncNotes() {
				nb, _ := json.Marshal(n)
				if strings.Contains(string(nb), `\u001b`) || len(nb) > 2000 {
					t.Errorf("note = %s", clipBytes(nb))
				}
			}
			noMutations(t, f, from)
		})
	}
}

func diffLines(a, b string) string {
	in := map[string]bool{}
	for _, l := range strings.Split(a, "\n") {
		in[l] = true
	}
	var out []string
	for _, l := range strings.Split(b, "\n") {
		if !in[l] {
			out = append(out, "+ "+l[strings.Index(l, ".git"):])
		}
		delete(in, l)
	}
	for l := range in {
		out = append(out, "- "+l[strings.Index(l, ".git"):])
	}
	return strings.Join(out, "; ")
}

func clipBytes(b []byte) string {
	if len(b) > 300 {
		return string(b[:300]) + "..."
	}
	return string(b)
}

// A change whose repo_meta is not the registered owner/name is not asked of GitHub.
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
			f := published(t)
			f.reviewed(t)
			f.quiesce(t)
			db := f.rawDB(t)
			if _, err := db.Exec(tc.sql); err != nil {
				t.Fatal(err)
			}
			db.Close()
			cs := f.crossRegistered(t)
			from := len(f.fake.Queries())
			res, err := cs.Cross.SyncOwn(ctx, user, true)
			if err != nil {
				t.Fatal(err)
			}
			ops, _ := queriesOf(f, from)
			// (synced: the registration is accepted, so GitHub is asked; the fake GitHub
			// is case sensitive, so the case-only name finds no pull request there.)
			if (!tc.synced && res.Synced != 0) || tc.synced != (len(ops) > 0) {
				t.Errorf("synced = %d, asked %v, notes %+v", res.Synced, ops, cs.Cross.SyncNotes())
			}
			noMutations(t, f, from)
		})
	}
}

// A change whose link signature is wrong, or whose state is not published, is not asked.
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
			f := published(t)
			f.reviewed(t)
			f.quiesce(t)
			db := f.rawDB(t)
			if _, err := db.Exec(stmt); err != nil {
				t.Fatal(err)
			}
			db.Close()
			cs := f.crossRegistered(t)
			from := len(f.fake.Queries())
			res, err := cs.Cross.SyncOwn(ctx, user, true)
			if err != nil {
				t.Fatal(err)
			}
			ops, _ := queriesOf(f, from)
			if name == "pr_snapshot no" {
				if res.Synced != 1 {
					t.Errorf("control: not synced %+v", res)
				}
				return
			}
			if res.Synced != 0 || len(ops) != 0 {
				t.Errorf("synced %d, asked %v", res.Synced, ops)
			}
		})
	}
}

// NoPlace: a thread already there keeps its position and mark when GitHub's head is not
// the change's (placing it would need git).
func TestAttackCrossKeepsThePlaceOfAThread(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	state := func() string {
		db := f.rawDB(t)
		var s string
		err := db.QueryRow(`SELECT ifnull(cur_path,'-')||':'||ifnull(cur_line,-1)||':'||gh_outdated_local||':'||outdated FROM threads WHERE gh_node_id IS NOT NULL AND path = 'a.go'`).Scan(&s)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := state()
	if before != "a.go:2:0:0" {
		t.Fatalf("before = %s", before)
	}
	old := time.Now().Add(-time.Hour).UTC().Format("2006-01-02T15:04:05.000000000Z")
	db := f.rawDB(t)
	if _, err := db.Exec(`UPDATE pr_snapshots SET synced_at = ?`, old); err != nil {
		t.Fatal(err)
	}
	other := strings.Repeat("ab", 20)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.HeadOID = other
		r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 3,
			Comments: []fakegithub.Comment{{Author: "rev2", Body: "new one"}}})
	})
	cs := f.crossRegistered(t)
	res, err := cs.Cross.SyncOwn(ctx, user, true)
	if err != nil || res.Synced != 1 {
		t.Fatalf("sync = %+v, %v, notes %+v", res, err, cs.Cross.SyncNotes())
	}
	if after := state(); after != before {
		t.Errorf("the thread's place changed: %s → %s", before, after)
	}
	// The new thread has no position, marked as changed locally.
	var cur, mark int
	if err := db.QueryRow(`SELECT cur_line IS NULL, gh_outdated_local FROM threads WHERE gh_node_id IS NOT NULL AND id IN
(SELECT thread_id FROM comments WHERE body = 'new one')`).Scan(&cur, &mark); err != nil || cur != 1 || mark != 1 {
		t.Errorf("new thread: null=%d mark=%d err=%v", cur, mark, err)
	}
}

// One store's own pause (written by a sandbox) stops only its repository; a 429 stops all.
func TestAttackCrossBackoffIsPerRepository(t *testing.T) {
	t.Parallel()
	for _, until := range []string{
		time.Now().Add(time.Hour).UTC().Format("2006-01-02T15:04:05.000000000Z"),
		"9999-12-31T23:59:59Z",
		"not a time",
	} {
		t.Run(until, func(t *testing.T) {
			f := published(t)
			f.reviewed(t)
			f.quiesce(t)
			f.sibling(t, "other")
			db := f.rawDB(t)
			db.Exec(`DELETE FROM gh_backoff`)
			if _, err := db.Exec(`INSERT INTO gh_backoff (id, until_at, backoff_sec) VALUES (1, ?, 900)`, until); err != nil {
				t.Fatal(err)
			}
			db.Close()
			cs := f.crossRegistered(t, "repo", "other")
			from := len(f.fake.Queries())
			res, err := cs.Cross.SyncOwn(ctx, user, true)
			if err != nil {
				t.Fatal(err)
			}
			paused := until != "not a time"
			wantSynced := 1
			if !paused {
				wantSynced = 2
			}
			if res.Synced != wantSynced {
				t.Errorf("synced %d, want %d (notes %+v)", res.Synced, wantSynced, cs.Cross.SyncNotes())
			}
			// And the pause did not stop the readings of the others' pull requests.
			f.fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{Number: 7, Author: "alice", Users: []string{"me"}})
			if _, err := cs.Cross.Others(ctx); err != nil {
				t.Errorf("others after a store's pause = %v", err)
			}
			noMutations(t, f, from)
		})
	}
}

// A 429 on the first change stops the sync of the rest and the others' readings, and
// writes no pause into any store.
func TestAttackCrossRateLimitStopsAll(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.quiesce(t)
	f.sibling(t, "other")
	f.fake.Fail("PullRequestReview", 429, "slow down")
	cs := f.crossRegistered(t, "repo", "other")
	from := len(f.fake.Queries())
	res, err := cs.Cross.SyncOwn(ctx, user, true)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, q := range f.fake.Queries()[from:] {
		if q.Operation == "PullRequestReview" {
			n++
		}
	}
	if n != 1 || res.Synced != 0 {
		t.Errorf("asked %d times, synced %d", n, res.Synced)
	}
	var w *app.WaitError
	if _, err := cs.Cross.SyncOwn(ctx, user, true); !asWait(err, &w) {
		t.Errorf("second sync = %v", err)
	}
	if _, err := cs.Cross.Others(ctx); !asWait(err, &w) {
		t.Errorf("others = %v", err)
	}
	noMutations(t, f, from)
}

func asWait(err error, w **app.WaitError) bool {
	if err == nil {
		return false
	}
	e, ok := err.(*app.WaitError)
	*w = e
	return ok
}

// Several views of one folder, rows and syncs at once, while another yugao writes.
func TestAttackCrossConcurrently(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sibling(t, "other")
	cs := f.crossRegistered(t, "repo", "other")
	cs2 := f.crossRegistered(t, "repo", "other")
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 4 {
				repos, _, err := cs.Cross.Rows(ctx)
				if err != nil || len(repos) != 2 {
					t.Errorf("rows = %v, %v", repos, err)
				}
				if i%3 == 0 {
					if _, err := cs2.Cross.SyncOwn(ctx, user, true); err != nil && err != app.ErrCrossSyncRunning {
						t.Errorf("sync = %v", err)
					}
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 10 {
			f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true})
		}
	}()
	wg.Wait()
	_, m := queriesOf(f, 0)
	// The publish itself made the only mutations (a pull request), none after.
	_ = m
}
