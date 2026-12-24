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

// The store's list of reviewers is whatever a sandbox wrote (#362): the summary is read all
// the same, and only logins of the repository's people who ask for changes are named.
func TestCrossSummaryReviewersAttack(t *testing.T) {
	t.Parallel()
	cid := func(i int) string { return fmt.Sprintf("chg_01J%023d", i) }
	oid := strings.Repeat("a", 40)
	asks := func(login string) string {
		return `{"login":"` + login + `","state":"CHANGES_REQUESTED","insider":true}`
	}
	with := func(state, insider string) string {
		return `[{"login":"octocat","state":` + state + `,"insider":` + insider + `}]`
	}
	lit := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	cases := []struct {
		name, sql string
		head      string
		by        []string
	}{
		{name: "empty text", sql: `''`},
		{name: "truncated", sql: lit(`[{"login":"octocat"`)},
		{name: "a number", sql: `12`},
		{name: "a blob of bytes", sql: `x'8f00ff17'`},
		{name: "a blob of text", sql: `CAST(` + lit(`[`+asks("octocat")+`]`) + ` AS BLOB)`, by: []string{"octocat"}},
		{name: "not UTF-8", sql: `CAST(x'5b7b226c6f67696e223a22ff227d5d' AS TEXT)`},
		{name: "nested past SQLite's depth", sql: lit(strings.Repeat("[", 20000) + strings.Repeat("]", 20000))},
		{name: "nested in one reviewer", sql: lit(`[{"login":"octocat","state":"CHANGES_REQUESTED","insider":true,"x":` +
			strings.Repeat("[", 1200) + strings.Repeat("]", 1200) + `}]`)},
		{name: "control characters", sql: lit(`[` + asks(`a\nb`) + `,` + asks(`\u0000`) + `,` + asks(`a\tb`) + `]`)},
		{name: "full width", sql: lit(`[` + asks("ｏｃｔｏｃａｔ") + `,` + asks("ねこ") + `]`)},
		{name: "a login too long", sql: lit(`[` + asks(strings.Repeat("a", 40)) + `]`)},
		{name: "insider as a string", sql: lit(with(`"CHANGES_REQUESTED"`, `"true"`))},
		{name: "insider as 2", sql: lit(with(`"CHANGES_REQUESTED"`, `2`))},
		{name: "no insider", sql: lit(`[{"login":"octocat","state":"CHANGES_REQUESTED"}]`)},
		{name: "state in another case", sql: lit(with(`"changes_requested"`, `true`))},
		{name: "state as a list", sql: lit(with(`["CHANGES_REQUESTED"]`, `true`))},
		{name: "one head not known", sql: lit(`[]`), head: ""},
		// What is not a list of reviewers names nobody (changesBy's comment).
		{name: "an object, not a list", sql: lit(`{"x":` + asks("octocat") + `}`)},
	}
	c := gitDir(t, true)
	for i, tc := range cases {
		n := i + 1
		head := oid
		if tc.name == "one head not known" {
			head = tc.head
		}
		rawExec(t, c,
			change+`('`+cid(n)+`','mine','main','feat/`+fmt.Sprint(n)+`','o','o','`+oid+`','user',1,'published','A','agent:cli','x','2026-01-02T00:00:00Z')`,
			`INSERT INTO pr_snapshots (`+snapshotCols12Names+`) VALUES ('`+cid(n)+`',`+fmt.Sprint(n)+`,'PR_1','OPEN',0,'`+head+`','main',NULL,NULL,NULL,'[]',
  '{"state":"","items":[]}',`+tc.sql+`,'U','me',1,'x','x','')`)
	}
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatalf("a list of reviewers stops the summary: %v", err)
	}
	got := map[string]review.CrossChange{}
	for _, ch := range s.Changes {
		got[ch.ID] = ch
	}
	if len(got) != len(cases) {
		t.Fatalf("%d changes read, want %d", len(got), len(cases))
	}
	for i, tc := range cases {
		g := got[cid(i+1)]
		if !slices.Equal(g.ChangesBy, tc.by) {
			t.Errorf("%s: asked by %q, want %q", tc.name, g.ChangesBy, tc.by)
		}
		if tc.name == "one head not known" && (g.PRHeadOID != "" || g.HeadOID != oid) {
			t.Errorf("%s: heads %q and %q", tc.name, g.HeadOID, g.PRHeadOID)
		}
	}
}

