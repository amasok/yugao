package gitrepo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// A path that git would read against the working directory, or that holds a line break, is
// refused before git runs; an oid that is not a plain 40-hex one too.
func TestFilePathAndOIDChecks(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("docs/a.md", "# a\n")
	r.Write("b.md", "secret\n")
	oid := r.Commit("docs")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"", ".", "..", "./b.md", "../b.md", "/b.md", "docs/a.md\n", "docs\n/a.md", "docs/a.md\r", "docs/a.md\x00", "\n", "../../etc/passwd"} {
		if _, err := repo.File(ctx, oid, p, 1<<20); err == nil {
			t.Errorf("File(%q) worked", p)
		}
		if _, err := repo.FileSize(ctx, oid, p); err == nil {
			t.Errorf("FileSize(%q) worked", p)
		}
	}
	for _, o := range []string{"", "HEAD", "main", "--help", "-p", oid[:39], oid + "0", strings.ToUpper(oid) + "z", "HEAD~1", oid + ":b.md"} {
		if _, err := repo.File(ctx, o, "b.md", 1<<20); err == nil {
			t.Errorf("File with oid %q worked", o)
		}
		if _, err := repo.FileSize(ctx, o, "b.md"); err == nil {
			t.Errorf("FileSize with oid %q worked", o)
		}
	}
}

// The limit is exact on both sides, and 0 means no byte at all.
func TestFileLimitBoundary(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a.md", strings.Repeat("x", 100))
	r.Write("empty.md", "")
	oid := r.Commit("a")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		limit int
		ok    bool
	}{{99, false}, {100, true}, {101, true}, {1, false}} {
		b, err := repo.File(ctx, oid, "a.md", tc.limit)
		if tc.ok && (err != nil || len(b) != 100) {
			t.Errorf("limit %d: %d bytes, %v", tc.limit, len(b), err)
		}
		if !tc.ok && !errors.Is(err, ErrFileTooLarge) {
			t.Errorf("limit %d: err = %v", tc.limit, err)
		}
	}
	if b, err := repo.File(ctx, oid, "empty.md", 0); err != nil || len(b) != 0 {
		t.Errorf("empty file at limit 0: %q, %v", b, err)
	}
	if n, err := repo.FileSize(ctx, oid, "empty.md"); err != nil || n != 0 {
		t.Errorf("FileSize(empty) = %d, %v", n, err)
	}
}

// A symlink is read as the text of the link, never followed.
func TestFileDoesNotFollowSymlink(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("TOPSECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(r.Dir, "link.md")); err != nil {
		t.Skip("no symlinks:", err)
	}
	oid := r.Commit("link")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := repo.File(ctx, oid, "link.md", 1<<20)
	if err == nil && strings.Contains(string(b), "TOPSECRET") {
		t.Fatalf("the link was followed: %q", b)
	}
}

// A path with the "oid:path" separator or glob characters in it is just a path.
func TestFileOddNames(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("we:ird*[x]?.md", "odd\n")
	oid := r.Commit("odd")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := repo.File(ctx, oid, "we:ird*[x]?.md", 1<<20)
	if err != nil || string(b) != "odd\n" {
		t.Fatalf("File = %q, %v", b, err)
	}
	if _, err := repo.File(ctx, oid, "we*", 1<<20); err == nil {
		t.Error("a glob matched")
	}
}
