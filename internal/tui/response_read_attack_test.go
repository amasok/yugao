package tui

import (
	"fmt"
	"strings"
	"testing"
)

// a on the response screen at every width, height and place of the scroll (#260): the first a
// accepts only when every line of the proposal is on the screen; else it writes nothing, shows
// an end of the proposal, and the next a accepts.
func TestAttackResponseReadFirstEverywhere(t *testing.T) {
	t.Parallel()
	for _, w := range []int{20, 40, 80, 119, 120, 121, 130, 200} {
		for _, plan := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d_plan_%v", w, plan), func(t *testing.T) {
				t.Parallel()
				sec, want := secReply, "accept user:tui th_prop"
				if plan {
					sec, want = secPlan, "accept-plan user:tui th_prop v2"
				}
				for _, h := range []int{1, 6, 9, 13, 24, 60} {
					for _, n := range []int{1, 4, 12, 40} {
						for _, at := range []int{0, 3, 9, 17, 30, 1 << 30} {
							for _, raw := range []bool{false, true} {
								m, wr, rv := respPropModel(t, w, nil, nil, nil)
								if plan {
									m.ov.Threads[0].Plan = respPlan("waiting", longText(n), 2)
								} else {
									m.ov.Threads[0].ReplyDraft = respReply("waiting", longText(n), 2)
								}
								m.height, m.raw, rv.sec, rv.off, rv.roff = h, raw, sec, at, at
								before := screenOf(m)
								whole := true
								for i := 1; i <= n; i++ {
									whole = whole && strings.Contains(before, fmt.Sprintf("直す所%02d", i))
								}
								name := fmt.Sprintf("h %d, n %d, at %d, raw %v", h, n, at, raw)
								navPump(m, keyCmd(m, "a"))
								if got := wr.got(); got != "" {
									// (a 20-cell screen cuts the words apart: not told)
									if !whole && w >= 40 {
										t.Fatalf("%s: the first a wrote %q with the proposal not all shown:\n%s", name, got, before)
									}
									continue
								}
								after := screenOf(m)
								if w >= 40 && h >= 13 && !strings.Contains(after, "直す所01") && !strings.Contains(after, fmt.Sprintf("直す所%02d", n)) {
									t.Fatalf("%s: neither end shown after the first a (%q):\n%s", name, m.status, after)
								}
								navPump(m, keyCmd(m, "a"))
								if got := wr.got(); got != want {
									t.Fatalf("%s: the second a wrote %q, want %q (%q)", name, got, want, m.status)
								}
							}
						}
					}
				}
			})
		}
	}
}

// What was shown for one thread or one kind does not count for another: the reply's a does
// not open the way for the plan's, and after ]u・[u the text is to be read again.
func TestAttackResponseReadFirstNotCarried(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 130} {
		m, wr, rv := respPropModel(t, w, respReply("waiting", longText(60), 2), respPlan("waiting", longText(60), 2), nil)
		m.height, rv.sec, rv.off, rv.roff = 24, secReply, 0, 0
		navPump(m, keyCmd(m, "a"))
		rv.sec = secPlan
		rv.off, rv.roff = 0, 0
		navPump(m, keyCmd(m, "a"))
		if got := wr.got(); got != "" {
			t.Errorf("%d: the plan's first a after the reply's wrote %q", w, got)
		}
		press(m, "]", "u")
		press(m, "[", "u")
		rv, ok := m.top().(*responseView)
		if !ok || rv.thread != respPropID {
			t.Fatalf("%d: not back on the thread", w)
		}
		rv.sec, rv.off, rv.roff = secReply, 0, 0
		navPump(m, keyCmd(m, "a"))
		if got := wr.got(); got != "" {
			t.Errorf("%d: a after stepping away and back wrote %q", w, got)
		}
	}
}
