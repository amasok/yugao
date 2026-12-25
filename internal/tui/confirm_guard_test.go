package tui

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// What every confirmation screen does the same with y, and how each ends with what came of
// its approval (openspec/changes/archive/2026-12-25-approval-flow design-tui.md 1・3 章). The expectations are
// written by hand: they are what the screens did before they shared a frame.

// guardPub is lateApprovals that also sends, counting that and the readings.
type guardPub struct {
	*lateApprovals
	sent, reads int
}

func (p *guardPub) Send(context.Context) (readmodel.SendResult, error) {
	p.sent++
	return readmodel.SendResult{}, nil
}

func (p *guardPub) Prepare(ctx context.Context, by actor.Actor, id string, again bool) (readmodel.PublishPreview, error) {
	p.reads++
	return p.lateApprovals.Prepare(ctx, by, id, again)
}

func (p *guardPub) PrepareRespond(ctx context.Context, by actor.Actor, id string, again bool) (readmodel.RespondPreview, error) {
	p.reads++
	return p.lateApprovals.PrepareRespond(ctx, by, id, again)
}

func (p *guardPub) PrepareReview(ctx context.Context, by actor.Actor, id string, again bool) (readmodel.ReviewPreview, error) {
	p.reads++
	return p.lateApprovals.PrepareReview(ctx, by, id, again)
}

// guardModel is a model with k's screen open.
func guardModel(t *testing.T, k lateKind) (*Model, *guardPub) {
	t.Helper()
	m, late, _ := lateModel(t)
	p := &guardPub{lateApprovals: late}
	m.opt.Publish = p
	hand(m, msgsOf(k.ask(m)))
	if !k.top(m) {
		t.Fatalf("not opened: %T %q", m.top(), m.status)
	}
	return m, p
}

// pastes are what holds a y, one alone and among lines.
var pastes = []string{"y", "yyyy", "y\ny\n", " yv1p-+dDt"}

// What is pasted is no key: it approves nothing and leaves the screen and its choices.
func TestGuardPasteApprovesNothing(t *testing.T) {
	t.Parallel()
	eachLate(t, func(t *testing.T, k lateKind) {
		m, p := guardModel(t, k)
		was, shown := m.top(), screenOf(m)
		for _, s := range pastes {
			_, cmd := m.Update(tea.PasteMsg{Content: s})
			hand(m, msgsOf(cmd))
			if p.n != 0 {
				t.Fatalf("pasting %q approved %d", s, p.n)
			}
			if m.top() != was || screenOf(m) != shown {
				t.Fatalf("pasting %q changed the screen:\n%s", s, screenOf(m))
			}
		}
		if yes(m); p.n != 1 {
			t.Errorf("y typed after it approved %d (%q)", p.n, m.status)
		}
	})
}

// The group's screen, before its first y and once its second would approve.
func TestGuardPasteApprovesNoGroup(t *testing.T) {
	t.Parallel()
	m, _, pub, clk := groupModel(t, "")
	paste := func() {
		t.Helper()
		shown := screenOf(m)
		for _, s := range pastes {
			_, cmd := m.Update(tea.PasteMsg{Content: s})
			mrun(m, cmd)
		}
		if len(pub.approved) != 0 || screenOf(m) != shown {
			t.Fatalf("pasted: approved %d, the screen:\n%s", len(pub.approved), screenOf(m))
		}
	}
	paste()
	if len(pub.preps) != 0 {
		t.Fatalf("pasted: prepared %v", pub.preps)
	}
	mpress(m, "y")
	clk.add(groupWaitY)
	paste()
	if mpress(m, "y"); len(pub.approved) != 1 {
		t.Errorf("the second y typed after it approved %d (%q)", len(pub.approved), m.status)
	}
}

// While what y approved is on its way, neither another y nor a key that leaves the screen
// does anything: one approval, and the screen waits for what comes of it.
func TestGuardBusy(t *testing.T) {
	t.Parallel()
	eachLate(t, func(t *testing.T, k lateKind) {
		m, p := guardModel(t, k)
		_, first := m.Update(keyMsg("y"))
		if first == nil {
			t.Fatalf("y did nothing: %q", m.status)
		}
		was, id := m.top(), m.changeID
		for _, s := range []string{"y", "esc", "H", "L", "g", "h", "q", "y"} {
			_, cmd := m.Update(keyMsg(s))
			if s != "g" { // (its command only forgets it when no second letter comes)
				hand(m, msgsOf(cmd))
			}
			if p.n != 0 {
				t.Fatalf("%s approved again", s)
			}
			if m.top() != was || m.changeID != id {
				t.Fatalf("%s left the screen for %T of %s", s, m.top(), m.changeID)
			}
		}
		if msgsOf(first); p.n != 1 {
			t.Errorf("approved %d, want 1", p.n)
		}
	})
}

