package gitfixture

import (
	"strings"
	"testing"
)

// Repo.Date is the repository's own: it dates the commits made through Commit and through
// Git, leaves another repository on the fixed date, and clearing it goes back to the fixed
// one (the tests run in parallel, so it must not reach the process's environment).
func TestRepoDateIsTheReposOwn(t *testing.T) {
	a, b := New(t), New(t)
	const fixed = "2026-01-01T00:00:00Z"
	const mine = "2025-03-04T05:06:07Z"
	dates := func(r *Repo) (string, string) {
		return strings.TrimSpace(r.Git("log", "-1", "--format=%aI")), strings.TrimSpace(r.Git("log", "-1", "--format=%cI"))
	}
	norm := func(s string) string { return strings.Replace(s, "+00:00", "Z", 1) }

	a.Date = mine
	a.Write("x.txt", "1\n")
	a.Commit("dated")
	if au, co := dates(a); norm(au) != mine || norm(co) != mine {
		t.Errorf("Commit with Date: author %s, committer %s, want %s", au, co, mine)
	}
	a.Git("commit", "-q", "--allow-empty", "-m", "via git")
	if au, co := dates(a); norm(au) != mine || norm(co) != mine {
		t.Errorf("Git(commit) with Date: author %s, committer %s, want %s", au, co, mine)
	}

	b.Write("y.txt", "1\n")
	b.Commit("other")
	if au, co := dates(b); norm(au) != fixed || norm(co) != fixed {
		t.Errorf("another repository: author %s, committer %s, want %s", au, co, fixed)
	}

	a.Date = ""
	a.Write("x.txt", "2\n")
	a.Commit("fixed again")
	if au, co := dates(a); norm(au) != fixed || norm(co) != fixed {
		t.Errorf("Date cleared: author %s, committer %s, want %s", au, co, fixed)
	}
}
