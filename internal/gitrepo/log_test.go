package gitrepo

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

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
	repo, err := Open(ctx, r.Dir)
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

// Records are cut by \x1e and fields by \x1f: a message holding them never makes a record
// with an oid that is not one.
func TestParseLogBadRecords(t *testing.T) {
	oid := strings.Repeat("a", 40)
	par := strings.Repeat("b", 40)
	out := "\x1e" + oid + "\x1f" + par + "\x1fth_A\x1fsubject \x1e not an oid\x1f\x1f\x1f\x1e" + oid + "\x1fnot-a-parent\x1f\x1fs\n"
	cs := parseLog(out)
	if len(cs) != 1 || cs[0].OID != oid || cs[0].Trailers[0] != "th_A" {
		t.Fatalf("parseLog = %+v", cs)
	}
}

func TestAncestorCommitsSubjects(t *testing.T) {
	r := gitfixture.New(t)
	first := r.Head()
	r.Write("a", "a\n")
	second := r.Commit("second")
	repo, err := Open(ctx, r.Dir)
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
	subjects, err := repo.Subjects(ctx, []string{second, gone, first})
	if err != nil || subjects[second] != "second" || subjects[first] != "init" || len(subjects) != 2 {
		t.Errorf("Subjects = %v, %v", subjects, err)
	}
}
