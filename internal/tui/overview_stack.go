package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The stack on the review screen (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 1・3・4 章): the
// line under the tabs that says where the open change is in its stack, J and K that go to
// the layer under and over it on the same tab, and the overview's list of the layers with
// what to do next (the list is the dashboard's preview's, dash_stack.go).

var (
	tPosLoose     = i18n.New("重なり %d/%d %s", "stack %d/%d %s")
	tPosBelow     = i18n.New("%s 下 %s %s", "%s below %s %s")
	tPosAbove     = i18n.New("%s 上 %s %s", "%s above %s %s")
	tPosAboveRef  = i18n.New("%s 上 %s", "%s above %s")
	tPosShort     = i18n.New("%s %s", "%s %s")
	tPosTop       = i18n.New("いちばん上", "the top")
	tPosStaleOf   = i18n.New("⚠ 下 %s が変わった", "⚠ %s below changed")
	tPosBaseMoved = i18n.New("⚠ base が %s に変わった ・ b", "⚠ the base changed to %s · b")
	tPosBaseAny   = i18n.New("⚠ base が変わった ・ b", "⚠ the base changed · b")
	tPosKeyDown   = i18n.New("J 下の段", "J layer below")
	tPosKeyUp     = i18n.New("K 上の段", "K layer above")

	tStackNoStack   = i18n.New("この変更は重なりの段ではありません", "this change is not a layer of a stack")
	tStackReading   = i18n.New("この変更を読んでいます ・ 読み終えてからもう一度", "reading this change · press it again once it is read")
	tStackAtBottom  = i18n.New("いちばん下の段です", "this is the bottom layer")
	tStackAtTop     = i18n.New("いちばん上の段です", "this is the top layer")
	tStackNotOpen   = i18n.New("#%d はまだ開いていません ・ 一覧で enter", "#%d is not opened here yet · enter on the list")
	tStackNotOpenBr = i18n.New("%s はまだ開いていません ・ 一覧で enter", "%s is not opened here yet · enter on the list")
	tStackGoneNum   = i18n.New("#%d は merge 済みです", "#%d is merged")
	tStackGoneAny   = i18n.New("その段は merge 済みです", "that layer is merged")

	tStackHereWord  = i18n.New("今ここ", "you are here")
	tStackThisLayer = i18n.New("この段だけ", "this layer only")
	tStackThreadsOf = i18n.New("この段の分", "of this layer")
	tStackNextRows  = i18n.NewN("下の %d 行", "the %d row below", "the %d rows below")
)

// stackShown is the stack the open change is a layer of, when it has two layers or more
// (nil: none, or the overview is not read).
func (m *Model) stackShown() *readmodel.Stack {
	if m.ov == nil || m.ov.Stack == nil || m.ov.Stack.Size < 2 {
		return nil
	}
	return m.ov.Stack
}

// stackLayerAt is the layer of s at position pos (nil: none).
func stackLayerAt(s *readmodel.Stack, pos int) *readmodel.StackLayer {
	for i := range s.Layers {
		if s.Layers[i].Position == pos {
			return &s.Layers[i]
		}
	}
	return nil
}

// stackLayerRef names layer x in a line: its pull request's number, or its branch.
func stackLayerRef(x *readmodel.StackLayer) string {
	if x.Number > 0 {
		return "#" + itoa(x.Number)
	}
	return cut(oneLine(x.Head), 24)
}

// stackPosLine is the line under the tabs on w cells (design-tui.md 3 章): where the open
// change is in its stack, the layers under and over it, and the keys that go to them, only
// those of a layer that is there. Under a width of 100 the short form. "" for a change in
// no stack.
func (m *Model) stackPosLine(w int) string { return m.stackPos(w, true) }

// stackPos is stackPosLine, with the keys J and K only where they work (keys): the
// screen of stacking again shows the line and does not move between layers.
func (m *Model) stackPos(w int, withKeys bool) string {
	s := m.stackShown()
	if s == nil {
		return ""
	}
	l := m.lang
	wide := w >= navWide
	var here readmodel.StackLayer
	if x := stackLayerAt(s, s.Position); x != nil {
		here = *x
	}
	below, above := stackLayerAt(s, s.Position-1), stackLayerAt(s, s.Position+1)
	head := tStackHead.F(l, s.Position, s.Size)
	if s.Loose > 0 {
		head = tPosLoose.F(l, s.Position, s.Size, gl().Loose)
	}
	parts := []string{stHeader.Render(head)}
	up := func(state bool) string {
		switch {
		case above == nil:
			return tPosTop.In(l)
		case !wide:
			return tPosShort.F(l, gl().UpArrow, stackLayerRef(above))
		case state:
			return tPosAbove.F(l, gl().UpArrow, stackLayerRef(above), stackState(l, *above, here.Section))
		}
		return tPosAboveRef.F(l, gl().UpArrow, stackLayerRef(above))
	}
	switch {
	case here.BaseMoved:
		to := ""
		if bm := m.ov.BaseMoved; bm != nil {
			to = cut(oneLine(bm.To), 24)
		}
		if to == "" {
			parts = append(parts, stWarn.Render(tPosBaseAny.In(l)))
		} else {
			parts = append(parts, stWarn.Render(tPosBaseMoved.F(l, to)))
		}
	case here.Stale != "":
		if below == nil || here.Stale == review.StaleTrunkMoved {
			parts = append(parts, stWarn.Render(tStackTrunkMoved.In(l)), up(false))
		} else {
			parts = append(parts, stWarn.Render(tPosStaleOf.F(l, stackLayerRef(below))), up(false))
		}
	default:
		switch {
		case below == nil:
			parts = append(parts, tPosShort.F(l, gl().DownArrow, cut(oneLine(s.Trunk), 24)))
		case wide:
			parts = append(parts, tPosBelow.F(l, gl().DownArrow, stackLayerRef(below), stackState(l, *below, here.Section)))
		default:
			parts = append(parts, tPosShort.F(l, gl().DownArrow, stackLayerRef(below)))
		}
		parts = append(parts, up(true))
	}
	var keys []string
	switch {
	case !withKeys:
	case wide:
		if below != nil {
			keys = append(keys, tPosKeyDown.In(l))
		}
		if above != nil {
			keys = append(keys, tPosKeyUp.In(l))
		}
	default:
		if below != nil {
			keys = append(keys, "J")
		}
		if above != nil {
			keys = append(keys, "K")
		}
	}
	sep := tSep.In(l)
	if !wide {
		sep = "/"
	}
	return spreadCut(" "+strings.Join(parts, tSep.In(l)), stDim.Render(strings.Join(keys, sep)), w-1)
}

