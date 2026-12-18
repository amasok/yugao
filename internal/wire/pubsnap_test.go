package wire

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The pubFixtures' states built once and copied (Issue #149). Building one runs git a few
// dozen times (the commits, yugao's reads, the push): hundreds of tests build the same
// state, and starting those processes was most of the package's time. The first test that
// asks for a stage (newPubFixture's "new", published's "published", approved's
// "approved", fixed's "fixed", newTheirs' "theirs") builds it as before and takes it; a
// copy of its files (the repository with its store, its WAL written back first, the bare
// repository, the test's home and XDG folders with the approval key, the state folder,
// the build's clones of the bare repository (pubFixture.clones: their origin kept as a
// placeholder the copy puts its own bare repository in, their reflogs not kept)) and of
// its fake GitHub's state (fakegithub's Clone) is kept in testguard's private directory,
// with what the build gave besides the fixture (pubFromWith). Each
// later test gets its own copy of these: nothing is shared between two tests, and a copy
// is the same state as the one the build left, opened again (another process's Open).
//
// A stage is copied only into the environment it was built in: the same variables (but
// the folders, which are the test's own) and the same default language (pubSnapKey), with
// the test's folders still empty (a test that wrote a setting before asking builds its
// own). A build whose files name its own folders (which a copy elsewhere would get wrong)
// is not kept, and every test builds its own then.

// pubDirVars are the variables that name a test's own folders (testenv.Vars).
var pubDirVars = []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"}

// pubSnap is a stage's state kept for the copies.
type pubSnap struct {
	dir    string             // repo/, remote.git/, env/<var>/, state/, clones/<name>/
	fake   *fakegithub.Server // a copy of the build's fake GitHub, asked by no one
	change string
	clones []string // the names of the build's clones (pubFixture.clones)
	extra  any      // what the build gave besides the fixture (pubFromWith's T)
}

type pubSnapOnce struct {
	once sync.Once
	snap *pubSnap // nil: none (the build failed, or it could not be kept)
}

var (
	pubSnapsMu sync.Mutex
	pubSnaps   = map[string]*pubSnapOnce{}
)

// pubFrom is a copy of the stage built by build, or build's own fixture for the test that
// builds it, or one built for t alone when t's environment is not one a stage is kept for.
func pubFrom(t *testing.T, stage string, build func(*testing.T) *pubFixture) *pubFixture {
	t.Helper()
	f, _ := pubFromWith(t, stage, func(t *testing.T) (*pubFixture, struct{}) { return build(t), struct{}{} })
	return f
}

// pubFromWith is pubFrom for a build that gives more than the fixture (a thread, a commit):
// a copy gets what the build gave. extra is kept as it is, and shared by the copies: a test
// does not change it.
func pubFromWith[T any](t *testing.T, stage string, build func(*testing.T) (*pubFixture, T)) (*pubFixture, T) {
	t.Helper()
	key, ok := pubSnapKey(t, stage)
	if !ok {
		return build(t)
	}
	pubSnapsMu.Lock()
	o := pubSnaps[key]
	if o == nil {
		o = &pubSnapOnce{}
		pubSnaps[key] = o
	}
	pubSnapsMu.Unlock()
	var built *pubFixture
	var extra T
	o.once.Do(func() {
		built, extra = build(t)
		o.snap = keepPub(t, built, extra)
	})
	switch {
	case built != nil:
		return built, extra
	case o.snap == nil:
		return build(t)
	}
	return o.snap.copyFor(t), o.snap.extra.(T)
}

// pubSnapKey is what a stage is kept for: the stage, the default language, and t's
// variables but its folders. ok is false when there is nowhere to keep it, or when one of
// t's folders is not empty.
func pubSnapKey(t *testing.T, stage string) (key string, ok bool) {
	t.Helper()
	if testguard.Dir() == "" {
		return "", false
	}
	vars := varsOf(t)
	vars.mu.Lock()
	m := make(map[string]string, len(vars.m))
	for k, v := range vars.m {
		m[k] = v
	}
	vars.mu.Unlock()
	for _, k := range pubDirVars {
		if es, err := os.ReadDir(m[k]); err != nil || len(es) != 0 {
			return "", false
		}
		delete(m, k)
	}
	kv := []string{"stage=" + stage, fmt.Sprintf("lang=%d", i18n.Default())}
	for k, v := range m {
		kv = append(kv, k+"="+v)
	}
	sort.Strings(kv)
	return strings.Join(kv, "\x00"), true
}

