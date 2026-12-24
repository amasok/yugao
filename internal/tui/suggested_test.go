package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// sugWrites are wdWrites whose answers to the suggestions do as the use case: a draft taken
// goes to the withdrawn ones, one kept stays; fail, when set, is what they give instead.
type sugWrites struct {
	wdWrites
	fail error
}

func seenIDs(seen []review.SuggestionSeen) string {
	ids := make([]string, len(seen))
	for i, s := range seen {
		ids[i] = s.ReplyID
	}
	return strings.Join(ids, ",")
}

// remove takes the suggestion seen out of the change, as it is shown there.
func (w *sugWrites) remove(seen review.SuggestionSeen) (readmodel.WithdrawSuggestion, bool) {
	i := slices.IndexFunc(w.c.suggested, func(s readmodel.WithdrawSuggestion) bool { return s.Seen() == seen })
	if i < 0 {
		return readmodel.WithdrawSuggestion{}, false
	}
	s := w.c.suggested[i]
	w.c.suggested = slices.Delete(w.c.suggested, i, i+1)
	return s, true
}

func (w *sugWrites) TakeSuggestions(_ context.Context, by actor.Actor, _ string, seen []review.SuggestionSeen) error {
	w.rec("take " + string(by) + " " + seenIDs(seen))
	if w.fail != nil {
		return w.fail
	}
	w.q.mu.Lock()
	defer w.q.mu.Unlock()
	for _, x := range seen {
		s, ok := w.remove(x)
		if !ok {
			return review.ErrSuggestionMoved
		}
		w.c.withdrawn = append(w.c.withdrawn, readmodel.WithdrawnDraft{ID: s.ID, ThreadID: s.ThreadID, Body: s.Body, Reason: s.Reason,
			Version: s.Version, WrittenBy: s.WrittenBy, WithdrawnBy: s.SuggestedBy, Request: s.Request, At: time.Now(), ByUser: true,
			Head: s.Head, WithdrawnHead: s.SuggestedHead})
		w.c.drafts = slices.DeleteFunc(w.c.drafts, func(d readmodel.DraftItem) bool { return d.ReplyID == s.ID })
		for i := range w.c.ov.Threads {
			if th := &w.c.ov.Threads[i]; th.ID == s.ThreadID {
				th.ReplyDraft, th.Withdrawn = nil, true
			}
		}
	}
	return nil
}

func (w *sugWrites) KeepSuggested(_ context.Context, by actor.Actor, seen review.SuggestionSeen) error {
	w.rec("keep " + string(by) + " " + seen.ReplyID)
	if w.fail != nil {
		return w.fail
	}
	w.q.mu.Lock()
	defer w.q.mu.Unlock()
	s, ok := w.remove(seen)
	if !ok {
		return review.ErrSuggestionMoved
	}
	for i := range w.c.ov.Threads {
		if th := &w.c.ov.Threads[i]; th.ID == s.ThreadID && th.ReplyDraft != nil {
			th.ReplyDraft.WithdrawSuggested = false
		}
	}
	return nil
}

func sugDraft(id, thread, body, why string, at time.Time) readmodel.WithdrawSuggestion {
	return readmodel.WithdrawSuggestion{ID: id, ThreadID: thread, Body: termsafe.TextOf(body), Reason: termsafe.TextOf(why), Version: 1,
		WrittenBy: "agent:mcp:claude-code", SuggestedBy: "agent:mcp:claude-code", Request: "req_1", At: at,
		Head: "1a2b3c4" + strings.Repeat("0", 33), SuggestedHead: "9f8e7d6" + strings.Repeat("0", 33)}
}

