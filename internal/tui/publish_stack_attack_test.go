package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the screen to publish several layers: ten of them with long names in terminals
// down to very small ones, and y while a layer added by a read again was not looked at.

// tenLayers makes the screen's two layers ten, the topmost the change open.
func tenLayers(pv *readmodel.PublishPreview) {
	low, top := pv.Stack.Layers[0], pv.Stack.Layers[1]
	var ls []readmodel.PublishPreview
	for i := range 9 {
		l := low
		l.ChangeID = fmt.Sprintf("chg_%d", i)
		l.Head = termsafe.Text(fmt.Sprintf("feat/%d-%s", i, strings.Repeat("とても長い名前-", 8)))
		ls = append(ls, l)
	}
	pv.Stack.Layers = append(ls, top)
	pv.Stack.Size = 11
}

func TestPublishLayersAttackTenInSmallTerminals(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{200, 60}, {120, 45}, {80, 24}, {80, 8}, {40, 12}, {20, 6}, {10, 3}, {120, 4}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			t.Parallel()
			m := layersModel(t, size[0], size[1], &layersRec{edit: tenLayers})
			check := func(at string) {
				t.Helper()
				s := screenOf(m)
				if size[0] >= 80 {
					noLinePast(t, s, size[0])
				}
				if n := strings.Count(s, "\n") + 1; size[1] >= 8 && n > size[1] {
					t.Errorf("%s: %d lines", at, n)
				}
			}
			check("opened")
			for i := range 12 {
				press(m, "k")
				check(fmt.Sprint("k", i))
			}
			press(m, "ctrl+f", "ctrl+f", "ctrl+d", "ctrl+u", "ctrl+b", "s", "r")
			check("scrolled")
			press(m, "esc")
			for range 12 {
				press(m, "j")
				check("j")
			}
			if st := pubOf(m).st; st.sel != 0 || st.unseen() >= 0 {
				t.Errorf("at %d, unseen %d", st.sel, st.unseen())
			}
		})
	}
}

// A layer that appears under by a read again is one not looked at: y shows it first, also
// with the reviewers' section of another layer open, where y does nothing.
func TestPublishLayersAttackAddedLayer(t *testing.T) {
	t.Parallel()
	rec := &layersRec{}
	m := layersModel(t, 120, 45, rec)
	press(m, "k") // both seen
	rec.edit = func(pv *readmodel.PublishPreview) {
		added := pv.Stack.Layers[0]
		added.ChangeID, added.Head = "chg_new", "feat/new"
		pv.Stack.Layers = append([]readmodel.PublishPreview{added}, pv.Stack.Layers...)
	}
	hand(m, msgsOf(m.prepare(false, m.keepPub(), "")))
	st := pubOf(m).st
	if st.sel != 2 || st.seen[0] || !st.seen[1] || !st.seen[2] {
		t.Fatalf("read again: %d %v", st.sel, st.seen)
	}
	rec.clk.add(remoteWaitY)
	press(m, "j", "r")
	yes(m) // (in the reviewers' section)
	if len(rec.approvals()) != 0 {
		t.Fatal("approved from the reviewers' section")
	}
	press(m, "esc")
	yes(m)
	if len(rec.approvals()) != 0 || st.sel != 0 {
		t.Errorf("at %d, approved %d", st.sel, len(rec.approvals()))
	}
}
