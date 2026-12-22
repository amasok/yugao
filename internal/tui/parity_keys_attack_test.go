package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The moved keys pushed at (openspec/changes/archive/2026-12-23-review-parity design.md 1・2 章): the real
// store, the screen changing under a question, and narrow screens.

// With the real store: D never reaches a proposal (before the question or under it), x never
// reaches a draft that is the user's, and Y is a yes.
func TestParityDraftsAndProposalsOnRealStore(t *testing.T) {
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
	draft := func() *readmodel.ReplyDraft {
		t.Helper()
		ov, err := f.other.Query.Overview(ctx, me, f.change)
		if err != nil {
			t.Fatal(err)
		}
		for _, th := range ov.Threads {
			if th.ID == id {
				if th.GitHub.ResolveChosen {
					t.Error("resolving on sending was chosen")
				}
				return th.Draft()
			}
		}
		t.Fatal("the thread is gone")
		return nil
	}
	propose := func(body string) {
		t.Helper()
		if _, err := f.other.Review.DraftReply(ctx, agent, id, body); err != nil {
			t.Fatal(err)
		}
	}
	is := func(what, state, body string) {
		t.Helper()
		if d := draft(); d == nil || d.Proposal != state || d.Body.String() != body {
			t.Errorf("%s: the draft is %+v, want %q %q", what, d, state, body)
		}
	}
	moved := tRespMovedDrop.In(i18n.Ja)

	propose("案その一")
	r.waitFor("◆ 返信の下書き")
	r.key("enter")
	r.waitFor("指摘 (GitHub)")
	r.waitFor("案その一")

	// The old habit D, y.
	r.key("D")
	r.waitFor(moved)
	r.key("y")
	is("D then y on a proposal", "waiting", "案その一")

	// t is refused on another's thread (the store's choice is checked by draft).
	r.key("t")
	r.waitFor(i18n.Message(i18n.Ja, review.ErrNotStarter))
	is("t on another's thread", "waiting", "案その一")

	r.key("x")
	r.waitFor("返信案 v1 を捨てますか")
	r.key("Y")
	r.waitUntil("the proposal gone", screenWait, func(string) bool { return draft() == nil })

	// Accepted: x has nothing to throw away, D asks and deletes.
	propose("案その二")
	r.waitFor("案その二")
	d := draft()
	if _, err := f.other.Review.AcceptSeen(ctx, me, id, "案その二", d.Version); err != nil {
		t.Fatal(err)
	}
	r.waitFor("✓")
	r.key("x")
	r.waitFor("捨てる案はありません")
	is("x on an accepted reply", "accepted", "案その二")
	r.key("D")
	r.waitFor("(y/N)")
	r.key("y")
	r.waitUntil("the accepted draft gone", screenWait, func(string) bool { return draft() == nil })

	// D asked about one's own draft; another screen deletes it and the agent proposes.
	if _, err := f.other.Review.DraftReply(ctx, me, id, "自分の下書き"); err != nil {
		t.Fatal(err)
	}
	r.waitFor("自分の下書き")
	r.key("D")
	r.waitFor("(y/N)")
	if err := f.other.Review.DeleteReply(ctx, me, id, "自分の下書き", draft().Version); err != nil {
		t.Fatal(err)
	}
	propose("割り込みの案")
	r.waitFor("割り込みの案")
	r.key("y")
	r.waitFor(moved)
	is("the yes to one's own draft", "waiting", "割り込みの案")
}

// The plan's section read before the plan went: x, D and Y after them write nothing, and do
// not reach the reply proposal.
func TestParityPlanGoneUnderKey(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"x", "D", "a"} {
		m, wr, rv := parityModel(t, 120, respReply("waiting", "案", 2), respPlan("waiting", "対応", 3), mine)
		toSec(t, m, rv, secPlan)
		for i := range m.ov.Threads {
			if m.ov.Threads[i].ID == respPropID {
				m.ov.Threads[i].Plan = nil
			}
		}
		pumpKeys(m, k)
		said, asked := m.status, m.confirm != nil
		pumpKeys(m, "Y")
		if got := wr.got(); got != "" || asked || said != tRespPlanGone.In(i18n.Ja) {
			t.Errorf("%s on a plan gone: wrote %q, asked %v, said %q", k, got, asked, said)
		}
	}
}

// The thread gone from the screen under the question of x: the yes is only of the version
// asked about, on that thread.
func TestParityThreadGoneUnderQuestion(t *testing.T) {
	t.Parallel()
	m, base, rv := respPropModel(t, 120, respReply("waiting", "案", 2), nil, nil)
	wr := &seenWrites{respWrites: base}
	m.opt.Review = wr
	toSec(t, m, rv, secReply)
	press(m, "x")
	m.ov.Threads = m.ov.Threads[1:]
	screenOf(m)
	navPump(m, keyCmd(m, "Y"))
	if len(wr.versions) != 1 || wr.versions[0] != 2 {
		t.Errorf("discarded %v (%s)", wr.versions, wr.got())
	}
}

// The keys' line of the response screen is whole on 80 cells in both languages, in every
// section and state.
func TestParityRespondKeyLinesAt80(t *testing.T) {
	t.Parallel()
	versions := []readmodel.ProposalVersion{replyVersion(1, "一"), planVersion(1, "一")}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, reply := range []string{"-", "", "waiting", "accepted"} {
			for _, plan := range []string{"", "waiting", "accepted"} {
				for sec := range secCount {
					if sec == secPlan && plan == "" {
						continue
					}
					var r *readmodel.ReplyDraft
					if reply != "-" {
						r = respReply(reply, "案", 2)
					}
					var p *readmodel.Plan
					if plan != "" {
						p = respPlan(plan, "対応", 2)
					}
					m, _, rv := respPropModel(t, 80, r, p, func(q *fakeQuery, c *fakeChange) {
						q.versions = map[string][]readmodel.ProposalVersion{respPropID: versions}
						mine(&c.ov.Threads[0])
					})
					m.lang = l
					toSec(t, m, rv, sec)
					want := rv.footer(m, m.findThread(respPropID))
					if last := lastLines(screenOf(m), 4); !strings.Contains(last, want) {
						t.Errorf("%s reply %q plan %q section %d: the keys' line is cut: %q\n%s", l, reply, plan, sec, want, last)
					}
				}
			}
		}
	}
}
