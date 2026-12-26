package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The keys made one over the screens (openspec/changes/archive/2026-12-23-review-parity design.md 1・2 章): what
// the hands used to the old keys do here, and what the new ones do.

// parityWrites also records the choice to resolve on sending.
type parityWrites struct{ respWrites }

func (w *parityWrites) SetResolveOnSend(_ context.Context, by actor.Actor, th string, on bool) (review.Thread, error) {
	w.rec(fmt.Sprintf("resolve %s %s %v", by, th, on))
	return review.Thread{}, nil
}

// parityModel is respPropModel on the thread as edit leaves it, its writes recorded.
func parityModel(t *testing.T, w int, r *readmodel.ReplyDraft, p *readmodel.Plan, edit func(th *readmodel.Thread)) (*Model, *parityWrites, *responseView) {
	t.Helper()
	m, _, rv := respPropModel(t, w, r, p, func(_ *fakeQuery, c *fakeChange) {
		if edit != nil {
			edit(&c.ov.Threads[0])
		}
	})
	wr := &parityWrites{}
	m.opt.Review = wr
	return m, wr, rv
}

// mine is a thread the user started, that GitHub lets them resolve.
func mine(th *readmodel.Thread) { th.GitHub.Mine, th.GitHub.CanResolve = true, true }

func pumpKeys(m *Model, keys ...string) {
	for _, k := range keys {
		navPump(m, keyCmd(m, k))
	}
}

// respSecs are the sections but the plan's.
var respSecs = []int{secReview, secLocal, secReply, secFix}

// x on the response screen asks about the proposal of the section, or says the keys: it
// writes nothing itself (design.md 2.1).
func TestParityRespondX(t *testing.T) {
	t.Parallel()
	noReply := "捨てる返信案はありません。対応案は tab で段を移って x、送るときに解決は t です"
	none := "捨てる案はありません。送るときに解決は t、自分の下書きを消すのは D です"
	askReply := "返信案 v2 を捨てますか? 文は会話に残ります (送るときに解決は t) (y/N)"
	for _, tc := range []struct {
		name  string
		reply *readmodel.ReplyDraft
		plan  *readmodel.Plan
		secs  []int
		ask   string
		says  string
	}{
		{"a reply proposal", respReply("waiting", "案", 2), nil, respSecs, askReply, ""},
		{"both", respReply("waiting", "案", 2), respPlan("waiting", "対応", 3), respSecs, askReply, ""},
		{"a plan only", nil, respPlan("waiting", "対応", 3), respSecs, "", noReply},
		{"a plan and an own draft", respReply("", "自分の文", 0), respPlan("accepted", "対応", 3), respSecs, "", noReply},
		{"nothing", nil, nil, respSecs, "", none},
		{"an own draft", respReply("", "自分の文", 0), nil, respSecs, "", none},
		{"an accepted reply", respReply("accepted", "案", 2), nil, respSecs, "", none},
		{"the plan's section", respReply("waiting", "案", 2), respPlan("waiting", "対応", 3), []int{secPlan}, "対応案 v3 を捨てますか? 文は会話に残ります (送るときに解決は t) (y/N)", ""},
		{"the plan's section, accepted", nil, respPlan("accepted", "対応", 3), []int{secPlan}, "受け入れた対応案 v3 を捨てますか? 文は残ります (送るときに解決は t) (y/N)", ""},
	} {
		for _, sec := range tc.secs {
			m, wr, rv := parityModel(t, 120, tc.reply, tc.plan, mine)
			toSec(t, m, rv, sec)
			m.status = ""
			pumpKeys(m, "x")
			ask := ""
			if m.confirm != nil {
				ask = m.confirm.text
			}
			if ask != tc.ask || m.status != tc.says || rv.sec != sec {
				t.Errorf("%s, section %d: asked %q, said %q, section %d", tc.name, sec, ask, m.status, rv.sec)
			}
			if got := wr.got(); got != "" {
				t.Errorf("%s, section %d: x wrote %q", tc.name, sec, got)
			}
		}
	}
}

