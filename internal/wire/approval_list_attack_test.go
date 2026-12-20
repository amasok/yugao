package wire

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on `yugao approval list` (openspec/changes/archive/2026-12-14-approval-list design-output.md 5 章):
// nothing written or run, the same judgement as approval show, no path out, and hostile or
// large stores read within bounds.

// listCLI runs `yugao approval list args...` started in dir and returns what it printed.
func listCLI(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := cli.ApprovalListCommand(func(c context.Context) (*app.ApprovalList, error) {
		return OpenApprovalList(c, dir, WithEnv(tenv(t)))
	})
	cmd.SetArgs(args)
	var b bytes.Buffer
	cmd.SetOut(&b)
	cmd.SetErr(&bytes.Buffer{})
	err := cmd.ExecuteContext(ctx)
	return b.String(), err
}

// wrapGit puts, in front of PATH, a git that records its folder and arguments before it
// runs the real one, and a gh that records it was called and fails. It returns the two logs.
func wrapGit(t *testing.T) (gitLog, ghLog string) {
	t.Helper()
	real, err := env.LookPath(tenv(t), "git")
	if err != nil {
		t.Fatal(err)
	}
	dir, logs := t.TempDir(), t.TempDir()
	gitLog, ghLog = filepath.Join(logs, "git.log"), filepath.Join(logs, "gh.log")
	testenv.WriteScript(t, filepath.Join(dir, "git"),
		"#!/bin/sh\nprintf '%s\\t%s\\n' \"$(pwd -P)\" \"$*\" >> '"+gitLog+"'\nexec '"+real+"' \"$@\"\n")
	testenv.WriteScript(t, filepath.Join(dir, "gh"),
		"#!/bin/sh\nprintf 'gh %s\\n' \"$*\" >> '"+ghLog+"'\nexit 1\n")
	setVar(t, "PATH", dir+string(os.PathListSeparator)+tget(t, "PATH"))
	return gitLog, ghLog
}

func realPathOf(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// 1. Nothing is written, no git runs in a registered repository, no gh runs, no store is
// made or moved, and a key that cannot be read does not matter.
func TestAttackListWritesAndRunsNothing(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	// An older store in one registration: it must not be migrated.
	old := lf.others[3]
	oldF := lf.f.sibling(t, "oldstore")
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/old", Path: oldF}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := lf.f.rawDBAt(t, oldF).Exec(`UPDATE repo_meta SET owner='acme', name='old'`); err != nil {
		t.Fatal(err)
	}
	if _, err := lf.f.rawDBAt(t, oldF).Exec(`PRAGMA user_version = 1`); err != nil {
		t.Fatal(err)
	}
	_ = old
	// The key cannot be read: its place is a folder nobody may open.
	key := filepath.Join(xdg.ConfigDir(tenv(t)), "approval.key")
	os.Remove(key)
	if err := os.Mkdir(key, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(key, 0o700) })

	roots := []string{xdg.ConfigDir(tenv(t)), xdg.StateDir(tenv(t)), filepath.Join(lf.f.repo.Dir, ".git"),
		filepath.Join(oldF, ".git")}
	for _, o := range lf.others {
		roots = append(roots, filepath.Join(o, ".git"))
	}
	sums := func() string {
		var b strings.Builder
		for _, r := range roots {
			b.WriteString(r + "\n" + fileSums(t, r) + "\n")
		}
		return b.String()
	}
	before := sums()
	gitLog, ghLog := wrapGit(t)
	outside := realPathOf(t, lf.outside)
	var texts []string
	for _, args := range [][]string{nil, {"--json"}, {"--repo", "octo/hello"}, {"--repo", "acme/old", "--json"}, {"--repo", "acme/empty"}} {
		out, err := listCLI(t, lf.outside, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		texts = append(texts, out)
	}
	if got := sums(); got != before {
		t.Errorf("files changed:\nbefore:\n%s\nafter:\n%s", before, got)
	}
	if _, err := os.Lstat(filepath.Join(lf.others[0], ".git", "yugao")); err == nil {
		t.Error(".git/yugao made in a repository without a store")
	}
	// The older store is told as older, not migrated.
	l, err := listAt(t, lf.outside, "acme/old")
	if err != nil || len(l.Repos) != 1 || l.Repos[0].Status != readmodel.CrossOlder {
		t.Errorf("older store = %+v, %v", l.Repos, err)
	}
	var v int
	db := lf.f.rawDBAt(t, oldF)
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != 1 {
		t.Errorf("user_version = %d, %v", v, err)
	}
	// Only the start folder's rev-parse ran.
	b, _ := os.ReadFile(gitLog)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(b) == 0 {
		t.Fatal("git was never recorded: the wrapper is not in PATH")
	}
	forbid := append([]string{realPathOf(t, lf.f.repo.Dir), realPathOf(t, oldF)}, lf.others...)
	for _, ln := range lines {
		cwd, args, _ := strings.Cut(ln, "\t")
		// Locate also reads the start folder's own config; only the start folder.
		if cwd != outside {
			t.Errorf("git ran: cwd %q args %q", cwd, args)
		}
		for _, p := range forbid {
			if strings.Contains(ln, p) || strings.Contains(ln, ".git/yugao") {
				t.Errorf("git touched a registration: %q", ln)
			}
		}
	}
	if g, err := os.ReadFile(ghLog); err == nil && len(g) > 0 {
		t.Errorf("gh ran: %s", g)
	}
	_ = texts
}

