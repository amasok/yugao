//go:build !windows

package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// The cross-repo view's mark of a proposal to rewrite a pull request's title and body (#166
// pr-edit c.9): only a published change's proposal has it, and it is not in the JSON
// (status --json stays as it was).
func TestAttackCrossSummaryEditMark(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	at := fmtTime(time.Now().UTC())
	rawExec(t, c,
		change+`('o1','mine','main','feat/open','o','o','o','user',1,'open','O','agent:cli','`+at+`','`+at+`')`,
		change+`('p1','mine','main','feat/pub','o','o','o','user',1,'published','P','agent:cli','`+at+`','`+at+`')`,
		change+`('p2','mine','main','feat/none','o','o','o','user',1,'published','Q','agent:cli','`+at+`','`+at+`')`,
		change+`('p3','mine','main','feat/title','o','o','o','user',1,'published','R','agent:cli','`+at+`','`+at+`')`,
		`UPDATE changes SET pr_number = 1 WHERE id IN ('p1','p2','p3')`,
		`INSERT INTO pr_edits (change_id, body, seen_body, created_by, created_at, updated_at)
  VALUES ('o1','b','`+strings.Repeat("a", 64)+`','user:tui','x','x'), ('p1','b','`+strings.Repeat("a", 64)+`','agent:cli','x','x')`,
		`INSERT INTO pr_edits (change_id, title, seen_title, created_by, created_at, updated_at)
  VALUES ('p3','t','`+strings.Repeat("b", 64)+`','user:tui','x','x')`,
	)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, ch := range s.Changes {
		got[ch.ID] = ch.Edit
	}
	want := map[string]bool{"o1": false, "p1": true, "p2": false, "p3": true}
	for id, w := range want {
		if g, ok := got[id]; !ok || g != w {
			t.Errorf("%s: Edit = %v (present %v), want %v", id, g, ok, w)
		}
	}
	// The row: the mark is in the TUI's row, not in the JSON.
	row := readmodel.CrossRowOf("octo/hello", s.Changes[0])
	row.Edit = true
	b, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(b)), "edit") {
		t.Errorf("the mark is in the JSON: %s", b)
	}
	for _, ch := range s.Changes {
		if ch.Edit {
			if !readmodel.CrossRowOf("octo/hello", ch).Edit {
				t.Errorf("%s: the row lost the mark", ch.ID)
			}
		}
	}
}
