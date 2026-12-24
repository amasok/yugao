package gitrepo

import (
	"bytes"
	"compress/zlib"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// forget stops handing out the copies kept for the repository at common, so that it is read
// again as a new process would.
func (c *storeCache) forget(common string) {
	c.mu.Lock()
	var remove []string
	for _, k := range append([]storeKey(nil), c.order...) {
		if k.common == common {
			remove = append(remove, c.dropLocked(k)...)
		}
	}
	c.mu.Unlock()
	removeAll(remove)
}

// forgeLoose puts content under oid's loose object in the repository at gitDir, as a
// sandbox that can write .git could: git reads it without checking its hash. The checked
// copies kept for the repository are let go (#179), so that what is read next is checked
// anew, as a new process would.
func forgeLoose(t *testing.T, gitDir, oid, typ, content string) {
	t.Helper()
	forgeLooseKept(t, gitDir, oid, typ, content)
	common, err := filepath.EvalSymlinks(gitDir)
	if err != nil {
		t.Fatal(err)
	}
	checkedStores.forget(common)
}

// forgeLooseKept is forgeLoose leaving the checked copies kept.
func forgeLooseKept(t *testing.T, gitDir, oid, typ, content string) {
	t.Helper()
	p := filepath.Join(gitDir, "objects", oid[:2], oid[2:])
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("%s is not a loose object: %v", oid, err)
	}
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	_, _ = w.Write([]byte(typ + " " + strconv.Itoa(len(content)) + "\x00" + content))
	_ = w.Close()
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b.Bytes(), 0o444); err != nil {
		t.Fatal(err)
	}
}

// objRepo is a repository with main (a.txt "safe") and feature (a.txt "change", new.txt),
// and the remote-tracking origin/main where main is.
type objRepo struct {
	r                *gitfixture.Repo
	repo             *Repo
	base, head       string
	baseBlob, newBlb string // a.txt on main, new.txt on feature
	headBlob         string // a.txt on feature
}

func newObjRepo(t *testing.T) objRepo {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("dir/a.txt", "safe\n")
	base := r.Commit("base")
	r.Git("update-ref", "refs/remotes/origin/main", base)
	r.Branch("feature")
	r.Write("dir/a.txt", "change\n")
	r.Write("new.txt", "new\n")
	head := r.Commit("feature")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return objRepo{r: r, repo: repo, base: base, head: head,
		baseBlob: r.OID(base + ":dir/a.txt"), headBlob: r.OID(head + ":dir/a.txt"), newBlb: r.OID(head + ":new.txt")}
}

// An object put under another's id is refused wherever yugao reads it for the user: the
// diff (either side), the file preview, and the check before an approval and its send.
func TestAttackForgedObjectsRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		forge func(o objRepo) (oid, typ, content string)
		// anyErr: git itself checks this object where yugao's gits parse it (a commit, a
		// root tree), so the refusal may be git's own error before the check's.
		anyErr bool
	}{
		{"head side blob", func(o objRepo) (string, string, string) { return o.headBlob, "blob", "harmless\n" }, false},
		{"base side blob", func(o objRepo) (string, string, string) { return o.baseBlob, "blob", "change\n" }, false},
		{"new file", func(o objRepo) (string, string, string) { return o.newBlb, "blob", "other\n" }, false},
		{"head subtree", func(o objRepo) (string, string, string) {
			sub := o.r.OID(o.head + ":dir")
			return sub, "tree", strings.Replace(o.r.Git("cat-file", "tree", sub), "a.txt", "b.txt", 1)
		}, false},
		{"head root tree", func(o objRepo) (string, string, string) {
			tree := o.r.OID(o.head + "^{tree}")
			return tree, "tree", strings.Replace(o.r.Git("cat-file", "tree", tree), "new.txt", "nex.txt", 1)
		}, true},
		{"head commit", func(o objRepo) (string, string, string) {
			msg := o.r.Git("cat-file", "commit", o.head)
			return o.head, "commit", strings.Replace(msg, "feature", "innocent", 1)
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := newObjRepo(t)
			oid, typ, content := c.forge(o)
			forgeLoose(t, o.r.CommonDir(), oid, typ, content)
			refused := func(what string, err error) {
				t.Helper()
				if c.anyErr && err == nil || !c.anyErr && !errors.Is(err, ErrObjectMismatch) {
					t.Errorf("%s = %v, want it refused (ErrObjectMismatch)", what, err)
				}
			}
			_, err := o.repo.Diff(ctx, o.base, o.head)
			refused("Diff", err)
			// What the push range holds: the base side's blob is the remote's already.
			if c.name != "base side blob" {
				refused("CheckObjects", o.repo.CheckObjects(ctx, o.base, o.head))
			}
		})
	}
}

