package gitrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// countGit puts a git on PATH that counts its calls and runs the real one; it returns how
// many calls were made so far.
func countGit(t *testing.T) func() int {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for git")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	script := "#!/bin/sh\necho x >> '" + count + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() int {
		b, _ := os.ReadFile(count)
		return strings.Count(string(b), "x")
	}
}

// Subjects reads the commits the repository has in one git call however many of the
// asked are gone (it does not ask git about each), and leaves out a gone one and an
// object that is not a commit.
func TestSubjectsWithGoneCommitsInOneCall(t *testing.T) {
	r := gitfixture.New(t)
	first := r.Head()
	r.Write("a", "a\n")
	second := r.Commit("second")
	blob := strings.TrimSpace(r.Git("hash-object", "-w", "a"))
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	oids := []string{second}
	for i := range 20 {
		oids = append(oids, strings.Repeat(string("123456789abcdef0"[i%16]), 40))
	}
	oids = append(oids, blob, first)
	calls := countGit(t)
	subjects, err := repo.Subjects(ctx, oids)
	if err != nil || subjects[second] != "second" || subjects[first] != "init" || len(subjects) != 2 {
		t.Errorf("Subjects = %v, %v", subjects, err)
	}
	// One log, and one read of the commits found to check them (verifyFound).
	if n := calls(); n != 2 {
		t.Errorf("Subjects ran git %d times, want 2", n)
	}
	// Only gone ones: no subjects, and not HEAD's.
	if subjects, err := repo.Subjects(ctx, oids[1:21]); err != nil || len(subjects) != 0 {
		t.Errorf("Subjects(gone) = %v, %v", subjects, err)
	}
}

func TestLogTrailers(t *testing.T) {
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	r.Write("a", "a\n")
	one := r.Commit("one\n\nbody\n\nYugao-Thread: th_A\nyugao-thread: th_B")
	r.Write("b", "b\n")
	two := r.Commit("two \x1b[31mred\x1b[0m")
	r.Git("switch", "-q", "-c", "side", one)
	r.Write("c", "c\n")
	r.Commit("side")
	r.Switch("feat/x")
	r.Git("merge", "-q", "--no-ff", "-m", "merge\n\nYugao-Thread: th_M", "side")
	merge := r.Head()
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := repo.Log(ctx, base, merge)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 4 {
		t.Fatalf("commits = %+v", cs)
	}
	byOID := map[string]int{}
	for i, c := range cs {
		byOID[c.OID] = i
	}
	c1 := cs[byOID[one]]
	if strings.Join(c1.Trailers, ",") != "th_A,th_B" || c1.Subject != "one" || len(c1.Parents) != 1 || c1.Parents[0] != base {
		t.Errorf("one = %+v", c1)
	}
	if c2 := cs[byOID[two]]; len(c2.Trailers) != 0 || strings.ContainsRune(c2.Subject, '\x1b') {
		t.Errorf("two = %+v", c2)
	}
	if m := cs[byOID[merge]]; !m.IsMerge() || strings.Join(m.Trailers, ",") != "th_M" {
		t.Errorf("merge = %+v", m)
	}
	if _, err := repo.Log(ctx, "-p", merge); err == nil {
		t.Error("an option as an oid")
	}
}

// A Yugao-Thread trailer in a paragraph before the last (a Co-Authored-By paragraph
// after it) is read too (#80), each thread of a commit once; lines in the text are not.
func TestLogTrailerBeforeCoAuthoredBy(t *testing.T) {
	a := "th_01ARYZ6S41AAAAAAAAAAAAAAAA"
	b := "th_01ARYZ6S41BBBBBBBBBBBBBBBB"
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	r.Write("a", "a\n")
	one := r.Commit("one\n\nYugao-Thread: " + a + "\n\nCo-Authored-By: Claude <noreply@anthropic.com>")
	r.Write("b", "b\n")
	two := r.Commit("two\n\nAs in Yugao-Thread: " + b + " above\n> Yugao-Thread: " + b + "\n\nyugao-thread: " + a + "\nyugao-thread: " + b + "\n\nSigned-off-by: x <x@example.com>")
	r.Write("c", "c\n")
	three := r.Commit("three\n\n> Yugao-Thread: " + a + "\n\nCo-Authored-By: Claude <noreply@anthropic.com>")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := repo.Log(ctx, base, three)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 3 || cs[0].OID != one || cs[1].OID != two || cs[2].OID != three {
		t.Fatalf("commits = %+v", cs)
	}
	if got := strings.Join(cs[0].Trailers, ","); got != a {
		t.Errorf("one's trailers = %q", got)
	}
	if got := strings.Join(cs[1].Trailers, ","); got != a+","+b {
		t.Errorf("two's trailers = %q", got)
	}
	if len(cs[2].Trailers) != 0 {
		t.Errorf("three's trailers = %q", cs[2].Trailers)
	}
	var w review.Warnings
	refs, complete := review.TrailerRefs(cs, &w)
	if !complete || len(refs) != 3 || refs[0] != (review.TrailerRef{ThreadID: review.ThreadID(a), OID: one}) || len(w.List()) != 0 {
		t.Errorf("TrailerRefs = %v, %v, %q", refs, complete, w.List())
	}
}

