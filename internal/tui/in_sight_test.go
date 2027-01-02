package tui

import (
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The first a accepts a proposal only when all of its text is on the screen, whatever the
// size of the terminal and the letters of the text; when it does not, the next ones do
// (in_sight.go).

// propScreen is a screen with the cursor on a proposal waiting.
type propScreen struct {
	m     *Model // the model whose Markdown is drawn (nil: none)
	draw  func() string
	press func() // a
	took  func() bool
	// opened (nil: never): a opened the proposal on another screen, which accepts it.
	opened func() bool
}

// propScreens are the screens that accept a proposal, each of w cells and h lines, with body
// for the proposal's text.
var propScreens = map[string]func(t *testing.T, w, h int, body string) propScreen{
	"agent": func(t *testing.T, w, h int, body string) propScreen {
		m, _, wr := agentThreadsModel(t)
		for i := range m.ov.Threads {
			if th := &m.ov.Threads[i]; th.ID == "th_plan" {
				th.ReplyDraft.Body = termsafe.TextOf(body)
			}
		}
		m.width, m.height = w, h
		m.top().(*tabsView).agent.sel = "th_plan"
		return modelScreen(m, func() bool { return wr.got() != "" })
	},
	"agent, no thread": func(t *testing.T, w, h int, body string) propScreen {
		m, wr := agentTabModel(t)
		for i := range m.conv.drafts {
			if p := &m.conv.drafts[i]; p.Proposal == "waiting" {
				p.Body = termsafe.TextOf(body)
			}
		}
		m.width, m.height = w, h
		m.top().(*tabsView).agent.sel = "th_wait"
		return modelScreen(m, func() bool { return wr.got() != "" })
	},
	"diff": func(t *testing.T, w, h int, body string) propScreen {
		m, wr := planModel(t, planThread("th_plan0000001", planOf("waiting", 2, body)))
		m.width, m.height = w, h
		return modelScreen(m, func() bool { return wr.got() != "" })
	},
	"diff beside the tree": func(t *testing.T, w, h int, body string) propScreen {
		m, wr := planModel(t, planThread("th_plan0000001", planOf("waiting", 2, body)))
		m.width, m.height, m.dview.tree = w, h, true
		return modelScreen(m, func() bool { return wr.got() != "" })
	},
	"diff with the conversation": func(t *testing.T, w, h int, body string) propScreen {
		m, wr := planModel(t, planThread("th_plan0000001", planOf("waiting", 2, body)))
		m.width, m.height, m.dview.tree, m.convPane = w, h, true, true
		return modelScreen(m, func() bool { return wr.got() != "" })
	},
	"body": func(t *testing.T, w, h int, body string) propScreen {
		th := aboutThread("th_1", review.PartBody, 3, 3, "見て")
		th.Plan = planOf("waiting", 1, body)
		th.Talk.State = string(review.TalkPlanWaiting)
		m, _ := bodyModel(t, w, h, bodyExample, th)
		press(m, "c")
		took := false
		s := modelScreen(m, func() bool { return took })
		s.press = func() { took = keyCmd(m, "a") != nil || m.inflight != 0 }
		return s
	},
	"response, a reply": func(t *testing.T, w, h int, body string) propScreen {
		m, wr, rv := respPropModel(t, w, respReply("waiting", body, 2), nil, nil)
		m.height, rv.sec = h, secReply
		return modelScreen(m, func() bool { return wr.got() != "" })
	},
	"response, a plan": func(t *testing.T, w, h int, body string) propScreen {
		m, wr, rv := respPropModel(t, w, nil, respPlan("waiting", body, 2), nil)
		m.height, rv.sec = h, secPlan
		return modelScreen(m, func() bool { return wr.got() != "" })
	},
	"dashboard, a result": func(t *testing.T, w, h int, body string) propScreen {
		hv, wr := hereResults(t, w, h, "user", func(c *fakeChange) { c.drafts[0].Body = termsafe.TextOf(body) })
		c := hv.c
		press2(c, "j", "j", "j")
		return propScreen{draw: func() string { return c.View().Content }, press: func() { press2(c, "a") },
			took: func() bool { return wr.got() != "" }, opened: func() bool { return c.inner != nil }}
	},
}

func modelScreen(m *Model, took func() bool) propScreen {
	return propScreen{m: m, draw: m.render, press: func() { runCmd(m, keyCmd(m, "a")) }, took: took}
}

// onTerminal is the screen s on a terminal of w cells and h lines that counts a cluster whole,
// or by its runes.
func onTerminal(s string, w, h int, runes bool) string {
	lines := strings.Split(s, "\n")
	var b strings.Builder
	for _, l := range lines[:min(h, len(lines))] {
		if runes {
			l = clipRunes(l, w, "")
		} else {
			l = ansi.Truncate(l, w, "")
		}
		b.WriteString(ansi.Strip(l) + "\n")
	}
	return b.String()
}

// unseen is the first letter of body that the screen s has fewer times than body (0: none).
func unseen(s, body string) rune {
	for _, r := range body {
		if !unicode.IsSpace(r) && r != '\ufe0f' && strings.Count(s, string(r)) < strings.Count(body, string(r)) {
			return r
		}
	}
	return 0
}

// checkInSight presses a on name's screen till it accepts body, and reports whether the first
// did: only with all of it on the screen just before.
func checkInSight(t *testing.T, name string, w, h int, body string, drawn bool) bool {
	t.Helper()
	s := propScreens[name](t, w, h, body)
	if drawn && s.m != nil {
		// (Not every screen asks for the drawing, but each takes the ones there are.)
		for width := 10; width < w; width++ {
			s.m.mdr.Render(t.Context(), termsafe.TextOf(body).String(), width, s.m.mdTheme(true))
		}
		s.m.ovGen++
	}
	before := s.draw()
	s.press()
	if s.took() {
		for _, runes := range []bool{false, true} {
			if runes && clustersWhole.Load() {
				continue
			}
			if r := unseen(onTerminal(before, w, h, runes), body); r != 0 {
				t.Errorf("%s, %dx%d, %.60q (by runes %v): accepted without %q on the screen:\n%s", name, w, h, body, runes, r,
					onTerminal(before, w, h, runes))
				break
			}
		}
		return true
	}
	if s.opened != nil && s.opened() {
		return false
	}
	for range 3 {
		if s.draw(); s.took() {
			break
		}
		s.press()
	}
	if !s.took() {
		t.Errorf("%s, %dx%d, %.60q: a never accepts it:\n%s", name, w, h, body, ansi.Strip(s.draw()))
	}
	return false
}

// letters are n letters that are in no other text of the screens, each once.
func letters(n int) string {
	var b strings.Builder
	for i := range n {
		b.WriteRune(rune(0x6c00 + i*3))
	}
	return b.String()
}

// clusterTexts are texts of clusters longer than a line, or broken by who counts them
// otherwise.
var clusterTexts = []string{
	"始 " + strings.Repeat("ᄀᄂᄃ", 60) + " 終",
	"始 " + strings.Repeat("क्ष्म्य्", 20) + " 終",
	"始 " + strings.Repeat("👩\u200d", 60) + "👩 終",
	"始消" + strings.Repeat("ำ", 90) + " 終",
	strings.Repeat("1\ufe0f\u20e3", 45) + "終",
}

func TestInSightEverySize(t *testing.T) {
	t.Parallel()
	first := 0
	for name := range propScreens {
		// (A fifth of the sizes, in turn: all of them take minutes.)
		for i, w := range []int{20, 22, 24, 26, 28, 30, 34, 38, 44, 60, 80, 100, 130, 160} {
			for j, h := range []int{6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 18, 24, 40, 60} {
				if (i+2*j)%5 == 0 && checkInSight(t, name, w, h, letters(3+27*(j%2)), false) {
					first++
				}
			}
		}
	}
	if first < 40 {
		t.Errorf("accepted by the first a %d times alone", first)
	}
}

func TestInSightClusters(t *testing.T) {
	t.Parallel()
	for name := range propScreens {
		for _, w := range []int{24, 40, 80, 130, 160} {
			for _, h := range []int{16, 60} {
				for _, body := range clusterTexts {
					checkInSight(t, name, w, h, body, false)
				}
			}
		}
	}
}

// (It changes what the process counts with.)
func TestInSightClustersWhole(t *testing.T) {
	t.Cleanup(func() { clustersWhole.Store(false) })
	clustersWhole.Store(true)
	for name := range propScreens {
		for _, w := range []int{24, 40, 80, 130} {
			for _, body := range clusterTexts {
				checkInSight(t, name, w, 60, body, false)
			}
		}
	}
}

// (It changes the process's set of glyphs.)
func TestInSightASCII(t *testing.T) {
	inASCII(t)
	for name := range propScreens {
		for _, w := range []int{24, 39, 40, 41, 80, 130} {
			for _, body := range append([]string{letters(30)}, clusterTexts...) {
				checkInSight(t, name, w, 60, body, false)
			}
		}
	}
}

// A tab in a text drawn as Markdown takes the cell it is drawn in.
func TestInSightMarkdownTabs(t *testing.T) {
	t.Parallel()
	for name := range propScreens {
		for _, w := range []int{40, 60, 100, 130, 160} {
			for _, n := range []int{1, 24, 60, 120} {
				body := "Looks good." + strings.Repeat("\t", n) + "plain words, 氆氉 氌氏ZQ"
				if !checkInSight(t, name, w, 60, body, true) && !strings.HasPrefix(name, "dashboard") {
					t.Errorf("%s, width %d, %d tabs: drawn whole, and not accepted by the first a", name, w, n)
				}
			}
		}
	}
}

// A keycap is broken over two lines at no width, and no line is wider than its room.
func TestKeycapsKeptWhole(t *testing.T) {
	inASCII(t)
	for w := 10; w <= 41; w++ {
		for _, s := range []string{strings.Repeat("1\ufe0f\u20e3", 45) + "終", "ab " + strings.Repeat("1\ufe0f\u20e3 x", 20)} {
			for _, l := range strings.Split(wrapCells(s, w), "\n") {
				if strings.HasPrefix(l, "\ufe0f") || strings.HasPrefix(l, "\u20e3") || cellWidth(l) > w {
					t.Errorf("width %d: line %+q of %d cells", w, l, cellWidth(l))
				}
			}
		}
	}
}

// What is to be sent is recorded as read only once all of it was on show, paged by space.
func checkSendInSight(t *testing.T) {
	t.Helper()
	for _, w := range []int{30, 80, 120, 160} {
		for _, h := range []int{16, 40} {
			for _, body := range clusterTexts {
				m, f, clock := toSendOpened(t, w, h, i18n.Ja, func(f *fakeSend) {
					f.list.Rows = f.list.Rows[2:3]
					f.seen = map[string]bool{}
					f.list.Respond.Replies[0].Body = termsafe.TextOf(body)
				})
				typ(m, "enter")
				shown := ""
				for i := 0; i < 100 && len(f.called("mark")) == 0 && sendTopItem(m) != nil; i++ {
					shown += onTerminal(m.render(), w, h, !clustersWhole.Load())
					clock.add(1100 * time.Millisecond)
					typ(m, "space")
				}
				if len(f.called("mark")) == 0 {
					t.Errorf("%dx%d, %.40q: never recorded (%q)", w, h, body, m.status)
				} else if r := unseen(shown, body); r != 0 {
					t.Errorf("%dx%d, %.40q: recorded without %q:\n%s", w, h, body, r, shown)
				}
			}
		}
	}
}

func TestToSendClustersInSight(t *testing.T) {
	t.Parallel()
	checkSendInSight(t)
}

// (It changes what the process counts with.)
func TestToSendClustersInSightWhole(t *testing.T) {
	t.Cleanup(func() { clustersWhole.Store(false) })
	clustersWhole.Store(true)
	checkSendInSight(t)
}

// On the dashboard's preview a accepts only what is on the screen too.
func TestInSightOnThePreview(t *testing.T) {
	t.Parallel()
	first, opened := 0, 0
	for _, w := range []int{60, 100, 130, 160} {
		for _, h := range []int{6, 8, 10, 12, 14, 16, 18, 20, 24, 30, 44} {
			for _, body := range []string{letters(3), letters(60), clusterTexts[0]} {
				hv, wr := hereResults(t, w, h, "user", func(c *fakeChange) {
					c.drafts = c.drafts[:1]
					c.drafts[0].Body = termsafe.TextOf(body)
					for i := range c.ov.Threads {
						if c.ov.Threads[i].ID == c.drafts[0].Thread {
							c.ov.Threads[i].ReplyDraft = &readmodel.ReplyDraft{ID: "r", Body: termsafe.TextOf(body), WrittenBy: "agent:mcp:claude",
								AuthorKind: "agent", Proposal: "waiting", State: "draft"}
						}
					}
				})
				hv.c.dash.previewSet, hv.c.dash.preview = true, true
				press2(hv.c, "j", "j") // (on the proposal: the rows of two requests are above)
				before := hv.c.View().Content
				press2(hv.c, "a")
				if wr.got() != "" {
					first++
				} else {
					opened++
				}
				if r := unseen(onTerminal(before, w, h, true), body); wr.got() != "" && r != 0 {
					t.Errorf("%dx%d, %.40q: accepted without %q:\n%s", w, h, body, r, onTerminal(before, w, h, true))
				}
			}
		}
	}
	if first < 10 || opened < 10 {
		t.Errorf("accepted by the first a %d times, opened first %d times", first, opened)
	}
}

// On a low screen too, a proposal opened shows its text, not its heading alone.
func TestOpenedShowsTextOnLowScreen(t *testing.T) {
	t.Parallel()
	for _, w := range []int{24, 60, 100, 160} {
		for h := 9; h <= 16; h++ {
			body := letters(3)
			s := propScreens["agent"](t, w, h, body)
			s.draw()
			s.press()
			if r := unseen(onTerminal(s.draw(), w, h, false), body); r != 0 {
				t.Errorf("%dx%d: %q is not shown after a:\n%s", w, h, r, onTerminal(s.draw(), w, h, false))
			}
		}
	}
}
