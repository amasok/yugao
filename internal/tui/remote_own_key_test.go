package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// The confirmation asked for from outside and by the user's own S at once: whichever
// reading comes first, the screen has the band and its second.

// heldMsgs runs commands on c, keeping back the messages hold takes.
type heldMsgs struct {
	c    *CrossModel
	hold func(tea.Msg) bool
	kept []tea.Msg
}

func (h *heldMsgs) run(cmd tea.Cmd) {
	for _, msg := range msgsOf(cmd) {
		if in, ok := msg.(innerMsg); ok && h.hold(readOf(in)) {
			h.kept = append(h.kept, msg)
			continue
		}
		if msg != nil {
			h.give(msg)
		}
	}
}

func (h *heldMsgs) give(msg tea.Msg) {
	_, next := h.c.Update(msg)
	h.run(next)
}

func (h *heldMsgs) press(s string) { h.give(keyMsg(s)) }

func isRespPrep(msg tea.Msg) bool { _, ok := msg.(respPrepMsg); return ok }

// goneTo is moveModel gone to moveTarget's approval from outside, the reading of its
// confirmation kept back.
func goneTo(t *testing.T) (*heldMsgs, *remoteClock) {
	t.Helper()
	c, k := moveModel(t)
	h := &heldMsgs{c: c, hold: isRespPrep}
	_, cmd := approve(c, moveTarget, "cli")
	h.run(cmd)
	if len(h.kept) != 1 || c.inner == nil {
		t.Fatalf("the confirmation is not being read: %d kept", len(h.kept))
	}
	k.add(3 * time.Second)
	return h, k
}

// fromOutside fails unless the confirmation on show has its band and takes no y for a
// second.
func fromOutside(t *testing.T, c *CrossModel, k *remoteClock) {
	t.Helper()
	ss := sendOf(c.inner)
	if ss == nil {
		t.Fatalf("no confirmation:\n%s", crossScreen(c))
	}
	if s := crossScreen(c); !strings.Contains(s, " 外から開きました: "+moveTarget+" ") {
		t.Errorf("no band:\n%s", s)
	}
	k.add(900 * time.Millisecond)
	c.Update(keyMsg("space"))
	c.Update(keyMsg("y"))
	if ss.busy || !ss.resp.Replies[0].Selected {
		t.Error("a key 0.9s after it opened was taken")
	}
	k.add(200 * time.Millisecond)
	if c.Update(keyMsg("y")); !ss.busy {
		t.Errorf("a y 1.1s after it opened did nothing: %q", c.inner.status)
	}
}

func TestRemoteApprovalWithOwnKey(t *testing.T) {
	t.Parallel()
	for name, order := range map[string][]int{"own first": {1, 0}, "outside first": {0, 1}, "own only yet": {1}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, k := goneTo(t)
			h.press("S")
			if len(h.kept) != 2 {
				t.Fatalf("%d readings, want 2", len(h.kept))
			}
			for _, i := range order {
				h.give(h.kept[i])
			}
			if len(order) == 2 && h.c.inner.outsideDue() {
				t.Error("still on its way")
			}
			fromOutside(t, h.c, k)
		})
	}
}

// Both wait under the help: the one opened once it closes has the band.
func TestRemoteApprovalWithOwnKeyCovered(t *testing.T) {
	t.Parallel()
	for name, order := range map[string][]int{"own first": {1, 0}, "outside first": {0, 1}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, k := goneTo(t)
			h.press("S")
			h.press("?")
			for _, i := range order {
				h.give(h.kept[i])
			}
			if sendOf(h.c.inner) != nil {
				t.Fatal("opened under the help")
			}
			h.press("x")
			fromOutside(t, h.c, k)
		})
	}
}

// S pressed while the overview the request waits for is read again.
func TestRemoteApprovalWithOwnKeyBeforeOverview(t *testing.T) {
	t.Parallel()
	c, k := moveModel(t)
	h := &heldMsgs{c: c}
	h.hold = func(msg tea.Msg) bool { _, ok := msg.(overviewMsg); return ok }
	_, cmd := approve(c, moveTarget, "cli")
	h.run(cmd)
	if len(h.kept) == 0 {
		t.Fatal("no overview is being read")
	}
	in := h.kept[0].(innerMsg)
	ov := readOf(readOf(in).(overviewMsg)).ov
	c.inner.ov = &ov // (an earlier reading's, on show)
	k.add(3 * time.Second)
	h.hold = isRespPrep
	h.kept = nil
	h.press("S")
	if len(h.kept) != 1 {
		t.Fatalf("S read %d", len(h.kept))
	}
	h.give(h.kept[0])
	h.give(in)
	if h.c.inner.isErr || h.c.inner.outsideDue() {
		t.Errorf("status %q, on its way %v", h.c.inner.status, h.c.inner.outsideDue())
	}
	fromOutside(t, h.c, k)
}

// The user's own: one asked for once the request's ended or failed, on the place left and
// come back to, or of another kind has neither band nor wait.
func TestRemoteApprovalOwnScreen(t *testing.T) {
	t.Parallel()
	own := func(t *testing.T, h *heldMsgs) {
		t.Helper()
		if s := crossScreen(h.c); strings.Contains(s, "外から開きました: "+moveTarget) {
			t.Errorf("a band on the user's own:\n%s", s)
		}
		if len(h.c.inner.waits) != 0 {
			t.Error("the user's own waits")
		}
	}
	t.Run("closed and asked again", func(t *testing.T) {
		t.Parallel()
		h, k := goneTo(t)
		h.give(h.kept[0])
		k.add(2 * time.Second)
		h.press("esc")
		h.press("S")
		h.give(h.kept[1])
		if sendOf(h.c.inner) == nil {
			t.Fatal("not opened")
		}
		if s := crossScreen(h.c); strings.Contains(s, "外から開きました: "+moveTarget) {
			t.Errorf("a band on the user's own:\n%s", s)
		}
	})
	t.Run("failed", func(t *testing.T) {
		t.Parallel()
		h, _ := goneTo(t)
		p := readOf(h.kept[0].(innerMsg)).(respPrepMsg)
		p.Reply = respPrep(p.id, readmodel.RespondPreview{}, errors.New("offline")).Reply
		h.give(late.Of(h.c.ticket(), tea.Msg(p)))
		h.press("S")
		h.give(h.kept[1])
		if sendOf(h.c.inner) == nil {
			t.Fatal("not opened")
		}
		own(t, h)
	})
	t.Run("another kind", func(t *testing.T) {
		t.Parallel()
		h, _ := goneTo(t)
		m := h.c.inner
		at := askedFor[*mergeView](m)
		msg := mergePrep(m.changeID, mergePreview(m.changeID), nil)
		msg.at = at
		m.gotConfirmRead(msg)
		if !onTop[*mergeView](m) {
			t.Fatal("not opened")
		}
		own(t, h)
	})
	t.Run("left and come back", func(t *testing.T) {
		t.Parallel()
		h, _ := goneTo(t)
		m := h.c.inner
		m.stay++ // (leaveHere)
		h.press("S")
		h.give(h.kept[1])
		if sendOf(m) == nil {
			t.Fatal("not opened")
		}
		own(t, h)
	})
}
