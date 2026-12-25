package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the screen to send (openspec/changes/archive/2026-12-17-tui-redesign design-send.md 2 章): sizes,
// strings from GitHub and the way back from the diff.

// sendHostile is wide and long, not unsafe: the strings reach the screen from the store
// and readmodel already through termsafe (TestMemoSendPreviewIsTermSafe in app checks it).
const sendHostile = "全角👍🏽ｗｉｄｅ\ttab é ZWJ👨‍👩‍👧 end"

func sendHostilePV() readmodel.ReviewPreview {
	pv := sendAllPV("c1")
	pv.Lines[0].Body = termsafe.Text(sendHostile + "\n" + strings.Repeat("長い行です ", 60) + "\n" + sendHostile)
	pv.Lines[0].Label = "a" + sendHostile + ".go:3 (RIGHT)"
	pv.Lines[0].Path = "a" + sendHostile + ".go"
	pv.Lines[1].Body = sendHostile
	pv.Lines[1].Label = sendHostile
	pv.Lines[2].Body = termsafe.Text(strings.Repeat("x", 3000))
	pv.Lines[2].Hidden = []termsafe.Text{sendHostile}
	pv.Repo = "o" + sendHostile + "/r"
	pv.Body = &readmodel.ReviewItem{ReplyID: "rb", Body: sendHostile, CanSend: true, Selected: true}
	return pv
}

func sendScreenAt(m *Model, w, h int) string {
	m.width, m.height = w, h
	return m.render()
}

// No size makes the screen spill out, and nothing of what GitHub sent reaches the
// terminal as a control or a turning character.
func TestSendAllSizesAndHostileText(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 44}, {40, 12}} {
		for _, drawn := range []bool{false, true} {
			for _, tab := range []bool{false, true} {
				name := fmt.Sprintf("%dx%d drawn=%v text=%v", sz[0], sz[1], drawn, tab)
				m, _ := viewModel(t, nil) // with a Markdown renderer
				ss := reviewSend(sendHostilePV())
				m.pushView(ss)
				ss.drawn, ss.text = drawn, tab
				for sel := 0; sel < 4; sel++ {
					ss.sel = sel
					out := sendScreenAt(m, sz[0], sz[1])
					lines := strings.Split(out, "\n")
					if len(lines) > sz[1] {
						t.Errorf("%s sel %d: %d lines over %d", name, sel, len(lines), sz[1])
					}
					for i, l := range lines {
						if sz[0] >= 20 && ansi.StringWidth(l) > sz[0] {
							t.Errorf("%s sel %d: line %d is %d wide: %q", name, sel, i, ansi.StringWidth(l), ansi.Strip(l))
						}
					}
				}
			}
		}
	}
}

// Keys on the empty screen and past its ends do not panic or move out of the list.
func TestSendAllKeysAtEdges(t *testing.T) {
	t.Parallel()
	pv := sendAllPV("c1")
	pv.Lines = nil
	m := reviewModel(pv)
	ss := reviewSendOf(m)
	for _, k := range []string{"space", "+", "-", "j", "k", "down", "up", "tab", "enter", "m", "G", "g", "pgdown", "pgup"} {
		ss.key(m, k)
		_ = sendScreenAt(m, 80, 24)
	}
	m = reviewModel(sendAllPV("c1"))
	ss = reviewSendOf(m)
	for i := 0; i < 20; i++ {
		ss.key(m, "j")
	}
	if ss.sel < 0 || ss.sel >= len(ss.rows()) {
		t.Errorf("sel = %d over %d rows", ss.sel, len(ss.rows()))
	}
	for i := 0; i < 20; i++ {
		ss.key(m, "k")
	}
	if ss.sel != 0 {
		t.Errorf("sel = %d at the top", ss.sel)
	}
}

// + never puts an agent's proposal in (a memo it does), however many times and wherever the
// cursor is; - then + again keeps it so.
func TestSendAllPlusNeverTakesProposals(t *testing.T) {
	t.Parallel()
	m := reviewModel(sendAllPV("c1"))
	ss := reviewSendOf(m)
	for _, k := range []string{"+", "+", "-", "+", "+"} {
		ss.key(m, k)
	}
	// The user's draft and the local memo go in; the agent's proposal never does.
	l := ss.rev.Lines
	if !l[0].Selected || l[1].Selected || !l[2].Selected {
		t.Errorf("after + - +: %v %v %v", l[0].Selected, l[1].Selected, l[2].Selected)
	}
	ss.sel = 1
	ss.key(m, "+")
	if ss.rev.Lines[1].Selected {
		t.Error("+ on the proposal's row put it in")
	}
}

// rereadSender reads the same screen again each time (what the store would give back), as
// a fresh copy with the store's choices.
type rereadSender struct {
	fakeSender
	pv *readmodel.ReviewPreview
}

func (r *rereadSender) PrepareReview(_ context.Context, _ actor.Actor, _ string, _ bool) (readmodel.ReviewPreview, error) {
	cp := *r.pv
	cp.Lines = append([]readmodel.ReviewItem(nil), r.pv.Lines...)
	for i := range cp.Lines {
		cp.Lines[i].Selected = i == 0 // the store's: the user's draft in, the others not
	}
	return cp, nil
}

// Through the diff and back, the choices, the row and both scrolls stay.
func TestSendAllBackKeepsScrolls(t *testing.T) {
	t.Parallel()
	var pv readmodel.ReviewPreview
	p := &rereadSender{pv: &pv}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	pv = sendAllPV(c.ov.ID)
	pv.Lines[0].Body = termsafe.Text(strings.Repeat("行\n", 80))
	m.update(reviewPrep(c.ov.ID, pv, nil))
	ss := reviewSendOf(m)
	if ss == nil {
		t.Fatal("not opened")
	}
	_ = sendScreenAt(m, 100, 30)
	ss.key(m, "-")
	ss.key(m, "space") // row 0 in again
	ss.toff, ss.off = 7, 0
	typ(m, "enter")
	if !onTop[*diffView](m) {
		t.Fatalf("enter: %T", m.top())
	}
	typ(m, "H")
	back := reviewSendOf(m)
	if back == nil {
		t.Fatalf("H: %T", m.top())
	}
	if !back.rev.Lines[0].Selected || back.rev.Lines[1].Selected || back.sel != 0 || back.toff != 7 {
		t.Errorf("back: picked %v/%v sel %d toff %d", back.rev.Lines[0].Selected, back.rev.Lines[1].Selected, back.sel, back.toff)
	}
	// esc is the same way back.
	typ(m, "enter")
	typ(m, "esc")
	if b := reviewSendOf(m); b == nil || b.toff != 7 || !b.rev.Lines[0].Selected {
		t.Errorf("esc did not come back as it was: %+v", b)
	}
}
