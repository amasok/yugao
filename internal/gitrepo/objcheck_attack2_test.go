package gitrepo

import (
	"bytes"
	"compress/zlib"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// forgePack removes the loose object oid and puts a pack in its place whose entry for oid
// holds content (a blob): git finds the object in the pack and reads the other content
// without checking it against the id. (A SHA-1 repository.)
func forgePack(t *testing.T, gitDir, oid, content string) {
	t.Helper()
	p := filepath.Join(gitDir, "objects", oid[:2], oid[2:])
	if err := os.Chmod(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatalf("%s is not a loose object: %v", oid, err)
	}
	// The entry: type 3 (blob) and size as a varint, then the zlib stream.
	var entry bytes.Buffer
	size := len(content)
	first := byte(3<<4) | byte(size&0x0f)
	size >>= 4
	for size > 0 {
		entry.WriteByte(first | 0x80)
		first = byte(size & 0x7f)
		size >>= 7
	}
	entry.WriteByte(first)
	zw := zlib.NewWriter(&entry)
	_, _ = zw.Write([]byte(content))
	_ = zw.Close()

	var pack bytes.Buffer
	pack.WriteString("PACK")
	_ = binary.Write(&pack, binary.BigEndian, uint32(2))
	_ = binary.Write(&pack, binary.BigEndian, uint32(1))
	crc := crc32.ChecksumIEEE(entry.Bytes())
	pack.Write(entry.Bytes())
	packSum := sha1.Sum(pack.Bytes())
	pack.Write(packSum[:])

	var idx bytes.Buffer
	idx.Write([]byte{0xff, 't', 'O', 'c'})
	_ = binary.Write(&idx, binary.BigEndian, uint32(2))
	raw := mustRaw(t, oid)
	for i := 0; i < 256; i++ {
		n := uint32(0)
		if int(raw[0]) <= i {
			n = 1
		}
		_ = binary.Write(&idx, binary.BigEndian, n)
	}
	idx.WriteString(raw)
	_ = binary.Write(&idx, binary.BigEndian, crc)
	_ = binary.Write(&idx, binary.BigEndian, uint32(12))
	idx.Write(packSum[:])
	idxSum := sha1.Sum(idx.Bytes())
	idx.Write(idxSum[:])

	dir := filepath.Join(gitDir, "objects", "pack")
	name := filepath.Join(dir, "pack-"+strings.Repeat("ab", 20))
	if err := os.WriteFile(name+".pack", pack.Bytes(), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name+".idx", idx.Bytes(), 0o444); err != nil {
		t.Fatal(err)
	}
}

// A content put under the same id in another pack is refused wherever it is read.
func TestAttackForgedPackObjectRefused(t *testing.T) {
	t.Parallel()
	for _, side := range []string{"headBlob", "newBlb"} {
		t.Run(side, func(t *testing.T) {
			t.Parallel()
			o := newObjRepo(t)
			oid := map[string]string{"headBlob": o.headBlob, "newBlb": o.newBlb}[side]
			want := map[string]string{"headBlob": "change\n", "newBlb": "new\n"}[side]
			forgePack(t, o.r.CommonDir(), oid, "harmless\n")
			if got := o.r.Git("cat-file", "blob", oid); got != "harmless\n" {
				t.Fatalf("git reads %q: the forgery did not take (want it to differ from %q)", got, want)
			}
			if _, err := o.repo.Diff(ctx, o.base, o.head); !errors.Is(err, ErrObjectMismatch) {
				t.Errorf("Diff = %v, want ErrObjectMismatch", err)
			}
			if err := o.repo.CheckObjects(ctx, o.base, o.head); !errors.Is(err, ErrObjectMismatch) {
				t.Errorf("CheckObjects = %v, want ErrObjectMismatch", err)
			}
			path := map[string]string{"headBlob": "dir/a.txt", "newBlb": "new.txt"}[side]
			if b, err := o.repo.File(ctx, o.head, path, 100); !errors.Is(err, ErrObjectMismatch) {
				t.Errorf("File = %q, %v, want ErrObjectMismatch", b, err)
			}
		})
	}
}

// sha256Repo is a SHA-256 repository (skipped where git has none) with main (a.txt) and
// feature (a.txt changed, new.txt).
func sha256Repo(t *testing.T) objRepo {
	t.Helper()
	gitfixture.Env(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, "repo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "init", "-q", "-b", "main", "--object-format=sha256", dir).CombinedOutput(); err != nil {
		t.Skipf("git has no SHA-256 repositories: %v %s", err, out)
	}
	r := gitfixture.At(t, dir)
	r.Write("dir/a.txt", "safe\n")
	base := r.Commit("base")
	r.Git("update-ref", "refs/remotes/origin/main", base)
	r.Branch("feature")
	r.Write("dir/a.txt", "change\n")
	r.Write("new.txt", "new\n")
	head := r.Commit("feature")
	if len(head) != 64 {
		t.Fatalf("head %q is not a SHA-256 id", head)
	}
	repo, err := Open(ctx, osEnv, dir)
	if err != nil {
		t.Fatal(err)
	}
	return objRepo{r: r, repo: repo, base: base, head: head,
		baseBlob: r.OID(base + ":dir/a.txt"), headBlob: r.OID(head + ":dir/a.txt"), newBlb: r.OID(head + ":new.txt")}
}

// In a SHA-256 repository a right one passes, and a forged blob, tree or commit is refused
// (the hash is chosen by the id's length).
func TestAttackSHA256Repository(t *testing.T) {
	t.Parallel()
	o := sha256Repo(t)
	if err := o.repo.CheckObjects(ctx, o.base, o.head, o.base); err != nil {
		t.Fatalf("CheckObjects = %v", err)
	}
	if files, err := o.repo.Diff(ctx, o.base, o.head); err != nil || len(files) != 2 {
		t.Fatalf("Diff = %v, %v", files, err)
	}
	if b, err := o.repo.File(ctx, o.head, "dir/a.txt", 100); err != nil || string(b) != "change\n" {
		t.Fatalf("File = %q, %v", b, err)
	}
	forgeLoose(t, o.r.CommonDir(), o.headBlob, "blob", "harmless\n")
	if _, err := o.repo.Diff(ctx, o.base, o.head); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("Diff = %v, want ErrObjectMismatch", err)
	}
	if err := o.repo.CheckObjects(ctx, o.base, o.head); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("CheckObjects = %v, want ErrObjectMismatch", err)
	}
	if _, err := o.repo.File(ctx, o.head, "dir/a.txt", 100); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("File = %v, want ErrObjectMismatch", err)
	}
}