// rawDBAt is another connection to the store of the repository at dir.
func (f *pubFixture) rawDBAt(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, ".git", "yugao", "yugao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// 2. approval show agrees with the list: whatever the list says does not open does not open
// in approval show, with the same first reason.
func TestAttackListMatchesApprovalShow(t *testing.T) {
	t.Parallel()
	const held = `UPDATE outbox SET state='held' WHERE kind='create_pr'`
	const sameHead = `UPDATE changes SET head_oid=(SELECT head_oid FROM pr_snapshots)`
	mineP := `UPDATE changes SET role='mine', state='published', turn='user'`
	mineO := `UPDATE changes SET role='mine', state='open', turn='user'`
	theirs := `UPDATE changes SET role='theirs', state='open', turn='user'`
	scens := map[string][]string{
		"published user":             {mineP},
		"published agent held":       {mineP, `UPDATE changes SET turn='agent'`, held},
		"published failed":           {mineP, `UPDATE outbox SET state='failed' WHERE kind='create_pr'`},
		"published pr closed held":   {mineP, held, `UPDATE pr_snapshots SET state='CLOSED'`},
		"published pr merged held":   {mineP, held, `UPDATE pr_snapshots SET state='MERGED'`},
		"published no snapshot held": {mineP, held, `DELETE FROM pr_snapshots`},
		"published sending":          {mineP, `UPDATE outbox SET state='sending' WHERE kind='create_pr'`},
		"open user":                  {mineO},
		"open agent held":            {mineO, `UPDATE changes SET turn='agent'`, held},
		"open held":                  {mineO, held},
		"open pending":               {mineO, `UPDATE outbox SET state='pending' WHERE kind='create_pr'`},
		"theirs user":                {theirs, sameHead},
		"theirs pushed":              {theirs, `UPDATE changes SET head_oid='deadbeef'`},
		"theirs agent held":          {theirs, sameHead, `UPDATE changes SET turn='agent'`, held},
		"theirs pushed held":         {theirs, held, `UPDATE changes SET head_oid='deadbeef'`},
		"theirs no snapshot held":    {theirs, held, `DELETE FROM pr_snapshots`},
		"theirs pr closed held":      {theirs, sameHead, held, `UPDATE pr_snapshots SET state='CLOSED'`},
	}
	mustBlock := map[string]string{
		"theirs pushed held":         readmodel.ScreenReview,
		"published no snapshot held": readmodel.ScreenRespond,
	}
	var mu sync.Mutex
	blocked := map[string]int{}
	t.Run("scenarios", func(t *testing.T) {
		for name, stmts := range scens {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				lf := newListFixture(t, "octo/hello")
				lf.f.reviewed(t)
				lf.f.sync(t)
				lf.f.quiesce(t)
				db := lf.f.rawDB(t)
				for _, s := range stmts {
					if _, err := db.Exec(s); err != nil {
						t.Fatalf("%s: %v", s, err)
					}
				}
				db.Close()
				l, err := listAt(t, lf.outside, "")
				if err != nil {
					t.Fatal(err)
				}
				show, err := OpenApproval(ctx, lf.f.repo.Dir, WithEnv(tenv(t)))
				if err != nil {
					t.Fatal(err)
				}
				for _, it := range l.Approvals {
					if it.Scope != "octo/hello" {
						continue
					}
					if it.Opens != (it.State == readmodel.ApprovalAwaiting) || it.Opens != (len(it.WhyNot) == 0) || it.CheckedGit {
						t.Errorf("item = %+v", it)
					}
					a, err := show.Show(ctx, it.ChangeID)
					if err != nil {
						t.Logf("%s: approval show: %v", it.ID, err)
						continue
					}
					var sc *readmodel.ApprovalScreen
					for i := range a.Screens {
						if a.Screens[i].Kind == it.Kind {
							sc = &a.Screens[i]
						}
					}
					if sc == nil {
						// The list shows a screen approval show does not offer.
						t.Errorf("%s: list has the screen, show has %d screens", it.ID, len(a.Screens))
						continue
					}
					if it.Opens {
						continue
					}
					mu.Lock()
					blocked[it.Kind]++
					mu.Unlock()
					if sc.Opens || len(sc.WhyNot) == 0 || sc.WhyNot[0] != it.WhyNot[0] {
						t.Errorf("%s: list %q, show opens=%v %q", it.ID, it.WhyNot, sc.Opens, sc.WhyNot)
					}
				}
				// What must not open does not open in the list either.
				if k, ok := mustBlock[name]; ok {
					found := false
					for _, it := range l.Approvals {
						found = found || (it.Scope == "octo/hello" && it.Kind == k && !it.Opens)
					}
					if !found {
						t.Errorf("the list has no %s that does not open: %+v", k, l.Approvals)
					}
				}
			})
		}
	})
	for _, k := range []string{readmodel.ScreenPublish, readmodel.ScreenRespond, readmodel.ScreenMerge, readmodel.ScreenReview} {
		if blocked[k] == 0 {
			t.Errorf("no scenario had a %s that does not open: the check was empty", k)
		}
	}
}

