package gitrepo

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Attacks on the fetch of another person's pull request (review-others stage 2,
// design-theirs.md 2 章 and 5 章).

// importCommit makes a commit on GitHub's bare repository gh at refs/pull/7/head (and
// refs/heads/evil) on top of base, holding base's files and the given ones (a mode in modes,
// 100644 when none), and returns its oid.
//
// The trees are written by hand (hash-object --literally), not with fast-import or
// mktree: the git of some systems (Linux's on CI) refuses there the very paths a pull
// request may hold (.GIT/config, GIT~1/config, .git/hooks/x, ..), and the attack is to be
// tried on every system all the same (issue #39).
func (f *prFixture) importCommit(t *testing.T, files map[string]string, modes map[string]string) string {
	t.Helper()
	root := &fakeTree{}
	ls := gitStdin(t, f.gh, nil, "ls-tree", "-r", "-z", "--full-tree", f.base)
	for _, rec := range strings.Split(strings.TrimSuffix(ls, "\x00"), "\x00") {
		meta, p, ok := strings.Cut(rec, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 {
			t.Fatalf("ls-tree: %q", rec)
		}
		root.put(t, strings.Split(p, "/"), fields[0], fields[2])
	}
	for p, content := range files {
		mode := "100644"
		if m, ok := modes[p]; ok {
			mode = m
		}
		oid := gitStdin(t, f.gh, []byte(content), "hash-object", "-w", "--stdin")
		root.put(t, strings.Split(p, "/"), mode, oid)
	}
	tree := root.write(t, f.gh)
	oid := gitStdin(t, f.gh, []byte("evil\n"), "-c", "user.name=t", "-c", "user.email=t@example.com",
		"commit-tree", tree, "-p", f.base)
	gitIn(t, f.gh, "update-ref", "refs/heads/evil", oid)
	gitIn(t, f.gh, "update-ref", "refs/pull/7/head", oid)
	return oid
}

// fakeTree is a tree being built: its files (mode and oid by name) and its trees.
type fakeTree struct {
	files map[string][2]string
	trees map[string]*fakeTree
}

func (d *fakeTree) put(t *testing.T, parts []string, mode, oid string) {
	t.Helper()
	if d.files == nil {
		d.files, d.trees = map[string][2]string{}, map[string]*fakeTree{}
	}
	if len(parts) == 1 {
		d.files[parts[0]] = [2]string{mode, oid}
		return
	}
	sub := d.trees[parts[0]]
	if sub == nil {
		sub = &fakeTree{}
		d.trees[parts[0]] = sub
	}
	sub.put(t, parts[1:], mode, oid)
}

// write writes the tree and those under it into the repository dir, with no check of the
// names, and returns its oid.
func (d *fakeTree) write(t *testing.T, dir string) string {
	t.Helper()
	type entry struct{ mode, name, oid string }
	var es []entry
	for name, mo := range d.files {
		es = append(es, entry{mo[0], name, mo[1]})
	}
	for name, sub := range d.trees {
		es = append(es, entry{"40000", name, sub.write(t, dir)})
	}
	// git's order: by name, a tree's name taken as if it ended with "/".
	key := func(e entry) string {
		if e.mode == "40000" {
			return e.name + "/"
		}
		return e.name
	}
	sort.Slice(es, func(i, j int) bool { return key(es[i]) < key(es[j]) })
	var b bytes.Buffer
	for _, e := range es {
		raw, err := hex.DecodeString(e.oid)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s %s\x00", e.mode, e.name)
		b.Write(raw)
	}
	return gitStdin(t, dir, b.Bytes(), "hash-object", "-w", "-t", "tree", "--literally", "--stdin")
}

// gitStdin runs git in dir with in on its standard input and returns its output, the
// line's end taken off.
func gitStdin(t *testing.T, dir string, in []byte, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Stdin = bytes.NewReader(in)
	var errb bytes.Buffer
	c.Stderr = &errb
	out, err := c.Output()
	if err != nil {
		t.Fatalf("git %q: %v\n%s", args, err, errb.Bytes())
	}
	return strings.TrimSuffix(string(out), "\n")
}

// A pull request holding what would attack a checkout (a .git entry, .gitmodules with an
// ext:: URL, a symlink out of the tree, hostile file names, a hook-looking file): fetched
// or refused, nothing of it runs, and the repository does not change but for the PR's refs.
func TestAttackFetchPRHostileContent(t *testing.T) {
	cases := map[string]map[string]string{
		"dot git config":    {".git/config": "[core]\n\tsshCommand = touch MARK\n"},
		"dot git hooks":     {".git/hooks/post-checkout": "#!/bin/sh\ntouch MARK\n"},
		"gitmodules ext":    {".gitmodules": "[submodule \"x\"]\n\tpath = x\n\turl = ext::sh -c touch% MARK\n"},
		"dotdot path":       {"../escape": "x"},
		"option file name":  {"--output=MARK": "x", "-rf": "x"},
		"newline file name": {"a\nb": "x", "a\x1b[2Jb": "x"},
		"gitattributes":     {".gitattributes": "* filter=x diff=x\n"},
		"dot GIT case":      {".GIT/config": "x", ".Git/hooks/x": "x"},
		"ntfs short name":   {"GIT~1/config": "x"},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			f := newPR(t)
			marker := filepath.Join(f.root, "ran")
			for p, c := range files {
				files[p] = strings.ReplaceAll(c, "MARK", marker)
			}
			head := f.importCommit(t, files, nil)
			req := f.req()
			req.HeadOID = head
			before := f.state(t)
			hooks := gitIn(t, f.work, "config", "--local", "--list") + dirList(t, filepath.Join(f.work, ".git", "hooks"))
			err := f.repo.FetchPR(context.Background(), req)
			t.Logf("FetchPR err = %v", err)
			if err != nil {
				if out := gitIn(t, f.work, "for-each-ref", PRRefs); out != "" {
					t.Errorf("refs written on a refusal: %s", out)
				}
			}
			if _, e := os.Stat(marker); e == nil {
				t.Error("a command of the pull request ran")
			}
			if after := f.state(t); after != before {
				t.Errorf("the repository changed:\n%s\n---\n%s", before, after)
			}
			if got := gitIn(t, f.work, "config", "--local", "--list") + dirList(t, filepath.Join(f.work, ".git", "hooks")); got != hooks {
				t.Errorf("the repository's config or hooks changed:\n%s\n---\n%s", hooks, got)
			}
			for p := range files {
				if _, e := os.Stat(filepath.Join(f.work, p)); e == nil && !strings.HasPrefix(strings.ToLower(p), ".git") {
					t.Errorf("%q is in the work tree", p)
				}
			}
			assertNoTemp(t)
		})
	}
}