// The group's screen may be left meanwhile, but it approves once.
func TestGuardBusyGroup(t *testing.T) {
	t.Parallel()
	m, gs, pub, clk := groupModel(t, "")
	was := m.top()
	busy := func(step string, keys ...string) {
		t.Helper()
		for _, s := range keys {
			_, cmd := m.Update(keyMsg(s))
			mrun(m, cmd)
			clk.add(groupWaitY)
			if len(pub.approved) != 0 || len(pub.preps) != 0 || len(gs.got()) != 0 || m.confirm != nil || m.top() != was {
				t.Fatalf("%s, %s: approved %d, prepared %v, wrote %v, on %T", step, s, len(pub.approved), pub.preps, gs.got(), m.top())
			}
		}
	}
	_, first := m.Update(keyMsg("y"))
	busy("while the screens are made", "y", "x", "d", "enter", "y")
	mrun(m, first)
	if len(pub.preps) != 2 {
		t.Fatalf("prepared %v", pub.preps)
	}
	pub.preps = nil
	clk.add(groupWaitY)
	_, second := m.Update(keyMsg("y"))
	busy("while it approves", "y", "x", "d", "enter", "y")
	if mrun(m, second); len(pub.approved) != 1 {
		t.Errorf("approved %d, want 1", len(pub.approved))
	}
}

// A screen being read again is not what is there now: y waits for the reading.
func TestGuardRereading(t *testing.T) {
	t.Parallel()
	eachLate(t, func(t *testing.T, k lateKind) {
		m, p := guardModel(t, k)
		reading := func(on bool) bool {
			switch v := m.top().(type) {
			case *pubView:
				v.stale = on
			case *sendAllView:
				v.loading = on
			case *editView:
				v.stale = on
			case *ffView:
				v.reading = on
			default:
				return false // M and B are never read again in place
			}
			return true
		}
		if !reading(true) {
			return
		}
		if cmd := m.top().key(m, "y"); cmd != nil || m.top().(busyView).approving() {
			t.Fatalf("y approved what is read again (%d)", p.n)
		}
		if !strings.Contains(m.status, "読み直しています") {
			t.Errorf("status = %q", m.status)
		}
		reading(false)
		if yes(m); p.n != 1 {
			t.Errorf("y once read approved %d (%q)", p.n, m.status)
		}
	})
}

// Only the approval of a link and a fast-forward count as a write running (they write at
// once; the others' is told by the outbox), until what came of it is there.
func TestGuardInflight(t *testing.T) {
	t.Parallel()
	eachLate(t, func(t *testing.T, k lateKind) {
		m, _ := guardModel(t, k)
		want := 0
		if k.name == "B" || k.name == "F" {
			want = 1
		}
		_, cmd := m.Update(keyMsg("y"))
		if m.inflight != want {
			t.Errorf("while it runs: %d writes, want %d", m.inflight, want)
		}
		if hand(m, msgsOf(cmd)); m.inflight != 0 {
			t.Errorf("after it: %d writes", m.inflight)
		}
	})
}

// The screen that says why the rewrite does not open takes no y.
func TestGuardEditBlocked(t *testing.T) {
	t.Parallel()
	k := lateOf[*editView]("E", func(m *Model) tea.Cmd { return m.prepareEdit("") })
	for _, moved := range []bool{false, true} {
		m, p := guardModel(t, k)
		ev := m.top().(*editView)
		ev.blocked = &app.EditBlockedError{Reasons: []string{"why"}, Moved: moved}
		if yes(m); p.n != 0 || ev.busy || m.top() != view(ev) {
			t.Errorf("moved %v: approved %d, busy %v", moved, p.n, ev.busy)
		}
	}
}

