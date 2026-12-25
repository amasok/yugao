package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The confirmation screens that send the title and body, opened from a group's screen
// (#253): what the group approves is what the user chose and saw on them.

// groupSend is sendRec that approves groups too.
type groupSend struct {
	*sendRec
	groups [][]readmodel.Screen
}

func (p *groupSend) ApproveGroup(_ context.Context, _ actor.Actor, _ string, _ int, pvs []readmodel.Screen) ([]outbox.Op, error) {
	p.groups = append(p.groups, pvs)
	return nil, nil
}

func (p *groupSend) Send(context.Context) (readmodel.SendResult, error) {
	return readmodel.SendResult{}, nil
}

// groupConfirm is the group of one item of kind, whose confirmation screen is open on top
// of the group's as enter opens it.
func groupConfirm(t *testing.T, kind string) (*Model, *groupSend, *groupClock) {
	t.Helper()
	open := pubConfirm
	if kind == readmodel.ScreenEdit {
		open = editConfirm
	}
	m, rec := open(t, 80, 60, 1)
	pressing(m, "esc")
	scr, _ := readmodel.GroupScreenOf(readmodel.GroupScreenIn{ID: groupTestID, Rev: 1, CreatedBy: "agent:mcp:claude", CreatedAt: canvasNow,
		Items:      []readmodel.GroupItemIn{{N: 1, ChangeID: m.ov.ID, Kind: kind, State: review.GroupWaiting}},
		Approvable: []int{1}})
	pub, clk := &groupSend{sendRec: rec}, &groupClock{now: canvasNow}
	m.opt.Groups, m.opt.Publish, m.opt.Now = &fakeGroups{scr: scr}, pub, clk.Now
	hand(m, msgsOf(m.openGroup(groupTestID)))
	g, ok := m.top().(*groupView)
	if !ok {
		t.Fatalf("on %T, not the group's screen", m.top())
	}
	g.opened[1] = true
	if kind == readmodel.ScreenEdit {
		hand(m, msgsOf(m.prepareEdit("")))
	} else {
		hand(m, msgsOf(m.prepare(false, &pubKeep{}, "")))
	}
	if _, ok := m.top().(confirmScreen); !ok || g.children[1] == nil {
		t.Fatalf("on %T, the item's screen is not the group's child: %q", m.top(), m.status)
	}
	return m, pub, clk
}

// approveGroup presses y twice on the group's screen and gives back what was approved.
func approveGroup(t *testing.T, m *Model, pub *groupSend, clk *groupClock) readmodel.Screen {
	t.Helper()
	if !onTop[*groupView](m) {
		t.Fatalf("on %T, not the group's screen", m.top())
	}
	g := m.top().(*groupView)
	hand(m, msgsOf(g.load(m))) // (pressing does not hand the group's reading, nor hand what follows)
	_, cmd := m.Update(keyMsg("y"))
	hand(m, msgsOf(cmd))
	if g.loading {
		hand(m, msgsOf(g.load(m)))
	}
	clk.add(2 * time.Second)
	_, cmd = m.Update(keyMsg("y"))
	hand(m, msgsOf(cmd))
	if len(pub.groups) == 0 {
		return nil
	}
	return pub.groups[len(pub.groups)-1][0]
}

// The choices stay when the item's screen is closed before it is read again: the group
// approves them on the title and body as they are then.
func TestGroupKeepsChoicesOfAScreenClosedWhileRead(t *testing.T) {
	t.Parallel()
	for _, wait := range []bool{true, false} {
		m, pub, clk := groupConfirm(t, readmodel.ScreenPublish)
		pressing(m, "D", "r", " ", "r", "c")
		theBody(t, m)
		pub.pub.Body, pub.pub.BodyThreads = bodyShorter, 0
		got := pressing(m, "esc")
		if wait {
			hand(m, got)
		}
		pressing(m, "esc")
		hand(m, got)
		pv, ok := approveGroup(t, m, pub, clk).(readmodel.PublishPreview)
		if !ok || !pv.Draft || pv.Reviewers[0].Selected || !pv.Reviewers[1].Selected || pv.Body != bodyShorter {
			t.Errorf("waited %v: approved draft %v, %+v, %q (%q)", wait, pv.Draft, pv.Reviewers, pv.Body, m.status)
		}
	}
}

// The item's screen closed as reading it again failed: the group keeps its choices, and
// approves them on the title and body as they are then.
func TestGroupKeepsChoicesOfAScreenNotReadAgain(t *testing.T) {
	t.Parallel()
	for _, naming := range []bool{false, true} {
		m, pub, clk := groupConfirm(t, readmodel.ScreenPublish)
		pressing(m, "D", "c")
		theBody(t, m)
		pub.pub.Body, pub.pub.BodyThreads = bodyShorter, 0
		pub.err = errors.New("offline")
		got := pressing(m, "esc")
		if naming {
			pressing(m, "r", "a", "k")
		}
		hand(m, got)
		if naming {
			pressing(m, "esc")
		}
		pub.err = nil
		pv, ok := approveGroup(t, m, pub, clk).(readmodel.PublishPreview)
		if !ok || !pv.Draft || pv.Body != bodyShorter {
			t.Errorf("naming %v: approved draft %v, %q (%q)", naming, pv.Draft, pv.Body, m.status)
		}
	}
}