func dirList(t *testing.T, dir string) string {
	t.Helper()
	es, _ := os.ReadDir(dir)
	var names []string
	for _, e := range es {
		b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		names = append(names, e.Name()+":"+string(b))
	}
	return strings.Join(names, "\n")
}

// assertNoTemp: no yugao-pr- folder is left in the temporary folder.
func assertNoTemp(t *testing.T) {
	t.Helper()
	for _, dir := range []string{os.TempDir()} {
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			if strings.HasPrefix(e.Name(), prTempPrefix) {
				t.Errorf("a temporary repository is left: %s", filepath.Join(dir, e.Name()))
			}
		}
	}
}

// A yugao-pr- folder another process has in the shared $TMPDIR at the time (go test ./...
// runs internal/wire, which fetches pull requests, alongside this package) is not taken
// for one this test's FetchPR left: the fixture gives the test a temporary folder of its
// own, and FetchPR makes its folder there.
func TestFetchPRTempFolderIsTheTestsOwn(t *testing.T) {
	shared := t.TempDir()
	t.Setenv("TMPDIR", shared)
	other, err := os.MkdirTemp(shared, prTempPrefix)
	if err != nil {
		t.Fatal(err)
	}
	f := newPR(t)
	if os.TempDir() == shared {
		t.Fatal("the fixture shares the temporary folder")
	}
	if err := f.repo.FetchPR(context.Background(), f.req()); err != nil {
		t.Fatal(err)
	}
	assertNoTemp(t)
	if _, err := os.Stat(other); err != nil {
		t.Errorf("the other process's folder: %v", err)
	}
	// The fetch's folders are made in the test's own one, where assertNoTemp looks.
	run, done, err := f.repo.newTempRun(prTempPrefix)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if filepath.Dir(run.root) != os.TempDir() {
		t.Errorf("temporary folder %s is not under %s", run.root, os.TempDir())
	}
}

