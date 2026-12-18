package readmodel

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// change-refs (#216): the read models check the references again, whatever the caller hands
// them (design.md 5 章): a value not of its form, a writer neither user nor agent, an agent's
// key with no value. Nothing of a hostile value is in the JSON.
func TestAttackReadModelsCheckRefsAgain(t *testing.T) {
	t.Parallel()
	hostile := map[string]review.Refs{
		"control": {Prj: "a\x1b[2J", PrjBy: actor.KindAgent, Asagao: "1\n2", AsagaoBy: actor.KindAgent},
		"long":    {Prj: strings.Repeat("a", 65), PrjBy: actor.KindUser, Asagao: strings.Repeat("1", 21), AsagaoBy: actor.KindUser},
		"form":    {Prj: "Upper", PrjBy: actor.KindAgent, Asagao: "desk:ABC", AsagaoBy: actor.KindAgent},
		"writer":  {Prj: "p", PrjBy: "agent:cli", Asagao: "42", AsagaoBy: "root"},
		"nobody":  {Prj: "p", Asagao: "42"},
		"bidi":    {Prj: "a‮b", PrjBy: actor.KindAgent, Asagao: "4​2", AsagaoBy: actor.KindAgent},
		"empty":   {PrjBy: actor.KindAgent, AsagaoBy: actor.KindAgent},
	}
	for name, refs := range hostile {
		sum := FromChange(review.Change{ID: "chg_x", Refs: refs}, "octo/hello", ThreadCounts{})
		req := RequestOf(review.Request{ID: "req_x"}, 1, refs, time.Now())
		row := CrossRowOf("octo/hello", review.CrossChange{ID: "chg_x", State: "open", Refs: refs})
		for what, v := range map[string]any{"summary": sum, "request": req, "row": row} {
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			js := string(b)
			for _, bad := range []string{`\u001b`, `‮`, `​`, `\n`, "Upper", "ABC", "root", "agent:cli"} {
				if strings.Contains(js, bad) {
					t.Errorf("%s %s: %q in %s", name, what, bad, js)
				}
			}
			if strings.Contains(js, `"prj":`) || strings.Contains(js, `"asagao":`) {
				t.Errorf("%s %s: a value passed: %s", name, what, js)
			}
		}
		// The writer of a key the user cleared is kept; no other.
		if name == "long" && (sum.PrjBy != "user" || sum.AsagaoBy != "user") {
			t.Errorf("long: the user's cleared keys: %+v", sum)
		}
		if name != "long" && (sum.PrjBy != "" || sum.AsagaoBy != "") {
			t.Errorf("%s: writers %q %q", name, sum.PrjBy, sum.AsagaoBy)
		}
	}
	// A good pair passes, with the writers only on the summary.
	ok := review.Refs{Prj: "prj-a", PrjBy: actor.KindAgent, Asagao: "desk:ab12", AsagaoBy: actor.KindUser}
	sum := FromChange(review.Change{ID: "chg_x", Refs: ok}, "octo/hello", ThreadCounts{})
	req := RequestOf(review.Request{ID: "req_x"}, 1, ok, time.Now())
	row := CrossRowOf("octo/hello", review.CrossChange{ID: "chg_x", State: "open", Refs: ok})
	if sum.Prj != "prj-a" || sum.PrjBy != "agent" || sum.Asagao != "desk:ab12" || sum.AsagaoBy != "user" ||
		req.Prj != "prj-a" || req.Asagao != "desk:ab12" || row.Prj != "prj-a" || row.Asagao != "desk:ab12" {
		t.Errorf("%+v %+v %+v", sum, req, row)
	}
}
