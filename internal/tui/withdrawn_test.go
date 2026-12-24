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

// wdWrites is the writes of a change with withdrawn drafts: RestoreDraft moves the draft
// back on its thread as the use case does; gone, when set, is what a, e and x are answered.
type wdWrites struct {
	convWrites
	q    *fakeQuery
	c    *fakeChange
	gone error
}

func (w *wdWrites) RestoreDraft(_ context.Context, by actor.Actor, id string) (review.GHReply, error) {
	w.rec("restore " + string(by) + " " + id)
	w.q.mu.Lock()
	defer w.q.mu.Unlock()
	i := slices.IndexFunc(w.c.withdrawn, func(d readmodel.WithdrawnDraft) bool { return d.ID == id })
	if i < 0 {
		return review.GHReply{}, review.ErrNoWithdrawn
	}
	d := w.c.withdrawn[i]
	w.c.withdrawn = slices.Delete(w.c.withdrawn, i, i+1)
	w.c.putBack(d)
	return review.GHReply{ID: id}, nil
}

// putBack makes d the draft of its thread again, waiting.
func (c *fakeChange) putBack(d readmodel.WithdrawnDraft) {
	for i := range c.ov.Threads {
		if th := &c.ov.Threads[i]; th.ID == d.ThreadID {
			th.Stage = ""
			th.Withdrawn = slices.ContainsFunc(c.withdrawn, func(o readmodel.WithdrawnDraft) bool { return o.ThreadID == th.ID })
			th.ReplyDraft = &readmodel.ReplyDraft{ID: d.ID, Body: d.Body, WrittenBy: d.WrittenBy, AuthorKind: "agent", Proposal: "waiting",
				State: "draft", Version: d.Version, Restored: true, At: d.At.Add(-time.Hour)}
		}
	}
	c.drafts = append(c.drafts, readmodel.DraftItem{Thread: d.ThreadID, ReplyID: d.ID, Kind: "line", Body: d.Body, WrittenBy: d.WrittenBy,
		AuthorKind: "agent", Proposal: "waiting", Version: d.Version, Request: "req_0"})
}

func (w *wdWrites) AcceptSeen(ctx context.Context, by actor.Actor, th, seen string, v int) (review.GHReply, error) {
	_, _ = w.convWrites.AcceptSeen(ctx, by, th, seen, v)
	return review.GHReply{}, w.gone
}

func (w *wdWrites) EditAccept(ctx context.Context, by actor.Actor, th, body string, v int) (review.GHReply, error) {
	_, _ = w.convWrites.EditAccept(ctx, by, th, body, v)
	return review.GHReply{}, w.gone
}

func (w *wdWrites) Discard(ctx context.Context, by actor.Actor, th string, v int) error {
	_ = w.convWrites.Discard(ctx, by, th, v)
	return w.gone
}

const (
	wdBody = "書き出しのエラーを捨てています。\n`err` を返してください。"
	wdWhy  = "取り込んだ版で、書き出しのエラーを確かめて\n返すようになっていたので、要らなくなりました。"
)

// wdModel is the agent tab of another person's pull request: a proposal on th_main waits,
// those on th_st and th_ls are withdrawn (3 and 5 minutes ago).
func wdModel(t *testing.T, l i18n.Lang, w, h int, edit ...func(*fakeChange)) (*Model, *wdWrites) {
	t.Helper()
	wr := &wdWrites{}
	m, c := viewModel(t, func(o *Options) { o.Review, o.Lang = wr, l })
	wr.c, wr.q = c, m.opt.Query.(*fakeQuery)
	at := time.Now()
	c.ov.Role = "theirs"
	c.ov.Withdrawn = 2
	line := func(id string, n int) readmodel.Thread {
		th := lineThread(id, "RIGHT", n, n, false)
		th.State, th.Reached = "open", true // (its first writer is an agent)
		return th
	}
	plan := line("th_main", 4)
	plan.ReplyDraft = &readmodel.ReplyDraft{ID: "rp_main", Body: "引数がないと panic します。", WrittenBy: "agent:mcp:claude-code", AuthorKind: "agent",
		Proposal: "waiting", State: "draft", Version: 1, At: at.Add(-time.Minute)}
	st, ls := line("th_st", 3), line("th_ls", 1)
	st.Withdrawn, ls.Withdrawn = true, true
	c.ov.Threads = []readmodel.Thread{plan, st, ls}
	c.drafts = []readmodel.DraftItem{{Thread: "th_main", ReplyID: "rp_main", Kind: "line", Body: "引数がないと panic します。", WrittenBy: "agent:mcp:claude-code",
		AuthorKind: "agent", Proposal: "waiting", Version: 1}}
	c.withdrawn = []readmodel.WithdrawnDraft{
		wdDraft("rp_ls", "th_ls", "空のときに何も出ません。", "空のときの文が入りました。", at.Add(-5*time.Minute)),
		wdDraft("rp_st", "th_st", wdBody, wdWhy, at.Add(-3*time.Minute)),
	}
	for _, f := range edit {
		f(c)
	}
	navPump(m, m.reload())
	m.stack[len(m.stack)-1] = m.newTabs(tabAgent)
	navPump(m, m.loadConv())
	navPump(m, m.loadGit(false))
	m.width, m.height = w, h
	return m, wr
}