// A pull request rewritten (force push): the next head is not a descendant of the previous
// one and is fetched all the same, and the refs are written over.
func TestAttackFetchPRForcePushedHead(t *testing.T) {
	f := newPR(t)
	ctx := context.Background()
	if err := f.repo.FetchPR(ctx, f.req()); err != nil {
		t.Fatal(err)
	}
	first := f.head
	second := f.importCommit(t, map[string]string{"other.txt": "other\n"}, nil)
	if second == first {
		t.Fatal("same head")
	}
	if err := exec.Command("git", "-C", f.work, "merge-base", "--is-ancestor", first, second).Run(); err == nil {
		t.Fatal("the new head is a descendant")
	}
	req := f.req()
	req.HeadOID = second
	if err := f.repo.FetchPR(ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "rev-parse", PRRefs+"7/head"); got != second {
		t.Errorf("head ref = %s, want %s", got, second)
	}
	// The old head is still in the object store until nothing keeps it; keep it by a ref.
	if err := f.repo.KeepPRRefs(ctx, 7, []string{first}); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "rev-parse", PRRefs+"7/keep/"+first); got != first {
		t.Errorf("keep = %s", got)
	}
	// A lie in the ref the sandbox wrote (the base ref pointing at the head) is written over.
	gitIn(t, f.work, "update-ref", PRRefs+"7/base", second)
	if err := f.repo.FetchPR(ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "rev-parse", PRRefs+"7/base"); got != f.base {
		t.Errorf("base ref = %s, want %s", got, f.base)
	}
}

// DropPRRefs and KeepPRRefs of pull request 7 leave 70, 17 and 7x alone, and a hostile ref
// name under the prefix is left (not of a ref's form) or removed by name, never by pattern.
func TestAttackPRRefsDoNotReachOtherPullRequests(t *testing.T) {
	f := newPR(t)
	ctx := context.Background()
	if err := f.repo.FetchPR(ctx, f.req()); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"70", "17", "7x", "07"} {
		gitIn(t, f.work, "update-ref", PRRefs+n+"/head", f.head)
		gitIn(t, f.work, "update-ref", PRRefs+n+"/keep/"+f.head, f.head)
	}
	gitIn(t, f.work, "update-ref", PRRefs+"7/head", f.head)
	gitIn(t, f.work, "update-ref", PRRefs+"7/keep/"+f.head, f.head)
	other := gitIn(t, f.work, "for-each-ref", "--format=%(refname)", PRRefs+"70/", PRRefs+"17/", PRRefs+"7x/", PRRefs+"07/")
	if err := f.repo.KeepPRRefs(ctx, 7, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.DropPRRefs(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "for-each-ref", "--format=%(refname)", PRRefs+"70/", PRRefs+"17/", PRRefs+"7x/", PRRefs+"07/"); got != other {
		t.Errorf("another pull request's refs changed:\n%s\n---\n%s", other, got)
	}
	if got := gitIn(t, f.work, "for-each-ref", PRRefs+"7/"); got != "" {
		t.Errorf("refs of #7 left: %s", got)
	}
	for _, n := range []int{0, -1, 1_000_000_001} {
		if err := f.repo.DropPRRefs(ctx, n); err == nil {
			t.Errorf("Drop(%d) was taken", n)
		}
		if err := f.repo.KeepPRRefs(ctx, n, nil); err == nil {
			t.Errorf("Keep(%d) was taken", n)
		}
	}
	for _, bad := range []string{"", "abc", strings.Repeat("g", 40), strings.Repeat("A", 40), "--delete", strings.Repeat("a", 39)} {
		if err := f.repo.KeepPRRefs(ctx, 7, []string{bad}); err == nil {
			t.Errorf("Keep(%q) was taken", bad)
		}
	}
}

