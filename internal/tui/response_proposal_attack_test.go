package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The response screen's proposals (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3 章),
// pushed at: the store changing under a question or an input, late diffs, narrow screens and
// hostile text.

// With the real store: a yes to x, or an e saved, after the proposal was rewritten, accepted
// or thrown away elsewhere changes nothing.
func TestResponseStaleDecisionsOnRealStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	reviewedOnScreen(t, f, r)
	r.key("s")
	r.waitFor("GitHub の指摘 1 件を渡します")
	r.key("y")
	r.waitFor("T 取り戻す")
	ths, err := f.other.Query.Threads(ctx, agent, "feat/x", app.ThreadFilter{State: "all", Origin: "github"})
	if err != nil || len(ths) != 1 {
		t.Fatalf("agent's threads = %+v, %v", ths, err)
	}
	id := ths[0].ID
	put := func(reply, plan string) {
		t.Helper()
		if _, err := f.other.Review.DraftReplyFor(ctx, agent, id, reply, plan, ""); err != nil {
			t.Fatal(err)
		}
	}
	read := func() readmodel.Thread {
		t.Helper()
		ov, err := f.other.Query.Overview(ctx, me, f.change)
		if err != nil {
			t.Fatal(err)
		}
		for _, th := range ov.Threads {
			if th.ID == id {
				return th
			}
		}
		t.Fatal("the thread is gone")
		return readmodel.Thread{}
	}
	planIs := func(what, state, body string, v int) {
		t.Helper()
		p := read().Plan
		if p == nil || p.State != state || p.Body.String() != body || p.Version != v {
			t.Errorf("%s: the plan is %+v, want %s %q v%d", what, p, state, body, v)
		}
	}
	moved := i18n.Message(i18n.Ja, review.ErrProposalMoved)

	put("返信その一", "対応その一")
	r.waitFor("◆ 返信の下書き")
	r.key("enter")
	r.waitFor("指摘 (GitHub)")
	r.waitFor("対応その一")
	// The screen opens on the reply's section.
	r.key("tab")
	r.waitFor(gl().Here + " 対応案")

	// x asked, the agent rewrites, y.
	r.key("x")
	r.waitFor("対応案 v1 を捨てますか")
	put("", "対応その二")
	r.waitFor("対応その二")
	r.key("y")
	r.waitFor(moved)
	planIs("x of v1 after a rewrite", "waiting", "対応その二", 2)

	// e opened, the agent rewrites, saved.
	r.key("e")
	r.waitFor("ctrl+s")
	put("", "対応その三")
	r.key("ctrl+s")
	r.waitFor(moved)
	planIs("e of v2 after a rewrite", "waiting", "対応その三", 3)
	r.key("esc")
	r.waitFor("x 捨てる")
	r.waitFor("対応その三")

	// x asked, the user accepts it on another screen, y: not thrown away.
	r.key("x")
	r.waitFor("対応案 v3 を捨てますか")
	if _, err := f.other.Review.AcceptPlan(ctx, me, "", id, "対応その三", 3); err != nil {
		t.Fatal(err)
	}
	r.waitFor("✓ 受け入れた")
	r.key("y")
	r.waitFor(i18n.Message(i18n.Ja, review.ErrPlanDecided))
	planIs("x of a plan accepted since", "accepted", "対応その三", 3)

	// The accepted one is thrown away only on a yes of its own (3.4).
	r.key("x")
	r.waitFor("(y/N)")
	r.key("n")
	planIs("x then n", "accepted", "対応その三", 3)

	// The reply: x asked, accepted elsewhere, y.
	r.key("shift+tab")
	r.waitFor("a 受け入れる")
	r.key("x")
	r.waitFor("返信案 v1 を捨てますか")
	if _, err := f.other.Review.AcceptSeen(ctx, me, id, "返信その一", 1); err != nil {
		t.Fatal(err)
	}
	r.waitFor("v1 ")
	r.key("y")
	r.waitFor(i18n.Message(i18n.Ja, review.ErrNotProposal))
	if d := read().Draft(); d == nil || d.Body.String() != "返信その一" {
		t.Errorf("an accepted reply thrown away by an old yes: %+v", d)
	}
}

