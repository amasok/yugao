package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// When a reading of a confirmation screen is taken (late_msgs_test.go): the messages are
// those the commands make, given back with the model moved on.

// screensOf are the screens of k's type on the stack, the kept screen to send too.
func screensOf(m *Model, k lateKind) (out []view) {
	for _, v := range m.stack {
		one := &Model{stack: []view{v}}
		if k.on(one) {
			out = append(out, v)
		}
	}
	return out
}

// Asked for anew, it opens only on the change and the place it was asked for; a failure is
// said on the change it was asked for, wherever the user is in it.
func TestLatePrepAnew(t *testing.T) {
	t.Parallel()
	eachLate(t, func(t *testing.T, k lateKind) {
		for _, tc := range []struct {
			name              string
			move              func(m *Model)
			opens, waits, say bool // say: a failure is said
		}{
			{"here", func(*Model) {}, true, false, true},
			{"another change", func(m *Model) { m.changeID = "chg_other" }, false, false, false},
			{"no change", func(m *Model) { m.changeID = "" }, false, false, false},
			{"another screen above", func(m *Model) { newRefsOver(m) }, false, false, true},
			{"left and back", func(m *Model) { m.stay++ }, false, false, true},
			{"the help above", func(m *Model) { m.help = true }, false, true, true},
		} {
			for _, fail := range []bool{false, true} {
				m, p, _ := lateModel(t)
				if fail {
					p.err = errors.New("offline")
				}
				got := msgsOf(k.ask(m))
				tc.move(m)
				hand(m, got)
				if want := tc.opens && !fail; k.on(m) != want {
					t.Errorf("%s, fail %v: opened %v", tc.name, fail, !want)
				}
				if want := tc.waits && !fail; (m.lateScr != nil) != want {
					t.Errorf("%s, fail %v: waits %v", tc.name, fail, !want)
				}
				if want := tc.say && fail; (m.isErr && m.status == "offline") != want {
					t.Errorf("%s, fail %v: said %q", tc.name, fail, m.status)
				}
				if want := !tc.opens && !tc.waits && !(tc.say && fail); (m.status == tLateNotOpened.In(m.lang)) != want {
					t.Errorf("%s, fail %v: %q, want that it did not open %v", tc.name, fail, m.status, want)
				}
			}
		}
	})
}

// Read again by the screen open, it takes that screen's place wherever the user is, as long
// as the screen is still there; else nothing of it is shown, its failure neither.
func TestLatePrepAgain(t *testing.T) {
	t.Parallel()
	again := lateAgain()
	again["F"] = func(m *Model) tea.Cmd { return m.openFastForward(viewOf[*ffView](m), "") }
	eachLate(t, func(t *testing.T, k lateKind) {
		if again[k.name] == nil {
			return
		}
		for _, tc := range []struct {
			name string
			move func(m *Model, v view)
			took bool
		}{
			{"here", func(*Model, view) {}, true},
			{"another change", func(m *Model, _ view) { m.changeID = "chg_other" }, true},
			{"another screen above", func(m *Model, _ view) { newRefsOver(m) }, true},
			{"closed", func(m *Model, v view) { m.drop(v) }, false},
			{"closed, another change", func(m *Model, v view) { m.drop(v); m.changeID = "chg_other" }, false},
		} {
			for _, fail := range []bool{false, true} {
				m, p, _ := lateModel(t)
				hand(m, msgsOf(k.ask(m)))
				old := m.top()
				if fail {
					p.err = errors.New("offline")
				}
				got := msgsOf(again[k.name](m))
				tc.move(m, old)
				m.setStatus("before")
				hand(m, got)
				on := screensOf(m, k)
				if want := tc.took && !fail; len(on) > 1 || (len(on) == 1) != want || want && on[0] == old {
					t.Errorf("%s, fail %v: on the stack %v, want a new one %v", tc.name, fail, len(on), want)
				}
				if want := tc.took && fail; (m.isErr && m.status == "offline") != want {
					t.Errorf("%s, fail %v: said %q", tc.name, fail, m.status)
				}
				if !tc.took && m.status != "before" {
					t.Errorf("%s, fail %v: dropped, yet said %q", tc.name, fail, m.status)
				}
			}
		}
	})
}