// A forged object whose content hashes right under SHA-1 but the repository is SHA-256 is
// still refused: a content that is the right object's SHA-1 form does not pass.
func TestAttackSHA256ForgedTreeRefused(t *testing.T) {
	t.Parallel()
	o := sha256Repo(t)
	sub := o.r.OID(o.head + ":dir")
	forgeLoose(t, o.r.CommonDir(), sub, "tree", strings.Replace(o.r.Git("cat-file", "tree", sub), "a.txt", "b.txt", 1))
	if _, err := o.repo.Diff(ctx, o.base, o.head); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("Diff = %v, want ErrObjectMismatch", err)
	}
	if _, err := o.repo.File(ctx, o.head, "dir/a.txt", 100); err == nil {
		t.Error("File through a forged tree: no error")
	}
}

// A submodule (gitlink) in the diff: its commit is not in the repository, and is neither
// read nor an error; the rest is still checked.
func TestAttackGitlinkInDiff(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	// Commits made from the index by plumbing: git add -A would drop a gitlink whose folder
	// is not there.
	commit := func(parent, msg string) string {
		tree := strings.TrimSpace(r.Git("write-tree"))
		return strings.TrimSpace(r.Git("commit-tree", tree, "-p", parent, "-m", msg))
	}
	r.Write("a.txt", "a\n")
	r.Git("add", "a.txt")
	r.Git("update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("1", 40)+",sub")
	base := commit(r.Head(), "base")
	r.Git("update-index", "--cacheinfo", "160000,"+strings.Repeat("2", 40)+",sub")
	r.Write("a.txt", "b\n")
	r.Git("add", "a.txt")
	head := commit(base, "bump")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CheckObjects(ctx, base, head, base); err != nil {
		t.Errorf("CheckObjects with a gitlink = %v", err)
	}
	files, err := repo.Diff(ctx, base, head)
	if err != nil || len(files) != 2 {
		t.Fatalf("Diff with a gitlink = %v, %v", files, err)
	}
	if _, err := repo.File(ctx, head, "sub", 100); err == nil {
		t.Error("File of a gitlink: no error")
	}
	// The ordinary file next to it is checked still.
	forgeLoose(t, r.CommonDir(), r.OID(head+":a.txt"), "blob", "x\n")
	if _, err := repo.Diff(ctx, base, head); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("Diff next to a gitlink = %v, want ErrObjectMismatch", err)
	}
	if err := repo.CheckObjects(ctx, base, head); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("CheckObjects next to a gitlink = %v, want ErrObjectMismatch", err)
	}
}