func wdDraft(id, thread, body, why string, at time.Time) readmodel.WithdrawnDraft {
	return readmodel.WithdrawnDraft{ID: id, ThreadID: thread, Body: termsafe.TextOf(body), Reason: termsafe.TextOf(why), Version: 1,
		WrittenBy: "agent:mcp:claude-code", WithdrawnBy: "agent:mcp:claude-code", Request: "req_1", At: at,
		Head: "1a2b3c4" + strings.Repeat("0", 33), WithdrawnHead: "9f8e7d6" + strings.Repeat("0", 33)}
}

// wdScreen is the screen with its Markdown drawn, checked to be w cells wide at most.
func wdScreen(t *testing.T, m *Model) string {
	t.Helper()
	_ = m.render()
	drawMD(m)
	out := screenOf(m)
	for _, s := range strings.Split(out, "\n") {
		if n := cellWidth(s); n > m.width {
			t.Errorf("%d cells of %d: %q", n, m.width, s)
		}
	}
	return out
}

func wdKeys(m *Model, keys ...string) {
	for _, k := range keys {
		navPump(m, keyCmd(m, k))
	}
}

func wdHas(t *testing.T, step, out string, want, not []string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(out, s) {
			t.Errorf("%s: no %q:\n%s", step, s, out)
		}
	}
	for _, s := range not {
		if strings.Contains(out, s) {
			t.Errorf("%s: %q is shown:\n%s", step, s, out)
		}
	}
}

// The section (design-screen.md 1・2・4 章): folded at first, opened, a draft read, put back
// with u and picked where it waits.
func TestWithdrawnFoldOpenRestore(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{146, 40}, {100, 40}, {80, 48}} {
		t.Run(fmt.Sprint(sz[0]), func(t *testing.T) {
			t.Parallel()
			m, w := wdModel(t, i18n.Ja, sz[0], sz[1])
			tab := viewOf[*agentTab](m)
			out := wdScreen(t, m)
			wdHas(t, "folded", out, []string{"スレッド (1)", "案が受け入れ待ち 1", "見直しで取り下げた 2", "▸ 取り下げた案 2 件 (戻せます)", "変更全体の会話"},
				[]string{"書き出しの", "理由"})
			if tab.sel != "th_main" {
				t.Fatalf("picked at first: %q", tab.sel)
			}
			wdKeys(m, "j")
			wdHas(t, "on the fold", wdScreen(t, m), []string{"enter 開く"}, nil)
			wdKeys(m, "enter")
			out = wdScreen(t, m)
			wdHas(t, "open", out, []string{"▾ 取り下げた案 2 件", "enter 畳む", "a.go:3", "a.go:1", "「書き出しのエラー", "理由: 取り込んだ版で"}, nil)
			if row := out[strings.Index(out, "理由: 取り込んだ"):]; !strings.Contains(row[:strings.Index(row, "\n")], "確かめて 返す") && sz[0] != 146 {
				t.Errorf("the reason's first line alone is listed:\n%s", out)
			}
			if strings.Index(out, "a.go:3") > strings.Index(out, "a.go:1 ") {
				t.Errorf("not the newest first:\n%s", out)
			}
			wdKeys(m, "j")
			out = wdScreen(t, m)
			wdHas(t, "a draft", out, []string{"a.go:3 ・ th_st ・ 取り下げた案", "◆ agent:mcp:claude-code v1 ・ 取り下げた案", "を返してください。",
				"取り下げた理由 (agent の申告)", "返すようになっていたので", "3 分前に agent:mcp:claude-code が取り下げ",
				"書いたときの版 1a2b3c4 → 取り下げたときの版 9f8e7d6", "u 戻す", "enter 差分へ", "z 畳む"}, nil)
			// The choices are for a draft put back first.
			for _, k := range []string{"a", "e", "x", "r"} {
				m.status = ""
				wdKeys(m, k)
				if m.status != "u で戻してから選びます" || w.got() != "" || m.input != nil {
					t.Errorf("%s: %q, wrote %q", k, m.status, w.got())
				}
			}
			wdKeys(m, "u")
			if w.got() != "restore user:tui rp_st" {
				t.Fatalf("u wrote %q", w.got())
			}
			if m.status != "案を受け入れ待ちに戻しました (a.go:3)。送るには a で受け入れます" {
				t.Errorf("told %q", m.status)
			}
			out = wdScreen(t, m)
			if tab.sel != "th_st" {
				t.Errorf("picked %q after u", tab.sel)
			}
			wdHas(t, "put back", out, []string{"スレッド (2)", "案が受け入れ待ち 2", "見直しで取り下げた 1", "▾ 取り下げた案 1 件 (戻せます)",
				"◆ agent:mcp:claude-code v1 ・ 戻した案", "a 受け入れる"}, []string{"th_st ・ 取り下げた案"})
		})
	}
}