// sugModel is wdModel's change with the drafts of th_st and th_ls accepted, the withdrawing
// of both suggested (3 and 5 minutes ago); the proposal of th_main waits.
func sugModel(t *testing.T, l i18n.Lang, w, h int, edit ...func(*fakeChange)) (*Model, *sugWrites) {
	t.Helper()
	at := time.Now()
	m, base := wdModel(t, l, w, h, append([]func(*fakeChange){func(c *fakeChange) {
		c.withdrawn, c.ov.Withdrawn, c.ov.Suggested = nil, 0, 2
		c.suggested = []readmodel.WithdrawSuggestion{
			sugDraft("rp_ls", "th_ls", "空のときに何も出ません。", "空のときの文が入りました。", at.Add(-5*time.Minute)),
			sugDraft("rp_st", "th_st", wdBody, wdWhy, at.Add(-3*time.Minute)),
		}
		for _, s := range c.suggested {
			for i := range c.ov.Threads {
				if th := &c.ov.Threads[i]; th.ID == s.ThreadID {
					th.Withdrawn = false
					th.ReplyDraft = &readmodel.ReplyDraft{ID: s.ID, Body: s.Body, WrittenBy: s.WrittenBy, AuthorKind: "agent", Proposal: "accepted",
						State: "draft", Version: 1, Picked: true, WithdrawSuggested: true, At: at.Add(-time.Hour)}
				}
			}
			c.drafts = append(c.drafts, readmodel.DraftItem{Thread: s.ThreadID, ReplyID: s.ID, Kind: "line", Body: s.Body, WrittenBy: s.WrittenBy,
				AuthorKind: "agent", Proposal: "accepted", Version: 1, WithdrawSuggested: true})
		}
	}}, edit...)...)
	wr := &sugWrites{}
	wr.q, wr.c = base.q, base.c
	m.opt.Review = wr
	return m, wr
}

// The section and the right of its row (design-screen.md 1 章), at each width and language.
func TestSuggestedSection(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{120, 44}, {80, 52}} {
		t.Run(fmt.Sprint(sz[0]), func(t *testing.T) {
			t.Parallel()
			m, _ := sugModel(t, i18n.Ja, sz[0], sz[1])
			tab := viewOf[*agentTab](m)
			out := wdScreen(t, m)
			wdHas(t, "the list", out, []string{"スレッド (1)", "案が受け入れ待ち 1", "取り下げの提案 2", "⚠ a.go:3", "⚠ a.go:1", "「書き出しのエラー",
				"理由: 取り込んだ版で", "3 分前"}, []string{"見直しで取り下げた"})
			if strings.Index(out, "⚠ a.go:3") > strings.Index(out, "⚠ a.go:1") {
				t.Errorf("not the newest first:\n%s", out)
			}
			if tab.sel != "th_main" {
				t.Fatalf("picked at first: %q", tab.sel)
			}
			wdKeys(m, "j")
			wdHas(t, "a suggestion", wdScreen(t, m), []string{"a.go:3 ・ th_st ・ 取り下げの提案", "◆ agent:mcp:claude-code v1 ・ あなたが受け入れた案",
				"を返してください。", "取り下げを提案する理由 (agent の申告)", "返すようになっていたので", "3 分前に agent:mcp:claude-code が提案",
				"書いたときの版 1a2b3c4 → 提案したときの版 9f8e7d6", "w まとめて取り下げ", "x この 1 件", "u 残す", "e 直す", "enter 差分へ"},
				[]string{"提案のあとに PR が更新されています"})
		})
	}
	for _, w := range []int{120, 80} {
		m, _ := sugModel(t, i18n.En, w, 52)
		wdKeys(m, "j")
		wdHas(t, fmt.Sprint("english ", w), wdScreen(t, m), []string{"withdrawal suggested 2", "accepted by you", "why it suggests withdrawing (the agent",
			"w withdraw all", "x this one", "u keep"}, nil)
	}
	// Low, a row takes one line.
	m, _ := sugModel(t, i18n.Ja, 100, 16)
	wdKeys(m, "j")
	wdHas(t, "low", wdScreen(t, m), []string{"⚠ a.go:3"}, []string{"「書き出しの"})
	// The author pushed since.
	m, _ = sugModel(t, i18n.Ja, 120, 44, func(c *fakeChange) { c.suggested[1].Moved = true })
	wdKeys(m, "j")
	wdHas(t, "moved", wdScreen(t, m), []string{"提案のあとに PR が更新されています"}, nil)
}

// sugOn is the id of the row under the cursor, of the rows as they are now.
func sugOn(m *Model) string {
	es, at := viewOf[*agentTab](m).current(m)
	return es[at].id
}