// forbiddenIn lists the strings of a registration that an output must never show.
func forbiddenIn(t *testing.T, lf listFixture, more ...string) []string {
	t.Helper()
	out := []string{tget(t, "HOME"), xdg.ConfigDir(tenv(t)), xdg.StateDir(tenv(t)), lf.f.repo.Dir, realPathOf(t, lf.f.repo.Dir),
		lf.outside, ".git/yugao", "yugao.db", "dup1", "dup2", "plain"}
	// t.TempDir names its folders 001, 002, ...: so short a name also turns up in a
	// timestamp's fraction (#127). The full paths above already cover it.
	if parent := filepath.Base(filepath.Dir(lf.f.repo.Dir)); len(parent) > 3 {
		out = append(out, parent)
	}
	out = append(out, lf.others...)
	return append(out, more...)
}

func unsafeRune(r rune) bool {
	return unicode.Is(unicode.Cc, r) && r != '\n' || unicode.Is(unicode.Cf, r) || r == 0x2028 || r == 0x2029
}

// 3. No path, home or folder name goes out, in JSON or text, from outside or inside, even
// with folders whose names hold newlines and escapes and a store nobody may read.
func TestAttackListShowsNoPath(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	base := filepath.Dir(lf.outside)
	evil := filepath.Join(base, "ev\nil\x1b[31mdir\u202e")
	mkRepo(t, evil)
	perm := lf.f.sibling(t, "perm-secret-dir")
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	for _, e := range []workspace.Entry{{GitHub: "acme/evil", Path: evil}, {GitHub: "acme/perm", Path: perm}} {
		if err := reg.Add(e, false); err != nil {
			t.Logf("registering %q: %v", e.Path, err)
		}
	}
	if _, err := lf.f.rawDBAt(t, perm).Exec(`UPDATE repo_meta SET owner='acme', name='perm'`); err != nil {
		t.Fatal(err)
	}
	dbfile := filepath.Join(perm, ".git", "yugao", "yugao.db")
	if err := os.Chmod(dbfile, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dbfile, 0o600) })
	bad := forbiddenIn(t, lf, perm, evil, "perm-secret-dir", "ev\nil", "\x1b[31mdir")
	for _, dir := range []string{lf.outside, lf.f.repo.Dir} {
		for _, args := range [][]string{nil, {"--json"}} {
			out, err := listCLI(t, dir, args...)
			if err != nil {
				t.Fatalf("%v: %v", args, err)
			}
			for _, s := range bad {
				if s != "" && strings.Contains(out, s) {
					t.Errorf("dir %s %v shows %q:\n%s", filepath.Base(dir), args, s, out)
				}
			}
			for _, r := range out {
				if unsafeRune(r) {
					t.Errorf("%v shows %U", args, r)
					break
				}
			}
			if strings.Contains(out, "\r") {
				t.Errorf("%v shows CR", args)
			}
		}
	}
	l, _ := listAt(t, lf.outside, "")
	if r, ok := repoRow(l, "acme/perm"); !ok || r.Status == readmodel.CrossOK {
		t.Errorf("unreadable store = %+v (%v)", r, ok)
	}
	// --repo with a hostile name is refused without echoing a path.
	for _, repo := range []string{"a\nb", "\x1b]0;x\x07", strings.Repeat("x", 5000), lf.f.repo.Dir + "/../x"} {
		_, err := listCLI(t, lf.outside, "--repo", repo)
		if err == nil {
			t.Errorf("--repo %q accepted", repo)
			continue
		}
		if strings.Contains(err.Error(), lf.f.repo.Dir) || strings.Contains(err.Error(), "\x1b") {
			t.Errorf("--repo %q: %v", repo, err)
		}
	}
}

