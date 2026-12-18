//go:build !windows

package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// rawExecOne runs stmts on one plain connection (so that a PRAGMA holds for the rest).
func rawExecOne(t *testing.T, c string, stmts ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+Path(c))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// The cross reading (status --json, get_status, the dashboard) reads a change's references
// (#216, change-refs design.md 3・5 章), open and closed, checked again in the SQL: a row
// not of its form is dropped, at most 8 a change.
func TestCrossSummaryReadsRefs(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	at := fmtTime(time.Now().UTC())
	ins := func(id, state, head string) string {
		return change + `('` + id + `','mine','main','` + head + `','o','o','o','user',1,'` + state + `','T','agent:cli','` + at + `','` + at + `')`
	}
	ref := func(id, key, value, by string) string {
		return `INSERT INTO change_refs (change_id, key, value, written_by) VALUES ('` + id + `', ` + key + `, ` + value + `, '` + by + `')`
	}
	stmts := []string{
		ins("o1", "open", "feat/a"), ins("o2", "published", "feat/b"), ins("o3", "open", "feat/c"),
		ins("x1", "closed", "feat/e"),
		ref("o1", `'prj'`, `'prj-security'`, "user"), ref("o1", `'asana'`, `'https://app.asana.com/0/1/2'`, "agent"),
		ref("o2", `'jira'`, `NULL`, "user"),
		ref("x1", `'prj'`, `'web.v2'`, "agent"),
		`PRAGMA ignore_check_constraints = ON`,
		ref("o3", `'esc'`, `'PRJ' || char(27) || '[2J'`, "agent"),
		ref("o3", `'long'`, `'`+strings.Repeat("v", 201)+`'`, "agent"),
		ref("o3", `'who'`, `'v'`, "root"),
		ref("o3", `'none'`, `NULL`, "agent"),
	}
	for i := range 20 {
		stmts = append(stmts, ref("o2", fmt.Sprintf("'m%02d'", i), `'v'`, "agent"))
	}
	rawExecOne(t, c, stmts...)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]review.Refs{}
	for _, ch := range append(append([]review.CrossChange{}, s.Changes...), s.Closed...) {
		got[ch.ID] = ch.Refs
	}
	if g := got["o1"]; len(g) != 2 || g[0].Key != "asana" || g[1].Key != "prj" || g[1].By != kU {
		t.Errorf("o1: %+v", g)
	}
	if g := got["o2"]; len(g) != review.MaxRefs || g[0].Key != "jira" || g[0].Value != "" || g[7].Key != "m06" {
		t.Errorf("o2: %+v", g)
	}
	if g := got["o3"]; len(g) != 0 {
		t.Errorf("o3: %+v", g)
	}
	if g := got["x1"]; len(g) != 1 || g[0].Value != "web.v2" {
		t.Errorf("x1: %+v", g)
	}
	// The row: the values only, never the writers; none is no key.
	for _, ch := range s.Changes {
		b, err := json.Marshal(readmodel.CrossRowOf("octo/hello", ch))
		if err != nil {
			t.Fatal(err)
		}
		js := string(b)
		if strings.Contains(js, "refs_by") || strings.Contains(js, `\u001b`) {
			t.Errorf("%s: row %s", ch.ID, js)
		}
		switch ch.ID {
		case "o1":
			if !strings.Contains(js, `"refs":{"asana":"https://app.asana.com/0/1/2","prj":"prj-security"}`) {
				t.Errorf("o1: %s", js)
			}
		case "o3":
			if strings.Contains(js, `"refs"`) {
				t.Errorf("o3: %s", js)
			}
		}
	}
}