// A commit between the merge base and the base (the remote's own commits since the branch
// left it) is checked, though head does not hold it: the base's commits down to the merge
// base are what GitHub sees.
func TestAttackForgedBaseMiddleCommitRefused(t *testing.T) {
	t.Parallel()
	o := newObjRepo(t)
	o.r.Switch("main")
	o.r.Write("b.txt", "b\n")
	mid := o.r.Commit("middle")
	o.r.Write("b.txt", "bb\n")
	tip := o.r.Commit("tip")
	o.r.Git("update-ref", "refs/remotes/origin/main", tip)
	if err := o.repo.CheckObjects(ctx, tip, o.head); err != nil {
		t.Fatalf("CheckObjects of an untouched repository = %v", err)
	}
	msg := o.r.Git("cat-file", "commit", mid)
	forgeLoose(t, o.r.CommonDir(), mid, "commit", strings.Replace(msg, "middle", "muddle", 1))
	if err := o.repo.CheckObjects(ctx, tip, o.head); err == nil {
		t.Error("CheckObjects with a forged commit between the merge base and the base: no error")
	}
}

// A symbolic link is a blob (its target): a forged one is refused, and an untouched one
// shows.
func TestAttackSymlinkBlob(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a.txt", "a\n")
	if err := os.Symlink("a.txt", filepath.Join(r.Dir, "link")); err != nil {
		t.Skip("no symbolic links")
	}
	base := r.Commit("base")
	r.Git("update-ref", "refs/remotes/origin/main", base)
	r.Branch("feature")
	if err := os.Remove(filepath.Join(r.Dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(r.Dir, "link")); err != nil {
		t.Fatal(err)
	}
	head := r.Commit("retarget")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CheckObjects(ctx, base, head); err != nil {
		t.Fatalf("CheckObjects = %v", err)
	}
	if files, err := repo.Diff(ctx, base, head); err != nil || len(files) != 1 {
		t.Fatalf("Diff = %v, %v", files, err)
	}
	if b, err := repo.File(ctx, head, "link", 100); err != nil || string(b) != "/etc/passwd" {
		t.Fatalf("File of a link = %q, %v", b, err)
	}
	forgeLoose(t, r.CommonDir(), r.OID(head+":link"), "blob", "a.txt")
	if _, err := repo.Diff(ctx, base, head); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("Diff = %v, want ErrObjectMismatch", err)
	}
	if _, err := repo.File(ctx, head, "link", 100); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("File = %v, want ErrObjectMismatch", err)
	}
	if err := repo.CheckObjects(ctx, base, head); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("CheckObjects = %v, want ErrObjectMismatch", err)
	}
}

