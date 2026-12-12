package wire

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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
// asks for a stage (newPubFixture's "new", published's "published") builds it as before
// and takes it; a copy of its files (the repository with its store, the bare repository,
// the test's home and XDG folders with the approval key, the state folder) and of its
// fake GitHub's state (fakegithub's Clone) is kept in testguard's private directory. Each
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
	dir    string             // repo/, remote.git/, env/<var>/, state/
	fake   *fakegithub.Server // a copy of the build's fake GitHub, asked by no one
	change string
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
	o.once.Do(func() {
		built = build(t)
		o.snap = keepPub(t, built)
	})
	switch {
	case built != nil:
		return built
	case o.snap == nil:
		return build(t)
	}
	return o.snap.copyFor(t)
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
func keepPub(t *testing.T, f *pubFixture) *pubSnap {
	t.Helper()
	if err := f.s.Close(); err != nil {
		t.Fatal(err)
	}
	defer func() { f.s = f.open(t) }()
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
	for _, c := range copies {
		if err := gitfixture.CopyTree(c[0], c[1]); err != nil {
			t.Logf("pubsnap: copy %s: %v", c[0], err)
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
	return &pubSnap{dir: dir, fake: fake, change: f.change}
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
		build func(*testing.T) *pubFixture
		get   func(*testing.T) *pubFixture
	}{{"new", buildPubFixture, newPubFixture}, {"published", buildPublished, published}} {
		t.Run(st.stage, func(t *testing.T) {
			fresh := st.build(t)
			// A subtest has its parent's folders: each takes empty ones of its own, as a
			// test of its own has.
			ownDirs := func(t *testing.T) {
				for _, k := range pubDirVars {
					setVar(t, k, t.TempDir())
				}
			}
			t.Run("copies", func(t *testing.T) {
				ownDirs(t)
				a := st.get(t)
				t.Run("another", func(t *testing.T) {
					ownDirs(t)
					key, ok := pubSnapKey(t, st.stage)
					b := st.get(t)
					pubSnapsMu.Lock()
					o := pubSnaps[key]
					pubSnapsMu.Unlock()
					if !ok || o == nil || o.snap == nil {
						t.Fatalf("stage %s was not kept", st.stage)
					}
					checkPubCopies(t, fresh, a, b)
					t.Run("after", func(t *testing.T) {
						ownDirs(t)
						c := st.get(t)
						if c.repo.OID("feat/x") != fresh.repo.OID("feat/x") || len(c.pulls.List()) != len(fresh.pulls.List()) {
							t.Error("a copy's commit or pull request reached the kept state")
						}
					})
				})
			})
		})
	}
}

// checkPubCopies checks a and b against fresh, and then that a commit and a pull request
// of a's do not reach b.
func checkPubCopies(t *testing.T, fresh, a, b *pubFixture) {
	t.Helper()
	if a.repo.Dir == b.repo.Dir || a.bare == b.bare || a.fake.URL == b.fake.URL || a.pulls == b.pulls {
		t.Fatal("two copies share their folders or their fake GitHub")
	}
	for _, f := range []*pubFixture{a, b} {
		for _, ref := range []string{"main", "feat/x", "origin/main"} {
			if f.repo.OID(ref) != fresh.repo.OID(ref) {
				t.Errorf("%s = %s, want %s", ref, f.repo.OID(ref), fresh.repo.OID(ref))
			}
		}
		got, _ := f.remoteOID("feat/x")
		want, _ := fresh.remoteOID("feat/x")
		if got != want {
			t.Errorf("remote feat/x = %q, want %q", got, want)
		}
		if f.states(t) != fresh.states(t) || len(f.pulls.List()) != len(fresh.pulls.List()) ||
			len(f.fake.Queries()) != len(fresh.fake.Queries()) {
			t.Errorf("ops %s, %d pulls, %d queries; want %s, %d, %d", f.states(t), len(f.pulls.List()),
				len(f.fake.Queries()), fresh.states(t), len(fresh.pulls.List()), len(fresh.fake.Queries()))
		}
		if f.changeState(t) != fresh.changeState(t) {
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
	for _, c := range copies {
		if err := gitfixture.CopyTree(filepath.Join(s.dir, c[0]), c[1]); err != nil {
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