// What followed the old x does not throw the proposal away: x again, n, a, enter, t. Only y.
func TestParityRespondXThen(t *testing.T) {
	t.Parallel()
	for _, sec := range []int{secReply, secPlan} {
		for _, k := range []string{"x", "n", "a", "e", "t", "D", "enter", "esc", "tab", "space"} {
			m, wr, rv := parityModel(t, 120, respReply("waiting", "案", 2), respPlan("waiting", "対応", 3), mine)
			toSec(t, m, rv, sec)
			pumpKeys(m, "x", k)
			if got := wr.got(); got != "" || m.confirm != nil || m.input != nil {
				t.Errorf("section %d, x then %s: wrote %q, asking %v, an input %v", sec, k, got, m.confirm != nil, m.input != nil)
			}
		}
	}
}

// The other old keys of the response screen write nothing and say the new one.
func TestParityRespondMovedKeys(t *testing.T) {
	t.Parallel()
	drop := "案を捨てるのは x です (D は自分の下書きを消す)"
	for _, tc := range []struct {
		name  string
		reply *readmodel.ReplyDraft
		plan  *readmodel.Plan
		sec   int
		key   string
		says  string
	}{
		{"D on a reply proposal", respReply("waiting", "案", 2), nil, secReply, "D", drop},
		{"D from the review's section", respReply("waiting", "案", 2), nil, secReview, "D", drop},
		{"D on a plan", respReply("", "自分の文", 0), respPlan("waiting", "対応", 3), secPlan, "D", drop},
		{"D on an accepted plan", nil, respPlan("accepted", "対応", 3), secPlan, "D", drop},
		{"Q", respReply("waiting", "案", 2), nil, secReply, "Q", "agent に質問するのは i です"},
		{"Q on the plan", nil, respPlan("waiting", "対応", 3), secPlan, "Q", "agent に質問するのは i です"},
	} {
		m, wr, rv := parityModel(t, 120, tc.reply, tc.plan, mine)
		toSec(t, m, rv, tc.sec)
		pumpKeys(m, tc.key)
		said := m.status
		pumpKeys(m, "y")
		if got := wr.got(); got != "" || m.confirm != nil || m.input != nil {
			t.Errorf("%s: wrote %q, asking %v, an input %v", tc.name, got, m.confirm != nil, m.input != nil)
		}
		if said != tc.says {
			t.Errorf("%s: said %q", tc.name, said)
		}
	}
}

// D is the user's own draft's: asked and deleted; one an agent's proposal took the place of
// under the question is left.
func TestParityRespondDOwnDraftOnly(t *testing.T) {
	t.Parallel()
	m, wr, rv := parityModel(t, 120, respReply("", "自分の文", 0), nil, mine)
	toSec(t, m, rv, secReply)
	pumpKeys(m, "D")
	if m.confirm == nil || wr.got() != "" {
		t.Fatalf("D: asking %v, wrote %q", m.confirm != nil, wr.got())
	}
	pumpKeys(m, "y")
	if got := wr.got(); got != "delete user:tui th_prop v0 自分の文" {
		t.Errorf("D y: %q", got)
	}

	m, wr, rv = parityModel(t, 120, respReply("", "自分の文", 0), nil, mine)
	toSec(t, m, rv, secReply)
	pumpKeys(m, "D")
	for i := range m.ov.Threads {
		if m.ov.Threads[i].ID == respPropID {
			m.ov.Threads[i].ReplyDraft = respReply("waiting", "agent の案", 1)
		}
	}
	pumpKeys(m, "y")
	if got := wr.got(); got != "" {
		t.Errorf("the yes to one's own draft reached the proposal: %q", got)
	}
}