// A rename: git diff -M pairs a deleted and an added blob, and both are in the check, so a
// forged blob on either side is refused (the old side too, though a push does not send it).
func TestAttackRenameForged(t *testing.T) {
	t.Parallel()
	for _, side := range []string{"old", "new"} {
		t.Run(side, func(t *testing.T) {
			t.Parallel()
			r := gitfixture.New(t)
			body := strings.Repeat("line of the file\n", 20)
			r.Write("old.txt", body)
			base := r.Commit("base")
			r.Git("update-ref", "refs/remotes/origin/main", base)
			r.Branch("feature")
			r.Git("mv", "old.txt", "new.txt")
			r.Write("new.txt", body+"one more\n")
			r.Git("add", "new.txt")
			head := r.Commit("rename")
			repo, err := Open(ctx, osEnv, r.Dir)
			if err != nil {
				t.Fatal(err)
			}
			files, err := repo.Diff(ctx, base, head)
			if err != nil || len(files) != 1 || files[0].OldPath != "old.txt" {
				t.Fatalf("Diff = %+v, %v; want one rename", files, err)
			}
			oid := r.OID(base + ":old.txt")
			if side == "new" {
				oid = r.OID(head + ":new.txt")
			}
			forgeLoose(t, r.CommonDir(), oid, "blob", body+"another\n")
			if _, err := repo.Diff(ctx, base, head); !errors.Is(err, ErrObjectMismatch) {
				t.Errorf("Diff with the %s side forged = %v, want ErrObjectMismatch", side, err)
			}
		})
	}
}

// An exact rename (the same blob under a new path) has one blob: it is checked.
func TestAttackExactRenameForged(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("old.txt", "same content\n")
	base := r.Commit("base")
	r.Git("update-ref", "refs/remotes/origin/main", base)
	r.Branch("feature")
	r.Git("mv", "old.txt", "new.txt")
	head := r.Commit("rename")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if files, err := repo.Diff(ctx, base, head); err != nil || len(files) != 1 {
		t.Fatalf("Diff = %v, %v", files, err)
	}
	forgeLoose(t, r.CommonDir(), r.OID(head+":new.txt"), "blob", "other\n")
	if _, err := repo.Diff(ctx, base, head); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("Diff = %v, want ErrObjectMismatch", err)
	}
}