// keepPub keeps a copy of f's state, or returns nil (and says why) when it cannot. f's
// services are closed for the copy (the store's WAL is written back) and opened again.
func keepPub(t *testing.T, f *pubFixture, extra any) *pubSnap {
	t.Helper()
	db := f.s.store.Path()
	if err := f.s.Close(); err != nil {
		t.Fatal(err)
	}
	defer func() { f.s = f.open(t) }()
	// The services an earlier step opened (a sync's new process) are still open: what is in
	// the WAL goes into the database first.
	if err := checkpoint(db); err != nil {
		t.Logf("pubsnap: %v", err)
		return nil
	}
	dir, err := os.MkdirTemp(testguard.Dir(), "pubsnap-")
	if err != nil {
		t.Logf("pubsnap: %v", err)
		return nil
	}
	own := []string{f.repo.Dir, filepath.Dir(f.repo.Dir), f.bare, filepath.Dir(f.bare), f.stateDir}
	copies := [][2]string{{f.repo.Dir, filepath.Join(dir, "repo")}, {f.bare, filepath.Join(dir, "remote.git")}}
	if _, err := os.Lstat(f.stateDir); err == nil {
		copies = append(copies, [2]string{f.stateDir, filepath.Join(dir, "state")})
	}
	if err := os.Mkdir(filepath.Join(dir, "env"), 0o700); err != nil {
		t.Logf("pubsnap: %v", err)
		return nil
	}
	for _, k := range pubDirVars {
		own = append(own, tget(t, k))
		copies = append(copies, [2]string{tget(t, k), filepath.Join(dir, "env", k)})
	}
	var clones []string
	if len(f.clones) > 0 {
		if err := os.Mkdir(filepath.Join(dir, "clones"), 0o700); err != nil {
			t.Logf("pubsnap: %v", err)
			return nil
		}
	}
	for name, p := range f.clones {
		clones = append(clones, name)
		own = append(own, p, filepath.Dir(p))
		copies = append(copies, [2]string{p, filepath.Join(dir, "clones", name)})
	}
	for _, c := range copies {
		if err := gitfixture.CopyTree(c[0], c[1]); err != nil {
			t.Logf("pubsnap: copy %s: %v", c[0], err)
			return nil
		}
	}
	// A clone's origin and its reflogs name the build's bare repository: the origin is
	// kept as a placeholder the copy puts its own bare repository in, the reflogs not.
	for _, name := range clones {
		cl := filepath.Join(dir, "clones", name)
		if out, err := exec.Command("git", "-C", cl, "config", "remote.origin.url", pubSnapBare).CombinedOutput(); err != nil {
			t.Logf("pubsnap: %v %s", err, out)
			return nil
		}
		if err := os.RemoveAll(filepath.Join(cl, ".git", "logs")); err != nil {
			t.Logf("pubsnap: %v", err)
			return nil
		}
	}
	if err := namesNone(dir, own); err != nil {
		t.Logf("pubsnap: not kept: %v", err)
		return nil
	}
	fake, _, err := f.fake.Clone(t)
	if err != nil {
		t.Logf("pubsnap: %v", err)
		return nil
	}
	return &pubSnap{dir: dir, fake: fake, change: f.change, clones: clones, extra: extra}
}

// pubSnapBare is a kept clone's origin, for the copy's bare repository.
const pubSnapBare = "yugao-pubsnap-bare"

// checkpoint writes the WAL of the database at path back into it.
func checkpoint(path string) error {
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return err
	}
	defer db.Close()
	var busy, logged, done int
	if err := db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logged, &done); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("the WAL is busy")
	}
	return nil
}

// namesNone fails when a file under dir has one of paths (or its real path) in it.
func namesNone(dir string, paths []string) error {
	var needles [][]byte
	for _, p := range paths {
		needles = append(needles, []byte(p))
		if r, err := filepath.EvalSymlinks(p); err == nil && r != p {
			needles = append(needles, []byte(r))
		}
	}
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, n := range needles {
			if bytes.Contains(b, n) {
				return errors.New(p + " names " + string(n))
			}
		}
		return nil
	})
}