// stackStep goes to the layer under (dir -1, J) or over (dir 1, K) the open change, on
// the tab on show; the history records it as any move to another change (screenKey). A
// layer that is no change here yet (a pull request not taken in, a branch not started) is
// not gone to: opening it asks or reads GitHub, which a key that moves does not start
// (design-tui.md 1 章).
func (t *tabsView) stackStep(m *Model, dir int) tea.Cmd {
	if m.ov == nil {
		// The change is being read (a move just before, or a read that failed): nothing says
		// yet whether it is a layer.
		m.setStatus(tStackReading.In(m.lang))
		return nil
	}
	s := m.stackShown()
	if s == nil {
		m.setStatus(tStackNoStack.In(m.lang))
		return nil
	}
	x := stackLayerAt(s, s.Position+dir)
	switch {
	case x == nil && dir < 0:
		m.setStatus(tStackAtBottom.In(m.lang))
		return nil
	case x == nil:
		m.setStatus(tStackAtTop.In(m.lang))
		return nil
	case x.State == readmodel.StackMerged && x.Number > 0:
		m.setStatus(tStackGoneNum.F(m.lang, x.Number))
		return nil
	case x.State == readmodel.StackMerged:
		m.setStatus(tStackGoneAny.In(m.lang))
		return nil
	case x.ChangeID == "" || !m.stackCanOpen(x.ChangeID):
		if x.Number > 0 {
			m.setStatus(tStackNotOpen.F(m.lang, x.Number))
		} else {
			m.setStatus(tStackNotOpenBr.F(m.lang, stackLayerRef(x)))
		}
		return nil
	}
	kind := navOverview
	switch t.cur {
	case tabComments:
		kind = navThreads
	case tabDiff:
		kind = navDiff
	case tabSpec:
		kind = navSpec
	case tabAgent:
		kind = navAgent
	}
	p := navPlace{kind: kind, change: x.ChangeID}
	if kind == navDiff {
		// The same line of the same file (diff_stack.go).
		m.stackDiffWant(&p, dir, x)
	}
	return m.restore(p)
}

// stackCanOpen reports whether change id is one this screen opens, as the history's
// places are (canGo): in the list read and not closed. A layer with a change's id is a
// change of this store not closed (app's stackEntries), so before the list is read it is.
func (m *Model) stackCanOpen(id string) bool {
	return m.canGo(navPlace{kind: navOverview, change: id})
}

// ovStackLines are the overview's lines of the open change's stack on w cells (design-tui.md
// 4 章): the layers and what to do next, above the agent's box and GitHub's part. Not
// wide (the overview under a width of 100, in one column) the list has no checks' column
// and no word on the layer seen from. nil for a change in no stack.
func (m *Model) ovStackLines(w int, wide bool) []string {
	if m.ov == nil || m.ov.Stack == nil {
		return nil
	}
	s := m.ov.Stack
	opt := stackListOpt{ci: wide}
	if wide {
		opt.here = tStackHereWord.In(m.lang)
		if n := s.Next; n.Kind == readmodel.NextReply && n.Layer == s.Position && n.Count > 0 && n.Count <= readmodel.MaxCount && listsThreads(m.ov) {
			// The comments are the rows of the list of threads below.
			opt.next = stackNextText(m.lang, s) + tSep.In(m.lang) + tStackNextRows.N(m.lang, n.Count, n.Count)
		}
	}
	return stackListLines(m.lang, s, w, opt)
}

// stackThreadsTitle is the heading title of the overview's list of GitHub's threads: of a
// layer of a stack, it says the threads are this layer's.
func (m *Model) stackThreadsTitle(title string) string {
	if m.stackShown() == nil {
		return title
	}
	return title + " " + gl().Rule + " " + tStackThreadsOf.In(m.lang)
}
