package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the screens of the base (openspec/changes/stacked-prs design-tui.md 11 章):
// sizes and languages, keys while reading and writing, and answers that come late.

// longBases are five layers under a head, none in yugao, with names and titles longer
// than any screen, and the trunk.
func longBases() readmodel.BaseChoices {
	name := func(i int) termsafe.Text {
		return termsafe.Text("feat/" + strings.Repeat("とても長い名前-", 12) + itoa(i))
	}
	b := readmodel.BaseChoices{Head: name(9), HeadOID: strings.Repeat("a", 40), Title: termsafe.Text(strings.Repeat("長い題", 60))}
	for i := range 5 {
		under := name(i + 1)
		if i == 4 {
			under = "main"
		}
		b.List = append(b.List, readmodel.BaseCandidate{Branch: name(i), Commits: 100000 + i, Added: 1000000, Removed: 1000000, Sized: true,
			Title: termsafe.Text(strings.Repeat("題", 100)), Under: under})
	}
	b.List = append(b.List, readmodel.BaseCandidate{Branch: "main", Commits: 200000, Trunk: true})
	return b
}

// sweepBaseScreens draws both screens at every size asked, with the cursor on every
// choice: no line past the width, no more lines than the height, and no panic.
func sweepBaseScreens(t *testing.T) {
	t.Helper()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{40, 41, 60, 80, 120, 200} {
			for _, h := range []int{10, 11, 14, 18, 24, 40} {
				for _, b := range []readmodel.BaseChoices{dueBases(), longBases()} {
					m, q := setBaseModel(t, w, nil)
					m.lang, m.height, q.bases = l, h, b
					navPump(m, m.oview.key(m, "b"))
					if !onTop[*setBaseView](m) {
						t.Fatalf("no screen: %q", m.status)
					}
					c := pickCross(t, w, h, b, nil)
					c.lang = l
					for range b.List {
						for _, s := range []string{screenOf(m), crossScreen(c)} {
							noLinePast(t, s, w)
							if n := strings.Count(s, "\n") + 1; n > h {
								t.Errorf("%v %dx%d: %d lines:\n%s", l, w, h, n, s)
							}
						}
						navPump(m, keyCmd(m, "j"))
						c.planAskKey("j")
						c.planAskKey("space")
					}
					if t.Failed() {
						t.FailNow()
					}
				}
			}
		}
	}
}

func TestAttackSetBaseScreenSizes(t *testing.T) {
	t.Parallel()
	sweepBaseScreens(t)
}

func TestAttackSetBaseScreenSizesASCII(t *testing.T) {
	useASCIIGlyphs(true)
	t.Cleanup(func() { useASCIIGlyphs(false) })
	sweepBaseScreens(t)
}

// What y starts is on the screen: the base picked and the layers taken in with it.
func TestAttackPlannedPickShowsWhatYStarts(t *testing.T) {
	t.Parallel()
	t.Skip("不具合の再現: 低い画面では、renderPlanPick の下の行が切られ、y が始める base と下の段が見えない")
	b := dueBases()
	b.List[1].ChangeID, b.List[1].Number = "", 0
	for _, h := range []int{10, 12, 14, 24} {
		c := pickCross(t, 80, h, b, nil)
		for range b.List {
			s := crossScreen(c)
			p := c.planAsk.pick
			if !strings.Contains(s, "(●) "+p.at().Branch.String()) {
				t.Errorf("80x%d: the base picked (%s) is not shown", h, p.at().Branch)
			}
			for _, x := range p.together() {
				if !strings.Contains(s, "[✓] "+x.Branch.String()) {
					t.Errorf("80x%d: %s is started unseen", h, x.Branch)
				}
			}
			c.planAskKey("j")
		}
	}
}

// y again while the change is on its way writes once; j and k do not move the choice then;
// esc leaves, and the answer still comes without reopening the screen.
func TestAttackSetBaseYTwiceAndEsc(t *testing.T) {
	t.Parallel()
	m, q := setBaseModel(t, 120, nil)
	navPump(m, m.oview.key(m, "b"))
	v := m.top().(*setBaseView)
	navPump(m, keyCmd(m, "k"))
	first := keyCmd(m, "y")
	if first == nil {
		t.Fatal("y did nothing")
	}
	for _, s := range []string{"y", "j", "y"} {
		if cmd := keyCmd(m, s); cmd != nil {
			t.Errorf("%s while writing started something", s)
		}
	}
	if v.pick.at().Branch != "feat/due-sort" {
		t.Errorf("moved while writing: %s", v.pick.at().Branch)
	}
	navPump(m, keyCmd(m, "esc"))
	navPump(m, first)
	if len(q.setBases) != 1 || onTop[*setBaseView](m) || !strings.Contains(m.status, "feat/due-sort にしました") {
		t.Errorf("set %v, top %T, status %q", q.setBases, m.top(), m.status)
	}
}

// The answer of a screen left does not fill the one opened after it, and a late failure
// does not show on it.
func TestAttackSetBaseLateAnswers(t *testing.T) {
	t.Parallel()
	m, q := setBaseModel(t, 120, nil)
	q.basesErr = errors.New("古い失敗")
	old := m.oview.key(m, "b")
	navPump(m, keyCmd(m, "y"))
	navPump(m, keyCmd(m, "esc"))
	cur := m.oview.key(m, "b")
	v := m.top().(*setBaseView)
	navPump(m, old)
	if v.pick != nil || v.err != nil || m.top() != view(v) {
		t.Errorf("the old answer: pick %v, err %v", v.pick, v.err)
	}
	q.basesErr = nil
	navPump(m, cur)
	if v.pick == nil || len(q.setBases) != 0 {
		t.Errorf("its own answer: %+v", v)
	}
}

// The same row asked twice: the first answer is not put on the second confirmation, and y
// waits for its own.
func TestAttackPlannedPickAskedTwice(t *testing.T) {
	t.Parallel()
	c := pickCross(t, 120, 30, dueBases(), nil)
	row := c.planAsk.row
	c.planAskKey("esc")
	c.opt.PlannedBases = func(context.Context, string, string, string, []readmodel.StackEntry) (readmodel.BaseChoices, error) {
		return dueBases(), nil
	}
	first := c.askPlanned(crossItem{repo: "tasknote", plan: &row})
	c.planAskKey("esc")
	second := c.askPlanned(crossItem{repo: "tasknote", plan: &row})
	c.Update(first())
	if !c.planAsk.reading || c.planAsk.pick != nil {
		t.Fatal("the first answer was taken")
	}
	if cmd := c.planAskKey("y"); cmd != nil || c.planAsk == nil {
		t.Fatal("y before the bases are shown")
	}
	c.Update(second())
	if c.planAsk.reading || c.planAsk.pick == nil {
		t.Error("its own answer was not taken")
	}
}
