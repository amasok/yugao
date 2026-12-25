package tui

import (
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The choice of the base a branch is stacked on (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 11 章): the rows picked with j and k, and how the layers stand on the one
// picked. The screen to start a planned branch (cross_planned.go) and the one to change
// the base of a change before its pull request (set_base.go) draw it.

var (
	tBasePick      = i18n.New("base ─ どこに積むか ─ j/k で選ぶ", "base ─ what to stack on ─ j/k picks")
	tBaseCommits   = i18n.NewN("コミット %d", "%d commit", "%d commits")
	tBaseNearest   = i18n.New("いちばん近いブランチ (おすすめ)", "the nearest branch (suggested)")
	tBaseTrunk     = i18n.New("積まずに、全部を 1 つの変更にする", "not stacked: all in one change")
	tBaseNow       = i18n.New("今の base", "the base now")
	tBaseNowNear   = i18n.New("今の base ・ いちばん近いブランチ", "the base now · the nearest branch")
	tBaseNowTrunk  = i18n.New("今の base ・ 積まずに、全部を 1 つの変更にする", "the base now · not stacked: all in one change")
	tBaseNowFar    = i18n.New("今の base ・ 履歴の途中にありません", "the base now · not in the history")
	tBaseUnpushed  = i18n.New("push 前: push まで差分は広く出ます", "not pushed: a wider diff until then")
	tBaseStacked   = i18n.New("こう積まれます", "it will be stacked so")
	tBaseStarting  = i18n.New("今から始める", "to be started now")
	tBaseThis      = i18n.New("この変更", "this change")
	tBaseNotHere   = i18n.New("まだ yugao にない", "not in yugao yet")
	tBaseHere      = i18n.New("PR の前の変更", "a change before its PR")
	tBaseTogether  = i18n.New("一緒に始める ─ space 入れる / 外す", "start together ─ space takes in / leaves out")
	tBaseLowerBase = i18n.New("base は %s", "base %s")
	tBaseTitles    = i18n.New("題は変更・PR の題か、最新のコミットの 1 行目。GitHub には何も送りません",
		"Titles: the change's or PR's, or the newest commit's. Nothing goes to GitHub")
)

// basePick is the choices with the one picked.
type basePick struct {
	b   readmodel.BaseChoices
	cur int
	// with is how many of the layers under the base picked (below) are started together
	// with the branch, the base's own first.
	with int
}

func newBasePick(b readmodel.BaseChoices, cur int) *basePick {
	p := &basePick{b: b, cur: max(min(cur, len(b.List)-1), 0)}
	p.with = len(p.below())
	return p
}

// at is the choice picked.
func (p *basePick) at() readmodel.BaseCandidate { return p.b.List[p.cur] }

// below are the layers under the branch that may be started together with it, the base
// picked first.
func (p *basePick) below() []readmodel.BaseCandidate {
	out := p.b.Below(p.at().Branch)
	return out[:min(len(out), review.MaxBaseCandidates)]
}

// together are the layers started with the branch, the bottom one first.
func (p *basePick) together() []readmodel.BaseCandidate {
	below := p.below()[:p.with]
	out := make([]readmodel.BaseCandidate, 0, len(below))
	for i := len(below) - 1; i >= 0; i-- {
		out = append(out, below[i])
	}
	return out
}

// move picks another base; every layer that may be started with it is taken in.
func (p *basePick) move(by int) {
	p.cur = max(min(p.cur+by, len(p.b.List)-1), 0)
	p.with = len(p.below())
}

// toggle leaves the lowest of the layers started together out, and after the last of them
// takes all in again.
func (p *basePick) toggle() {
	if p.with--; p.with < 0 {
		p.with = len(p.below())
	}
}

// nameCells is the width of the names' column on w cells.
func (p *basePick) nameCells(w int) int {
	n := cellWidth(oneLine(p.b.Head))
	for _, c := range p.b.List {
		n = max(n, cellWidth(oneLine(c.Branch)))
	}
	return min(n, max(w*3/10, 10))
}

// rows are the bases to pick from.
func (p *basePick) rows(l i18n.Lang, w int) []string {
	out := []string{rule(own(tBasePick.In(l)), w)}
	nw := p.nameCells(w)
	cw, sw := 0, 0
	size := func(c readmodel.BaseCandidate) string {
		if !c.Sized {
			return ""
		}
		return "+" + itoa(c.Added) + " −" + itoa(c.Removed)
	}
	for _, c := range p.b.List {
		cw = max(cw, cellWidth(tBaseCommits.N(l, c.Commits, c.Commits)))
		sw = max(sw, cellWidth(size(c)))
	}
	for i, c := range p.b.List {
		mark := "( )"
		if i == p.cur {
			mark = "(" + gl().New + ")"
		}
		note := ""
		switch {
		case c.Current && c.Trunk:
			note = tBaseNowTrunk.In(l)
		case c.Unpushed:
			note = tBaseUnpushed.In(l)
		case c.Current && c.Far && !c.InHistory:
			note = tBaseNowFar.In(l)
		case c.Current && i == 0 && !c.Far:
			note = tBaseNowNear.In(l)
		case c.Current:
			note = tBaseNow.In(l)
		case c.Trunk:
			note = tBaseTrunk.In(l)
		case i == 0 && !c.Far:
			note = tBaseNearest.In(l)
		}
		line := cut(" "+mark+" "+fit(oneLine(c.Branch), nw)+"  "+fit(tBaseCommits.N(l, c.Commits, c.Commits), cw)+"  "+
			fit(size(c), sw)+"  "+note, w)
		if i == p.cur {
			line = stHeader.Render(line)
		}
		out = append(out, line)
	}
	return out
}

// short are the rows for a screen with no room for all: must, the bases around the one
// picked and the layers started with it. ok is false when even what y starts has no room.
func (p *basePick) short(l i18n.Lang, w, room int, must []string) (out []string, ok bool) {
	bases, lower := p.rows(l, w)[1:], p.lowerRows(l, w)
	if len(lower) > 0 {
		lower = lower[1:]
	}
	n := room - len(must) - len(lower)
	ok = n >= 1
	n = min(max(n, 1), len(bases))
	from := max(min(p.cur-n/2, len(bases)-n), 0)
	out = append(out, must...)
	out = append(out, bases[from:from+n]...)
	return append(out, lower...), ok
}

// figure is how the layers stand on the base picked, the branch itself first with
// headNote.
func (p *basePick) figure(l i18n.Lang, w int, headNote string) []string {
	nw := p.nameCells(w)
	tw := cellWidth(oneLine(p.b.Title))
	for _, c := range p.b.List {
		tw = max(tw, cellWidth(oneLine(c.Title)))
	}
	tw = min(tw, max(w-nw-3-2-2-18, 8))
	row := func(name, title termsafe.Text, note string) string {
		return cut("   "+fit(oneLine(name), nw)+"  "+fit(oneLine(title), tw)+"  "+note, w)
	}
	out := []string{rule(tBaseStacked.In(l), w), row(p.b.Head, p.b.Title, headNote)}
	trunk := p.b.List[len(p.b.List)-1].Branch
	seen := map[termsafe.Text]bool{trunk: true, p.b.Head: true}
	for name := p.at().Branch; name != "" && !seen[name]; {
		seen[name] = true
		c, ok := p.b.Of(name)
		if !ok {
			// A layer's base that is no choice itself: only its name is known here.
			out = append(out, cut("   "+oneLine(name), w))
			break
		}
		note := tBaseNotHere.In(l)
		switch {
		case c.Number > 0:
			note = "PR #" + itoa(c.Number)
		case c.ChangeID != "":
			note = tBaseHere.In(l)
		}
		out = append(out, row(c.Branch, c.Title, note))
		name = c.Under
	}
	return append(out, stDim.Render(cut("   "+oneLine(trunk), w)))
}

// lowerRows are the layers that may be started together (none: nothing).
func (p *basePick) lowerRows(l i18n.Lang, w int) []string {
	below := p.below()
	if len(below) == 0 {
		return nil
	}
	nw := p.nameCells(w)
	out := []string{rule(own(tBaseTogether.In(l)), w)}
	for i, c := range below {
		box := "[ ]"
		if i < p.with {
			box = "[" + own("✓") + "]"
		}
		out = append(out, cut(" "+box+" "+fit(oneLine(c.Branch), nw)+"  "+tBaseLowerBase.F(l, oneLine(c.Under)), w))
	}
	return out
}