// Both stages are kept (no file of theirs names the build's folders), and a copy is the
// state a build gives: the same commits here and on the remote, the same rows of the
// outbox, the same pull requests on GitHub, the change where it was; and it is the test's
// own (its folders, its fake GitHub), apart from the build's and from another copy's.
// (Parallel subtests of one test share its folders (varsOf) once it has some: each takes
// its own with setVar before asking for a fixture, as ownDirs does here, or two copies
// would be written into the same folders.)
func TestPubSnapshotsAreCopies(t *testing.T) {
	t.Parallel()
	for _, st := range []struct {
		stage string
		build func(*testing.T) (*pubFixture, any)
		get   func(*testing.T) (*pubFixture, any)
		// sameOIDs: two builds make the same commits. fixed's fix names its thread, whose
		// id is new in each build; the author's commit of theirs has the time it was made.
		sameOIDs bool
	}{
		{"new", only(buildPubFixture), only(newPubFixture), true},
		{"published", only(buildPublished), only(published), true},
		{"approved", only(buildApproved), only(approved), true},
		{"fixed", func(t *testing.T) (*pubFixture, any) { return buildFixed(t) }, func(t *testing.T) (*pubFixture, any) {
			f, line, fix := fixed(t)
			return f, fixedExtra{line: line, fix: fix}
		}, false},
		{"theirs", func(t *testing.T) (*pubFixture, any) { return buildTheirs(t) }, func(t *testing.T) (*pubFixture, any) {
			w := newTheirs(t)
			if w.other == "" || w.other != w.clones["other"] {
				t.Fatalf("other = %q, clones %v", w.other, w.clones)
			}
			return w.pubFixture, w.head
		}, false},
	} {
		t.Run(st.stage, func(t *testing.T) {
			fresh, freshExtra := st.build(t)
			// A subtest has its parent's folders: each takes empty ones of its own, as a
			// test of its own has.
			ownDirs := func(t *testing.T) {
				for _, k := range pubDirVars {
					setVar(t, k, t.TempDir())
				}
			}
			t.Run("copies", func(t *testing.T) {
				ownDirs(t)
				a, aExtra := st.get(t)
				t.Run("another", func(t *testing.T) {
					ownDirs(t)
					key, ok := pubSnapKey(t, st.stage)
					b, bExtra := st.get(t)
					pubSnapsMu.Lock()
					o := pubSnaps[key]
					pubSnapsMu.Unlock()
					if !ok || o == nil || o.snap == nil {
						t.Fatalf("stage %s was not kept", st.stage)
					}
					checkPubKept(t, o.snap, fresh, freshExtra, st.sameOIDs, map[*pubFixture]any{a: aExtra, b: bExtra})
					checkPubCopies(t, o.snap, fresh, a, b)
					t.Run("after", func(t *testing.T) {
						ownDirs(t)
						c, _ := st.get(t)
						if c.repo.OID("feat/x") != o.snap.oid("repo", "feat/x") || len(c.pulls.List()) != len(fresh.pulls.List()) {
							t.Error("a copy's commit or pull request reached the kept state")
						}
					})
				})
			})
		})
	}
}

// only is a stage's fixture with nothing more.
func only(get func(*testing.T) *pubFixture) func(*testing.T) (*pubFixture, any) {
	return func(t *testing.T) (*pubFixture, any) { return get(t), nil }
}

