package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// clipRunes is s cut to w cells as a terminal that counts a cluster by its runes does.
// (ansi.TruncateWc leaves a line that fits with its clusters whole: one made longer is cut.)
func clipRunes(s string, w int, tail string) string {
	return ansi.TruncateWc(s+strings.Repeat(" ", w+1), w, tail)
}

// On every screen that draws the comments' frames, a proposal the first a takes was all on the
// screen, on a terminal that counts a cluster (👍🏽) whole or by its runes: with clusters in it
// and in the thread's words, which are beside it on the wide screens.
func TestClustersReadFirstElsewhere(t *testing.T) {
	t.Parallel()
	type screen struct {
		m    *Model
		took func() bool
	}
	open := map[string]func(t *testing.T, w int, body, says string) screen{
		"body": func(t *testing.T, w int, body, says string) screen {
			th := aboutThread("th_1", review.PartBody, 3, 3, says)
			th.Plan = planOf("waiting", 1, body)
			th.Talk.State = string(review.TalkPlanWaiting)
			m, _ := bodyModel(t, w, 60, bodyExample, th)
			press(m, "c")
			return screen{m, func() bool { return keyCmd(m, "a") != nil || m.inflight != 0 }}
		},
		"response": func(t *testing.T, w int, body, says string) screen {
			m, wr, rv := respPropModel(t, w, nil, respPlan("waiting", body, 2), func(_ *fakeQuery, c *fakeChange) {
				c.ov.Threads[0].Comments[0].Body = termsafe.TextOf(says)
			})
			rv.sec = secPlan
			return screen{m, func() bool { navPump(m, keyCmd(m, "a")); return wr.got() != "" }}
		},
		"agent": func(t *testing.T, w int, body, says string) screen {
			m, _, wr := agentThreadsModel(t)
			for i := range m.ov.Threads {
				th := &m.ov.Threads[i]
				if th.ID == "th_plan" {
					th.ReplyDraft.Body = termsafe.TextOf(body)
				}
				if len(th.Comments) > 0 {
					th.Comments[0].Body = termsafe.TextOf(says)
				}
			}
			m.width, m.height = w, 60
			m.top().(*tabsView).agent.sel = "th_plan"
			return screen{m, func() bool { typ(m, "a"); return wr.got() != "" }}
		},
		// (A proposal of no thread read: its text has no frame.)
		"agent, no thread": func(t *testing.T, w int, body, _ string) screen {
			m, wr := agentTabModel(t)
			for i := range m.conv.drafts {
				if p := &m.conv.drafts[i]; p.Proposal == "waiting" {
					p.Body = termsafe.TextOf(body)
				}
			}
			m.width, m.height = w, 60
			tab := m.top().(*tabsView).agent
			es, _ := tab.current(m)
			i := slices.IndexFunc(es, func(e agentEntry) bool { return e.th == nil && e.prop != nil })
			if i < 0 {
				t.Fatal("no proposal without a thread")
			}
			tab.sel = es[i].id
			return screen{m, func() bool { typ(m, "a"); return wr.got() != "" }}
		},
	}
	for name, mk := range open {
		took := 0
		for _, unit := range []string{"1️⃣", "👍🏽", "👩‍👩‍👧"} {
			for _, w := range []int{22, 70, 130, 160} {
				for _, where := range []string{"in", "words", "beside"} {
					for n := 1; n <= 40; n += 6 {
						body, says := "直す所 終", "見て"
						switch where {
						case "in":
							body = "直す所 " + strings.Repeat(unit, n) + "終"
						case "words":
							body = "直す所 " + strings.Repeat("手順 "+unit+" 取得、", n) + "終"
						case "beside":
							// (A frame as wide as its room, its lines told one from the other.)
							body, says = "直す所 "+strings.Repeat("文", 300)+"終", strings.Repeat(unit, n)
						}
						s := mk(t, w, body, says)
						raw := strings.Split(s.m.render(), "\n")
						if !s.took() {
							continue
						}
						took++
						for count, clip := range map[string]func(string, int, string) string{"runes": clipRunes, "clusters": ansi.Truncate} {
							seen := ""
							for _, l := range raw {
								seen += ansi.Strip(clip(l, w, "")) + "\n"
							}
							// (By its first letter: a keycap may be broken over two lines.)
							first := string([]rune(unit)[:1])
							if !strings.Contains(seen, "終") || strings.Count(seen, "文") < strings.Count(body, "文") || where != "beside" && strings.Count(seen, first) < n*strings.Count(unit, first) {
								t.Fatalf("%s, width %d, %s %q ×%d, counted by %s: taken, not all on the screen:\n%s", name, w, where, unit, n, count, seen)
							}
						}
					}
				}
			}
		}
		if took < 30 {
			t.Errorf("%s: taken by the first a %d times alone", name, took)
		}
	}
}

// A frame is drawn to the cell as before when no letter in it is counted in two ways.
func TestFramesWithoutClusters(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	for _, s := range []string{"plain words", "日本語の文 と word", strings.Repeat("長い文", 40), "a\n\n- b\n- `c`\n", "👍 1つの絵文字"} {
		for _, w := range []int{24, 40, 61} {
			b := commentBlock{head: "h", src: termsafe.TextOf(s), body: func(indent string, width int) []string {
				return mdLinesWhole(m, s, indent, width, true)
			}}
			var want []string
			for _, l := range b.body("", boxInner(w)) {
				want = append(want, panelRow(l, w, true))
			}
			if got := m.framedBody(b, w); fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
				t.Errorf("%q in %d cells:\n%q\nwant\n%q", s, w, got, want)
			}
		}
	}
}