// A head or base GitHub names that the remote does not have, a base branch of another name,
// and a remote without the pull request's ref: no ref written, no temporary folder left.
func TestAttackFetchPRMissingOnTheRemote(t *testing.T) {
	f := newPR(t)
	ctx := context.Background()
	for name, edit := range map[string]func(*outbox.PRFetchRequest){
		"base branch missing": func(r *outbox.PRFetchRequest) { r.BaseRef = "nope" },
		"pr number missing":   func(r *outbox.PRFetchRequest) { r.Number = 8 },
		"base ref tag-like":   func(r *outbox.PRFetchRequest) { r.BaseRef = "refs/heads/main" },
		"base ref uppercase":  func(r *outbox.PRFetchRequest) { r.BaseRef = "MAIN" },
	} {
		r := f.req()
		edit(&r)
		if err := f.repo.FetchPR(ctx, r); err == nil {
			t.Errorf("%s: fetched", name)
		}
	}
	if out := gitIn(t, f.work, "for-each-ref", PRRefs); out != "" {
		t.Errorf("refs = %s", out)
	}
	assertNoTemp(t)
}

// Many fetches at once of the same pull request end with the right refs and no leftover.
func TestAttackFetchPRConcurrent(t *testing.T) {
	f := newPR(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = f.repo.FetchPR(ctx, f.req())
		}()
	}
	wg.Wait()
	for i, err := range errs {
		var s *outbox.FFStop
		if err != nil && !errors.As(err, &s) {
			t.Logf("fetch %d: %v", i, err)
		}
	}
	if got := gitIn(t, f.work, "rev-parse", PRRefs+"7/head"); got != f.head {
		t.Errorf("head ref = %s", got)
	}
	if got := gitIn(t, f.work, "rev-parse", PRRefs+"7/base"); got != f.base {
		t.Errorf("base ref = %s", got)
	}
	assertNoTemp(t)
}

// The pack moved to the local repository is bounded: past the bound it is errPackTooLarge
// (FetchPR turns that into FFTooMany), within it the objects arrive. Checked with
// movePack's bound, since review.MaxPRPack is 512 MiB.
func TestAttackMovePackIsBounded(t *testing.T) {
	f := newPR(t)
	big := make([]byte, 300_000)
	x := uint32(1)
	for i := range big {
		x = x*1664525 + 1013904223
		big[i] = byte(x >> 24)
	}
	head := f.importCommit(t, map[string]string{"big.bin": string(big)}, nil)
	ctx := context.Background()
	run := func(limit int64) error {
		r, done, err := f.repo.newTempRun(prTempPrefix)
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		if err := r.prepare(ctx, ffURL, ffAllowed, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := r.git(ctx, ffFetchTimeout, r.tmp, "", false, nil, "fetch", "-q", "--no-tags", "--", testTarget(r.r.dir, ffURL),
			"+refs/pull/7/head:refs/incoming/head", "+refs/heads/main:refs/incoming/base"); err != nil {
			t.Fatal(err)
		}
		return r.movePack(ctx, head+"\n"+f.base+"\n", []string{"--local"}, limit)
	}
	if err := run(50_000); !errors.Is(err, errPackTooLarge) {
		t.Fatalf("err = %v, want errPackTooLarge", err)
	}
	if ok, _ := f.repo.HasCommit(ctx, head); ok {
		t.Error("the commit of an oversized pack arrived")
	}
	if err := run(1 << 20); err != nil {
		t.Fatal(err)
	}
	if ok, _ := f.repo.HasCommit(ctx, head); !ok {
		t.Error("the commit within the bound did not arrive")
	}
	assertNoTemp(t)
}

// A cancelled context stops the fetch and writes no ref.
func TestAttackFetchPRCancelled(t *testing.T) {
	f := newPR(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.repo.FetchPR(ctx, f.req()); err == nil {
		t.Error("fetched with a cancelled context")
	}
	if out := gitIn(t, f.work, "for-each-ref", PRRefs); out != "" {
		t.Errorf("refs = %s", out)
	}
	assertNoTemp(t)
}

// The fetch of a pull request whose head object is a tag or a tree (not a commit) of the
// oid GitHub names: refused.
func TestAttackFetchPRHeadNotACommit(t *testing.T) {
	f := newPR(t)
	tree := gitIn(t, f.gh, "rev-parse", f.head+"^{tree}")
	gitIn(t, f.gh, "update-ref", "refs/pull/7/head", tree)
	r := f.req()
	r.HeadOID = tree
	if err := f.repo.FetchPR(context.Background(), r); err == nil {
		t.Error("a tree was fetched as a head")
	}
	if out := gitIn(t, f.work, "for-each-ref", PRRefs); out != "" {
		t.Errorf("refs = %s", out)
	}
}
