package tui

import (
	"context"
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