// A reading for the screen of another change does not touch the one open now; nor does one
// more than were asked for.
func TestLatePrepAgainOfAnother(t *testing.T) {
	t.Parallel()
	eachLate(t, func(t *testing.T, k lateKind) {
		again := lateAgain()[k.name]
		if again == nil {
			return
		}
		for _, name := range []string{"another change", "one too many"} {
			m, _, _ := lateModel(t)
			hand(m, msgsOf(k.ask(m)))
			got := msgsOf(again(m))
			if name == "another change" {
				m.drop(m.top())
				m.changeID, m.ov.ID = "chg_other", "chg_other"
				hand(m, msgsOf(k.ask(m)))
			} else {
				hand(m, got)
			}
			now := m.top()
			if !k.top(m) {
				t.Fatalf("%s: on %T", name, now)
			}
			hand(m, got)
			if on := screensOf(m, k); len(on) != 1 || on[0] != now {
				t.Errorf("%s: the screen open went", name)
			}
		}
	})
}

// The screen to send left for the diff: what is read again for it stays with it, and one
// more than were asked for, or another change's, does not touch it.
func TestLatePrepKept(t *testing.T) {
	t.Parallel()
	for _, k := range lateKinds()[1:3] {
		for _, name := range []string{"asked", "failed", "one too many", "another change's kept"} {
			m, p, _ := lateModel(t)
			hand(m, msgsOf(k.ask(m)))
			ss := m.top().(*sendAllView)
			if name == "failed" {
				p.err = errors.New("offline")
			}
			got := msgsOf(lateAgain()[k.name](m))
			m.drop(ss)
			m.sendKept = ss
			switch name {
			case "one too many":
				ss.reads = 0
			case "another change's kept":
				if ss.rev != nil {
					ss.rev.ChangeID = "chg_other"
				} else {
					ss.resp.ChangeID = "chg_other"
				}
			}
			m.setStatus("before")
			hand(m, got)
			if said := m.status != "before"; k.on(m) || said != (name == "failed") {
				t.Errorf("%s, %s: opened %v, said %q", k.name, name, k.on(m), m.status)
			}
			if want := name == "asked"; m.sendKept == nil || (m.sendKept != ss) != want {
				t.Errorf("%s, %s: read again %v", k.name, name, !want)
			}
			if name == "failed" && (ss.loading || ss.reads != 0) {
				t.Errorf("%s: still being read", k.name)
			}
		}
	}
}

// lookups is lateApprovals whose names are found.
type lookups struct{ *lateApprovals }

func (p lookups) LookupReviewer(_ context.Context, _ actor.Actor, _, name string) (readmodel.PublishReviewer, error) {
	return readmodel.PublishReviewer{ID: "U_" + name, Name: termsafe.TextOf(name), Source: readmodel.SourceTyped, Selected: true}, p.err
}