// checkPubKept checks that each of copies is the state the build left (s): the rows of its
// store are the kept store's, row for row; and that it is a build's state (fresh, built
// apart): the same number of rows in each table, the same refs and git settings here, on
// the remote and in the clones, and the same of what the build gave besides.
func checkPubKept(t *testing.T, s *pubSnap, fresh *pubFixture, freshExtra any, sameOIDs bool, copies map[*pubFixture]any) {
	t.Helper()
	one := fresh
	for f := range copies {
		one = f
	}
	rel, err := filepath.Rel(realPath(t, one.repo.Dir), realPath(t, one.s.store.Path()))
	if err != nil {
		t.Fatal(err)
	}
	// The kept store is read from a copy of it: opening it where it is would write there.
	keptDir := filepath.Join(t.TempDir(), "kept")
	if err := gitfixture.CopyTree(filepath.Join(s.dir, "repo", filepath.Dir(rel)), keptDir); err != nil {
		t.Fatal(err)
	}
	kept := dbRows(t, filepath.Join(keptDir, filepath.Base(rel)))
	if len(kept) == 0 {
		t.Fatal("the kept store has no rows")
	}
	freshRows := dbRows(t, fresh.s.store.Path())
	for f, x := range copies {
		rows := dbRows(t, f.s.store.Path())
		if !equalRows(rows, kept) {
			t.Errorf("the store's rows are not the kept ones:\n%v\nwant\n%v", rows, kept)
		}
		for table := range freshRows {
			if len(rows[table]) != len(freshRows[table]) {
				t.Errorf("%s has %d rows, a build %d", table, len(rows[table]), len(freshRows[table]))
			}
		}
		// The repository, the remote and the clones: the kept ones' refs and settings, and
		// a build's (with its commits when two builds make the same).
		dirs := [][3]string{{f.repo.Dir, filepath.Join(s.dir, "repo"), fresh.repo.Dir}, {f.bare, filepath.Join(s.dir, "remote.git"), fresh.bare}}
		if len(f.clones) != len(fresh.clones) {
			t.Errorf("clones %v, want %v", f.clones, fresh.clones)
		}
		for name, p := range fresh.clones {
			dirs = append(dirs, [3]string{f.clones[name], filepath.Join(s.dir, "clones", name), p})
			// gitState names the kept placeholder BARE too: the copy's origin is its own
			// bare repository.
			if got := gitRun(t, f.clones[name], "config", "remote.origin.url"); got != f.bare {
				t.Errorf("clone %s's origin = %q, want %q", name, got, f.bare)
			}
		}
		for _, d := range dirs {
			got := gitState(t, d[0], f.bare)
			if kept := gitState(t, d[1], ""); got != kept {
				t.Errorf("%s:\n%s\nwant (kept)\n%s", d[0], got, kept)
			}
			want := gitState(t, d[2], fresh.bare)
			if !sameOIDs {
				got, want = oidRe.ReplaceAllString(got, "OID"), oidRe.ReplaceAllString(want, "OID")
			}
			if got != want {
				t.Errorf("%s:\n%s\nwant (a build)\n%s", d[0], got, want)
			}
		}
		switch x := x.(type) {
		case fixedExtra:
			if want := s.extra.(fixedExtra); x.fix != want.fix || x.line.ID != want.line.ID || x.fix != f.repo.OID("feat/x") {
				t.Errorf("fixed gave %s %s, want %s %s (feat/x %s)", x.fix, x.line.ID, want.fix, want.line.ID, f.repo.OID("feat/x"))
			}
			if x.line.ID == "" || f.lineThread(t).ID != x.line.ID || freshExtra.(fixedExtra).line.ID == "" {
				t.Errorf("line thread %q, the store's %q", x.line.ID, f.lineThread(t).ID)
			}
		case string:
			if x != s.extra.(string) || x != gitRun(t, f.clones["other"], "rev-parse", "HEAD") ||
				x != oidIn(filepath.Join(f.bare), "refs/pull/2/head") || freshExtra.(string) == "" {
				t.Errorf("head = %s, want %s", x, s.extra)
			}
		case nil:
		default:
			t.Fatalf("extra %T", x)
		}
	}
}

func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// dbRows is each table's rows of the store at path, each row as text, sorted.
func dbRows(t *testing.T, path string) map[string][]string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var tables []string
	rs, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	for rs.Next() {
		var n string
		if err := rs.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	if err := rs.Close(); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, table := range tables {
		rs, err := db.Query(`SELECT * FROM "` + table + `"`)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rs.Columns()
		for rs.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rs.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			var row []string
			for i, v := range vals {
				if b, ok := v.([]byte); ok {
					v = fmt.Sprintf("%x", b)
				}
				row = append(row, fmt.Sprintf("%s=%v", cols[i], v))
			}
			out[table] = append(out[table], strings.Join(row, " "))
		}
		if err := rs.Close(); err != nil {
			t.Fatal(err)
		}
		sort.Strings(out[table])
		if out[table] == nil {
			out[table] = []string{}
		}
	}
	return out
}

func equalRows(a, b map[string][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		w, ok := b[k]
		if !ok || strings.Join(v, "\n") != strings.Join(w, "\n") {
			return false
		}
	}
	return true
}

// gitState is the refs, HEAD and the settings of the repository at dir, with bare (its
// remote's folder, a test's own; "" for none) and a kept clone's placeholder named BARE.
// It only reads: it is run on the kept state too.
func gitState(t *testing.T, dir, bare string) string {
	t.Helper()
	out := gitRun(t, "", "--git-dir", gitDirOf(dir), "for-each-ref", "--format=%(refname) %(objectname)") + "\n" +
		gitRun(t, "", "--git-dir", gitDirOf(dir), "symbolic-ref", "HEAD") + "\n" +
		gitRun(t, "", "--git-dir", gitDirOf(dir), "config", "--local", "--list")
	names := []string{pubSnapBare}
	if bare != "" {
		names = append(names, bare, realPath(t, bare))
	}
	for _, b := range names {
		out = strings.ReplaceAll(out, b, "BARE")
	}
	return out
}

var oidRe = regexp.MustCompile(`\b[0-9a-f]{40}\b`)

// oid is what ref is in the kept repository (repo or remote.git), or "".
func (s *pubSnap) oid(repo, ref string) string {
	return oidIn(gitDirOf(filepath.Join(s.dir, repo)), ref)
}