// A rewrite that changes nothing is not approved: there is nothing to send.
func TestGuardEditUnchanged(t *testing.T) {
	t.Parallel()
	k := lateOf[*editView]("E", func(m *Model) tea.Cmd { return m.prepareEdit("") })
	m, p := guardModel(t, k)
	ev := m.top().(*editView)
	ev.pv.Unchanged = true
	if yes(m); p.n != 0 || ev.busy || !m.isErr {
		t.Errorf("approved %d, busy %v, said %q", p.n, ev.busy, m.status)
	}
}

var (
	errGuardChanged = i18n.Message(i18n.Ja, app.ErrChanged)
	errGuardOther   = errors.New("the disk is full")
)

// guardEnd is how a screen ends: still open, read again (on show) with what is there now,
// what it says, whether as an error, and whether the outbox is sent.
type guardEnd struct {
	open, again bool
	said        string // "" nothing new
	isErr       bool
	sent        int
}

// guardEnds are how each screen ends when it went through, when what it showed changed, and
// when it failed otherwise.
var guardEnds = map[string]struct{ done, changed, other guardEnd }{
	"P": {
		done:    guardEnd{said: "承認しました。送っています…", sent: 1},
		changed: guardEnd{open: true, again: true, said: errGuardChanged + "。新しい内容で出し直しました", isErr: true},
		other:   guardEnd{said: "the disk is full", isErr: true},
	},
	"S mine": {
		done:    guardEnd{said: "承認しました。送っています…", sent: 1},
		changed: guardEnd{open: true, again: true, said: errGuardChanged + "。新しい内容で出し直しました", isErr: true},
		other:   guardEnd{said: "the disk is full", isErr: true},
	},
	"S theirs": {
		done:    guardEnd{said: "承認しました。送っています…", sent: 1},
		changed: guardEnd{open: true, again: true, said: errGuardChanged + "。新しい内容で出し直しました", isErr: true},
		other:   guardEnd{said: "the disk is full", isErr: true},
	},
	"M": {
		done:    guardEnd{said: "承認しました。merge しています…", sent: 1},
		changed: guardEnd{said: errGuardChanged + "。M で開き直してください", isErr: true},
		other:   guardEnd{said: "the disk is full", isErr: true},
	},
	"E": {
		done:    guardEnd{said: "承認しました。題と本文を書き換えています…", sent: 1},
		changed: guardEnd{said: errGuardChanged + "。E で開き直してください", isErr: true},
		other:   guardEnd{said: "the disk is full", isErr: true},
	},
	"B": { // (it is linked at once: nothing goes in the outbox)
		done:    guardEnd{said: "取り込みました"},
		changed: guardEnd{said: "PR が画面を開いた後に変わりました。B で開き直してください", isErr: true},
		other:   guardEnd{said: "the disk is full", isErr: true},
	},
	"F": { // (nor is a fast-forward)
		done:    guardEnd{said: "GitHub のコミットを 1 つ取り込みました"},
		changed: guardEnd{open: true, said: errGuardChanged, isErr: true},
		other:   guardEnd{open: true, said: "the disk is full", isErr: true},
	},
}

// ended gives m what came of the approval, and reports how k's screen ended. What it says is
// what it said at once, or once read again.
func ended(m *Model, p *guardPub, k lateKind, came []tea.Msg) guardEnd {
	reads := p.reads
	var out guardEnd
	for _, msg := range came {
		_, cmd := m.Update(msg)
		out.said, out.isErr = m.status, m.isErr
		next := msgsOf(cmd)
		hand(m, next)
		if p.reads > reads {
			out.again, out.said, out.isErr = true, m.status, m.isErr
		}
	}
	out.open, out.sent = k.on(m), p.sent
	return out
}

func eachEnd(t *testing.T, f func(t *testing.T, k lateKind, fail error, want guardEnd)) {
	t.Helper()
	eachLate(t, func(t *testing.T, k lateKind) {
		e, ok := guardEnds[k.name]
		if !ok {
			t.Fatal("no expectation: write down how it ends")
		}
		for name, tc := range map[string]struct {
			fail error
			want guardEnd
		}{"done": {nil, e.done}, "changed": {app.ErrChanged, e.changed}, "other": {errGuardOther, e.other}} {
			t.Run(name, func(t *testing.T) { f(t, k, tc.fail, tc.want) })
		}
	})
}