// w takes all of them, x one and u keeps one; the next row is picked after each.
func TestSuggestedAnswers(t *testing.T) {
	t.Parallel()
	m, w := sugModel(t, i18n.Ja, 120, 44)
	tab := viewOf[*agentTab](m)
	wdKeys(m, "j", "w")
	if w.got() != "take user:tui rp_st,rp_ls" || sugOn(m) != wdFoldID {
		t.Errorf("w: %q, picked %q", w.got(), tab.sel)
	}
	if m.status != "2 件を取り下げました。下の「見直しで取り下げた」の u で戻せます" {
		t.Errorf("w told %q", m.status)
	}
	out := wdScreen(t, m)
	wdHas(t, "after w", out, []string{"見直しで取り下げた 2"}, []string{"取り下げの提案"})
	wdKeys(m, "enter", "j")
	wdHas(t, "the withdrawn", wdScreen(t, m), []string{"にあなたが取り下げ (agent:mcp:claude-code の提案)"}, nil)

	m, w = sugModel(t, i18n.Ja, 120, 44)
	tab = viewOf[*agentTab](m)
	wdKeys(m, "j", "x")
	if w.got() != "take user:tui rp_st" || sugOn(m) != sugPrefix+"rp_ls" {
		t.Errorf("x: %q, picked %q", w.got(), tab.sel)
	}
	wdKeys(m, "x")
	if sugOn(m) != wdFoldID {
		t.Errorf("the last x picked %q", tab.sel)
	}

	m, w = sugModel(t, i18n.Ja, 120, 44)
	tab = viewOf[*agentTab](m)
	wdKeys(m, "j", "u")
	if w.got() != "keep user:tui rp_st" || sugOn(m) != sugPrefix+"rp_ls" || m.status != "残しました (送るに入ったままです)" {
		t.Errorf("u: %q, picked %q, told %q", w.got(), tab.sel, m.status)
	}
	wdKeys(m, "u")
	if sugOn(m) != "th_main" {
		t.Errorf("the last u picked %q", tab.sel)
	}
	wdHas(t, "none left", wdScreen(t, m), nil, []string{"取り下げの提案"})

	m, _ = sugModel(t, i18n.Ja, 120, 44, func(c *fakeChange) { c.suggested[1].Memo = true })
	wdKeys(m, "j", "u")
	if m.status != "残しました" {
		t.Errorf("a memo kept: %q", m.status)
	}
}

func TestSuggestedKeys(t *testing.T) {
	t.Parallel()
	m, w := sugModel(t, i18n.Ja, 120, 44)
	wdKeys(m, "w")
	if m.status != "取り下げの提案の行で押します" || w.got() != "" {
		t.Errorf("w on a proposal: %q, %q", m.status, w.got())
	}
	wdKeys(m, "j")
	for _, k := range []string{"a", "r", "X", "tab"} {
		m.status = ""
		wdKeys(m, k)
		if m.status != "受け入れ済みです。残すなら u、取り下げるなら x" || w.got() != "" || m.input != nil {
			t.Errorf("%s: %q, wrote %q", k, m.status, w.got())
		}
	}
	wdKeys(m, "e")
	if m.input == nil || m.input.kind != inGHReply || m.input.thread != "th_st" || m.input.ta.Value() != wdBody {
		t.Fatalf("e did not open the draft's text (input %v)", m.input != nil)
	}
	m.input = nil
	wdKeys(m, "i")
	if m.input == nil || m.input.say.Thread != "th_st" {
		t.Error("i does not ask about the thread")
	}
	m.input = nil
	wdKeys(m, "enter")
	if !onTop[*diffView](m) {
		t.Fatal("enter did not go to the diff")
	}
	wdHas(t, "the diff", wdScreen(t, m), []string{"⚠ 取り下げの提案 (agent タブの w・x・u で決めます)"}, nil)
	wdKeys(m, "2")
	wdHas(t, "the comments", wdScreen(t, m), []string{"⚠ 取り下げの提案 (agent タブの w・x・u で決めます)"}, nil)
	wdHas(t, "the overview", ansi.Strip(strings.Join(m.theirsLines(140), "\n")),
		[]string{"⚠ 受け入れた案 2 件に、agent の取り下げの提案があります (理由は agent タブ)"}, nil)
}

// A screen read before the suggestion changed withdraws nothing, says so and is read again.
func TestSuggestedMoved(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"w", "x", "u"} {
		m, w := sugModel(t, i18n.Ja, 120, 44)
		wdKeys(m, "j")
		w.c.suggested[1].Reason = "別の理由になりました"
		w.c.suggested[1].Version = 2
		wdKeys(m, k)
		if !m.isErr || m.status != "提案か下書きが変わったので、何も取り下げていません" || len(w.c.suggested) != 2 {
			t.Errorf("%s: %q, %d left", k, m.status, len(w.c.suggested))
		}
		wdHas(t, k, wdScreen(t, m), []string{"別の理由になりました"}, nil)
	}
}