// The preview reads the file through the commit and the trees, each checked: a forged
// blob, or a forged tree on the way, is refused; an untouched one reads.
func TestAttackForgedFileRefused(t *testing.T) {
	t.Parallel()
	o := newObjRepo(t)
	if b, err := o.repo.File(ctx, o.head, "dir/a.txt", 100); err != nil || string(b) != "change\n" {
		t.Fatalf("File = %q, %v", b, err)
	}
	forgeLoose(t, o.r.CommonDir(), o.headBlob, "blob", "harmless\n")
	if _, err := o.repo.File(ctx, o.head, "dir/a.txt", 100); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("File of a forged blob = %v, want ErrObjectMismatch", err)
	}

	o = newObjRepo(t)
	sub := o.r.OID(o.head + ":dir")
	// The tree of dir names the base's a.txt instead: what git would show is the old file.
	tree := strings.Replace(o.r.Git("cat-file", "tree", sub), mustRaw(t, o.headBlob), mustRaw(t, o.baseBlob), 1)
	forgeLoose(t, o.r.CommonDir(), sub, "tree", tree)
	if got := o.r.Git("cat-file", "blob", o.head+":dir/a.txt"); got != "safe\n" {
		t.Fatalf("git reads %q: the forgery did not take", got)
	}
	if _, err := o.repo.File(ctx, o.head, "dir/a.txt", 100); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("File through a forged tree = %v, want ErrObjectMismatch", err)
	}
}

func mustRaw(t *testing.T, oid string) string {
	t.Helper()
	b := make([]byte, len(oid)/2)
	for i := range b {
		n, err := strconv.ParseUint(oid[2*i:2*i+2], 16, 8)
		if err != nil {
			t.Fatal(err)
		}
		b[i] = byte(n)
	}
	return string(b)
}

// A commit of the base branch after the merge base is checked too: the merge base, and
// what is left out as the remote's, are the ones GitHub sees.
func TestAttackForgedBaseCommitRefused(t *testing.T) {
	t.Parallel()
	o := newObjRepo(t)
	o.r.Switch("main")
	o.r.Write("b.txt", "b\n")
	later := o.r.Commit("later")
	o.r.Git("update-ref", "refs/remotes/origin/main", later)
	if err := o.repo.CheckObjects(ctx, later, o.head); err != nil {
		t.Fatalf("CheckObjects of an untouched repository = %v", err)
	}
	msg := o.r.Git("cat-file", "commit", later)
	forgeLoose(t, o.r.CommonDir(), later, "commit", strings.Replace(msg, "later", "other", 1))
	// git's merge-base parses the commit and may refuse it first: refused either way.
	if err := o.repo.CheckObjects(ctx, later, o.head); err == nil {
		t.Error("CheckObjects of a forged base commit: no error")
	}
}

// An untouched repository passes, and every read gives what git gives.
func TestObjectsUntouchedPass(t *testing.T) {
	t.Parallel()
	o := newObjRepo(t)
	if err := o.repo.CheckObjects(ctx, o.base, o.head, o.base, o.head, ""); err != nil {
		t.Fatalf("CheckObjects = %v", err)
	}
	files, err := o.repo.Diff(ctx, o.base, o.head)
	if err != nil || len(files) != 2 {
		t.Fatalf("Diff = %v, %v", files, err)
	}
	if b, err := o.repo.File(ctx, o.head, "new.txt", 100); err != nil || string(b) != "new\n" {
		t.Errorf("File = %q, %v", b, err)
	}
	// A tree id reads too (the walk starts from it).
	tree := o.r.OID(o.head + "^{tree}")
	if b, err := o.repo.File(ctx, tree, "dir/a.txt", 100); err != nil || string(b) != "change\n" {
		t.Errorf("File from a tree = %q, %v", b, err)
	}
	for _, p := range []string{"dir", "dir/", "dir//a.txt", "dir/./a.txt", "nope/a.txt", "new.txt/x"} {
		if _, err := o.repo.File(ctx, o.head, p, 100); err == nil {
			t.Errorf("File(%q): no error", p)
		}
	}
}

// Past its limits a check refuses: nothing is shown or sent unchecked.
func TestCheckLimitsRefuse(t *testing.T) {
	o := newObjRepo(t)
	defer func(n, b int64) { checkObjects, checkBytes = n, b }(checkObjects, checkBytes)

	checkObjects = 3
	if err := o.repo.CheckObjects(ctx, o.base, o.head); !errors.Is(err, ErrCheckTooLarge) {
		t.Errorf("CheckObjects over the objects' limit = %v, want ErrCheckTooLarge", err)
	}
	// Also a diff too large to read: refresh makes the threads outdated and goes on, as for
	// a diff over its own limits (it must not stop the change for good).
	if _, err := o.repo.Diff(ctx, o.base, o.head); !errors.Is(err, ErrCheckTooLarge) || !errors.Is(err, ErrDiffTooLarge) {
		t.Errorf("Diff over the objects' limit = %v, want ErrCheckTooLarge and ErrDiffTooLarge", err)
	} else if i18n.Message(i18n.En, err) != i18n.Message(i18n.En, ErrCheckTooLarge) {
		t.Errorf("Diff over the limit says %q", i18n.Message(i18n.En, err))
	}

	checkObjects, checkBytes = maxCheckObjects, 64
	if err := o.repo.CheckObjects(ctx, o.base, o.head); !errors.Is(err, ErrCheckTooLarge) {
		t.Errorf("CheckObjects over the bytes' limit = %v, want ErrCheckTooLarge", err)
	}
	if _, err := o.repo.Diff(ctx, o.base, o.head); !errors.Is(err, ErrCheckTooLarge) {
		t.Errorf("Diff over the bytes' limit = %v, want ErrCheckTooLarge", err)
	}
}