// t chooses to resolve on sending as x did: on the user's own thread, off anywhere, never on
// a conversation.
func TestParityRespondT(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		edit func(th *readmodel.Thread)
		want string
		says string
	}{
		{"one's own", mine, "resolve user:tui th_prop true", ""},
		{"one's own, chosen", func(th *readmodel.Thread) { mine(th); th.GitHub.ResolveChosen = true }, "resolve user:tui th_prop false", ""},
		{"another's", func(th *readmodel.Thread) { th.GitHub.CanResolve = true }, "", i18n.Message(i18n.Ja, review.ErrNotStarter)},
		{"another's, chosen", func(th *readmodel.Thread) { th.GitHub.ResolveChosen = true }, "resolve user:tui th_prop false", ""},
		{"GitHub does not let", func(th *readmodel.Thread) { th.GitHub.Mine = true }, "", i18n.Message(i18n.Ja, review.ErrCannotResolve)},
		{"a conversation", func(th *readmodel.Thread) {
			mine(th)
			th.GitHub.Subject, th.Anchor = string(review.SubjectConversation), nil
		}, "", "会話は解決できません"},
	} {
		m, wr, _ := parityModel(t, 120, respReply("", "自分の文", 0), nil, tc.edit)
		m.status = ""
		pumpKeys(m, "t")
		if got := wr.got(); got != tc.want {
			t.Errorf("%s: t wrote %q, want %q", tc.name, got, tc.want)
		}
		if tc.says != "" && m.status != tc.says {
			t.Errorf("%s: said %q, want %q", tc.name, m.status, tc.says)
		}
	}
}

// d goes to the thread's line on the diff from every section, the plan's with versions too.
func TestParityRespondDiff(t *testing.T) {
	t.Parallel()
	for sec := range secCount {
		m, wr, rv := parityModel(t, 120, respReply("waiting", "案", 2), respPlan("waiting", "対応", 3), mine)
		m.stack[len(m.stack)-2] = m.newTabs(tabAgent)
		toSec(t, m, rv, sec)
		pumpKeys(m, "d")
		if !onTop[*diffView](m) || wr.got() != "" {
			t.Errorf("section %d: d leads to %T, wrote %q", sec, m.top(), wr.got())
		}
	}
	m, _, _ := parityModel(t, 120, nil, nil, func(th *readmodel.Thread) { th.Anchor = nil })
	pumpKeys(m, "d")
	if !onTop[*responseView](m) || m.status != tComNoLineDiff.In(i18n.Ja) {
		t.Errorf("without a line: %T, %q", m.top(), m.status)
	}
}

// The screen to send another's review: x says t and changes no choice; t is what x was.
// One's own PR has neither.
func TestParitySendKeys(t *testing.T) {
	t.Parallel()
	pv := func() readmodel.ReviewPreview {
		pv := sendAllPV("c1")
		pv.Lines = nil
		pv.Replies = []readmodel.RespondItem{{ThreadID: "t1", Label: "a.go:3", Body: "直しました", CanSend: true, Selected: true, Mine: true, CanResolve: true}}
		return pv
	}
	m := reviewModel(pv())
	ss := reviewSendOf(m)
	at := -1
	for i, r := range ss.rows() {
		if r.kind == sendReply {
			at = i
		}
	}
	if at < 0 {
		t.Fatal("no reply row")
	}
	ss.sel = at
	before := fmt.Sprintf("%+v", *ss.rev)
	ss.key(m, "x")
	if got := fmt.Sprintf("%+v", *ss.rev); got != before || m.status != "送るときに解決もするのは t です" {
		t.Errorf("x: said %q, the screen changed %v", m.status, got != before)
	}
	ss.key(m, "t")
	if !ss.rev.Replies[0].Resolve {
		t.Error("t did not choose to resolve")
	}
	ss.key(m, "x")
	if !ss.rev.Replies[0].Resolve {
		t.Error("x took the choice off")
	}
	ss.key(m, "t")
	if ss.rev.Replies[0].Resolve {
		t.Error("t did not take the choice off")
	}

	own := respSend(respPV("chg_x"))
	m, _ = viewModel(t, nil)
	m.pushView(own)
	before, m.status = fmt.Sprintf("%+v", *own.resp), ""
	pumpKeys(m, "x", "t")
	if got := fmt.Sprintf("%+v", *own.resp); got != before || m.status != "" {
		t.Errorf("one's PR: x and t said %q, changed %v", m.status, got != before)
	}
}