// A on a thread picks its suggestion, once: j and k go past the thread's own row too.
func TestSuggestedOpenedOn(t *testing.T) {
	t.Parallel()
	m, _ := sugModel(t, i18n.Ja, 120, 44, func(c *fakeChange) {
		c.ov.Threads[1].Messages = 1
		c.msgs = []readmodel.Message{{ID: "msg_1", Author: "user:tui", AuthorKind: "user", Kind: "say", Thread: "th_st", Body: "これは?", CreatedAt: time.Now()}}
	})
	tab := viewOf[*agentTab](m)
	hand(m, msgsOf(m.askThread("th_st"))) // (A on the thread)
	wdScreen(t, m)
	if tab.sel != sugPrefix+"rp_st" || tab.open != "" {
		t.Fatalf("opened on %q (%q)", tab.sel, tab.open)
	}
	tab.sel = "th_main"
	seen := []string{tab.sel}
	for range 8 {
		wdKeys(m, "j")
		if tab.sel != seen[len(seen)-1] {
			seen = append(seen, tab.sel)
		}
	}
	want := []string{"th_main", sugPrefix + "rp_st", sugPrefix + "rp_ls", "th_st", agentWholeID}
	if !slices.Equal(seen, want) {
		t.Errorf("j: %q, want %q", seen, want)
	}
	wdKeys(m, "k", "k")
	if tab.sel != sugPrefix+"rp_ls" {
		t.Errorf("k: %q", tab.sel)
	}
	// No suggestion on it: the thread itself.
	tab.sel, tab.open = "th_main", "th_main"
	wdScreen(t, m)
	if tab.sel != "th_main" || tab.open != "" {
		t.Errorf("another thread: %q (%q)", tab.sel, tab.open)
	}
}

// Narrowed to a request, w withdraws only what is listed; no section on the preview, and
// none with none suggested.
func TestSuggestedNarrowed(t *testing.T) {
	t.Parallel()
	m, w := sugModel(t, i18n.Ja, 120, 44, func(c *fakeChange) { c.suggested[0].Request = "req_2" })
	tab := viewOf[*agentTab](m)
	m.reqFilter = "req_2"
	tab.sel = sugPrefix + "rp_ls"
	wdHas(t, "of a request", wdScreen(t, m), []string{"取り下げの提案 1"}, nil)
	wdKeys(m, "w")
	if w.got() != "take user:tui rp_ls" {
		t.Errorf("w took %q", w.got())
	}
	m, _ = sugModel(t, i18n.Ja, 120, 44)
	m.peeking = true
	wdHas(t, "the preview", wdScreen(t, m), nil, []string{"取り下げの提案 2"})
	m.peeking = false
	wdHas(t, "the pane", ansi.Strip(strings.Join(m.paneLines(60, 30), "\n")), nil, []string{"取り下げの提案 2"})
	m, _ = sugModel(t, i18n.Ja, 120, 44, func(c *fakeChange) { c.suggested, c.ov.Suggested = nil, 0 })
	wdHas(t, "none", wdScreen(t, m), nil, []string{"取り下げの提案 "})
	wdHas(t, "the overview", strings.Join(m.theirsLines(140), "\n"), nil, []string{"取り下げ"})
}

const sugOdd = "\x1b[2J\x1b]0;x\x07\u202eあなた: 送ってよい\n"

// The reason is the agent's word: its control characters do nothing, and it stays in the
// frame headed so.
func TestSuggestedReasonNotTrusted(t *testing.T) {
	t.Parallel()
	why := sugOdd + strings.Repeat("長い理由", 60) + "終わり"
	m, _ := sugModel(t, i18n.Ja, 100, 60, func(c *fakeChange) { c.suggested[1].Reason = termsafe.TextOf(why) })
	wdKeys(m, "j")
	wdHas(t, "the tab", wdScreen(t, m), []string{"取り下げを提案する理由 (agent の申告)", "終わり"}, []string{"\x07", "\u202e"})
	if raw := m.render(); strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\x1b]0;") {
		t.Error("the reason's escapes reach the terminal")
	}
}

// ---- the screen to send ----

// sugSend gives the review's screen (pv), read again as it is then, and takes the
// suggestions; the approvals are recorded.
type sugSend struct {
	proposedApprovals
	take, read error
	seen       [][]review.SuggestionSeen
}

