//go:build !windows

package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The cross reading cuts prj at 65 and asagao at 38 before it checks them (#216): the edges
// of the form, a value longer than the cut (its first 64 are of the form: it must not pass
// as them), NUL, a writer's name near-missed, and a column that is not text.
func TestAttackCrossSummaryRefsEdges(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	at := fmtTime(time.Now().UTC())
	ins := func(id, head string) string {
		return change + `('` + id + `','mine','main','` + head + `','o','o','o','user',1,'open','T','agent:cli','` + at + `','` + at + `')`
	}
	a64, a65, a200 := strings.Repeat("a", 64), strings.Repeat("a", 65), strings.Repeat("a", 200)
	desk32 := "desk:" + strings.Repeat("9", 32)
	type tc struct {
		id, set string
		want    review.Refs
	}
	cases := []tc{
		{"e01", `prj = '` + a64 + `', prj_by = 'agent', asagao = '` + strings.Repeat("7", 20) + `', asagao_by = 'agent'`,
			review.Refs{Prj: a64, PrjBy: actor.KindAgent, Asagao: strings.Repeat("7", 20), AsagaoBy: actor.KindAgent}},
		{"e02", `prj = '` + a65 + `', prj_by = 'agent', asagao = '` + strings.Repeat("7", 21) + `', asagao_by = 'agent'`, review.Refs{}},
		{"e03", `prj = '` + a200 + `', prj_by = 'user', asagao = 'desk:` + strings.Repeat("9", 200) + `', asagao_by = 'user'`,
			review.Refs{PrjBy: actor.KindUser, AsagaoBy: actor.KindUser}},
		{"e04", `prj = 'ok', prj_by = 'agent', asagao = '` + desk32 + `', asagao_by = 'user'`,
			review.Refs{Prj: "ok", PrjBy: actor.KindAgent, Asagao: desk32, AsagaoBy: actor.KindUser}},
		{"e05", `prj = 'a' || char(0) || 'b', prj_by = 'agent', asagao = '1' || char(0) || '2', asagao_by = 'agent'`,
			// SQLite and the driver cut or wash the NUL first: what is left is of the form, and clean.
			review.Refs{Prj: "a", PrjBy: actor.KindAgent, Asagao: "1", AsagaoBy: actor.KindAgent}},
		{"e06", `prj = 'ok', prj_by = 'agent' || char(0), asagao = '5', asagao_by = char(0) || 'user'`,
			review.Refs{Prj: "ok", PrjBy: actor.KindAgent}},
		{"e07", `prj = 'ok', prj_by = 'User', asagao = '5', asagao_by = 'agent:cli'`, review.Refs{}},
		{"e08", `prj = 'ok', prj_by = 'agent' || char(10), asagao = '5' || char(10), asagao_by = 'user'`, review.Refs{AsagaoBy: actor.KindUser}},
		{"e09", `prj = NULL, prj_by = NULL, asagao = NULL, asagao_by = NULL`, review.Refs{}},
		{"e10", `prj = x'6162', prj_by = x'7573657200', asagao = x'3132', asagao_by = 'agent'`, review.Refs{Prj: "ab", PrjBy: actor.KindUser, Asagao: "12", AsagaoBy: actor.KindAgent}},
		{"e11", `prj = '` + strings.Repeat("a", 64) + `', prj_by = 'agent' || '` + strings.Repeat(" ", 40) + `', asagao = '1', asagao_by = 'user'`,
			review.Refs{Asagao: "1", AsagaoBy: actor.KindUser}},
		{"e12", `prj = '.dot', prj_by = 'agent', asagao = 'desk:UP', asagao_by = 'user'`, review.Refs{AsagaoBy: actor.KindUser}},
	}
	stmts := []string{`PRAGMA ignore_check_constraints = ON`}
	for i, x := range cases {
		stmts = append([]string{ins(x.id, "feat/"+x.id)}, stmts...)
		_ = i
	}
	for _, x := range cases {
		stmts = append(stmts, `UPDATE changes SET `+x.set+` WHERE id = '`+x.id+`'`)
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
	got := map[string]review.CrossChange{}
	for _, ch := range s.Changes {
		got[ch.ID] = ch
	}
	for _, x := range cases {
		ch, ok := got[x.id]
		if !ok {
			t.Errorf("%s: not read", x.id)
			continue
		}
		if ch.Refs != x.want {
			t.Errorf("%s: refs = %+v, want %+v", x.id, ch.Refs, x.want)
		}
		b, err := json.Marshal(readmodel.CrossRowOf("octo/hello", ch))
		if err != nil {
			t.Fatal(err)
		}
		js := string(b)
		if strings.Contains(js, "_by") || strings.Contains(js, `\u0000`) || strings.Contains(js, `\u0001`) || strings.Contains(js, `\n`) {
			t.Errorf("%s: row %s", x.id, js)
		}
		if (x.want.Prj != "") != strings.Contains(js, `"prj"`) || (x.want.Asagao != "") != strings.Contains(js, `"asagao"`) {
			t.Errorf("%s: row %s", x.id, js)
		}
	}
}
