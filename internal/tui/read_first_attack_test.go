package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Ways around "a never accepts a text not shown" (#273), and dead ends it could make.

func allShown(screen string, n int) bool {
	for i := 1; i <= n; i++ {
		if !strings.Contains(screen, fmt.Sprintf("直す所%02d", i)) {
			return false
		}
	}
	return true
}

// The agent tab at many sizes: a accepts at once only when every line of the proposal is on
// the screen, and a second a accepts whatever the size (no dead end).
func TestAttackReadFirstAgentTabSizes(t *testing.T) {
	t.Parallel()
	var unseen, stuck []string
	for _, width := range []int{40, 60, 80, 100, 120, 160} {
		for _, height := range []int{6, 8, 10, 12, 15, 18, 22, 28, 40} {
			for _, n := range []int{1, 2, 3, 5, 8, 12, 17, 25, 200} {
				m, _, w := agentThreadsModel(t)
				for i := range m.ov.Threads {
					if m.ov.Threads[i].ID == "th_plan" {
						m.ov.Threads[i].ReplyDraft.Body = termsafe.TextOf(longText(n))
					}
				}
				m.width, m.height = width, height
				m.top().(*tabsView).agent.sel = "th_plan"
				before := screenOf(m)
				typ(m, "a")
				tc := fmt.Sprintf("%dx%d/%d", width, height, n)
				if w.got() != "" {
					if !allShown(before, n) {
						unseen = append(unseen, tc)
					}
					continue
				}
				screenOf(m)
				typ(m, "a")
				if w.got() == "" {
					stuck = append(stuck, tc+" "+m.status)
				}
			}
		}
	}
	if len(unseen) > 0 {
		t.Errorf("accepted at once while not all on the screen (%d): %v", len(unseen), unseen[:min(len(unseen), 15)])
	}
	if len(stuck) > 0 {
		t.Errorf("never accepted (%d): %v", len(stuck), stuck[:min(len(stuck), 15)])
	}
}

// The diff at small sizes and with a very long plan: two presses accept.
func TestAttackReadFirstDiffNoDeadEnd(t *testing.T) {
	t.Parallel()
	const id = "th_plan0000001"
	for _, width := range []int{20, 40, 60, 80, 140} {
		for _, height := range []int{4, 8, 14, 40} {
			for _, n := range []int{21, 60, 800} {
				m, w := planModel(t, planThread(id, planOf("waiting", 2, longText(n))))
				m.width, m.height = width, height
				screenOf(m)
				onHeading(t, m, id)
				runCmd(m, keyCmd(m, "a"))
				if got := w.got(); got != "" {
					t.Errorf("%dx%d/%d: the first a wrote %q", width, height, n, got)
					continue
				}
				screenOf(m)
				runCmd(m, keyCmd(m, "a"))
				if got := w.got(); got != "accept-plan user:tui "+id+" v2" {
					t.Errorf("%dx%d/%d: the second a wrote %q (%q)", width, height, n, got, m.status)
				}
			}
		}
	}
}

// A reply proposal and a plan on one thread, both cut: opening one (a) does not count for
// the other (tab), and a plan rewritten under the same version is to be read again.
func TestAttackReadFirstTwoProposals(t *testing.T) {
	t.Parallel()
	const id = "th_plan0000001"
	th := planThread(id, planOf("waiting", 2, longText(40)))
	th.GitHub = &readmodel.ThreadGitHub{CanReply: true}
	th.ReplyDraft = &readmodel.ReplyDraft{ID: "r1", Body: termsafe.TextOf(longText(41)), WrittenBy: "agent:mcp:claude",
		AuthorKind: "agent", Proposal: "waiting", State: "draft"}
	m, w := planModel(t, th)
	runCmd(m, keyCmd(m, "a")) // the first of the two: opened
	screenOf(m)
	runCmd(m, keyCmd(m, "tab"))
	screenOf(m)
	runCmd(m, keyCmd(m, "a")) // the other: not opened yet
	if got := w.got(); got != "" {
		t.Fatalf("a on the other proposal, never opened, wrote %q", got)
	}
	// Rewritten under the same version.
	m.ov.Threads[0].Plan = planOf("waiting", 2, longText(42))
	m.ov.Threads[0].ReplyDraft.Body = termsafe.TextOf(longText(43))
	m.ovGen++
	screenOf(m)
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "" {
		t.Fatalf("a on a rewritten proposal wrote %q", got)
	}
}

// The agent tab filtered by a request: the thread has the request's reply, accepted, and a
// plan of no request waiting, which the tab does not show. a must not accept that plan.
func TestAttackReadFirstFilteredOutProposal(t *testing.T) {
	t.Parallel()
	m, _, w := agentThreadsModel(t)
	for i := range m.ov.Threads {
		if th := &m.ov.Threads[i]; th.ID == "th_plan" {
			th.ReplyDraft.Proposal = "accepted"
			th.Plan = planOf("waiting", 1, longText(40))
		}
	}
	m.conv.drafts = []readmodel.DraftItem{{Thread: "th_plan", ReplyID: "r_plan", Kind: "thread_reply",
		Body: "止める側に倒しました。", AuthorKind: "agent", Proposal: "accepted", Request: "req_1"}}
	m.reqFilter = "req_1"
	m.top().(*tabsView).agent.sel = "th_plan"
	before := screenOf(m)
	if strings.Contains(before, "直す所01") && strings.Contains(before, "直す所40") {
		t.Fatalf("the plan is shown whole:\n%s", before)
	}
	typ(m, "a")
	if got := w.got(); got != "" {
		t.Errorf("a accepted a proposal not on the screen: %q\n%s", got, before)
	}
}

// The dashboard's preview at many sizes: a accepts at once only when the whole proposal is
// on the screen.
func TestAttackReadFirstPreviewSizes(t *testing.T) {
	t.Parallel()
	var unseen []string
	for _, width := range []int{70, 100, 130, 170, 220} {
		for _, height := range []int{14, 20, 26, 32, 40, 60} {
			for _, n := range []int{1, 3, 6, 10, 18, 30} {
				c, w, _ := peekDash(t, width, height, func(ch *fakeChange) {
					ch.drafts[0].Thread = "th_1"
					ch.drafts[0].Kind = "thread_reply"
					ch.drafts[0].Body = termsafe.TextOf(longText(n))
					d := &readmodel.ReplyDraft{ID: "r1", Body: termsafe.TextOf(longText(n)), WrittenBy: "agent:mcp:claude",
						AuthorKind: "agent", Proposal: "waiting", State: "draft"}
					ch.ov.Threads[0].ReplyDraft = d
					ch.ov.Threads[0].GitHub = &readmodel.ThreadGitHub{CanReply: true}
				})
				c.dash.tab = tabAgent
				peekPress(c, "k", "j")
				before := crossScreen(c)
				peekPress(c, "a")
				if w.got() != "" && !allShown(before, n) {
					unseen = append(unseen, fmt.Sprintf("%dx%d/%d", width, height, n))
				}
			}
		}
	}
	if len(unseen) > 0 {
		t.Errorf("accepted while not all on the screen (%d): %v", len(unseen), unseen[:min(len(unseen), 15)])
	}
}

// The preview of a request's row, under its head of more lines: a proposal past the end of
// the panel is not one shown.
func TestAttackReadFirstRequestPreviewSizes(t *testing.T) {
	t.Parallel()
	for _, width := range []int{130, 200} {
		for height := 14; height <= 36; height += 2 {
			for _, n := range []int{2, 5, 9, 14} {
				hv, wr := hereResults(t, width, height, "user", func(ch *fakeChange) { ch.drafts[0].Body = termsafe.TextOf(longText(n)) })
				c := hv.c
				press2(c, "j", "j")
				before := crossScreen(c)
				press2(c, "a")
				if wr.got() != "" && !allShown(before, n) {
					t.Errorf("%dx%d/%d: accepted while not all on the screen: %q\n%s", width, height, n, wr.got(), before)
					return
				}
			}
		}
	}
}

// The dashboard's result rows at many sizes: the same.
func TestAttackReadFirstResultRowSizes(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("長い一行の案。", 40) + "末尾です"
	bodies := []string{"短い案", longText(2), longText(30), long, "短い案\n\n末尾です", "末尾 …", "tab\tあり"}
	for _, width := range []int{40, 60, 80, 120, 160, 220} {
		for _, height := range []int{16, 30, 44} {
			for i, body := range bodies {
				hv, wr := hereResults(t, width, height, "user", func(ch *fakeChange) { ch.drafts[0].Body = termsafe.TextOf(body) })
				c := hv.c
				press2(c, "j", "j", "j")
				before := crossScreen(c)
				press2(c, "a")
				if wr.got() == "" {
					continue
				}
				// Accepted at once: its end was on the screen.
				last := strings.Split(strings.ReplaceAll(strings.TrimSpace(body), "\t", " "), "\n")
				end := []rune(last[len(last)-1])
				tail := string(end[max(len(end)-4, 0):])
				if !strings.Contains(before, tail) {
					t.Errorf("%dx%d body %d: accepted while its end %q was not shown:\n%s", width, height, i, tail, before)
				}
			}
		}
	}
}
