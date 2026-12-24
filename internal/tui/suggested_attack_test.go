package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// sugHostile are reasons an agent may write within its 1024 bytes.
var sugHostile = map[string]string{
	"escapes and bidi": sugOdd + strings.Repeat("\u2066\u202e\x1b[31m\u009b2J\r\b", 30) + "x",
	"one long word":    strings.Repeat("W", review.MaxWithdrawReason),
	"wide":             strings.Repeat("長", review.MaxWithdrawReason/3),
	"all newlines":     "a" + strings.Repeat("\n", review.MaxWithdrawReason-2) + "b",
	"tabs":             strings.Repeat("\t", 500) + "x",
	"combining":        "a" + strings.Repeat("\u0301", 500),
}

func sugRawClean(t *testing.T, step, raw string) {
	t.Helper()
	for _, bad := range []string{"\x1b[2J", "\x1b]0;", "\x07", "\u202e", "\u2066", "\u009b"} {
		if strings.Contains(raw, bad) {
			t.Errorf("%s: %q reaches the terminal", step, bad)
			return
		}
	}
}

// The agent tab and the row's flow, at any size and with any reason, draw within the width
// and pass nothing of the reason to the terminal.
func TestSuggestedTabHostileSizesAttack(t *testing.T) {
	t.Parallel()
	for name, why := range sugHostile {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, _ := sugModel(t, i18n.En, 100, 40, func(c *fakeChange) {
				c.suggested[0].Reason, c.suggested[1].Reason = termsafe.TextOf(why), termsafe.TextOf(why)
			})
			wdKeys(m, "j")
			for _, w := range []int{20, 40, 79, 80, 120, 220} {
				for _, h := range []int{6, 10, 16, 40} {
					m.width, m.height = w, h
					wdScreen(t, m)
					sugRawClean(t, fmt.Sprint(w, "x", h), m.render())
				}
			}
		})
	}
}

// The screen to send, the same: any size, the reason's lines never past it.
func TestSuggestedSendHostileSizesAttack(t *testing.T) {
	t.Parallel()
	for name, why := range sugHostile {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pv := sugPV()
			pv.Lines[1].Suggested.Reason = termsafe.TextOf(why)
			m, _, _ := sugSendModel(t, i18n.En, 120, 40, pv)
			reviewSendOf(m).sel = 1
			for _, w := range []int{40, 79, 80, 120, 220} {
				for _, h := range []int{8, 12, 16, 24, 40} {
					m.width, m.height = w, h
					out := wdScreen(t, m)
					if n := strings.Count(out, "\n") + 1; n > h {
						t.Errorf("%dx%d: %d lines:\n%s", w, h, n, out)
					}
					sugRawClean(t, fmt.Sprint(w, "x", h), m.render())
				}
			}
		})
	}
}

// Keys pressed before the writes come back: each answers only what was on the row, and no
// draft but those is named.
func TestSuggestedKeysRepeatedAttack(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]string{{"x", "x"}, {"w", "w"}, {"u", "x"}, {"x", "u"}, {"w", "u"}} {
		m, wr := sugModel(t, i18n.Ja, 120, 44)
		wdKeys(m, "j") // a suggestion's row
		first := sugOn(m)
		if !strings.HasPrefix(first, sugPrefix) {
			t.Fatalf("not on a suggestion: %q", first)
		}
		a, b := keyCmd(m, keys[0]), keyCmd(m, keys[1])
		navPump(m, a)
		navPump(m, b)
		if len(wr.c.suggested)+len(wr.c.withdrawn) > 2 {
			t.Errorf("%v: %d suggested, %d withdrawn", keys, len(wr.c.suggested), len(wr.c.withdrawn))
		}
		var ids []string
		for _, d := range wr.c.withdrawn {
			if slices.Contains(ids, d.ID) {
				t.Errorf("%v: %s withdrawn twice", keys, d.ID)
			}
			ids = append(ids, d.ID)
		}
		// The second key names no draft the first row did not.
		if keys[0] != "w" && len(ids) > 1 {
			t.Errorf("%v: withdrew %v", keys, ids)
		}
		wdScreen(t, m)
	}
}

// While w runs on the screen to send, neither w nor y starts another, and a failure of the
// store leaves the screen to be used again with nothing approved.
func TestSuggestedSendWhileWithdrawingAttack(t *testing.T) {
	t.Parallel()
	m, p, clk := sugSendModel(t, i18n.Ja, 120, 40, sugPV())
	_, cmd := m.Update(keyMsg("w"))
	mpress(m, "w", "y", "w", "y")
	if len(p.seen) != 0 || len(p.got) != 0 || m.confirm != nil {
		t.Fatalf("while withdrawing: took %d, approved %d, asked %v", len(p.seen), len(p.got), m.confirm != nil)
	}
	mrun(m, cmd)
	if len(p.seen) != 1 {
		t.Errorf("took %d", len(p.seen))
	}

	m, p, clk = sugSendModel(t, i18n.Ja, 120, 40, sugPV())
	p.take = fmt.Errorf("disk full")
	mpress(m, "w")
	if reviewSendOf(m) == nil || !strings.Contains(wdScreen(t, m), "disk full") {
		t.Fatalf("after a failure: %q", m.status)
	}
	clk.add(remoteWaitY)
	mpress(m, "y")
	if m.confirm == nil || len(p.got) != 0 {
		t.Errorf("asked %v, approved %d (%q)", m.confirm != nil, len(p.got), m.status)
	}
}

// The count asked is of the drafts that go: one left out or not sendable is not counted, and
// a second y is not taken for the answer of a screen with more suggested.
func TestSuggestedSendAskCountAttack(t *testing.T) {
	t.Parallel()
	pv := sugPV()
	s := sugDraft("r1", "t1", "mine", "もう 1 件", canvasNow)
	pv.Lines[0].Suggested = &s
	m, _, _ := sugSendModel(t, i18n.Ja, 120, 40, pv)
	mpress(m, "y")
	if m.confirm == nil || !strings.Contains(m.confirm.text, "2 件も送ります") {
		t.Fatalf("asked: %+v", m.confirm)
	}
	mpress(m, "n")
	reviewSendOf(m).sel = 1
	mpress(m, "space", "y")
	if m.confirm == nil || !strings.Contains(m.confirm.text, "1 件も送ります") {
		t.Errorf("one left out: %+v", m.confirm)
	}
}

// Narrowed to a request, w takes that request's alone.
func TestSuggestedNarrowedWithdrawsShownAttack(t *testing.T) {
	t.Parallel()
	m, wr := sugModel(t, i18n.Ja, 120, 44, func(c *fakeChange) { c.suggested[1].Request = "req_other" })
	wdKeys(m, "j")
	m.reqFilter = "req_other"
	wdScreen(t, m)
	wdKeys(m, "w")
	var left []string
	for _, s := range wr.c.suggested {
		left = append(left, s.ID)
	}
	if !slices.Equal(left, []string{"rp_ls"}) || !slices.EqualFunc(wr.c.withdrawn, []string{"rp_st"},
		func(d readmodel.WithdrawnDraft, id string) bool { return d.ID == id }) {
		t.Errorf("left %v, withdrawn %d", left, len(wr.c.withdrawn))
	}
}