func TestWithdrawnEnglish(t *testing.T) {
	t.Parallel()
	for _, w := range []int{146, 100, 80} {
		m, _ := wdModel(t, i18n.En, w, 48)
		wdKeys(m, "j", "enter", "j")
		wdHas(t, fmt.Sprint(w), wdScreen(t, m), []string{"withdrawn in a re-review 2", "▾ 2 withdrawn drafts (can be restored)", "why it was withdrawn (the agent", "u restore", "z fold"}, nil)
		wdKeys(m, "u")
		if !strings.HasPrefix(m.status, "the draft waits for you again (a.go:3).") {
			t.Errorf("told %q", m.status)
		}
		wdHas(t, fmt.Sprint(w), wdScreen(t, m), []string{"1 withdrawn draft (can be restored)", "restored"}, nil)
	}
}

// Without room a draft takes its first line alone.
func TestWithdrawnLowScreen(t *testing.T) {
	t.Parallel()
	m, _ := wdModel(t, i18n.Ja, 100, 16)
	wdKeys(m, "j", "enter", "j", "j")
	wdHas(t, "low", wdScreen(t, m), []string{"▾ 取り下げた案 2 件", "a.go:1"}, []string{"理由: 空のときの"})
}

func TestWithdrawnKeys(t *testing.T) {
	t.Parallel()
	m, w := wdModel(t, i18n.Ja, 146, 40)
	tab := viewOf[*agentTab](m)
	wdKeys(m, "u")
	if m.status != "取り下げた案ではありません" {
		t.Errorf("u on a proposal: %q", m.status)
	}
	wdKeys(m, "z")
	if tab.wdOpen {
		t.Error("z on a proposal opened the section")
	}
	wdKeys(m, "j", "u")
	if m.status != "戻す案を選んでください" || w.got() != "" {
		t.Errorf("u on the fold: %q, %q", m.status, w.got())
	}
	wdKeys(m, "z", "j", "j")
	if tab.sel != wdPrefix+"rp_ls" {
		t.Fatalf("picked %q", tab.sel)
	}
	wdKeys(m, "z")
	if tab.wdOpen || tab.sel != wdFoldID {
		t.Errorf("z on a draft: open %v, picked %q", tab.wdOpen, tab.sel)
	}
	wdKeys(m, "a")
	if m.status != "u で戻してから選びます" {
		t.Errorf("a on the fold: %q", m.status)
	}
	wdKeys(m, "i")
	if m.input == nil || m.input.say.Thread != "" {
		t.Errorf("i on the fold: %+v", m.input)
	}
	m.input = nil
	wdKeys(m, "enter", "j", "i")
	if m.input == nil || m.input.say.Thread != "th_st" {
		t.Errorf("i on a draft: %+v", m.input)
	}
	m.input = nil
	wdKeys(m, "enter")
	if !onTop[*diffView](m) {
		t.Fatal("enter on a draft did not go to the diff")
	}
	wdHas(t, "the diff", wdScreen(t, m), []string{"取り下げた案 (agent タブの u で戻せます)"}, nil)
	wdKeys(m, "2")
	wdHas(t, "the comments", wdScreen(t, m), []string{"取り下げた案 (agent タブの u で戻せます)"}, nil)
	wdHas(t, "the overview", ansi.Strip(strings.Join(m.theirsLines(140), "\n")), []string{"\n ⚠ エージェントが案を 2 件取り下げています (agent タブで読んで戻せます)"}, nil)
	// Narrow, it is folded onto lines, never cut.
	narrow := ansi.Strip(strings.ReplaceAll(strings.Join(m.theirsLines(40), ""), " ", ""))
	wdHas(t, "the narrow overview", narrow, []string{"(agentタブで読んで戻せます)"}, nil)
}

