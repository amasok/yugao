//go:build !windows

package store

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// What the dashboard's preview says of one's own pull request (#362): who asks for changes,
// the two heads, and who wrote the newest comment not seen and when. The store's values are
// as a sandbox may have written them.
func TestCrossSummaryMineGitHub(t *testing.T) {
	t.Parallel()
	oidA, oidB := strings.Repeat("a", 40), strings.Repeat("b", 40)
	tm := func(n int) string { return fmtTime(t0.Add(time.Duration(n) * time.Second)) }
	cid := func(i int) string { return fmt.Sprintf("chg_01J%023d", i) }
	tid := func(i int) string { return fmt.Sprintf("th_01J%023d", i) }
	seq := 0
	comment := func(i, at int, by string, seen int) string {
		seq++
		return `INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at, origin, gh_node_id, gh_kind, seen) VALUES ('` +
			fmt.Sprintf("cm_01J%023d", seq) + `','` + tid(i) + `','` + by + `','sent_local','b',1,'` + tm(at) + `','` + tm(at) + `','github','N` +
			fmt.Sprint(seq) + `','review_comment',` + fmt.Sprint(seen) + `)`
	}
	rev := func(login, state, insider string) string {
		return `{"login":"` + login + `","state":"` + state + `","insider":` + insider + `}`
	}
	cases := []struct {
		name, reviewers string
		comments        func(i int) []string
		by              []string
		newBy           string
		newAt           int
	}{
		{name: "asked by one", reviewers: `[` + rev("octocat", "CHANGES_REQUESTED", "true") + `,` + rev("rev", "APPROVED", "true") + `,` +
			rev("outsider", "CHANGES_REQUESTED", "false") + `]`, by: []string{"octocat"},
			comments: func(i int) []string {
				return []string{comment(i, 1, "github:rev", 0), comment(i, 5, "github:octocat", 0), comment(i, 7, "github:late", 1), comment(i, 9, "github:me", 0)}
			}, newBy: "octocat", newAt: 5},
		{name: "asked by many", reviewers: `[` + rev("a", "CHANGES_REQUESTED", "true") + `,` + rev("b", "CHANGES_REQUESTED", "true") + `,` +
			rev("c", "CHANGES_REQUESTED", "true") + `,` + rev("d", "CHANGES_REQUESTED", "true") + `]`, by: []string{"a", "b", "c"}},
		{name: "not a login", reviewers: `[` + rev("x y", "CHANGES_REQUESTED", "true") + `]`,
			comments: func(i int) []string { return []string{comment(i, 3, "github:a b", 0)} }, newAt: 3},
		{name: "not JSON", reviewers: `nope`},
		{name: "not a list", reviewers: `"octocat"`},
		{name: "not reviewers", reviewers: `["octocat", 1, null, [2], {"login":["x"],"state":"CHANGES_REQUESTED","insider":true}]`},
		{name: "too long", reviewers: `[` + rev("octocat", "CHANGES_REQUESTED", "true") + `,"` + strings.Repeat("x", maxReviewersJSON) + `"]`},
	}
	c := gitDir(t, true)
	for i, tc := range cases {
		n := i + 1
		stmts := []string{
			change + `('` + cid(n) + `','mine','main','feat/` + fmt.Sprint(n) + `','o','o','` + oidA + `','user',1,'published','A','agent:cli','x','2026-01-02T00:00:00Z')`,
			`INSERT INTO pr_snapshots (` + snapshotCols12Names + `) VALUES ('` + cid(n) + `',` + fmt.Sprint(n) + `,'PR_1','OPEN',0,'` + oidB + `','main','CHANGES_REQUESTED',NULL,NULL,'[]',
  '{"state":"","items":[]}','` + tc.reviewers + `','U','me',1,'x','x','')`,
			`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject) VALUES ('` + tid(n) + `','` + cid(n) +
				`','open','github:rev','x','x','github','T` + fmt.Sprint(n) + `','line')`,
		}
		if tc.comments != nil {
			stmts = append(stmts, tc.comments(n)...)
		}
		rawExec(t, c, stmts...)
	}
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]review.CrossChange{}
	for _, ch := range s.Changes {
		got[ch.ID] = ch
	}
	for i, tc := range cases {
		g, ok := got[cid(i+1)]
		if !ok {
			t.Fatalf("%s: the change is not read", tc.name)
		}
		if !slices.Equal(g.ChangesBy, tc.by) {
			t.Errorf("%s: asked by %q, want %q", tc.name, g.ChangesBy, tc.by)
		}
		if g.HeadOID != oidA || g.PRHeadOID != oidB {
			t.Errorf("%s: heads %q and %q", tc.name, g.HeadOID, g.PRHeadOID)
		}
		want := time.Time{}
		if tc.newAt != 0 {
			want = t0.Add(time.Duration(tc.newAt) * time.Second)
		}
		if g.NewBy != tc.newBy || !g.NewAt.Equal(want) {
			t.Errorf("%s: new by %q at %v, want %q at %v", tc.name, g.NewBy, g.NewAt, tc.newBy, want)
		}
	}
}