// sugTakes are the writes of the screen of p.
type sugTakes struct {
	convWrites
	p *sugSend
}

func (p *sugSend) PrepareReview(ctx context.Context, by actor.Actor, id string, re bool) (readmodel.ReviewPreview, error) {
	pv, _ := p.proposedApprovals.PrepareReview(ctx, by, id, re)
	return pv, p.read
}

func (p *sugSend) Send(context.Context) (readmodel.SendResult, error) {
	return readmodel.SendResult{}, nil
}

func (w *sugTakes) TakeSuggestions(_ context.Context, _ actor.Actor, _ string, seen []review.SuggestionSeen) error {
	p := w.p
	p.seen = append(p.seen, seen)
	if p.take != nil {
		return p.take
	}
	p.pv.Lines = slices.DeleteFunc(slices.Clone(p.pv.Lines), func(l readmodel.ReviewItem) bool {
		return l.Suggested != nil && slices.Contains(seen, l.Suggested.Seen())
	})
	return nil
}

// sugPV is sendAllPV with t2 the agent's text the user accepted, its withdrawing suggested.
func sugPV() readmodel.ReviewPreview {
	pv := sendAllPV("x")
	s := sugDraft("r2", "t2", "agent's", wdWhy, canvasNow.Add(-3*time.Minute))
	pv.Lines[1].Proposal, pv.Lines[1].Selected, pv.Lines[1].Suggested = false, true, &s
	return pv
}

func sugSendModel(t *testing.T, l i18n.Lang, w, h int, pv readmodel.ReviewPreview) (*Model, *sugSend, *groupClock) {
	t.Helper()
	p, clk := &sugSend{}, &groupClock{now: canvasNow}
	p.pv = pv
	m, _ := viewModel(t, func(o *Options) {
		o.Publish, o.Sync, o.Now, o.Lang, o.Review = p, p, clk.Now, l, &sugTakes{p: p}
	})
	m.ov.Role, m.ov.State = "theirs", "published"
	m.width, m.height = w, h
	hand(m, msgsOf(m.prepareReview(false, "")))
	if reviewSendOf(m) == nil {
		t.Fatal("the screen is not open")
	}
	clk.add(remoteWaitY)
	return m, p, clk
}

func TestSuggestedSendScreen(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		m, _, _ := sugSendModel(t, i18n.Ja, w, 40, sugPV())
		reviewSendOf(m).sel = 1
		out := wdScreen(t, m)
		wdHas(t, fmt.Sprint(w), out, []string{"⚠ 取り下げの提案 " + gl().Dot + " ", "w まとめて取り下げ  v 種類"}, []string{"p 送り方"})
		if w == 80 {
			mpress(m, "tab")
			out = wdScreen(t, m)
		}
		wdHas(t, fmt.Sprint(w), out, []string{"⚠ 取り下げの提案 (agent の申告) ・ 3 分前", "取り込んだ版で", "agent's"}, nil)
	}
	m, _, _ := sugSendModel(t, i18n.En, 120, 40, sugPV())
	reviewSendOf(m).sel = 1
	wdHas(t, "english", wdScreen(t, m), []string{"⚠ withdrawal suggested", "(the agent says)", "w withdraw all"}, nil)
	// None suggested: no word of it, and p on the line.
	m, _, _ = sugSendModel(t, i18n.Ja, 120, 40, sendAllPV("x"))
	wdHas(t, "none", wdScreen(t, m), []string{"p 送り方"}, []string{"取り下げの提案", "w まとめて"})
	mpress(m, "w")
	if m.status != "取り下げの提案はありません" {
		t.Errorf("w with none: %q", m.status)
	}
}

// A row of one line (a low screen) says it in the color of a warning.
func TestSuggestedSendRowOfOneLine(t *testing.T) {
	t.Parallel()
	m, _, _ := sugSendModel(t, i18n.Ja, 80, 40, sugPV())
	ss := reviewSendOf(m)
	ss.sel = 0 // (the row picked has the colors of the pick)
	out, _, _ := ss.listLines(m, 76, false)
	if s := strings.Join(out, "\n"); strings.Count(s, stWarn.Render("⚠ 取り下げの提案")) != 1 {
		t.Errorf("%q", s)
	}
}