// Two drafts of one thread, which is talked over too: three rows, each picked by j and k.
func TestWithdrawnTwoOnAThread(t *testing.T) {
	t.Parallel()
	m, _ := wdModel(t, i18n.Ja, 146, 44, func(c *fakeChange) {
		c.withdrawn = append(c.withdrawn, wdDraft("rp_st0", "th_st", "前の案", "前の理由", time.Now().Add(-time.Hour)))
		c.ov.Threads[1].Messages = 1
		c.msgs = []readmodel.Message{{ID: "msg_1", Author: "user:tui", AuthorKind: "user", Kind: "say", Thread: "th_st", Body: "これは?", CreatedAt: time.Now()}}
	})
	tab := viewOf[*agentTab](m)
	wdKeys(m, "j", "j", "z")
	var down, up []string
	for range 6 {
		wdKeys(m, "j")
		down = append(down, tab.sel)
	}
	want := []string{wdPrefix + "rp_st", wdPrefix + "rp_ls", wdPrefix + "rp_st0", agentWholeID, agentWholeID, agentWholeID}
	if !slices.Equal(down, want) {
		t.Errorf("j: %q", down)
	}
	for range 5 {
		wdKeys(m, "k")
		up = append(up, tab.sel)
	}
	if want := []string{wdPrefix + "rp_st0", wdPrefix + "rp_ls", wdPrefix + "rp_st", wdFoldID, "th_st"}; !slices.Equal(up, want) {
		t.Errorf("k: %q", up)
	}
	out := wdScreen(t, m)
	wdHas(t, "the thread's own row", out, []string{"スレッド (2)", "これは?", "取り下げた案 (agent タブの u で戻せます)"}, nil)
}

// None withdrawn: no section, on another's pull request or one's own.
func TestWithdrawnNone(t *testing.T) {
	t.Parallel()
	m, _ := wdModel(t, i18n.Ja, 146, 40, func(c *fakeChange) { c.withdrawn, c.ov.Withdrawn = nil, 0 })
	wdHas(t, "none", wdScreen(t, m), nil, []string{"取り下げた案 ", "見直しで取り下げた"})
	wdHas(t, "the overview", strings.Join(m.theirsLines(140), "\n"), nil, []string{"⚠ エージェント"})
	m, _ = wdModel(t, i18n.Ja, 146, 40, func(c *fakeChange) { c.ov.Role = "mine" })
	wdHas(t, "mine", wdScreen(t, m), nil, []string{"見直しで取り下げた"})
}

// Narrowed to a request, only what was withdrawn in it; on the dashboard's preview and the
// diff's side pane, none.
func TestWithdrawnNarrowed(t *testing.T) {
	t.Parallel()
	m, _ := wdModel(t, i18n.Ja, 146, 40, func(c *fakeChange) { c.withdrawn[0].Request = "req_2" })
	m.reqFilter = "req_2"
	wdHas(t, "of a request", wdScreen(t, m), []string{"見直しで取り下げた 1", "取り下げた案 1 件"}, nil)
	m.reqFilter = "req_9"
	wdHas(t, "of another", wdScreen(t, m), nil, []string{"見直しで取り下げた"})
	m.reqFilter = ""
	m.peeking = true
	wdHas(t, "the preview", wdScreen(t, m), []string{"スレッド (1)"}, []string{"見直しで取り下げた"})
	m.peeking = false
	wdHas(t, "the pane", ansi.Strip(strings.Join(m.paneLines(60, 30), "\n")), nil, []string{"取り下げ"})
}

