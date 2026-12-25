package webui

import (
	"net/http"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
)

// Attacks on the browser's approval of several layers: picks of what the screen does not
// have, and a layer that changes between the dialog and the answer to it.

func TestPublishLayersAttackPicks(t *testing.T) {
	t.Parallel()
	f := layeredWeb(t)
	sc := f.screen()
	for _, p := range []map[string]any{
		{"what": "stack", "on": false, "layer": f.ids[0]},
		{"what": "draft", "on": true, "layer": "chg_of_another_screen"},
		{"what": "reviewer", "key": "u:nobody", "on": true, "layer": f.ids[0]},
		{"what": "cleanup", "key": "worktree", "on": true, "layer": f.ids[1]},
		{"what": "task", "on": true, "layer": f.ids[0]},
		{"what": "draft", "on": true, "layer": f.change + " "},
	} {
		f.now.add(RefreshGap) // (picks are counted)
		if code, _ := f.pick(sc.ID, 0, p); code != http.StatusBadRequest {
			t.Errorf("%v = %d", p, code)
		}
	}
	if got := f.screen().ApprovalFP; got != sc.ApprovalFP {
		t.Errorf("a refused pick changed the screen: %s, was %s", got, sc.ApprovalFP)
	}
}

// A layer below changes while the dialog is open: the answer to it approves nothing, and
// nothing is pushed.
func TestPublishLayersAttackChangedAtFinish(t *testing.T) {
	t.Parallel()
	for i, name := range []string{"the bottom", "the top"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := layeredWeb(t)
			b := f.beginNow(f.screen())
			title := "べつの題"
			if _, err := f.s.Review.UpdateDescription(bg, actor.UserTUI, "", f.ids[i], &title, nil); err != nil {
				t.Fatal(err)
			}
			code, fo := f.finish(b)
			if code == http.StatusOK && len(fo.Results) > 0 && fo.Results[0].Approved {
				t.Errorf("approved: %+v", fo)
			}
			if len(f.pulls.List()) != 0 || len(f.hub.Asks()) != 0 {
				t.Errorf("made %+v", f.pulls.List())
			}
		})
	}
}