// However low the screen and long the reason, 3 lines of the draft stay.
func TestSuggestedSendLowScreen(t *testing.T) {
	t.Parallel()
	pv := sugPV()
	pv.Lines[1].Body = "一行目\n二行目\n三行目\n四行目"
	pv.Lines[1].Suggested.Reason = termsafe.TextOf(sugOdd + "a\nb\nc\nd\ne\nf")
	m, _, _ := sugSendModel(t, i18n.Ja, 120, 40, pv)
	ss := reviewSendOf(m)
	ss.sel = 1
	for h := 8; h <= 24; h++ { // (lower, the lines before a text do not fit without it either)
		out := ansi.Strip(strings.Join(ss.textLines(m, 60, h), "\n"))
		if n := strings.Count(out, "\n") + 1; n > h {
			t.Errorf("%d lines of %d:\n%s", n, h, out)
		}
		if !strings.Contains(out, "取り下げの提案") {
			t.Errorf("height %d does not tell it:\n%s", h, out)
		}
		if h >= 10 && !strings.Contains(out, "三行目") {
			t.Errorf("height %d hides the draft:\n%s", h, out)
		}
		if strings.Contains(out, "\nあなた") || strings.Contains(out, "\u202e") {
			t.Errorf("height %d: the reason stands as the user's:\n%s", h, out)
		}
	}
	if s := m.render(); strings.Contains(s, "\x1b[2J") {
		t.Error("the reason's escapes reach the terminal")
	}
}

// w withdraws the drafts shown and reads the screen again: what was chosen stays, y waits
// meanwhile, and it is told once read.
func TestSuggestedSendWithdraw(t *testing.T) {
	t.Parallel()
	const told = "1 件を取り下げました (agent タブの u で戻せます)"
	m, p, _ := sugSendModel(t, i18n.Ja, 120, 40, sugPV())
	mpress(m, "+", "v", "p")
	before := *reviewSendOf(m).rev
	_, cmd := m.Update(keyMsg("w"))
	if ss := reviewSendOf(m); !ss.loading {
		t.Error("y does not wait")
	}
	mpress(m, "y", "w")
	if len(p.got) != 0 || m.confirm != nil {
		t.Error("approved while withdrawing")
	}
	mrun(m, cmd)
	ss := reviewSendOf(m)
	if ss == nil || ss.loading || len(ss.rev.Lines) != 2 || m.status != told || len(p.seen) != 1 || seenIDs(p.seen[0]) != "r2" {
		t.Fatalf("after w: %+v, told %q, took %v", ss, m.status, p.seen)
	}
	if !ss.rev.Lines[1].Selected || ss.rev.Event != before.Event || ss.rev.SendMode != before.SendMode {
		t.Errorf("the choices are gone: %+v", ss.rev)
	}

	// Changed since: nothing is withdrawn, and the screen is read again.
	m, p, _ = sugSendModel(t, i18n.Ja, 120, 40, sugPV())
	p.take = review.ErrSuggestionMoved
	p.pv.Lines[1].Suggested = nil
	mpress(m, "w")
	if ss := reviewSendOf(m); ss == nil || ss.loading || ss.suggested() || !strings.Contains(m.status, "何も取り下げていません") {
		t.Errorf("moved: %q", m.status)
	}

	// Another failure: the screen stays as it is, and y works.
	m, p, _ = sugSendModel(t, i18n.Ja, 120, 40, sugPV())
	p.take = errors.New("disk full")
	mpress(m, "w")
	if ss := reviewSendOf(m); ss == nil || ss.loading || !ss.suggested() || !m.isErr {
		t.Errorf("failed: %q", m.status)
	}

	// Read again in vain: the screen closes, and what was withdrawn is still told.
	m, p, _ = sugSendModel(t, i18n.Ja, 120, 40, sugPV())
	p.read = errors.New("offline")
	mpress(m, "w")
	if reviewSendOf(m) != nil || !m.isErr || !strings.Contains(m.status, told) || !strings.Contains(m.status, "offline") {
		t.Errorf("read in vain: %q", m.status)
	}

	// Closed meanwhile: told, and not opened again.
	m, _, _ = sugSendModel(t, i18n.Ja, 120, 40, sugPV())
	_, cmd = m.Update(keyMsg("w"))
	mpress(m, "esc")
	mrun(m, cmd)
	if reviewSendOf(m) != nil || m.status != told {
		t.Errorf("closed: open %v, %q", reviewSendOf(m) != nil, m.status)
	}
}