// A name typed with a is not in what is read again: the group does not approve without it
// unsaid, and does once the item's screen was opened again.
func TestGroupTypedReviewerLostIsSaid(t *testing.T) {
	t.Parallel()
	m, pub, clk := groupConfirm(t, readmodel.ScreenPublish)
	ps := pubOf(m)
	ps.pv.Reviewers = append(ps.pv.Reviewers, readmodel.PublishReviewer{ID: "U9", Name: "typed", Source: readmodel.SourceTyped, Selected: true})
	pressing(m, "c", "esc", "esc")
	if pv := approveGroup(t, m, pub, clk); pv != nil || !m.isErr || !strings.Contains(m.status, "a で足した") {
		t.Fatalf("approved %+v, %q", pv, m.status)
	}
	g := m.top().(*groupView)
	g.opened[1] = true
	hand(m, msgsOf(m.prepare(false, &pubKeep{}, "")))
	pressing(m, "esc")
	if approveGroup(t, m, pub, clk) == nil {
		t.Errorf("not approved once opened again: %q", m.status)
	}
}

// The task's link left out on the item's screen is left out of what the group approves.
func TestGroupKeepsTheLinkLeftOut(t *testing.T) {
	t.Parallel()
	for _, again := range []bool{false, true} {
		m, pub, clk := groupConfirm(t, readmodel.ScreenPublish)
		pub.pub.TaskLink = "https://app.asana.com/0/0/1"
		hand(m, msgsOf(m.prepare(false, m.keepPub(), "")))
		clk.add(remoteWaitY) // (it reads another thing now)
		pressing(m, "t")
		if again { // closed while it is read again
			pressing(m, "c", "esc")
		}
		pressing(m, "esc")
		pv, ok := approveGroup(t, m, pub, clk).(readmodel.PublishPreview)
		if !ok || !pv.TaskOff {
			t.Errorf("again %v: the link left out is approved: %+v", again, pv)
		}
	}
}

// E's screen closed while it is read again: the group reads its own, not the one before.
func TestGroupRewriteClosedWhileRead(t *testing.T) {
	t.Parallel()
	m, pub, clk := groupConfirm(t, readmodel.ScreenEdit)
	m.stack[len(m.stack)-2].(*groupView).picks[1] = choice{screen: pub.edit} // of a screen closed before
	pressing(m, "c")
	pub.edit.AfterBody = termsafe.TextOf("書き直した本文")
	pressing(m, "esc", "esc")
	pv, ok := approveGroup(t, m, pub, clk).(readmodel.EditPreview)
	if !ok || pv.AfterBody.String() != "書き直した本文" {
		t.Errorf("approved %q (%q)", pv.AfterBody.String(), m.status)
	}
}

// A choice made while the screen is read again stays.
func TestBodyConfirmChoiceWhileRead(t *testing.T) {
	t.Parallel()
	m, _ := pubConfirm(t, 100, 40, 1)
	got := pressing(m, "c", "esc")
	pressing(m, "D")
	hand(m, got)
	if !pubOf(m).draft {
		t.Error("D pressed while it was read is gone")
	}
}

// P or E pressed twice: the second reading, in after c opened the title and body's screen,
// does not come up over it.
func TestBodyConfirmOpenedTwice(t *testing.T) {
	t.Parallel()
	for name, open := range bodyConfirms {
		m, rec := open(t, 100, 40, 1)
		pressing(m, "c")
		theBody(t, m)
		if name == "publish" {
			m.Update(pubPrep(m.ov.ID, rec.pub, nil))
		} else {
			m.Update(editPrep(m.ov.ID, rec.edit, nil))
		}
		theBody(t, m)
		hand(m, pressing(m, "esc"))
		if v, ok := m.top().(interface{ rereading() bool }); !ok || v.rereading() || rec.reads != 1 {
			t.Errorf("%s: %d readings, on %T still read again", name, rec.reads, m.top())
		}
		// One asked for while the title and body's screen is up counts itself out.
		pressing(m, "c")
		cmd := m.prepareEdit("")
		if name == "publish" {
			cmd = m.prepare(false, m.keepPub(), "")
		}
		hand(m, readings(cmd))
		theBody(t, m)
		hand(m, pressing(m, "esc"))
		if v, ok := m.top().(interface{ rereading() bool }); !ok || v.rereading() {
			t.Errorf("%s: on %T, read again for ever", name, m.top())
		}
	}
}

// The rows of E begin in the same column, the title's too when it stays.
func TestEditTitleKeptLinesUp(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80, 50} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, _ := editConfirm(t, w, 44, 0)
			m.lang = l
			want := "  題       (変えない)"
			if l == i18n.En {
				want = "  title    (kept)"
			}
			if out := strings.ReplaceAll(screenOf(m), "│", " "); !strings.Contains(out, "\n"+want) {
				t.Errorf("w %d %v: the title is out of line:\n%s", w, l, out)
			}
		}
	}
}

// From what c says on a published change's overview to the title and body: E, then c.
func TestBodyFromOverviewThroughE(t *testing.T) {
	t.Parallel()
	m, rec := editConfirm(t, 120, 44, 0)
	pressing(m, "esc")
	if !onTop[*overviewView](m) {
		t.Fatalf("on %T, not the overview", m.top())
	}
	pressing(m, "c")
	if m.status != tBodyFromE.In(m.lang) || !onTop[*overviewView](m) {
		t.Fatalf("c says %q on %T", m.status, m.top())
	}
	hand(m, pressing(m, "E"))
	if v := toSendOf(m); v == nil || v.sel != sendEditKey {
		t.Fatalf("E is on %T: %q", m.top(), m.status)
	}
	pressing(m, "c")
	theBody(t, m)
	wantLines(t, screenOf(m), "題と本文 ─ ", "PR のあと")
	hand(m, pressing(m, "esc"))
	if !onTop[*sendView](m) || rec.reads != 2 || confirmsSent(rec) != 0 {
		t.Errorf("back on %T after %d readings", m.top(), rec.reads)
	}
}
