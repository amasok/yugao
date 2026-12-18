//go:build !windows

package store

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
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
// (#216, change-refs tasks 2.4), open and closed, checked again: a value not of its form, a
// writer neither user nor agent, and an agent's key without a value are none.
func TestCrossSummaryReadsRefs(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	at := fmtTime(time.Now().UTC())
	ins := func(id, state, head string) string {
		return change + `('` + id + `','mine','main','` + head + `','o','o','o','user',1,'` + state + `','T','agent:cli','` + at + `','` + at + `')`
	}
	rawExecOne(t, c,
		ins("o1", "open", "feat/a"), ins("o2", "published", "feat/b"), ins("o3", "open", "feat/c"),
		ins("o4", "open", "feat/d"), ins("x1", "closed", "feat/e"),
		`UPDATE changes SET prj = 'prj-security', prj_by = 'user', asagao = '1209876543210987', asagao_by = 'agent' WHERE id = 'o1'`,
		`UPDATE changes SET prj_by = 'user', asagao = 'desk:3f9a0c1d2e4b5a69', asagao_by = 'agent' WHERE id = 'o2'`,
		`UPDATE changes SET prj = 'web.v2', prj_by = 'agent' WHERE id = 'x1'`,
		`PRAGMA ignore_check_constraints = ON`,
		// Rewritten: a control character, one past the longest, an upper case, a writer
		// that is neither.
		`UPDATE changes SET prj = 'a' || char(27) || '[2J', prj_by = 'user', asagao = '`+strings.Repeat("1", 21)+`', asagao_by = 'agent' WHERE id = 'o3'`,
		`UPDATE changes SET prj = '`+strings.Repeat("a", 65)+`', prj_by = 'agent', asagao = 'desk:ABC', asagao_by = 'root' WHERE id = 'o4'`,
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
	got := map[string]review.Refs{}
	for _, ch := range append(append([]review.CrossChange{}, s.Changes...), s.Closed...) {
		got[ch.ID] = ch.Refs
	}
	want := map[string]review.Refs{
		"o1": {Prj: "prj-security", PrjBy: actor.KindUser, Asagao: "1209876543210987", AsagaoBy: actor.KindAgent},
		"o2": {PrjBy: actor.KindUser, Asagao: "desk:3f9a0c1d2e4b5a69", AsagaoBy: actor.KindAgent},
		"o3": {PrjBy: actor.KindUser},
		"o4": {},
		"x1": {Prj: "web.v2", PrjBy: actor.KindAgent},
	}
	for id, w := range want {
		if g, ok := got[id]; !ok || g != w {
			t.Errorf("%s: refs = %+v (present %v), want %+v", id, g, ok, w)
		}
	}
	// The row: the values, never the writers; none is no key.
	for _, ch := range s.Changes {
		b, err := json.Marshal(readmodel.CrossRowOf("octo/hello", ch))
		if err != nil {
			t.Fatal(err)
		}
		js := string(b)
		if strings.Contains(js, "_by") || strings.Contains(js, `\u001b`) {
			t.Errorf("%s: row %s", ch.ID, js)
		}
		w := want[ch.ID]
		if strings.Contains(js, `"prj"`) != (w.Prj != "") || strings.Contains(js, `"asagao"`) != (w.Asagao != "") {
			t.Errorf("%s: row %s, want %+v", ch.ID, js, w)
		}
		if w.Prj != "" && !strings.Contains(js, `"prj":"`+w.Prj+`"`) || w.Asagao != "" && !strings.Contains(js, `"asagao":"`+w.Asagao+`"`) {
			t.Errorf("%s: row %s, want %+v", ch.ID, js, w)
		}
	}
}