func (e guardEnd) check(t *testing.T, want guardEnd) {
	t.Helper()
	if e.said != want.said {
		t.Errorf("said %q, want %q", e.said, want.said)
	}
	e.said, want.said = "", ""
	if e != want {
		t.Errorf("ended %+v, want %+v", e, want)
	}
}

func TestGuardEnds(t *testing.T) {
	t.Parallel()
	eachEnd(t, func(t *testing.T, k lateKind, fail error, want guardEnd) {
		m, p := guardModel(t, k)
		p.fail = fail
		_, cmd := m.Update(keyMsg("y"))
		ended(m, p, k, msgsOf(cmd)).check(t, want)
		if want.open && !k.top(m) {
			t.Errorf("not on show: %T", m.top())
		}
		// What stays open waits for nothing any more: it closes.
		if want.open {
			if press(m, "esc"); k.on(m) {
				t.Error("still busy: esc did not close it")
			}
		}
	})
}

// The screen is gone when the result comes: what was approved is sent all the same, and a
// failure is said; nothing opens again.
func TestGuardEndsOfScreenGone(t *testing.T) {
	t.Parallel()
	eachEnd(t, func(t *testing.T, k lateKind, fail error, want guardEnd) {
		m, p := guardModel(t, k)
		p.fail = fail
		_, cmd := m.Update(keyMsg("y"))
		came := msgsOf(cmd)
		m.drop(m.top())
		m.status, m.isErr = "", false
		if k.on(m) {
			t.Fatal("not gone")
		}
		switch {
		case k.name == "F" && fail != nil: // (said with what it was: #347)
			want = guardEnd{said: "GitHub のコミットを取り込めませんでした: " + i18n.Message(i18n.Ja, fail), isErr: true}
		case want.again:
			want = guardEnd{said: errGuardChanged, isErr: true}
		}
		ended(m, p, k, came).check(t, want)
	})
}

// A linked change whose first sync failed is linked: the screen closes, the sync's error said.
func TestGuardEndsLinkedNotSynced(t *testing.T) {
	t.Parallel()
	k := lateOf[*linkView]("B", func(m *Model) tea.Cmd { return m.prepareLink() })
	m, p := guardModel(t, k)
	p.fail = &app.LinkedSyncError{Err: errors.New("offline")}
	_, cmd := m.Update(keyMsg("y"))
	ended(m, p, k, msgsOf(cmd)).check(t, guardEnd{said: "offline", isErr: true})
	if len(m.gh.fail) != 1 {
		t.Errorf("the sync's failure is not kept: %v", m.gh.fail)
	}
}

// The group's ends: sent when approved (also when a linked change's sync failed); refused,
// the choices kept from its items' screens go, and it is read again without sending.
func TestGuardEndsGroup(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err   error
		said  string
		isErr bool
		sent  int
		picks int
	}{
		"done":       {nil, "組の 2 件を承認しました", false, 1, 0},
		"not synced": {&app.LinkedSyncError{Err: errors.New("offline")}, "offline", true, 1, 0},
		"changed":    {review.ErrGroupChanged, "件の確認の画面での選びは捨てました", true, 0, 0},
		"other":      {errGuardOther, "the disk is full (件の確認の画面での選びは捨てました", true, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, gs, pub, clk := groupModel(t, "")
			sends := &groupSends{groupPublisher: pub}
			m.opt.Publish = sends
			g := m.top().(*groupView)
			mpress(m, "y")
			// (as one that was opened with enter and gave its choices back)
			g.picks[3] = choice{screen: g.prepared[1].pv}
			clk.add(groupWaitY)
			pub.err = tc.err
			_, cmd := m.Update(keyMsg("y"))
			came := msgsOf(cmd)
			if len(pub.approved) != 1 || m.inflight != 1 {
				t.Fatalf("approved %d, %d writes", len(pub.approved), m.inflight)
			}
			gs.scr.Rev = 99 // what is there now
			for _, msg := range came {
				_, next := m.Update(msg)
				if !strings.Contains(m.status, tc.said) || m.isErr != tc.isErr {
					t.Errorf("said %q (error %v), want %q", m.status, m.isErr, tc.said)
				}
				mrun(m, next)
			}
			if m.top() != view(g) || g.busy || len(g.picks) != tc.picks || len(g.prepared) != 0 {
				t.Errorf("on %T, busy %v, picks %v, prepared %d", m.top(), g.busy, g.picks, len(g.prepared))
			}
			if g.scr.Rev != 99 || m.inflight != 0 {
				t.Errorf("not read again (rev %d), or %d writes running", g.scr.Rev, m.inflight)
			}
			if sends.sent != tc.sent {
				t.Errorf("sent %d, want %d", sends.sent, tc.sent)
			}
		})
	}
}