// oidIn is what ref is in the git folder dir, or "".
func oidIn(dir, ref string) string {
	out, err := exec.Command("git", "--git-dir", dir, "rev-parse", "-q", "--verify", ref+"^{commit}").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// gitDirOf is dir's git folder: dir itself when it is bare.
func gitDirOf(dir string) string {
	if fi, err := os.Stat(filepath.Join(dir, ".git")); err == nil && fi.IsDir() {
		return filepath.Join(dir, ".git")
	}
	return dir
}

// checkPubCopies checks a and b against fresh, and then that a commit and a pull request
// of a's do not reach b.
func checkPubCopies(t *testing.T, s *pubSnap, fresh, a, b *pubFixture) {
	t.Helper()
	if a.repo.Dir == b.repo.Dir || a.bare == b.bare || a.fake.URL == b.fake.URL || a.pulls == b.pulls {
		t.Fatal("two copies share their folders or their fake GitHub")
	}
	for _, f := range []*pubFixture{a, b} {
		for _, ref := range []string{"main", "feat/x", "origin/main"} {
			if want := s.oid("repo", ref); f.repo.OID(ref) != want {
				t.Errorf("%s = %s, want %s", ref, f.repo.OID(ref), want)
			}
		}
		got, _ := f.remoteOID("feat/x")
		if want := s.oid("remote.git", "refs/heads/feat/x"); got != want {
			t.Errorf("remote feat/x = %q, want %q", got, want)
		}
		if f.states(t) != fresh.states(t) || len(f.pulls.List()) != len(fresh.pulls.List()) ||
			len(f.fake.Queries()) != len(fresh.fake.Queries()) {
			t.Errorf("ops %s, %d pulls, %d queries; want %s, %d, %d", f.states(t), len(f.pulls.List()),
				len(f.fake.Queries()), fresh.states(t), len(fresh.pulls.List()), len(fresh.fake.Queries()))
		}
		if !reflect.DeepEqual(f.changeState(t), fresh.changeState(t)) {
			t.Errorf("change = %+v, want %+v", f.changeState(t), fresh.changeState(t))
		}
		if out := f.repo.Git("status", "--porcelain"); out != "" {
			t.Errorf("status = %q", out)
		}
	}
	// What one copy does reaches neither the other nor the kept state.
	a.repo.Write("a.go", "changed\n")
	a.repo.Commit("more")
	a.pulls.Add(fakegithub.PR{Head: "other", Base: "main"})
	if b.repo.OID("feat/x") == a.repo.OID("feat/x") || len(b.pulls.List()) == len(a.pulls.List()) {
		t.Error("a copy's commit or pull request reached the other")
	}
}

// copyFor is a copy of the stage for t, in t's own folders, opened.
func (s *pubSnap) copyFor(t *testing.T) *pubFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &pubFixture{bare: filepath.Join(t.TempDir(), "remote.git"), stateDir: filepath.Join(t.TempDir(), "yugao"), change: s.change}
	copies := [][2]string{{"repo", filepath.Join(root, "repo")}, {"remote.git", f.bare}}
	if _, err := os.Lstat(filepath.Join(s.dir, "state")); err == nil {
		copies = append(copies, [2]string{"state", f.stateDir})
	}
	for _, k := range pubDirVars {
		es, err := os.ReadDir(filepath.Join(s.dir, "env", k))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			copies = append(copies, [2]string{filepath.Join("env", k, e.Name()), filepath.Join(tget(t, k), e.Name())})
		}
	}
	if len(s.clones) > 0 {
		f.clones = map[string]string{}
	}
	for _, name := range s.clones {
		f.clones[name] = filepath.Join(t.TempDir(), name)
		copies = append(copies, [2]string{filepath.Join("clones", name), f.clones[name]})
	}
	for _, c := range copies {
		if err := gitfixture.CopyTree(filepath.Join(s.dir, c[0]), c[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range f.clones {
		cfg := filepath.Join(p, ".git", "config")
		b, err := os.ReadFile(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfg, bytes.Replace(b, []byte("url = "+pubSnapBare+"\n"), []byte("url = "+f.bare+"\n"), 1), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f.repo = gitfixture.At(t, filepath.Join(root, "repo"))
	// The index has the build's file times and inode numbers (gitfixture.New).
	f.repo.Git("update-index", "-q", "--refresh")
	gitrepo.RedirectRepoForTests(t, f.repo.Dir, originURL, f.bare)
	if f.fake, f.pulls, err = s.fake.Clone(t); err != nil {
		t.Fatal(err)
	}
	f.pulls.Branches(func(head string) bool { _, ok := f.remoteOID(head); return ok })
	f.s = f.open(t)
	return f
}