// A yes after the proposal was thrown away and another put in its place does not reach the
// new one: the version goes on.
func TestResponseStaleYesOnReplacedReply(t *testing.T) {
	t.Parallel()
	m, base, rv := respPropModel(t, 130, respReply("waiting", "前の返信", 1), nil, nil)
	wr := &seenWrites{respWrites: base}
	m.opt.Review = wr
	toSec(t, m, rv, secReply)
	press(m, "x")
	// Another screen threw v1 away, the agent put v2; this screen read it under the question.
	for i := range m.ov.Threads {
		if m.ov.Threads[i].ID == respPropID {
			m.ov.Threads[i].ReplyDraft = respReply("waiting", "別の返信", 2)
		}
	}
	navPump(m, keyCmd(m, "y"))
	if len(wr.versions) != 1 || wr.versions[0] != 1 {
		t.Errorf("the yes was asked of v1; discarded: %v (%s)", wr.versions, wr.got())
	}
}

// seenWrites records the versions Discard is told the user read.
type seenWrites struct {
	*respWrites
	versions []int
}

func (w *seenWrites) Discard(_ context.Context, _ actor.Actor, _ string, v int) error {
	w.versions = append(w.versions, v)
	return nil
}

// V with numbers that jump, a diff that comes late after ]u, and versions added while one is
// shown.
func TestResponseVersionDiffAttack(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 130} {
		var q *fakeQuery
		m, _, rv := respPropModel(t, w, nil, respPlan("waiting", "十二", 12), func(fq *fakeQuery, _ *fakeChange) {
			q = fq
			fq.versions = map[string][]readmodel.ProposalVersion{respPropID: {planVersion(1, "一"), planVersion(3, "三"), planVersion(7, "七")}}
		})
		toSec(t, m, rv, secPlan)
		for _, want := range []string{"対応案 v12 と v7 の差", "対応案 v7 と v3 の差", "対応案 v3 と v1 の差"} {
			navPump(m, keyCmd(m, "V"))
			if out := screenOf(m); !strings.Contains(out, want) {
				t.Errorf("width %d: want %q:\n%s", w, want, out)
			}
		}
		navPump(m, keyCmd(m, "V"))

		// Rewritten while the newest diff shows: the same two versions stay, or the new ones;
		// never "reading" for ever.
		navPump(m, keyCmd(m, "V"))
		q.mu.Lock()
		q.versions[respPropID] = append(q.versions[respPropID], planVersion(12, "十二"))
		q.mu.Unlock()
		for _, c := range q.changes {
			for i := range c.ov.Threads {
				if c.ov.Threads[i].ID == respPropID {
					c.ov.Threads[i].Plan = respPlan("waiting", "十三", 13)
				}
			}
		}
		navPump(m, m.reload())
		out := screenOf(m)
		if !strings.Contains(out, "対応案 v12 と v7 の差") || strings.Contains(out, tRespReading.In(i18n.Ja)) {
			t.Errorf("width %d: rewritten while shown:\n%s", w, out)
		}
		navPump(m, keyCmd(m, "V"))
		if out := screenOf(m); !strings.Contains(out, "対応案 v7 と v3 の差") {
			t.Errorf("width %d: V after a rewrite:\n%s", w, out)
		}
	}
	// Late: asked on one thread, answered on the next.
	m, _, rv := respPropModel(t, 130, nil, respPlan("waiting", "二", 2), func(fq *fakeQuery, _ *fakeChange) {
		fq.versions = map[string][]readmodel.ProposalVersion{respPropID: {planVersion(1, "一")}}
	})
	rv.diffs = nil
	toSec(t, m, rv, secPlan)
	cmd := keyCmd(m, "V")
	press(m, "]", "u")
	navPump(m, cmd)
	now := viewOf[*responseView](m)
	if now.thread == respPropID {
		t.Fatal("]u did not move")
	}
	if out := screenOf(m); strings.Contains(out, "の差") || len(now.diffs) != 0 || now.sec == secPlan {
		t.Errorf("a late diff on another thread (sec %d, %d diffs):\n%s", now.sec, len(now.diffs), out)
	}
}

const respHostile = "\x1b]0;title\x07\x1b[2J‮evil‏\r\t\x00 \u2028 👩‍👩‍👧 é ｱ … ◆ "