// A name looked up is added to the screen it was typed on, its line still there, also with
// another change open meanwhile: gone back to, the line takes keys again (#347).
func TestLateLookup(t *testing.T) {
	t.Parallel()
	for i, name := range []string{"P", "S mine"} {
		for _, tc := range []struct {
			name string
			move func(m *Model, v view)
			took bool
		}{
			{"here", func(*Model, view) {}, true},
			{"another screen above", func(m *Model, _ view) { newRefsOver(m) }, true},
			{"another change", func(m *Model, _ view) { m.changeID = "chg_other" }, true},
			{"another change's screen above", func(m *Model, v view) {
				m.changeID = "chg_other"
				if _, ok := v.(*pubView); ok {
					m.pushView(&pubView{pv: readmodel.PublishPreview{ChangeID: "chg_other"}, add: &nameInput{busy: true}})
				} else {
					m.pushView(&sendAllView{resp: &readmodel.RespondPreview{ChangeID: "chg_other"}, add: &nameInput{busy: true}})
				}
			}, true},
			{"left for the diff", func(m *Model, v view) {
				if ss, ok := v.(*sendAllView); ok {
					m.drop(ss)
					m.sendKept = ss
				}
			}, true},
			{"another name typed since", func(_ *Model, v view) {
				if ps, ok := v.(*pubView); ok {
					ps.add = &nameInput{busy: true}
				} else {
					v.(*sendAllView).add = &nameInput{busy: true}
				}
			}, false},
			{"another change's screen", func(m *Model, v view) {
				if ps, ok := v.(*pubView); ok {
					ps.pv.ChangeID = "chg_other"
				} else {
					v.(*sendAllView).resp.ChangeID = "chg_other"
				}
			}, false},
			{"closed", func(m *Model, v view) { m.drop(v) }, false},
			{"the line closed", func(_ *Model, v view) {
				if ps, ok := v.(*pubView); ok {
					ps.add = nil
				} else {
					v.(*sendAllView).add = nil
				}
			}, false},
		} {
			for _, fail := range []bool{false, true} {
				k := lateKinds()[i]
				m, p, _ := lateModel(t)
				m.opt.Publish = lookups{p}
				hand(m, msgsOf(k.ask(m)))
				v := m.top()
				if name == "P" {
					press(m, "r")
				}
				press(m, "a", "k", "i", "t", "e")
				if fail {
					p.err = errors.New("no such name")
				}
				_, cmd := m.Update(keyMsg("enter"))
				got := msgsOf(cmd)
				if len(got) == 0 {
					t.Fatalf("%s: nothing looked up", name)
				}
				tc.move(m, v)
				m.setStatus("before")
				hand(m, got)
				// Added to its screen; said only with its change open, not on another's.
				if want := tc.took && !fail && m.changeID != "chg_other"; (m.status != "before") != want {
					t.Errorf("%s, %s, fail %v: said %q", name, tc.name, fail, m.status)
				}
				if o, ok := m.top().(*sendAllView); ok && view(o) != v && (o.add == nil || !o.add.busy) {
					t.Errorf("%s, %s, fail %v: the other screen's name taken", name, tc.name, fail)
				}
				if o, ok := m.top().(*pubView); ok && view(o) != v && (o.add == nil || !o.add.busy) {
					t.Errorf("%s, %s, fail %v: the other screen's name taken", name, tc.name, fail)
				}
				var in *nameInput
				var names []string
				if ps, ok := v.(*pubView); ok {
					in = ps.add
					for _, r := range ps.pv.Reviewers {
						names = append(names, r.Name.String())
					}
				} else {
					ss := v.(*sendAllView)
					in = ss.add
					for _, r := range ss.resp.Reviewers {
						names = append(names, r.Login.String())
					}
				}
				if want := tc.took && !fail; slices.Contains(names, "kite") != want {
					t.Errorf("%s, %s, fail %v: added %v", name, tc.name, fail, !want)
				}
				if want := tc.took && fail; (in != nil && strings.Contains(in.err, "no such name")) != want {
					t.Errorf("%s, %s, fail %v: why said %v", name, tc.name, fail, !want)
				}
				if in != nil && in.busy == tc.took {
					t.Errorf("%s, %s, fail %v: still looked up %v", name, tc.name, fail, in.busy)
				}
			}
		}
	}
}

// The diff read goes to its screen under another one and with another change open, and to
// none once it is closed.
func TestLateConfirmDiffPlace(t *testing.T) {
	t.Parallel()
	const base, head = "3333333333", "1111111111"
	for name, screen := range confirmDiffKinds {
		for _, tc := range []struct {
			name string
			move func(m *Model, v view)
			took bool
		}{
			{"another screen above", func(m *Model, _ view) { newRefsOver(m) }, true},
			{"another change", func(m *Model, _ view) { m.changeID = "chg_b" }, true},
			{"closed", func(m *Model, v view) { m.drop(v) }, false},
			{"left for the diff", func(m *Model, v view) {
				m.drop(v)
				m.sendKept, _ = v.(*sendAllView)
			}, name != "publish"},
		} {
			m := diffModel(nil)
			m.changeID, m.opt.Publish = "chg_a", &oidDiffs{base: base, head: head}
			v := screen("chg_a", base, head)
			m.pushView(v)
			got := msgsOf(v.key(m, "d"))
			tc.move(m, v)
			hand(m, got)
			if d, why := diffOn(v); (d != nil) != tc.took || why != "" {
				t.Errorf("%s, %s: taken %v %q", name, tc.name, d != nil, why)
			}
		}
	}
}
