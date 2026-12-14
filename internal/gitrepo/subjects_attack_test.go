package gitrepo

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// An oid asked twice still gets its subject (git's --no-walk answers a commit once or
// twice; either way the subject is not lost).
func TestSubjectsAttackDuplicateOID(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a", "a\n")
	second := r.Commit("second")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.Subjects(ctx, []string{second, second})
	if err != nil || got[second] != "second" {
		t.Errorf("Subjects(dup) = %v, %v; want the subject", got, err)
	}
}

// A commit whose object was rewritten (it no longer hashes to its id) gives no subject; the
// others keep theirs (ADR 0100: what is shown is checked against its id).
func TestSubjectsAttackForgedCommit(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a", "a\n")
	first := r.Commit("first")
	r.Write("a", "b\n")
	second := r.Commit("second")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	msg := r.Git("cat-file", "commit", second)
	forgeLoose(t, r.CommonDir(), second, "commit", strings.Replace(msg, "second", "forged", 1)+"\n")
	got, err := repo.Subjects(ctx, []string{first, second})
	if err != nil {
		t.Fatal(err)
	}
	if got[first] != "first" {
		t.Errorf("Subjects[first] = %q", got[first])
	}
	if s, ok := got[second]; ok {
		t.Errorf("Subjects[forged] = %q, want none", s)
	}
}

// An annotated tag's oid (not a commit) beside a commit: the commit's subject is still given.
func TestSubjectsAttackTagOIDBesideCommit(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a", "a\n")
	second := r.Commit("second")
	r.Git("tag", "-a", "-m", "t", "v1")
	tag := r.OID("v1")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.Subjects(ctx, []string{tag, second})
	if err != nil || got[second] != "second" {
		t.Errorf("Subjects(tag, commit) = %v, %v; want the commit's subject", got, err)
	}
}

// More gone commits than one chunk (maxSubjects), with real ones at both ends and in the
// middle, are all read, in as many git calls as chunks.
func TestSubjectsAttackManyGoneAcrossChunks(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	var have []string
	for i := range 3 {
		r.Write("a", strings.Repeat("x", i+1)+"\n")
		have = append(have, r.Commit("c"+string(rune('0'+i))))
	}
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	var oids []string
	oids = append(oids, have[0])
	for i := 0; i < maxSubjects+5; i++ {
		oids = append(oids, strings.Repeat(string("123456789abcdef0"[i%16]), 39)+string("0123456789abcdef"[(i/16)%16]))
	}
	oids = append(oids, have[1])
	for i := 0; i < maxSubjects; i++ {
		oids = append(oids, strings.Repeat("e", 38)+string("0123456789abcdef"[i%16])+string("0123456789abcdef"[(i/16)%16]))
	}
	oids = append(oids, have[2])
	got, err := repo.Subjects(ctx, oids)
	if err != nil || len(got) != 3 || got[have[0]] != "c0" || got[have[1]] != "c1" || got[have[2]] != "c2" {
		t.Errorf("Subjects = %v, %v", got, err)
	}
}