// Opened from outside, the new keys wait the second the old ones did.
func TestParityConfirmHeld(t *testing.T) {
	t.Parallel()
	now := reposNow
	m := New(context.Background(), Options{Now: func() time.Time { return now }})
	m.width, m.height, m.changeID = 100, 30, "c1"
	pv := sendAllPV("c1")
	pv.Lines = nil
	pv.Replies = []readmodel.RespondItem{{ThreadID: "t1", Label: "a.go:3", CanSend: true, Selected: true, Mine: true, CanResolve: true}}
	ss := reviewSend(pv)
	m.pushView(ss)
	m.remoteConfirm = "外から開きました"
	m.openedFromOutside(nil, ss)
	now = reposNow.Add(999 * time.Millisecond)
	ss.key(m, "t")
	if ss.rev.Replies[0].Resolve || !strings.Contains(m.status, "1 秒待ってから") {
		t.Errorf("t at 0.999s: %v, %q", ss.rev.Replies[0].Resolve, m.status)
	}
	now = reposNow.Add(time.Second)
	ss.key(m, "t")
	if !ss.rev.Replies[0].Resolve {
		t.Error("t at 1s did not work")
	}

	now = reposNow
	ps := &pubView{pv: pubPV("c1")}
	m.pushView(ps)
	m.remoteConfirm = "外から開きました"
	m.openedFromOutside(nil, ps)
	now = reposNow.Add(999 * time.Millisecond)
	ps.key(m, "a")
	if ps.add != nil {
		t.Error("a at 0.999s opened the line")
	}
	now = reposNow.Add(time.Second)
	ps.key(m, "a")
	if ps.add == nil {
		t.Error("a at 1s did not open the line")
	}
}

// The screen to publish: a adds a reviewer, in the reviewers' section and out of it; + only
// says so.
func TestParityPublishAdd(t *testing.T) {
	t.Parallel()
	for _, revOn := range []bool{false, true} {
		m, _ := viewModel(t, nil)
		v := &pubView{pv: pubPV("chg_x"), revOn: revOn}
		m.pushView(v)
		pumpKeys(m, "+")
		if v.add != nil || m.status != "レビュアーを足すのは a です" {
			t.Errorf("+ (section %v): the line %v, said %q", revOn, v.add != nil, m.status)
		}
		pumpKeys(m, "a")
		if v.add == nil {
			t.Errorf("a (section %v) opened no line", revOn)
		}
		// A + typed in the line is a character, as any key.
		pumpKeys(m, "a", "+")
		if v.add == nil || !strings.HasPrefix(string(v.add.text), "a") {
			t.Errorf("the letters typed: %+v", v.add)
		}
	}
	m, _ := viewModel(t, nil)
	v := &pubView{pv: pubPV("chg_x"), showDiff: true}
	m.pushView(v)
	pumpKeys(m, "a", "+")
	if v.add != nil {
		t.Error("a over the diff opened the line")
	}
}

// The thread's screen: x says X, and where a waiting proposal is thrown away; X resolves.
func TestParityThreadX(t *testing.T) {
	t.Parallel()
	plain := lineThread("th_first000001", "RIGHT", 3, 4, false, readmodel.Comment{ID: "cm_1", Author: "user:tui", AuthorKind: "user", Body: "見て"})
	waiting := plain
	waiting.Plan = respPlan("waiting", "対応", 1)
	accepted := plain
	accepted.Plan = respPlan("accepted", "対応", 1)
	for _, tc := range []struct {
		name string
		th   readmodel.Thread
		says string
	}{
		{"no proposal", plain, "解決・開き直すのは X です"},
		{"a proposal waiting", waiting, "解決・開き直すのは X です (案を捨てるのは差分か 5 agent で x)"},
		{"an accepted plan", accepted, "解決・開き直すのは X です"},
	} {
		m := diffModel([]readmodel.DiffFile{sampleFile()}, tc.th)
		wr := &parityWrites{}
		m.opt.Review = wr
		m.pushView(&threadView{thread: "th_first000001"})
		if cmd := keyCmd(m, "x"); cmd != nil || m.confirm != nil || wr.got() != "" {
			t.Errorf("%s: x did something (%v, wrote %q)", tc.name, m.confirm != nil, wr.got())
		}
		if m.status != tc.says {
			t.Errorf("%s: said %q", tc.name, m.status)
		}
		if cmd := keyCmd(m, "X"); cmd == nil && m.confirm == nil {
			t.Errorf("%s: X did nothing (%q)", tc.name, m.status)
		}
	}
}