// At any width and height, with and without a plan, on a line and on the conversation, with a
// diff shown: no panic, no line wider than the screen, no control or direction character.
func TestResponseDrawsAtAnySize(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("長い書き手の名前", 40)
	body := respHostile + "\n\n```diff\n+ " + strings.Repeat("追加", 100) + "\n- " + respHostile + "\n```\n\n" + strings.Repeat("x", 500)
	for _, conv := range []bool{false, true} {
		for _, planState := range []string{"", "waiting", "accepted"} {
			var p *readmodel.Plan
			if planState != "" {
				p = respPlan(planState, body, 3)
				p.WrittenBy = termsafe.TextOf("agent:mcp:" + long + respHostile)
			}
			rp := respReply("waiting", body, 2)
			rp.WrittenBy = termsafe.TextOf("agent:mcp:" + long)
			m, _, rv := respPropModel(t, 130, rp, p, func(q *fakeQuery, c *fakeChange) {
				th := &c.ov.Threads[0]
				th.Comments[0].Author = termsafe.TextOf(long + respHostile)
				th.Comments[0].Body = termsafe.TextOf(body)
				th.AskedAt, th.AgentWorking = respPropNow.Add(-time.Hour*1000), true
				if conv {
					th.GitHub.Subject = string(review.SubjectConversation)
					th.Anchor = nil
				}
				q.versions = map[string][]readmodel.ProposalVersion{respPropID: {planVersion(1, "短い\n"+respHostile), planVersion(2, body+"\n二"), replyVersion(1, "前"+body)}}
			})
			sec := secReply
			if p != nil {
				sec = secPlan
			}
			toSec(t, m, rv, sec)
			navPump(m, keyCmd(m, "V"))
			for _, raw := range []bool{false, true} {
				m.raw = raw
				for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
					m.lang = l
					for _, w := range []int{24, 31, 40, 60, 79, 80, 100, 119, 120, 121, 160, 200} {
						for _, h := range []int{6, 12, 40} {
							m.width, m.height = w, h
							name := fmt.Sprintf("conv %v plan %q raw %v lang %v %dx%d", conv, planState, raw, l, w, h)
							for _, key := range []string{"", "j", "ctrl+d", "tab", "tab", "tab", "tab", "tab", "G", "g"} {
								if key != "" {
									press(m, key)
								}
								out := screenOf(m)
								for i, line := range strings.Split(out, "\n") {
									if n := cellWidth(line); n > w {
										t.Fatalf("%s key %q: line %d is %d cells: %q", name, key, i, n, line)
									}
									for _, r := range line {
										if unicode.IsControl(r) || r == '‮' || r == '‏' || r == '\u2028' {
											t.Fatalf("%s: U+%04X in %q", name, r, line)
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}
}

// tab puts the section it moves to on a low screen, in one column and side by side.
func TestResponseTabScrollsToSection(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("行\n\n", 40)
	for _, w := range []int{60, 119, 120, 200} {
		m, _, rv := respPropModel(t, w, respReply("waiting", long, 1), respPlan("waiting", long, 1), func(_ *fakeQuery, c *fakeChange) {
			c.ov.Threads[0].Comments[0].Body = termsafe.TextOf(long)
		})
		m.height = 14
		for range 2 * secCount {
			press(m, "tab")
			want := map[int]string{secReview: "指摘 (GitHub)", secLocal: "ローカルのやりとり", secReply: "返信の下書き", secPlan: "対応案 (GitHub には", secFix: "修正"}[rv.sec]
			if out := screenOf(m); !strings.Contains(out, gl().Here+" "+want) && !strings.Contains(out, gl().Here+want) {
				t.Errorf("width %d, section %d: its heading is off the screen:\n%s", w, rv.sec, out)
			}
		}
	}
}

// The diff of versions at its limits is drawn; the times of a frame are logged only (-v).
func TestResponseVersionDiffCost(t *testing.T) {
	t.Parallel()
	var a, b []string
	for i := range 1999 {
		s := fmt.Sprintf("line %d %s", i, strings.Repeat("x", 20))
		a = append(a, s)
		if i%8 == 0 {
			s += "y"
		}
		b = append(b, s)
	}
	for name, c := range map[string][2]string{
		"2000 lines":   {strings.Join(a, "\n"), strings.Join(b, "\n")},
		"one 64k line": {strings.Repeat("a", 64<<10), strings.Repeat("b", 64<<10)},
	} {
		m, _, rv := respPropModel(t, 130, nil, respPlan("waiting", c[1], 2), func(q *fakeQuery, _ *fakeChange) {
			q.versions = map[string][]readmodel.ProposalVersion{respPropID: {planVersion(1, c[0])}}
		})
		toSec(t, m, rv, secPlan)
		start := time.Now()
		for range 5 {
			screenOf(m)
		}
		closed := time.Since(start) / 5
		navPump(m, keyCmd(m, "V"))
		start = time.Now()
		for range 5 {
			screenOf(m)
		}
		t.Logf("%s: a frame %v without the diff, %v with it", name, closed, time.Since(start)/5)
	}
}