type groupSends struct {
	*groupPublisher
	sent int
}

func (p *groupSends) Send(context.Context) (readmodel.SendResult, error) {
	p.sent++
	return readmodel.SendResult{}, nil
}

// Why what may be cleaned up was not read comes with the reading of M's screen, and the
// merge goes on without: y approves it with no cleanup.
func TestGuardMergeSaysWhyNoCleanup(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		c    *fakeCleaner
		says bool
	}{
		"not read": {&fakeCleaner{planErr: errors.New("no work tree here")}, true},
		"read":     {&fakeCleaner{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, _, _ := lateModel(t)
			rec := &mergeRec{}
			m.opt.Publish, m.opt.Cleanup = rec, tc.c
			m.height = 60
			hand(m, msgsOf(m.prepareMerge()))
			if !onTop[*mergeView](m) {
				t.Fatalf("not opened: %T %q", m.top(), m.status)
			}
			if got := strings.Contains(screenOf(m), "no work tree here"); got != tc.says {
				t.Errorf("says why: %v, want %v:\n%s", got, tc.says, screenOf(m))
			}
			if yes(m); len(rec.approved) != 1 || rec.approved[0].Cleanup != nil {
				t.Errorf("approved %+v", rec.approved)
			}
		})
	}
}

// mergeRec records the merges approved.
type mergeRec struct {
	lateApprovals
	approved []readmodel.MergePreview
}

func (p *mergeRec) ApproveMerge(_ context.Context, _ actor.Actor, pv readmodel.MergePreview) ([]outbox.Op, error) {
	p.approved = append(p.approved, pv)
	return nil, nil
}

// What P's screen approves is what app makes of the same preview for the browser and the
// groups (app.ApproveInputOf), with the user's choices: a value one of them leaves out would
// be approved unseen, or never.
func TestGuardPublishInput(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		keys   []string
		choose func(pv *readmodel.PublishPreview)
	}{
		"as it opened": {nil, func(*readmodel.PublishPreview) {}},
		"draft":        {[]string{"D"}, func(pv *readmodel.PublishPreview) { pv.Draft = true }},
		"no task link": {[]string{"t"}, func(pv *readmodel.PublishPreview) { pv.TaskOff = true }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := &fakePublisher{}
			m, _ := viewModel(t, func(o *Options) { o.Publish = f })
			pv := pubPV(m.ov.ID)
			pv.ViewerID, pv.RepoID, pv.PushRunsOf, pv.Reapprove = "U_me", "R_1", strings.Repeat("a", 64), true
			pv.Reviewers = []readmodel.PublishReviewer{{ID: "U_1", Name: "hubot", Source: "settings", Selected: true},
				{ID: "T_1", Name: "octo/core", Team: true, Source: "settings"}}
			hand(m, []tea.Msg{pubPrep(m.ov.ID, pv, nil)})
			if pubOf(m) == nil {
				t.Fatalf("not opened: %q", m.status)
			}
			press(m, tc.keys...)
			yes(m)
			got := f.approvals()
			tc.choose(&pv)
			if want := []app.ApproveInput{app.ApproveInputOf(pv)}; !reflect.DeepEqual(got, want) {
				t.Errorf("approved %+v\nwant     %+v", got, want)
			}
			if name != "draft" {
				return
			}
			// Each value was one to be lost: a new one is to be filled in above.
			// (Those of several layers: TestPublishLayersApproves.)
			several := []string{"Layers", "Stack", "AddTo", "With"}
			for v, i := reflect.ValueOf(got[0]), 0; i < v.NumField(); i++ {
				if v.Field(i).IsZero() && !slices.Contains(several, v.Type().Field(i).Name) {
					t.Errorf("%s is empty: nothing is seen of it here", v.Type().Field(i).Name)
				}
			}
		})
	}
}