// The records of the messages must be commits of the range, in its order and each once.
func TestAddBodyRefsMustMatchRevList(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	th := "th_01ARYZ6S41AAAAAAAAAAAAAAAA"
	cs := func() []review.LogCommit { return []review.LogCommit{{OID: a}, {OID: b, Trailers: []string{th}}} }
	got := cs()
	if err := addBodyRefs(got, b+"\x00x\n\nYugao-Thread: "+th+"\n\nCo: y\n\x00"); err != nil || len(got[0].Trailers) != 0 || len(got[1].Trailers) != 1 {
		t.Fatalf("addBodyRefs = %+v, %v", got, err)
	}
	for name, out := range map[string]string{
		"another commit": strings.Repeat("c", 40) + "\x00Yugao-Thread: " + th,
		"swapped":        b + "\x00m\x00\n" + a + "\x00m",
		"twice":          a + "\x00m\x00\n" + a + "\x00m",
		"odd":            a + "\x00m\x00" + b,
	} {
		if err := addBodyRefs(cs(), out); err == nil {
			t.Errorf("%s: read", name)
		}
	}
}

// The log's records must be rev-list's commits, one to one and in order: a record that
// names another commit, one too many or one too few is refused, never read.
func TestAddMessagesMustMatchRevList(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	cs := func() []review.LogCommit { return []review.LogCommit{{OID: a}, {OID: b}} }
	good := a + "\x00th_A\x00one\x00\n" + b + "\x00\x00two\n"
	got := cs()
	if err := addMessages(got, good); err != nil || got[0].Trailers[0] != "th_A" || got[1].Subject != "two" || len(got[1].Trailers) != 0 {
		t.Fatalf("addMessages = %+v, %v", got, err)
	}
	for name, out := range map[string]string{
		"another commit": a + "\x00\x00one\x00" + strings.Repeat("c", 40) + "\x00\x00two",
		"swapped":        b + "\x00\x00two\x00" + a + "\x00\x00one",
		"one too many":   good + "\x00" + b + "\x00\x00three",
		"one too few":    a + "\x00\x00one",
		"empty":          "",
	} {
		if err := addMessages(cs(), out); err == nil {
			t.Errorf("%s: read", name)
		}
	}
	if pl, err := parseRevList(a + " " + b + "\n" + b + "\n"); err != nil || len(pl) != 2 || pl[0].Parents[0] != b || len(pl[1].Parents) != 0 {
		t.Errorf("parseRevList = %+v, %v", pl, err)
	}
	if _, err := parseRevList("-p\n"); err == nil {
		t.Error("parseRevList read a non-oid")
	}
}

func TestAncestorCommitsSubjects(t *testing.T) {
	r := gitfixture.New(t)
	first := r.Head()
	r.Write("a", "a\n")
	second := r.Commit("second")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.IsAncestor(ctx, first, second); !ok || err != nil {
		t.Errorf("IsAncestor(first, second) = %v, %v", ok, err)
	}
	if ok, err := repo.IsAncestor(ctx, second, first); ok || err != nil {
		t.Errorf("IsAncestor(second, first) = %v, %v", ok, err)
	}
	gone := strings.Repeat("0", 40)
	if ok, err := repo.HasCommit(ctx, gone); ok || err != nil {
		t.Errorf("HasCommit(gone) = %v, %v", ok, err)
	}
	if ok, err := repo.HasCommit(ctx, second); !ok || err != nil {
		t.Errorf("HasCommit(second) = %v, %v", ok, err)
	}
	if oid, err := repo.ResolveCommit(ctx, strings.ToUpper(second[:8])); oid != second || err != nil {
		t.Errorf("ResolveCommit = %q, %v", oid, err)
	}
	for _, bad := range []string{"-p", "HEAD", second[:6], "main", gone} {
		if _, err := repo.ResolveCommit(ctx, bad); err == nil {
			t.Errorf("ResolveCommit(%q) resolved", bad)
		}
	}
	// Hex that git reads as a ref name (or, in some versions, hex longer than an oid read
	// as the oid it starts with) does not name a commit whose oid it does not start.
	r.Git("branch", "abcdef0", first)
	r.Git("branch", second+"0", second)
	for _, bad := range []string{"abcdef0", second + "0", second + strings.Repeat("0", 24)} {
		if oid, err := repo.ResolveCommit(ctx, bad); err == nil {
			t.Errorf("ResolveCommit(%q) = %s", bad, oid)
		}
	}
	subjects, err := repo.Subjects(ctx, []string{second, gone, first})
	if err != nil || subjects[second] != "second" || subjects[first] != "init" || len(subjects) != 2 {
		t.Errorf("Subjects = %v, %v", subjects, err)
	}
}
