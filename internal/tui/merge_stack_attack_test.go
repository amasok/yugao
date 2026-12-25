package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen of a stack at every width, with all the layers and long words.
func TestMergeStackAttackWidths(t *testing.T) {
	t.Parallel()
	long := termsafe.Text(strings.Repeat("長い題と long words ", 12))
	rec := &stackRec{edit: func(pv *readmodel.MergePreview) {
		var ls []readmodel.MergeStackLayer
		for i := range 12 {
			x := pv.Stack.Layers[0]
			x.Number, x.Title, x.Head = 100000+i, long, long
			if i >= 10 {
				x.Why = long
			}
			ls = append(ls, x)
		}
		pv.Stack.Layers, pv.Stack.Merging, pv.Stack.Max = ls, 10, 10
		pv.Base, pv.Viewer = long, long
	}}
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		m := stackMergeModel(t, 120, rec)
		m.lang = lang
		for _, w := range []int{40, 41, 59, 60, 79, 80, 99, 100, 119, 120, 160, 200} {
			m.width = w
			noLinePast(t, screenOf(m), w)
			// The screen cuts what is past its edge: the lines themselves fit too.
			noLinePast(t, strings.Join(viewOf[*mergeView](m).stackLines(lang, w), "\n"), w)
		}
	}
}

// The result of a merge closes its screen also under another one.
func TestMergeStackAttackUnderAnotherScreen(t *testing.T) {
	t.Parallel()
	m := stackMergeModel(t, 120, &stackRec{})
	_, cmd := m.Update(keyMsg("y"))
	hand(m, msgsOf(cmd))
	m.Update(sendMsg{res: atIt})
	m.pushView(m.newTabs(tabOverview))
	top := m.top()
	m.Update(sendMsg{res: bothIn, follow: true})
	if viewOf[*mergeView](m) != nil || m.top() != top {
		t.Errorf("the screen %v, top %T", viewOf[*mergeView](m), m.top())
	}
}