// The comments' tab: C writes on the whole change, c says so.
func TestParityCommentsWhole(t *testing.T) {
	t.Parallel()
	m := localThreadModel()
	m.pushView(&commentsTab{})
	keyCmd(m, "c")
	if m.input != nil || m.status != "全体のコメントは C です" {
		t.Errorf("c: an input %v, said %q", m.input != nil, m.status)
	}
	keyCmd(m, "C")
	if m.input == nil {
		t.Error("C opened no input")
	}
}

// The questions, what the old keys say and the keys' lines are whole on 80 cells, in both
// languages.
func TestParityWidth80(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, sec := range []int{secReply, secPlan} {
			for _, st := range []string{"waiting", "accepted"} {
				m, _, rv := parityModel(t, 80, respReply("waiting", "案", 99), respPlan(st, "対応", 99), mine)
				m.lang = l
				toSec(t, m, rv, sec)
				pumpKeys(m, "x")
				if m.confirm == nil || !strings.Contains(screenOf(m), m.confirm.text) {
					t.Errorf("%s section %d %s: the question is cut:\n%s", l, sec, st, lastLines(screenOf(m), 2))
				}
			}
		}
		for _, text := range []i18n.Text{tRespNoReplyProp, tRespNoProposal, tRespMovedDrop, tRespMovedAsk, tSendMovedResolve, tThMovedResolve,
			tThMovedResolveProp, tComMovedWhole, tPubMovedAdd} {
			m, _, _ := parityModel(t, 80, nil, nil, nil)
			m.lang = l
			m.setStatus(text.In(l))
			if s := screenOf(m); !strings.Contains(s, text.In(l)) {
				t.Errorf("%s: %q is cut:\n%s", l, text.In(l), lastLines(s, 2))
			}
		}
	}
}

