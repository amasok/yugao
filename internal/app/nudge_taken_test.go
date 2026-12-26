package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// What a line put before stands for, yugao's own screen, and what comes in between
// (#433, openspec/changes/archive/2026-12-26-agent-nudge design-agents.md 1 章・2 章).

// A line is taken when a later ask of the same is: it told the agent of that too.
func TestNudgeLineTakenWithALaterAsk(t *testing.T) {
	t.Parallel()
	got := map[string]bool{}
	see := func(_ context.Context, a NudgeAsk) (NudgeLook, error) {
		return NudgeLook{Over: got[a.Request], Got: got[a.Request]}, nil
	}
	f := newDesk(t, nil, pane("w1:t1p1"))
	ask := func(id string) NudgeAsk {
		a := requested()
		a.Request, a.At = id, f.clock.Now()
		return a
	}
	f.Start(ask("1"), see)
	f.want("first", f.tick(0), "pasted w1:t1p1")
	f.Start(ask("2"), see)
	f.want("second", f.tick(time.Minute), "unanswered w1:t1p1")
	got["2"] = true
	f.Start(ask("3"), see)
	f.want("third", f.tick(time.Minute), "pasted w1:t1p1")
	// Taken while it is followed, before its own turn.
	f.Start(ask("4"), see)
	got["4"] = true
	f.want("fourth", f.tick(time.Minute), "received")
	f.Start(ask("5"), see)
	f.want("fifth", f.tick(time.Minute), "pasted w1:t1p1")
}

// yugao's own screen is known by its process group, whatever its id is now.
func TestNudgeNeverOnItself(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, change := range map[string]func(*NudgeDeskOptions){
		"moved":   func(o *NudgeDeskOptions) { o.Self.Pane = "w9:t1p1" },
		"outside": func(o *NudgeDeskOptions) { o.Self = NudgeSelf{Group: ownPane} },
	} {
		f := newDesk(t, change, pane("w1:t2p1"))
		own := NudgePane{Server: "/run/h.sock", Terminal: "term-w1-t1p0"}
		if _, err := f.ChoosePane(ctx, nudgeHanded(), own); !errors.Is(err, ErrNudgeNoPick) {
			t.Errorf("%s: chosen: %v", name, err)
		}
		f.targets[nudgeChange] = NudgeTarget{Change: nudgeChange, Kind: "herdr", Server: "/run/h.sock", Terminal: own.Terminal, Group: ownPane}
		if v := f.View(ctx, nudgeHanded()); v.Why != NudgeGone {
			t.Errorf("%s: view of an earlier choice = %+v", name, v)
		}
	}
}

type brokenTargets struct{ memTargets }

func (brokenTargets) Target(review.ChangeID) (NudgeTarget, bool, error) {
	return NudgeTarget{}, false, errors.New("unreadable")
}

// When it cannot be read whether the user chose a screen, the nearest is not taken.
func TestNudgeChoiceUnread(t *testing.T) {
	t.Parallel()
	f := newDesk(t, func(o *NudgeDeskOptions) { o.Targets = brokenTargets{} }, pane("w1:t1p1"))
	f.Start(nudgeHanded(), f.see)
	f.want("alone", f.tick(0), "failed")
	if v := f.View(context.Background(), nudgeHanded()); v.Why != NudgeFailed {
		t.Errorf("view = %+v", v)
	}
	if len(f.panes.puts) != 0 {
		t.Errorf("put %q", f.panes.puts)
	}
}

func TestNudgePasteIsOfWhatWasShown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		look   NudgeLook
		seeErr error
		want   NudgeWhy
	}{
		"taken since":      {look: NudgeLook{Over: true, Got: true}, want: NudgeReceived},
		"taken back since": {look: NudgeLook{Over: true}, want: NudgeReceived},
		"cannot be read":   {seeErr: errors.New("x"), want: NudgeFailed},
	} {
		f := newDesk(t, nil, pane("w1:t1p1"))
		v := f.View(ctx, nudgeHanded())
		f.look[nudgeChange], f.seeErr = tc.look, tc.seeErr
		if n, now := f.Paste(ctx, v, f.see); n.Why != tc.want || now.Why != tc.want || len(f.panes.puts) != 0 {
			t.Errorf("%s: %s, view %s, put %q", name, n.Why, now.Why, f.panes.puts)
		}
	}
	// y twice on one view puts it once.
	f := newDesk(t, nil, pane("w1:t1p1"))
	v := f.View(ctx, nudgeHanded())
	f.Paste(ctx, v, f.see)
	n, now := f.Paste(ctx, v, f.see)
	if n.Why != NudgeChanged || !now.Before || len(f.panes.puts) != 1 {
		t.Errorf("again: %s, before %v, put %q", n.Why, now.Before, f.panes.puts)
	}
	// What the last look found is in the view given back.
	for s, want := range map[PaneStatus]NudgeWhy{PaneBlocked: NudgeBlocked, PaneWorking: NudgeReady} {
		f = newDesk(t, nil, pane("w1:t1p1"))
		v = f.View(ctx, nudgeHanded())
		f.panes.onLook = func() { f.panes.at("w1:t1p1").Status = s }
		if _, now := f.Paste(ctx, v, f.see); now.Why != want || now.Pane.Status != s || len(f.panes.puts) != 0 {
			t.Errorf("%s at the last look: %+v", s, now)
		}
	}
	// One begun while the line is put goes on.
	f = newDesk(t, nil, pane("w1:t1p1"))
	f.panes.onPut = func() {
		a := nudgeHanded()
		a.Round = 2
		f.Start(a, f.see)
	}
	f.Paste(ctx, f.View(ctx, nudgeHanded()), f.see)
	if _, _, ok := f.Waiting(nudgeChange, NudgeHandOff); !ok {
		t.Error("the one begun meanwhile is gone")
	}
}

// Free, then a wait of an agent's, then free again: not twice in a row.
func TestNudgeFreeAcrossAHold(t *testing.T) {
	t.Parallel()
	const five = 5 * time.Second
	f := newDesk(t, nil, pane("w1:t1p1", status(PaneWorking)))
	f.Start(nudgeHanded(), f.see)
	f.tick(0)
	f.panes.at("w1:t1p1").Status = PaneIdle
	f.want("free once", f.tick(five), "")
	f.watches = []Watch{waits(WatchViaReview, f.clock.Now(), nil)}
	f.want("held", f.tick(five), "held ...")
	f.want("free once again", f.tick(five), "")
	f.want("twice", f.tick(five), "pasted w1:t1p1")
}
