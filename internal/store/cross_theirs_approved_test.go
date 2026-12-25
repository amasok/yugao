//go:build !windows

package store

import (
	"strings"
	"testing"
)

// The cross-repo view's rows of other people's pull requests say whether the viewer's own
// latest review approves (stacked-prs tasks 4b.5): the snapshot's reviewer of the viewer's
// login, and nobody else's. The list is not trusted: what is not a list of reviewers, a
// login that is not text, and a list too long approve nothing.
func TestCrossTheirsViewerApproved(t *testing.T) {
	t.Parallel()
	snap := func(id, n, reviewers, login string) string {
		return `INSERT INTO pr_snapshots (` + snapshotCols12Names + `) VALUES ('` + id + `',` + n + `,'PR_` + n + `','OPEN',0,'` + strings.Repeat("a", 40) + `','main',NULL,NULL,NULL,'[]',
  '{"state":"","items":[]}',` + reviewers + `,'U',` + login + `,1,'x','x','')`
	}
	cases := []struct {
		n, reviewers, login string
		want                bool
	}{
		{"31", `'[{"login":"me","state":"APPROVED"}]'`, `'me'`, true},
		{"32", `'[{"login":"octocat","state":"APPROVED"},{"login":"me","state":"COMMENTED"}]'`, `'me'`, false},
		{"33", `'[{"login":"me","state":"CHANGES_REQUESTED"}]'`, `'me'`, false},
		{"34", `'not json'`, `'me'`, false},
		{"35", `'{"login":"me","state":"APPROVED"}'`, `'me'`, false},
		{"36", `'["me","APPROVED",7,null,[{"login":"me","state":"APPROVED"}]]'`, `'me'`, false},
		{"37", `'[{"login":"","state":"APPROVED"}]'`, `''`, false},
		{"38", `'[{"login":"6d65","state":"APPROVED"},{"login":7,"state":"APPROVED"}]'`, `x'6d65'`, false},
		{"39", `'[{"login":"me","state":"APPROVED"}' || printf('%.*c', 70000, ' ') || ']'`, `'me'`, false},
		{"40", `'[{"login":"x","state":"APPROVED"},{"login":"me","state":"APPROVED"}]'`, `'me'`, true},
	}
	s := atkTheirsFixture(t, func(id func(string) string) []string {
		var st []string
		for _, c := range cases {
			st = append(st, atkTheirsRow(id(c.n), "b"+c.n, c.n, "2026-01-09T00:00:00Z", `'t'`)...)
			st = append(st, snap(id(c.n), c.n, c.reviewers, c.login))
		}
		// One with no snapshot.
		return append(st, atkTheirsRow(id("41"), "b41", "41", "2026-01-09T00:00:00Z", `'t'`)...)
	})
	got := map[int64]bool{}
	for _, tr := range s.TheirsOpen {
		got[tr.Number] = tr.ViewerApproved
	}
	if len(got) != len(cases)+1 {
		t.Fatalf("rows %d, want %d: %+v", len(got), len(cases)+1, s.TheirsOpen)
	}
	for _, c := range cases {
		var n int64
		for _, r := range c.n {
			n = n*10 + int64(r-'0')
		}
		if got[n] != c.want {
			t.Errorf("#%s reviewers %s login %s: approved %v, want %v", c.n, c.reviewers[:min(len(c.reviewers), 60)], c.login, got[n], c.want)
		}
	}
	if got[41] {
		t.Error("a pull request with no snapshot is approved")
	}
}