// The keys' lines on 120 cells of the places whose keys are one now (design.md 1.1). The
// screens are drawn with -v.
func TestParityKeyLinesAt120(t *testing.T) {
	t.Parallel()
	resp := func(sec int, r *readmodel.ReplyDraft, p *readmodel.Plan, versions []readmodel.ProposalVersion, edit func(th *readmodel.Thread)) func(t *testing.T) *Model {
		return func(t *testing.T) *Model {
			m, _, rv := respPropModel(t, 120, r, p, func(q *fakeQuery, c *fakeChange) {
				q.versions = map[string][]readmodel.ProposalVersion{respPropID: versions}
				if edit != nil {
					edit(&c.ov.Threads[0])
				}
			})
			toSec(t, m, rv, sec)
			return m
		}
	}
	hint := func(name string) func(t *testing.T) *Model {
		return func(t *testing.T) *Model {
			for _, tc := range append(hintCases(), hintCases2()...) {
				if tc.name == name {
					return tc.make(t, i18n.Ja, 120, 40)
				}
			}
			t.Fatalf("no hint case %q", name)
			return nil
		}
	}
	for _, tc := range []struct {
		name string
		make func(t *testing.T) *Model
		want string
	}{
		{"response, a reply proposal", resp(secReply, respReply("waiting", "案", 1), nil, nil, nil),
			"a 受け入れる  e 直す  x 捨てる  @ 聞く  d 差分へ  ? すべて"},
		{"response, a reply proposal with versions", resp(secReply, respReply("waiting", "案 2", 2), nil,
			[]readmodel.ProposalVersion{replyVersion(1, "案 1"), replyVersion(2, "案 2")}, nil),
			"a 受け入れる  e 直す  x 捨てる  @ 聞く  V 前の版との差  ? すべて"},
		{"response, a plan with versions", resp(secPlan, nil, respPlan("waiting", "対応 2", 2),
			[]readmodel.ProposalVersion{planVersion(1, "対応 1"), planVersion(2, "対応 2")}, nil),
			"a 受け入れる  e 直す  x 捨てる  @ 聞く  V 前の版との差  ? すべて"},
		{"response, one's draft on another's thread", resp(secReply, respReply("", "自分の文", 0), nil, nil, nil),
			"a 送るに入れる / 外す  e 直す  r 返事  d 差分へ  ? すべて"},
		{"response, one's draft on one's thread", resp(secReply, respReply("", "自分の文", 0), nil, nil, mine),
			"a 送るに入れる / 外す  e 直す  t 解決も  r 返事  d 差分へ  ? すべて"},
		{"thread", hint("thread screen"), "r 書く  X 解決  F 修正コミット  m 整形/生  ? すべて"},
		{"comments, none", hint("comments, none"), "C 全体のコメント  ? すべて"},
		{"diff, a proposal on a GitHub thread", hint("GitHub thread, a proposal waiting"),
			"a 受け入れる  e 直す  x 案を捨てる  @ 聞く  r 返事  ? すべて"},
		{"diff, a local thread", hint("thread open"), "r 書く  X 解決  z 畳む・開く  enter 全部を読む  ? すべて"},
		{"agent tab", hint("agent tab, waiting"), "a 受け入れる  e 直す  x 案を捨てる  @ 聞く  enter 差分へ  ? すべて"},
		{"send, one's PR", hint("send, one's PR"), "y 承認して送る  space 入れる/外す  p 送り方  e 直す  esc やめる  ? すべて"},
		{"send, another's PR", hint("send, another's PR"), "y 承認して送る  space 入れる/外す  p 送り方  v 種類  esc やめる  ? すべて"},
		{"publish", hint("publish"), "y 承認して送る  e 題と本文を直す  c 本文に書く  r レビュアー  esc やめる  ? すべて"},
		{"publish, reviewers", hint("publish, reviewers"), "space 入れる/外す  a 足す  r 段から出る  ? すべて"},
	} {
		s := screenOf(tc.make(t))
		t.Logf("%s:\n%s", tc.name, s)
		// (the frame's own keys, H L, may stand at the right end)
		if got := strings.TrimSpace(lastLines(s, 1)); !strings.HasPrefix(got, tc.want) {
			t.Errorf("%s: the keys' line is %q, want %q", tc.name, got, tc.want)
		}
	}
}

func lastLines(s string, n int) string {
	ls := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return strings.Join(ls[max(0, len(ls)-n):], "\n")
}

