package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// d on a confirmation screen: the diff read is shown only on the screen of the change and
// the commits it was read for.

// oidDiffs is Options.Publish reading the diffs only, from base to head, its file named
// after the change.
type oidDiffs struct {
	Publisher
	base, head string
	err        error
}

func (p *oidDiffs) diff(id string) (readmodel.Diff, error) {
	return readmodel.Diff{BaseOID: p.base, HeadOID: p.head,
		Files: []readmodel.DiffFile{{Path: termsafe.PathText(id + ".go"), Status: "added"}}}, p.err
}

func (p *oidDiffs) UnreviewedDiff(_ context.Context, id, _ string) (readmodel.Diff, error) {
	return p.diff(id)
}
func (p *oidDiffs) FixDiff(_ context.Context, id string) (readmodel.Diff, error) { return p.diff(id) }

// confirmDiffKinds make the screen of change id whose diff is of base..head.
var confirmDiffKinds = map[string]func(id, base, head string) view{
	"publish": func(id, base, head string) view {
		pv := pubPV(id)
		pv.UnreviewedOf, pv.HeadOID = base, head
		return &pubView{pv: pv}
	},
	"respond": func(id, base, head string) view {
		pv := respPV(id)
		pv.Unreviewed, pv.UnreviewedOf, pv.LocalOID = 1, base, head
		return respSend(pv)
	},
	"fix": func(id, base, head string) view {
		pv := respPV(id)
		pv.LocalOID = head
		pv.Fix = &readmodel.RespondFix{HeadOID: base, OID: head}
		return respSend(pv)
	},
}

func diffOn(v view) (*readmodel.Diff, string) {
	if ps, ok := v.(*pubView); ok {
		return ps.diff, ps.diffErr
	}
	ss := v.(*sendAllView)
	return ss.diff, ss.diffErr
}

func TestConfirmDiffOfItsScreen(t *testing.T) {
	t.Parallel()
	const base, head, other = "3333333333", "1111111111", "4444444444"
	for name, screen := range confirmDiffKinds {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// asked is the model with d pressed on a's screen, and what was read for it.
			asked := func(p *oidDiffs) (*Model, view, tea.Msg) {
				m := diffModel(nil)
				m.changeID, m.opt.Publish = "chg_a", p
				v := screen("chg_a", base, head)
				m.pushView(v)
				cmd := v.key(m, "d")
				if cmd == nil {
					t.Fatal("d read nothing")
				}
				return m, v, cmd()
			}

			m, v, msg := asked(&oidDiffs{base: base, head: head})
			m.Update(msg)
			if d, why := diffOn(v); d == nil || why != "" || !strings.Contains(screenOf(m), "chg_a.go") {
				t.Errorf("its own diff: %v %q", d, why)
			}

			// Another change's screen, or the same change's of other commits, is there instead.
			for what, now := range map[string]view{
				"another change": screen("chg_b", base, head),
				"another head":   screen("chg_a", base, other),
				"another base":   screen("chg_a", other, head),
			} {
				for _, err := range []error{nil, errors.New("offline")} {
					m, v, msg := asked(&oidDiffs{base: base, head: head, err: err})
					m.drop(v)
					m.pushView(now)
					if what == "another change" {
						m.changeID = "chg_b"
					}
					m.Update(msg)
					if d, why := diffOn(now); d != nil || why != "" {
						t.Errorf("%s (%v): took %v %q", what, err, d, why)
					}
				}
			}

			// The commits moved while it was read: not shown, and why is said.
			for _, p := range []*oidDiffs{{base: base, head: other}, {base: other, head: head}} {
				m, v, msg := asked(p)
				m.Update(msg)
				if d, why := diffOn(v); d != nil || why == "" {
					t.Errorf("of %s..%s: took %v %q", p.base, p.head, d, why)
				}
				// Asked again, the right one takes its place.
				v.key(m, "d")
				p.base, p.head = base, head
				m.Update(v.key(m, "d")())
				if d, why := diffOn(v); d == nil || why != "" {
					t.Errorf("read again: %v %q", d, why)
				}
			}
		})
	}
}