// insertChanges adds n live changes of mine, the user's turn, with a hostile title and
// created_by, to the store at db.
func insertChanges(t *testing.T, db *sql.DB, from, n int, state, title, by string) {
	t.Helper()
	_, err := db.Exec(fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT %d UNION ALL SELECT i+1 FROM n WHERE i < %d)
INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title, body, created_by, created_at, updated_at)
SELECT 'chg_01J'||printf('%%023d', i), 'mine', 'main', 'feat/n'||i, 'o', 'o', 'h'||i, 'user', 1, ?1, ?2, '', ?3,
  strftime('%%Y-%%m-%%dT%%H:%%M:%%fZ', 'now', '-'||i||' seconds'), strftime('%%Y-%%m-%%dT%%H:%%M:%%fZ', 'now') FROM n`, from, from+n-1),
		state, title, by)
	if err != nil {
		t.Fatal(err)
	}
}

func hostileTitle() string {
	return "\x1b[31m\u202e\u2066red\r\n\x07\u200b" + strings.Repeat("あ", 4096)
}

func hostileBy() string { return "agent:\x1b]0;x\x07\u202e" + strings.Repeat("b", 1024) }

func checkSafe(t *testing.T, what, s string, max int) {
	t.Helper()
	for _, r := range s {
		if unsafeRune(r) {
			t.Errorf("%s has %U", what, r)
			return
		}
	}
	if n := utf8.RuneCountInString(s); n > max {
		t.Errorf("%s has %d chars (max %d)", what, n, max)
	}
}

// 4. Hostile, many: titles and names are washed and cut, 300 changes in a store are
// bounded (more = 100), and three such stores stay within the output bound.
func TestAttackListDistrustsTheStore(t *testing.T) {
	t.Parallel()
	distrustStores(t, 300)
}

// distrustStores fills three registered stores with per live changes each (hostile titles
// and names) and checks what the list shows of them.
func distrustStores(t *testing.T, per int) {
	t.Helper()
	lf := newListFixture(t, "octo/hello")
	dirs := map[string]string{"octo/hello": lf.f.repo.Dir}
	for _, n := range []string{"s2", "s3"} {
		d := lf.f.sibling(t, n)
		dirs["acme/"+n] = d
		if _, err := lf.f.rawDBAt(t, d).Exec(`UPDATE repo_meta SET owner='acme', name='` + n + `'`); err != nil {
			t.Fatal(err)
		}
		reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
		if err := reg.Add(workspace.Entry{GitHub: "acme/" + n, Path: d}, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range dirs {
		db := lf.f.rawDBAt(t, d)
		var live int
		if err := db.QueryRow(`SELECT count(*) FROM changes WHERE state IN ('open','published')`).Scan(&live); err != nil {
			t.Fatal(err)
		}
		insertChanges(t, db, 1, per-live, "open", hostileTitle(), hostileBy())
		db.Close()
	}
	start := time.Now()
	out, err := listCLI(t, lf.outside, "--json")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("3 stores of %d changes: %v", per, time.Since(start))
	if len(out) > readmodel.MaxApprovalOutput {
		t.Errorf("output is %d bytes", len(out))
	}
	var l readmodel.ApprovalList
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"octo/hello", "acme/s2", "acme/s3"} {
		r, ok := repoRow(l, scope)
		if !ok || r.Status != readmodel.CrossOK || r.More != max(per-200, 0) {
			t.Errorf("%s = %+v", scope, r)
		}
	}
	for _, it := range l.Approvals {
		checkSafe(t, "summary", string(it.Summary), 64)
		checkSafe(t, "created_by", string(it.CreatedBy), 70)
		for _, w := range it.WhyNot {
			checkSafe(t, "why_not", string(w), 260)
		}
	}
	if len(l.Approvals) == 0 {
		t.Error("nothing listed")
	}
	text, err := listCLI(t, lf.outside)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range text {
		if unsafeRune(r) {
			t.Errorf("text shows %U", r)
			break
		}
	}
	// Inside one of the repositories: 200 read, the rest counted.
	in, err := listCLI(t, lf.f.repo.Dir, "--json")
	if err != nil {
		t.Fatal(err)
	}
	var li readmodel.ApprovalList
	err = json.Unmarshal([]byte(in), &li)
	// The bound of 200 is of changes: a published change is two items (respond_pr and
	// merge_pr), so the items may be more than 200.
	changes := map[string]bool{}
	for _, it := range li.Approvals {
		changes[it.ChangeID] = true
	}
	if err != nil || len(li.Repos) != 1 || li.Repos[0].More != max(per-200, 0) || len(changes) != min(per, 200) {
		t.Errorf("inside = %d approvals of %d changes, repos %+v, %v", len(li.Approvals), len(changes), li.Repos, err)
	}
}

// 4b. A long store (100000 closed changes, bodies of 1 MiB) is read within the store's
// deadline (2 seconds; raceSlow times that under -race), or told as unreadable.
func TestAttackListLongStoreIsBounded(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	db := lf.f.rawDB(t)
	if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1000 UNION ALL SELECT i+1 FROM n WHERE i < 100999)
INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title, body, created_by, created_at, updated_at)
SELECT 'chg_01J'||printf('%023d', i), 'mine', 'main', 'feat/c'||i, 'o', 'o', 'h', 'user', 1, 'closed', 't', '', 'agent:cli', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z' FROM n`); err != nil {
		t.Fatal(err)
	}
	insertChanges(t, db, 200000, 20, "open", "", "agent:cli")
	if _, err := db.Exec(`UPDATE changes SET body = printf('%.*c', 1048000, 'x') WHERE id LIKE 'chg_01J0000000000000002%'`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	start := time.Now()
	l, err := listAt(t, lf.outside, "")
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := repoRow(l, "octo/hello")
	if r.Status != readmodel.CrossOK && r.Status != readmodel.CrossUnreadable {
		t.Errorf("octo/hello = %+v", r)
	}
	// The store's own deadline is 2 seconds (raceSlow times that under -race,
	// store.SlowForTests in wire_test.go's init); the 4 more are the other registrations and slack.
	if took > store.CrossTimeout*raceSlow+4*time.Second {
		t.Errorf("took %v", took)
	}
	t.Logf("took %v, status %s, %d approvals", took, r.Status, len(l.Approvals))
	for _, it := range l.Approvals {
		checkSafe(t, "summary", string(it.Summary), 64)
	}
}