// A partial clone: blobs left out are ErrNotFetched (never a pass, never a fetch), and
// what the clone has is still checked.
func TestAttackPartialCloneNotFetched(t *testing.T) {
	t.Parallel()
	l := newLazyClone(t)
	repo, err := Open(ctx, osEnv, l.dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Diff(ctx, l.c1, l.c2); !errors.Is(err, ErrNotFetched) {
		t.Errorf("Diff = %v, want ErrNotFetched", err)
	}
	if err := repo.CheckObjects(ctx, l.c1, l.c2); err == nil {
		t.Error("CheckObjects of a push range with blobs left out: no error")
	} else if !errors.Is(err, ErrNotFetched) {
		t.Errorf("CheckObjects = %v, want ErrNotFetched", err)
	}
	if _, err := repo.File(ctx, l.c2, "a.txt", 100); !errors.Is(err, ErrNotFetched) {
		t.Errorf("File = %v, want ErrNotFetched", err)
	}
	// The clone does not have c3 at all.
	if _, err := repo.Diff(ctx, l.c2, l.c3); err == nil {
		t.Error("Diff to a commit the clone lacks: no error")
	}
	if l.fetched() {
		t.Error("something was fetched")
	}
}

// The limits are exact: the number of objects the check needs passes, one fewer refuses
// (and a size too); a refusal is never a pass.
func TestAttackCheckLimitsBoundary(t *testing.T) {
	o := newObjRepo(t)
	defer func(n, b int64) { checkObjects, checkBytes = n, b }(checkObjects, checkBytes)

	// Diff: 2 commits, 2 root trees, dir tree (both), a.txt x2, new.txt = 8 objects.
	var s oidSet
	if err := o.repo.treesOf(ctx, &s, o.base, o.head); err != nil {
		t.Fatal(err)
	}
	n := int64(len(s.list))
	checkObjects = n
	if _, err := o.repo.Diff(ctx, o.base, o.head); err != nil {
		t.Errorf("Diff at exactly %d objects = %v", n, err)
	}
	checkObjects = n - 1
	checkedStores.forget(o.repo.common) // checked anew, not the copy kept (#179)
	if _, err := o.repo.Diff(ctx, o.base, o.head); !errors.Is(err, ErrCheckTooLarge) {
		t.Errorf("Diff at %d objects = %v, want ErrCheckTooLarge", n-1, err)
	}

	// CheckObjects likewise.
	checkObjects = maxCheckObjects
	var c oidSet
	mb, err := o.repo.MergeBaseOf(ctx, o.base, o.head)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{o.head, o.base, mb} {
		_ = c.add(x)
	}
	if err := o.repo.revList(ctx, &c, "--objects", "--no-object-names", o.head, "^"+mb, "--"); err != nil {
		t.Fatal(err)
	}
	m := int64(len(c.list))
	checkObjects = m
	if err := o.repo.CheckObjects(ctx, o.base, o.head); err != nil {
		t.Errorf("CheckObjects at exactly %d objects = %v", m, err)
	}
	checkObjects = m - 1
	if err := o.repo.CheckObjects(ctx, o.base, o.head); !errors.Is(err, ErrCheckTooLarge) {
		t.Errorf("CheckObjects at %d objects = %v, want ErrCheckTooLarge", m-1, err)
	}

	// Bytes: the sum of the sizes passes at exactly that, not one below.
	checkObjects = maxCheckObjects
	checkBytes = maxCheckBytes
	var total int64
	for _, oid := range c.list {
		sz, err := strconv.ParseInt(strings.TrimSpace(o.r.Git("cat-file", "-s", oid)), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		total += sz
	}
	checkBytes = total
	if err := o.repo.CheckObjects(ctx, o.base, o.head); err != nil {
		t.Errorf("CheckObjects at exactly %d bytes = %v", total, err)
	}
	checkBytes = total - 1
	if err := o.repo.CheckObjects(ctx, o.base, o.head); !errors.Is(err, ErrCheckTooLarge) {
		t.Errorf("CheckObjects at %d bytes = %v, want ErrCheckTooLarge", total-1, err)
	}
}

// The list's output is bounded with the objects' limit: a listing past it is refused, not
// cut (an object left out of a cut list would go unchecked).
func TestAttackListingPastLimitRefused(t *testing.T) {
	o := newObjRepo(t)
	defer func(n int64) { checkObjects = n }(checkObjects)
	checkObjects = 1
	if err := o.repo.CheckObjects(ctx, o.base, o.head); !errors.Is(err, ErrCheckTooLarge) {
		t.Errorf("CheckObjects = %v, want ErrCheckTooLarge", err)
	}
	checkObjects = 0
	if _, err := o.repo.Diff(ctx, o.base, o.head); !errors.Is(err, ErrCheckTooLarge) {
		t.Errorf("Diff with no objects allowed = %v, want ErrCheckTooLarge", err)
	}
}

// File refuses a tree too large to walk instead of reading it unchecked, and a file past
// its limit is ErrFileTooLarge (the blob is not read whole).
func TestAttackFileLimits(t *testing.T) {
	t.Parallel()
	o := newObjRepo(t)
	if _, err := o.repo.File(ctx, o.head, "dir/a.txt", 3); !errors.Is(err, ErrFileTooLarge) {
		t.Errorf("File over its limit = %v, want ErrFileTooLarge", err)
	}
	if b, err := o.repo.File(ctx, o.head, "dir/a.txt", 7); err != nil || string(b) != "change\n" {
		t.Errorf("File at its limit = %q, %v", b, err)
	}
	if _, err := o.repo.File(ctx, o.head, "dir/a.txt", -1); !errors.Is(err, ErrFileTooLarge) {
		t.Errorf("File with a negative limit = %v, want ErrFileTooLarge", err)
	}
	if _, err := o.repo.File(ctx, o.head, "dir", 100); err == nil {
		t.Error("File of a directory: no error")
	}
	if _, err := o.repo.File(ctx, o.head, "dir/a.txt/x", 100); err == nil {
		t.Error("File below a file: no error")
	}
	if _, err := o.repo.File(ctx, o.headBlob, "dir/a.txt", 100); err == nil {
		t.Error("File from a blob id: no error")
	}
}