// The words typed on after +, Q and c, which opened something to type in before, are not
// keys: nothing is approved, picked, accepted or left until a second without a key.
func TestParityTypedOn(t *testing.T) {
	t.Parallel()
	clock := func(m *Model) *time.Time {
		now := reposNow
		m.opt.Now = func() time.Time { return now }
		return &now
	}
	typeOn := func(m *Model, now *time.Time, word string) {
		for _, r := range word {
			*now = now.Add(900 * time.Millisecond) // (slow hands: the wait goes on with each)
			pumpKeys(m, string(r))
		}
	}
	for _, revOn := range []bool{false, true} {
		m, _ := viewModel(t, nil)
		pub := &fakePublisher{}
		m.opt.Publish = pub
		now := clock(m)
		v := &pubView{pv: pubPV("chg_x"), revOn: revOn}
		m.pushView(v)
		pumpKeys(m, "+")
		before := fmt.Sprintf("%+v", *v)
		typeOn(m, now, "yDtred q?Hoctoct")
		pumpKeys(m, "enter")
		if got := fmt.Sprintf("%+v", *v); got != before || len(pub.approvals()) != 0 || m.top() != view(v) || m.help || m.input != nil {
			t.Errorf("section %v: the name typed after + did something: approved %d, top %T\n%s\n%s", revOn, len(pub.approvals()), m.top(), before, got)
		}
		if m.status != "レビュアーを足すのは a です" {
			t.Errorf("section %v: said %q", revOn, m.status)
		}
		// esc closed the line before: here it ends the wait, and the screen stays.
		pumpKeys(m, "esc")
		if m.top() != view(v) || m.typingOn() {
			t.Errorf("section %v: esc left %T, waiting %v", revOn, m.top(), m.typingOn())
		}
		pumpKeys(m, "+", "a")
		if v.add == nil {
			t.Errorf("section %v: a right after + opened no line", revOn)
		}
	}

	m, _ := viewModel(t, nil)
	now := clock(m)
	v := &pubView{pv: pubPV("chg_x")}
	m.pushView(v)
	pumpKeys(m, "+")
	*now = now.Add(movedWait)
	pumpKeys(m, "D")
	if !v.draft {
		t.Error("D a second after + did not work")
	}

	m, wr, rv := parityModel(t, 120, respReply("waiting", "案", 2), respPlan("waiting", "対応", 3), mine)
	now = clock(m)
	pumpKeys(m, "Q")
	typeOn(m, now, "can we sort nXt")
	if got := wr.got(); got != "" || m.top() != view(rv) || m.confirm != nil || m.input != nil {
		t.Errorf("the words after Q: wrote %q, top %T", got, m.top())
	}

	m = localThreadModel()
	now = clock(m)
	cw := &parityWrites{}
	m.opt.Review = cw
	com := &commentsTab{}
	m.pushView(com)
	pumpKeys(m, "c")
	typeOn(m, now, "fix sXdq")
	if cw.got() != "" || m.top() != view(com) || m.confirm != nil || m.input != nil || com.filter != "" {
		t.Errorf("the words after c: wrote %q, top %T, filter %q", cw.got(), m.top(), com.filter)
	}
}

// With a reply proposal waiting, the keys' line says what a and x do from each section.
func TestParityFooterOfWaiting(t *testing.T) {
	t.Parallel()
	for sec, want := range map[int]string{
		secReview: "a 受け入れる  e 直す  x 捨てる  @ 聞く  d 差分へ",
		secLocal:  "a 受け入れる  x 捨てる  @ 聞く  d 差分へ",
		secFix:    "a 受け入れる  e 直す  x 捨てる  @ 聞く  d 差分へ",
	} {
		m, _, rv := parityModel(t, 120, respReply("waiting", "案", 2), nil, mine)
		toSec(t, m, rv, sec)
		if got := rv.keys(m); got != want {
			t.Errorf("section %d: %q, want %q", sec, got, want)
		}
	}
}

// The keys kept only to say the new one are not in their screen's key list; the new ones
// are.
func TestMovedKeysNotInHelp(t *testing.T) {
	t.Parallel()
	m := &Model{lang: i18n.Ja}
	views := map[string]struct {
		v   view
		now string
	}{
		"responseView.key": {&responseView{}, "i"},
		"threadView.key":   {&threadView{}, "X"},
		"commentsTab.key":  {&commentsTab{}, "C"},
		"sendAllView.key":  {&sendAllView{}, "t"},
		"pubView.key":      {&pubView{}, "a"},
		"sendView.key":     {&sendView{}, "enter"},
	}
	for fn, keys := range keysMoved {
		tc, ok := views[fn]
		if !ok {
			t.Fatalf("no view for %s", fn)
		}
		for _, k := range keys {
			if helpHasKey(m, tc.v, k) {
				t.Errorf("%s: %q is still in the key list", fn, k)
			}
		}
		if !helpHasKey(m, tc.v, tc.now) {
			t.Errorf("%s: %q is not in the key list", fn, tc.now)
		}
	}
}
