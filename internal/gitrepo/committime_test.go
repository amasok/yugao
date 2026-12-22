package gitrepo

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// When a commit was made is read from the bytes checked: its zone does not move it, and
// what does not read is no time, never an error.
func TestCommitTime(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	const sec = "1797933000" // 2026-12-22T08:30:00Z
	want := time.Unix(1797933000, 0).UTC()
	commit := func(committer string) string {
		return "tree " + strings.Repeat("a", 40) + "\nauthor A <a@example.com> 1 +0000\n" + committer + "\n\nsubject\n\ncommitter X <x@example.com> 5 +0000\n"
	}
	for name, tc := range map[string]struct {
		data string
		want time.Time
	}{
		"utc":             {commit("committer A <a@example.com> " + sec + " +0000"), want},
		"another zone":    {commit("committer A <a@example.com> " + sec + " +0900"), want},
		"a zone behind":   {commit("committer A <a@example.com> " + sec + " -1130"), want},
		"> in the name":   {commit("committer A> 7 +0000 <a@example.com> " + sec + " +0000"), want},
		"none":            {commit("encoding x"), time.Time{}},
		"no time":         {commit("committer A <a@example.com>"), time.Time{}},
		"no zone":         {commit("committer A <a@example.com> " + sec), time.Time{}},
		"a bad zone":      {commit("committer A <a@example.com> " + sec + " +09:0"), time.Time{}},
		"negative":        {commit("committer A <a@example.com> -5 +0000"), time.Time{}},
		"a sign":          {commit("committer A <a@example.com> +" + sec + " +0000"), time.Time{}},
		"zero":            {commit("committer A <a@example.com> 0 +0000"), time.Time{}},
		"not a number":    {commit("committer A <a@example.com> 12x +0000"), time.Time{}},
		"too large":       {commit("committer A <a@example.com> 99999999999999999999999 +0000"), time.Time{}},
		"the future":      {commit("committer A <a@example.com> 1797940000 +0000"), time.Time{}},
		"in a signature":  {commit("gpgsig x\n committer A <a@example.com> " + sec + " +0000"), time.Time{}},
		"in the message":  {"tree x\n\ncommitter A <a@example.com> " + sec + " +0000\n", time.Time{}},
		"nothing written": {"", time.Time{}},
	} {
		if got := commitTime([]byte(tc.data), now); !got.Equal(tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// Commits gives each commit its committer's time.
func TestCommitsHaveTheirTime(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	r.Date = "2026-11-01T09:00:00+09:00"
	r.Write("f", "1")
	r.Commit("one")
	r.Date = "2099-01-01T00:00:00Z"
	r.Write("f", "2")
	r.Commit("two")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := repo.Commits(ctx, base, r.Head())
	if err != nil || len(cs) != 2 {
		t.Fatalf("%+v %v", cs, err)
	}
	for _, c := range cs {
		want := time.Time{}
		if c.Subject == "one" {
			want = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		}
		if !c.At.Equal(want) {
			t.Errorf("%s: %v, want %v", c.Subject, c.At, want)
		}
	}
}
