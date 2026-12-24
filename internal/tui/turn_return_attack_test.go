package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the question that takes the turn back (#254, openspec/changes/archive/2026-12-24-turn-return):
// what happens between the question, its y and the screen.

// The dashboard's S, the user's own, asks too, and y brings the screen up.
func TestAttackDashSendTakesBack(t *testing.T) {
	t.Parallel()
	hv, _ := hereResults(t, 120, 30, "agent", func(ch *fakeChange) {
		ch.ov.Round = 1
		ch.rounds = []review.Round{{Number: 1}}
	})
	c := hv.c
	press2(c, "S")
	if c.inner == nil || c.inner.confirm == nil {
		t.Fatalf("not asked: %q", c.status)
	}
	c.inner.opt.Review = hv.q.writes()
	secondPassed(c)
	press2(c, "y")
	if got := hv.q.fakeOverview("c1").Turn; got != "user" || hv.send.preps.Load() != 1 {
		t.Errorf("turn %s, prepared %d (%q, %q)", got, hv.send.preps.Load(), c.status, c.inner.status)
	}
}

// A review of another person's pull request in the agent's group does not ask either.
func TestAttackGroupReviewItemDoesNotAsk(t *testing.T) {
	t.Parallel()
	for _, open := range []bool{true, false} {
		f := newTurnFix(t, i18n.Ja, asState("theirs", "open"))
		id := f.c.ov.ID
		g := &groupView{opened: map[int]bool{}, scr: &readmodel.GroupScreen{Items: []readmodel.GroupItemView{{N: 1, ChangeID: id, Kind: readmodel.ScreenReview}}}}
		if !open {
			f.m.changeID, f.m.ov = "", nil
		}
		navPump(f.m, g.enterItem(f.m))
		if f.question() != "" || f.turn() != "agent" || len(f.pub.made) != 0 || f.m.status != app.ErrAgentTurnRespond.Error() {
			t.Errorf("open %v: asked %q, said %q, turn %s", open, f.question(), f.m.status, f.turn())
		}
	}
}

// The turn came back and was told of while the question was on show: y goes on, and the
// request after it is still told of.
func TestAttackBoardReadUnderTheQuestion(t *testing.T) {
	t.Parallel()
	f := newTurnFix(t, i18n.Ja, nil)
	pumpKeys(f.m, "P")
	f.q.agentSays(t, f.th)
	navPump(f.m, f.m.reload())
	if f.question() == "" || !strings.HasPrefix(f.m.banner, "エージェントの返事待ちが無くなりました") {
		t.Fatalf("question %q, banner %q", f.question(), f.m.banner)
	}
	pumpKeys(f.m, "y")
	if len(f.pub.made) != 1 || f.m.isErr || len(f.m.tookBack) != 0 {
		t.Fatalf("screens %v, marks %v, said %q", f.pub.made, f.m.tookBack, f.m.status)
	}
	f.q.requestReview(f.c.ov.ID, "答えました")
	navPump(f.m, f.m.reload())
	if !strings.HasPrefix(f.m.banner, "エージェントがレビューを頼みました") {
		t.Errorf("banner %q", f.m.banner)
	}
}

// Handed over again between s's question and y: refused, nothing handed, asked anew.
func TestAttackHandAgainMoved(t *testing.T) {
	t.Parallel()
	f := newTurnFix(t, i18n.Ja, nil)
	id := f.c.ov.ID
	pumpKeys(f.m, "s")
	w := f.q.writes()
	if err := w.TakeBack(context.Background(), me, id); err != nil {
		t.Fatal(err)
	}
	if _, err := w.HandOff(context.Background(), me, id); err != nil {
		t.Fatal(err)
	}
	pumpKeys(f.m, "y")
	ov := f.q.fakeOverview(id)
	if ov.Turn != "agent" || ov.Round != 2 || f.m.status != app.ErrRoundMoved.Error() || f.m.ov.Round != 2 {
		t.Errorf("turn %s round %d (screen %d), said %q", ov.Turn, ov.Round, f.m.ov.Round, f.m.status)
	}
}

// Left the overview after y, before the write came back: the turn is taken back and no
// screen opens over where the user went.
func TestAttackLeftBeforeTheScreen(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"d", "esc"} { // to the diff, and back to the list
		f := newTurnFix(t, i18n.Ja, nil)
		pumpKeys(f.m, "P")
		cmd := keyCmd(f.m, "y")
		before := f.m.askedHere()
		pumpKeys(f.m, key)
		if f.m.isHere(before) {
			t.Fatalf("%s: did not leave", key)
		}
		navPump(f.m, cmd)
		if _, ok := f.m.top().(*pubView); ok {
			t.Errorf("%s: the screen to publish opened after leaving", key)
		}
		if f.turn() != "user" || f.m.banner != "" {
			t.Errorf("%s: turn %s, banner %q", key, f.turn(), f.m.banner)
		}
	}
}

// P y twice before the first write came back: one screen, and no notice of the agent's
// request for the user's own taking back.
func TestAttackTwiceBeforeTheWrite(t *testing.T) {
	t.Parallel()
	f := newTurnFix(t, i18n.Ja, nil)
	pumpKeys(f.m, "P")
	first := keyCmd(f.m, "y")
	pumpKeys(f.m, "P")
	cmds := []tea.Cmd{first}
	if f.question() != "" { // (not asked twice is as good)
		cmds = append(cmds, keyCmd(f.m, "y"))
	}
	// Both writes end before either is heard of, and the list is read after both.
	var msgs []tea.Msg
	for _, cmd := range cmds {
		msgs = append(msgs, cmd())
	}
	var after []tea.Cmd
	for _, msg := range msgs {
		_, cmd := f.m.update(msg)
		after = append(after, cmd)
	}
	for _, cmd := range after {
		navPump(f.m, cmd)
	}
	if f.turn() != "user" {
		t.Fatalf("turn %s", f.turn())
	}
	if f.m.banner != "" {
		t.Errorf("its own taking back told of: %q", f.m.banner)
	}
	screens := 0
	for _, v := range f.m.stack {
		if _, ok := v.(*pubView); ok {
			screens++
		}
	}
	if screens > 1 {
		t.Errorf("%d screens to publish stacked", screens)
	}
}