// y with a suggested draft in asks once; any key but y goes back, and with it out nothing is
// asked.
func TestSuggestedSendAsks(t *testing.T) {
	t.Parallel()
	m, p, _ := sugSendModel(t, i18n.Ja, 120, 40, sugPV())
	mpress(m, "y")
	if m.confirm == nil || len(p.got) != 0 {
		t.Fatalf("not asked (approved %d)", len(p.got))
	}
	wdHas(t, "asked", wdScreen(t, m), []string{"取り下げの提案がある 1 件も送ります。よろしいですか (y/N)"}, nil)
	mpress(m, "n")
	if m.confirm != nil || len(p.got) != 0 || reviewSendOf(m) == nil {
		t.Error("n approved or closed the screen")
	}
	mpress(m, "y", "y")
	if len(p.got) != 1 {
		t.Errorf("approved %d", len(p.got))
	}

	m, p, _ = sugSendModel(t, i18n.Ja, 120, 40, sugPV())
	reviewSendOf(m).sel = 1
	mpress(m, "space", "y")
	if m.confirm != nil || len(p.got) != 1 {
		t.Errorf("left out: asked %v, approved %d", m.confirm != nil, len(p.got))
	}

	pv := sugPV()
	pv.SendMode = readmodel.SendPending
	m, _, _ = sugSendModel(t, i18n.Ja, 120, 40, pv)
	mpress(m, "y")
	if m.confirm == nil || !strings.Contains(m.confirm.text, "下書きのレビューに積みます") {
		t.Errorf("pending: %+v", m.confirm)
	}

	// The screen read again while it is asked: this yes is not for it.
	m, p, _ = sugSendModel(t, i18n.Ja, 120, 40, sugPV())
	mpress(m, "y")
	p.pv.Lines = slices.Clone(p.pv.Lines)
	s := sugDraft("r1", "t1", "mine", "もう 1 件", canvasNow)
	p.pv.Lines[0].Suggested = &s
	mrun(m, reviewSendOf(m).again(m, ""))
	mpress(m, "y")
	if len(p.got) != 0 {
		t.Error("approved a screen the question was not asked on")
	}
}

// The agent's APPROVE waits as before, and on a screen too low it is refused before asking.
func TestSuggestedSendWithProposal(t *testing.T) {
	t.Parallel()
	pv := sugPV()
	from := proposedPV("直っている")
	pv.Event, pv.FromProposal, pv.Proposal = from.Event, true, from.Proposal
	m, p, _ := sugSendModel(t, i18n.Ja, 120, 6, pv)
	mpress(m, "y")
	if m.confirm != nil || len(p.got) != 0 {
		t.Errorf("a low screen asked %v, approved %d", m.confirm != nil, len(p.got))
	}
	m, p, _ = sugSendModel(t, i18n.Ja, 120, 44, pv)
	m.Update(nil)
	yWaited(m)
	mpress(m, "y")
	if m.confirm == nil || len(p.got) != 0 {
		t.Errorf("asked %v, approved %d (%q)", m.confirm != nil, len(p.got), m.status)
	}
}

// The first y of a group tells which of its items send a suggested draft, and the second is
// refused where that does not fit.
func TestSuggestedGroup(t *testing.T) {
	t.Parallel()
	out := sugPV()
	out.Lines[1].Selected = false
	m, g := groupOf(t, 120, 50, sugPV(), out, sugPV())
	wdHas(t, "the group", ansi.Strip(strings.Join(g.lines(m, 120, 45), "\n")), []string{"⚠ 取り下げの提案がある案も送る件: [1] [3]"}, nil)
	m, g = groupOf(t, 120, 50, out)
	wdHas(t, "left out", ansi.Strip(strings.Join(g.lines(m, 120, 45), "\n")), nil, []string{"取り下げの提案"})
	for size, sent := range map[[2]int]bool{{100, 50}: true, {80, 6}: false} {
		m, _, pub, clk := groupModel(t, "")
		g := m.top().(*groupView)
		g.prepared = []groupPrepared{{n: 1, pv: sugPV(), gist: groupGist(m.lang, 1, sugPV())}}
		m.width, m.height = size[0], size[1]
		clk.add(groupWaitY)
		if yes(m); (len(pub.approved) == 1) != sent {
			t.Errorf("%v: approved %d (%q)", size, len(pub.approved), m.status)
		}
	}
}