// Of more than 100 the newest are listed and the rest told, all counted.
func TestWithdrawnMany(t *testing.T) {
	t.Parallel()
	m, _ := wdModel(t, i18n.Ja, 146, 40, func(c *fakeChange) {
		for i := range 101 {
			c.withdrawn = append(c.withdrawn, wdDraft(fmt.Sprintf("rp_%03d", i), "th_ls", "古い案", "理由", time.Now().Add(-time.Duration(i+10)*time.Minute)))
		}
	})
	tab := viewOf[*agentTab](m)
	tab.wdOpen = true
	es, _ := tab.current(m)
	tab.sel = es[len(es)-1].id
	wdHas(t, "many", wdScreen(t, m), []string{"ほか 3 件"}, nil)
	tab.sel = wdFoldID
	wdHas(t, "many", wdScreen(t, m), []string{"取り下げた案 103 件"}, nil)
}

// The reason is the agent's: control characters do nothing and one long line is wrapped,
// in its own frame headed as its word.
func TestWithdrawnReasonNotTrusted(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("長い理由", 60) + "終わり"
	m, _ := wdModel(t, i18n.Ja, 100, 60, func(c *fakeChange) {
		c.withdrawn[1].Reason = termsafe.TextOf("\x1b[2J\x1b]0;x\x07\u202e" + long)
		c.withdrawn[1].Body = "本文\n<!-- 隠した文 -->"
	})
	wdKeys(m, "j", "enter", "j")
	out := wdScreen(t, m)
	wdHas(t, "long", out, []string{"終わり", "取り下げた理由 (agent の申告)", "隠した文"}, []string{"\x07", "\u202e"})
	if raw := m.render(); strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\x1b]0;") {
		t.Error("the reason's escapes reach the terminal")
	}
}

// The proposal on the screen withdrawn since: a and x tell so and the screen is read again;
// e's text stays in the input. Put back and thrown away since, no word of withdrawing.
func TestWithdrawnSinceRead(t *testing.T) {
	t.Parallel()
	const gone = "エージェントがこの案を取り下げました。agent タブの u で戻せます"
	for _, k := range []string{"a", "x"} {
		m, w := wdModel(t, i18n.Ja, 146, 40)
		wdScreen(t, m)
		w.gone = review.ErrDraftWithdrawn
		w.c.drafts, w.c.ov.Threads[0].ReplyDraft, w.c.ov.Threads[0].Withdrawn = nil, nil, true
		w.c.withdrawn = append(w.c.withdrawn, wdDraft("rp_main", "th_main", "引数がないと panic します。", "x", time.Now()))
		wdKeys(m, k)
		if m.status != gone || !m.isErr {
			t.Errorf("%s: %q", k, m.status)
		}
		wdHas(t, k, wdScreen(t, m), []string{"見直しで取り下げた 3"}, []string{"案が受け入れ待ち"})
	}
	m, w := wdModel(t, i18n.Ja, 146, 40)
	wdScreen(t, m)
	w.gone = review.ErrDraftWithdrawn
	wdKeys(m, "e")
	if m.input == nil {
		t.Fatal("e opened no input")
	}
	m.input.ta.SetValue("自分で直した文")
	wdKeys(m, "ctrl+s")
	if m.input == nil || m.input.ta.Value() != "自分で直した文" || !strings.Contains(w.got(), "edit user:tui th_main 自分で直した文") {
		t.Errorf("after the refusal: input %v, wrote %q", m.input != nil, w.got())
	}
	if !strings.Contains(m.status, gone) {
		t.Errorf("e: %q", m.status)
	}

	m, w = wdModel(t, i18n.Ja, 146, 40)
	wdScreen(t, m)
	w.gone = review.ErrNoReply
	wdKeys(m, "a")
	if strings.Contains(m.status, "取り下げ") || !m.isErr {
		t.Errorf("put back and thrown away: %q", m.status)
	}
}