// 5. created_at is the hand-off status shows for the same row.
func TestAttackListCreatedAtIsStatusHandedOffAt(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	db := lf.f.rawDB(t)
	handed := time.Date(2026, 12, 1, 3, 4, 5, 0, time.UTC).Format(time.RFC3339Nano)
	if _, err := db.Exec(`UPDATE changes SET role='mine', state='open', turn='user'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM rounds`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO rounds (change_id, number, handed_off_at, handed_off_oid) SELECT id, 1, ?, 'o' FROM changes`, handed); err != nil {
		t.Fatal(err)
	}
	db.Close()
	l, err := listAt(t, lf.outside, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := OpenStatus(ctx, lf.outside, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]readmodel.CrossRow{}
	for _, r := range s.Repos {
		for _, row := range r.Rows {
			rows[row.ChangeID] = row
		}
	}
	n := 0
	for _, it := range l.Approvals {
		if it.Scope != "octo/hello" {
			continue
		}
		row, ok := rows[it.ChangeID]
		if !ok {
			t.Errorf("%s: no status row", it.ChangeID)
			continue
		}
		n++
		if row.HandedOffAt.IsZero() || !it.CreatedAt.Equal(row.HandedOffAt) {
			t.Errorf("%s: created_at %v, status handed_off_at %v", it.ChangeID, it.CreatedAt, row.HandedOffAt)
		}
	}
	if n == 0 {
		t.Error("no item to compare")
	}
}