// The newest new comment of the preview goes with the count of new threads (#362): the
// user's own words, those seen and those of a local thread are not named.
func TestCrossSummaryNewestNewAttack(t *testing.T) {
	t.Parallel()
	oid := strings.Repeat("a", 40)
	tm := func(n int) string { return fmtTime(t0.Add(time.Duration(n) * time.Second)) }
	cid := func(i int) string { return fmt.Sprintf("chg_01J%023d", i) }
	tid := func(i, k int) string { return fmt.Sprintf("th_01J%021d%02d", i, k) }
	seq := 0
	// A comment written at at and copied here at in ("" when not known).
	comment := func(i, k, at int, by, imported string, seen int) string {
		seq++
		return `INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at, origin, gh_node_id, gh_kind, seen, imported_at) VALUES ('` +
			fmt.Sprintf("cm_01J%023d", seq) + `','` + tid(i, k) + `','` + by + `','sent_local','b',1,'` + tm(at) + `','` + tm(at) + `','github','N` +
			fmt.Sprint(seq) + `','review_comment',` + fmt.Sprint(seen) + `,` + imported + `)`
	}
	q := func(s string) string { return "'" + s + "'" }
	cases := []struct {
		name     string
		comments func(i int) []string
		marks    map[int]int // thread → seen at
		newN     int
		by       string
		at       int
	}{
		{name: "the viewer in another case", newN: 0, comments: func(i int) []string {
			return []string{comment(i, 1, 1, "github:ME", "NULL", 0)}
		}},
		{name: "written after but copied before the look", newN: 1, by: "old", at: 1, marks: map[int]int{1: 50},
			comments: func(i int) []string {
				return []string{comment(i, 1, 90, "github:seen", q(tm(40)), 0), comment(i, 1, 1, "github:old", q(tm(60)), 1)}
			}},
		{name: "the newest of two threads", newN: 2, by: "second", at: 20, comments: func(i int) []string {
			return []string{comment(i, 1, 10, "github:first", "NULL", 0), comment(i, 2, 20, "github:second", "NULL", 0),
				comment(i, 2, 30, "github:me", "NULL", 0)}
		}},
		{name: "the newest is no login", newN: 2, by: "", at: 20, comments: func(i int) []string {
			return []string{comment(i, 1, 10, "github:first", "NULL", 0), comment(i, 2, 20, "github:x y", "NULL", 0)}
		}},
		{name: "a time that does not read", newN: 1, by: "", at: 0, comments: func(i int) []string {
			return []string{strings.ReplaceAll(comment(i, 1, 10, "github:first", "NULL", 0), tm(10), "soon")}
		}},
	}
	c := gitDir(t, true)
	for i, tc := range cases {
		n := i + 1
		stmts := []string{
			change + `('` + cid(n) + `','mine','main','feat/` + fmt.Sprint(n) + `','o','o','` + oid + `','user',1,'published','A','agent:cli','x','2026-01-02T00:00:00Z')`,
			`INSERT INTO pr_snapshots (` + snapshotCols12Names + `) VALUES ('` + cid(n) + `',` + fmt.Sprint(n) + `,'PR_1','OPEN',0,'` + oid + `','main',NULL,NULL,NULL,'[]',
  '{"state":"","items":[]}','[]','U','me',1,'x','x','')`,
		}
		for k := 1; k <= 2; k++ {
			stmts = append(stmts, `INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject) VALUES ('`+
				tid(n, k)+`','`+cid(n)+`','open','github:me','x','x','github','T`+fmt.Sprint(n)+`_`+fmt.Sprint(k)+`','line')`)
			if at, ok := tc.marks[k]; ok {
				stmts = append(stmts, `INSERT INTO thread_marks (thread_id, seen_at) VALUES ('`+tid(n, k)+`','`+tm(at)+`')`)
			}
		}
		rawExec(t, c, append(stmts, tc.comments(n)...)...)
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
		g := got[cid(i+1)]
		want := time.Time{}
		if tc.at != 0 {
			want = t0.Add(time.Duration(tc.at) * time.Second)
		}
		if g.States.New != tc.newN || g.NewBy != tc.by || !g.NewAt.Equal(want) {
			t.Errorf("%s: %d new, by %q at %v; want %d, %q, %v", tc.name, g.States.New, g.NewBy, g.NewAt, tc.newN, tc.by, want)
		}
	}
}
