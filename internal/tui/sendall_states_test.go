package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The states only the screen to send has (openspec/changes/archive/2026-12-25-approval-flow design-tui.md
// 4 章), each held by a test that fails without it. Those of sendKept read while it is left
// are late_prep_test.go's and late_told_send_test.go's; kindBack and cramped are
// approve_proposal_screen_test.go's.

// yOnly: on the agent's APPROVE only y waits its second, not the keys that change what is
// sent; so too once it is read again the same. Read again with something else, every key
// waits.
func TestApproveProposalOnlyYWaits(t *testing.T) {
	t.Parallel()
	m, p, _ := proposedModel(t)
	again := func() { hand(m, msgsOf(m.prepareReview(false, ""))) }
	first := func() bool { return reviewSendOf(m).rows()[0].selected() }
	was := first()
	if press(m, "space"); first() == was {
		t.Fatalf("space waited with y (%q)", m.status)
	}
	again()
	if !reviewSendOf(m).asProposed() {
		t.Fatal("read again, the kind is not the proposal's")
	}
	if press(m, "space"); first() != was {
		t.Errorf("read again the same, space waited (%q)", m.status)
	}
	if yes(m); len(p.got) != 0 {
		t.Error("y sent the proposal's APPROVE at once")
	}

	p.pv.Lines = slices.Clone(p.pv.Lines)
	p.pv.Lines[0].Body += " (rewritten)"
	again()
	if !reviewSendOf(m).asProposed() {
		t.Fatal("read again changed, the kind is not the proposal's")
	}
	if press(m, "space"); first() != was {
		t.Error("read again with another text, space did not wait")
	}
	if yes(m); len(p.got) != 0 {
		t.Error("y sent the text read again at once")
	}
}

// leaving: once v left the agent's APPROVE on a screen held for more, the v after it is not
// swallowed either, also when the screen was read again the same in between.
func TestApproveProposalLeavingIsCarried(t *testing.T) {
	t.Parallel()
	m, _, _ := proposedModel(t)
	again := func() { hand(m, msgsOf(m.prepareReview(false, ""))) }
	ss := reviewSendOf(m)
	ss.yOnly = false
	m.holdY(ss)
	again()
	press(m, "v")
	if r := reviewSendOf(m).rev; r.Event != readmodel.ReviewRequestChanges || r.FromProposal {
		t.Fatalf("v: %q, from the proposal %v", r.Event, r.FromProposal)
	}
	again()
	press(m, "v")
	if r := reviewSendOf(m).rev; r.Event != readmodel.ReviewComment {
		t.Errorf("v after the screen was read again: %q (%q)", r.Event, m.status)
	}
}

// told: what w did is said again after the last of the readings on their way, which may
// fail: then the screen closes and both are said.
func TestSendToldAfterTheLastRead(t *testing.T) {
	t.Parallel()
	const told = "withdrawn"
	for _, k := range sendKinds(t) {
		for _, fail := range []bool{false, true} {
			m, p, _ := lateModel(t)
			hand(m, msgsOf(k.ask(m)))
			ss := m.top().(*sendAllView)
			ss.told = told
			again := lateAgain()[k.name]
			first, second := again(m), again(m)
			hand(m, msgsOf(first))
			now, _ := m.top().(*sendAllView)
			if now == nil || now == ss || !now.loading || m.status != told {
				t.Fatalf("%s: after the first reading on %T, said %q", k.name, m.top(), m.status)
			}
			m.setStatus("said since")
			if fail {
				p.err = errors.New("offline")
			}
			hand(m, msgsOf(second))
			last, _ := m.top().(*sendAllView)
			switch {
			case fail && (last != nil || !m.isErr || !strings.Contains(m.status, told) || !strings.Contains(m.status, "offline")):
				t.Errorf("%s: the last reading failed: on %T, said %q", k.name, m.top(), m.status)
			case !fail && (last == nil || last.loading || m.status != told):
				t.Errorf("%s: after the last reading on %T, said %q", k.name, m.top(), m.status)
			}
		}
	}
}

// sendKept: the screen left for the diff is let go once it is opened anew (as it was
// left), closed, or approved.
func TestSendKeptIsLetGo(t *testing.T) {
	t.Parallel()
	for _, k := range sendKinds(t) {
		m, _, _ := lateModel(t)
		hand(m, msgsOf(k.ask(m)))
		ss := m.top().(*sendAllView)
		ss.drawn = true
		m.drop(ss)
		m.sendKept = ss
		hand(m, msgsOf(k.ask(m)))
		now, _ := m.top().(*sendAllView)
		if now == nil || now == ss || !now.drawn || m.sendKept != nil {
			t.Errorf("%s: opened anew on %T, as left %v, kept %v", k.name, m.top(), now != nil && now.drawn, m.sendKept != nil)
		}

		// Gone back to with H, it is on show and kept till it is read again.
		m.sendKept = now
		hand(m, msgsOf(lateAgain()[k.name](m)))
		if read, _ := m.top().(*sendAllView); read == nil || read == now || m.sendKept != nil {
			t.Errorf("%s: read again on %T, kept %v", k.name, m.top(), m.sendKept != nil)
		}
		m.sendKept, _ = m.top().(*sendAllView)
		if press(m, "esc"); k.on(m) || m.sendKept != nil {
			t.Errorf("%s: esc: open %v, kept %v", k.name, k.on(m), m.sendKept != nil)
		}

		m, p, _ := lateModel(t)
		hand(m, msgsOf(k.ask(m)))
		m.sendKept = m.top().(*sendAllView)
		_, cmd := m.Update(keyMsg("y"))
		hand(m, msgsOf(cmd))
		if p.n != 1 || k.on(m) || m.sendKept != nil {
			t.Errorf("%s: approved %d: open %v, kept %v (%q)", k.name, p.n, k.on(m), m.sendKept != nil, m.status)
		}
	}
}
