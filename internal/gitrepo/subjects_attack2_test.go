package gitrepo

import (
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Several commits forged among real ones and gone ones: every forged one is left out, every
// real one keeps its subject, and a forged subject with control characters never shows.
func TestSubjectsAttackMixedForgedGoneReal(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	var oids []string
	for i := range 8 {
		r.Write("a", strings.Repeat("x", i+1)+"\n")
		oids = append(oids, r.Commit("c"+strconv.Itoa(i)))
	}
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	forged := map[string]bool{oids[0]: true, oids[3]: true, oids[7]: true}
	for oid := range forged {
		msg := r.Git("cat-file", "commit", oid)
		subj := strings.SplitN(msg, "\n\n", 2)[1]
		forgeLoose(t, r.CommonDir(), oid, "commit", strings.Replace(msg, subj, "evil\x1b[2J\n", 1))
	}
	gone := strings.Repeat("1", 40)
	ask := append(append([]string{gone}, oids...), gone)
	got, err := repo.Subjects(ctx, ask)
	if err != nil {
		t.Fatal(err)
	}
	for i, oid := range oids {
		s, ok := got[oid]
		switch {
		case forged[oid] && ok:
			t.Errorf("forged c%d given as %q", i, s)
		case !forged[oid] && s != "c"+strconv.Itoa(i):
			t.Errorf("real c%d = %q, %v", i, s, ok)
		}
	}
	if _, ok := got[gone]; ok || len(got) != 5 {
		t.Errorf("got = %v", got)
	}
}

// Every commit forged: an empty answer without an error.
func TestSubjectsAttackAllForged(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a", "a\n")
	one := r.Commit("one")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	msg := r.Git("cat-file", "commit", one)
	forgeLoose(t, r.CommonDir(), one, "commit", strings.Replace(msg, "one", "two", 1)+"\n")
	got, err := repo.Subjects(ctx, []string{one})
	if err != nil || len(got) != 0 {
		t.Errorf("Subjects = %v, %v", got, err)
	}
}
