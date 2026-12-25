package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// #43 の 4: e で本文を直したあと、画面を読み直しているあいだの y は、古い内容を承認しに
// いかない (いくと「内容が変わりました」で断られ、送られない)。読み直しが済めば送れる。
func TestReviewSendYWaitsWhileReadAgain(t *testing.T) {
	t.Parallel()
	m := reviewModel(reviewPV())
	m.opt.Publish = &app.Publish{}
	m.ov = &readmodel.Overview{ID: "c1"}
	m.changeID = "c1"
	if cmd := m.prepareReview(false, ""); cmd == nil {
		t.Fatal("prepareReview made no command")
	}
	if cmd := reviewSendOf(m).key(m, "y"); cmd != nil || reviewSendOf(m).busy {
		t.Fatal("y approved the values from before e while the screen was read again")
	}
	if !strings.Contains(m.status, "読み直しています") {
		t.Errorf("status = %q", m.status)
	}
	m.gotReviewPrep(reviewPrep("c1", reviewPV(), nil))
	if cmd := reviewSendOf(m).key(m, "y"); cmd == nil {
		t.Errorf("y after the screen was read again: status %q", m.status)
	}
}

func TestSendRepliesYWaitsWhileReadAgain(t *testing.T) {
	t.Parallel()
	pv := readmodel.RespondPreview{ChangeID: "c1", Push: true}
	m := &Model{width: 100, height: 40, stack: []view{newOverviewView(), respSend(pv)}}
	m.opt.Publish = &app.Publish{}
	m.ov = &readmodel.Overview{ID: "c1"}
	m.changeID = "c1"
	if cmd := m.prepareRespond(false, ""); cmd == nil {
		t.Fatal("prepareRespond made no command")
	}
	if cmd := sendOf(m).key(m, "y"); cmd != nil || sendOf(m).busy {
		t.Fatal("y approved the values from before e while the screen was read again")
	}
	if !strings.Contains(m.status, "読み直しています") {
		t.Errorf("status = %q", m.status)
	}
}

// The screen to publish one's own pull request, read again after its title and body were
// written (e), holds y the same way until the last read is in.
func TestPublishYWaitsWhileReadAgain(t *testing.T) {
	t.Parallel()
	m := &Model{width: 100, height: 40, stack: []view{newOverviewView()}}
	m.pushView(&pubView{pv: readmodel.PublishPreview{ChangeID: "c1"}})
	m.opt.Publish = &app.Publish{}
	m.ov = &readmodel.Overview{ID: "c1"}
	m.changeID = "c1"
	m.prepare(false, nil, "")
	m.prepare(false, nil, "")
	if cmd := pubOf(m).key(m, "y"); cmd != nil || pubOf(m).busy {
		t.Fatal("y approved while the screen was read again")
	}
	m.gotConfirmRead(pubPrep("c1", readmodel.PublishPreview{ChangeID: "c1"}, nil))
	if cmd := pubOf(m).key(m, "y"); cmd != nil || pubOf(m).busy {
		t.Fatal("y approved after the first of two reads")
	}
	m.gotConfirmRead(pubPrep("c1", readmodel.PublishPreview{ChangeID: "c1"}, nil))
	if pubOf(m).reads != 0 {
		t.Errorf("reads = %d after both answers", pubOf(m).reads)
	}
}

// #43 の 5: what changed after the screen was confirmed (git's hooks and settings, the
// names offered) does not close the screen with an error: it is read again, saying why.
func TestApprovalRefusedForAChangeShowsTheScreenAgain(t *testing.T) {
	t.Parallel()
	for _, err := range []error{app.ErrTooManyPushRuns, app.ErrPickedUnknown, fmt.Errorf("%w (git: x)", app.ErrChanged)} {
		m := reviewModel(reviewPV())
		m.opt.Publish = &app.Publish{}
		m.ov = &readmodel.Overview{ID: "c1"}
		m.changeID = "c1"
		if cmd := m.gotConfirmDone(confirmDoneMsg{id: "c1", kind: readmodel.ScreenReview, err: err}); cmd == nil || !onTop[*sendAllView](m) || reviewSendOf(m) == nil {
			t.Errorf("%v: the review screen closed", err)
		}
		pv := readmodel.RespondPreview{ChangeID: "c1", Push: true}
		m = &Model{width: 100, height: 40, stack: []view{newOverviewView(), respSend(pv)}}
		m.opt.Publish = &app.Publish{}
		m.ov = &readmodel.Overview{ID: "c1"}
		m.changeID = "c1"
		if cmd := m.gotConfirmDone(confirmDoneMsg{id: "c1", kind: readmodel.ScreenRespond, err: err}); cmd == nil || !onTop[*sendAllView](m) || sendOf(m) == nil {
			t.Errorf("%v: the reply screen closed", err)
		}
		if !strings.Contains(m.status, "GitHub から取り込んでいます") {
			t.Errorf("%v: status %q", err, m.status)
		}
	}
	if got := againNote(i18n.Ja, fmt.Errorf("%w (git: bad)", app.ErrChanged)); !strings.Contains(got, "git: bad") {
		t.Errorf("note = %q", got)
	}
}

// e で直して、読み直しが済んでから y を押せば、直した本文が送られる。
func TestSendRepliesEditThenApprove(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	draftedOnScreen(t, f, r)
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "CHANGES_REQUESTED"}}
	})
	r.key("S")
	r.waitFor("@me として送る")
	r.waitFor("[✓] 返信      a.go:3 (rev)")
	r.key("e")
	r.waitFor("─ 返信 a.go:3 (rev) ─")
	r.typeText("NAOSHITA")
	r.key("ctrl+s")
	r.waitUntil("the screen read again", screenWait, func(s string) bool {
		return strings.Contains(s, "NAOSHITA") && strings.Contains(s, "@me として送る") && !strings.Contains(s, "取り込んでいます")
	})
	r.yAgain()
	r.waitFor("2 件を送りました")
	ws := f.pulls.Writes()
	if len(ws) == 0 || ws[0].Op != "AddThreadReply" || !strings.Contains(ws[0].Body, "NAOSHITA") {
		t.Fatalf("writes = %+v", ws)
	}
}
