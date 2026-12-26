package tui

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The agent tab's keys to the letter (#351): its part of the key list (?) and its keys'
// line in each of its places, in both languages. A change to a word, the order or the
// columns is meant to be made here too.

func TestAgentTabHelpToTheLetter(t *testing.T) {
	t.Parallel()
	for l, want := range map[i18n.Lang][]string{
		i18n.Ja: {
			" agent     j/k・]p/[p 次・前のスレッド (段の見出しは飛ばす)  enter/d 差分のこのスレッドへ  @ agent に聞く・頼む  i 質問 (ローカルのスレッドと変更全体の会話では書く)  r 書く・返事",
			"           a 案を受け入れる  e 直して受け入れる  x 案を捨てる (文は会話に残る)  tab 案を替える  X ローカルのスレッドを解決 / 開き直す",
			"           w 取り下げの提案を全部取り下げる  取り下げの提案の行の x はこの 1 件を取り下げる・u は残す (提案を消す)・e は直す (あなたの文になる)",
			"           u agent が取り下げた案を受け入れ待ちに戻す  z 取り下げた案を畳む・開く",
			"           ctrl+d/ctrl+u・ctrl+f/ctrl+b 右の流れを送る (gg で最初へ、G で最後へ)",
		},
		i18n.En: {
			" agent     j/k, ]p/[p next/previous thread (the sections' headings passed over)  enter/d this thread in the diff  @ ask the agent  i ask (write, on a local thread and the change's talk)  r write, reply",
			"           a accept the proposal  e edit and accept  x throw the proposal away (its text stays in the conversation)  tab switch proposals  X resolve / reopen a local thread",
			"           w withdraw all the drafts suggested for withdrawal  on the row of one of them, x withdraws it, u keeps it (the suggestion goes), e edits it (it becomes your text)",
			"           u restore a draft the agent withdrew, to wait for you  z fold / open the withdrawn drafts",
			"           ctrl+d/ctrl+u, ctrl+f/ctrl+b scroll the flow on the right (gg to the start, G to the end)",
		},
	} {
		if got := (&agentTab{}).help(&Model{lang: l}); !slices.Equal(got, want) {
			t.Errorf("%v:\n%q\nwant\n%q", l, got, want)
		}
	}
}

// The tab's part of the keys' pages. That scripts/helpkeys still writes the pages as they
// are is its -check (site.yml).
func TestAgentTabKeysPageToTheLetter(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]string{
		"../../docs/guide/keys.md": "\n## agent (エージェントとの会話)\n\n" +
			"タブ `5`。`A` でも開きます。\n\n" +
			"| キー | すること |\n|---|---|\n" +
			"| `j` / `k`・`]p` / `[p` | 次・前のスレッド (段の見出しは飛ばす) |\n" +
			"| `enter` / `d` | 差分のこのスレッドへ |\n" +
			"| `@` | agent に聞く・頼む |\n" +
			"| `i` | 質問 (ローカルのスレッドと変更全体の会話では書く) |\n" +
			"| `r` | 書く・返事 |\n" +
			"| `a` | 案を受け入れる |\n" +
			"| `e` | 直して受け入れる |\n" +
			"| `x` | 案を捨てる (文は会話に残る) |\n" +
			"| `tab` | 案を替える |\n" +
			"| `X` | ローカルのスレッドを解決 / 開き直す |\n" +
			"| `w` | 取り下げの提案を全部取り下げる |\n" +
			"| `u` | agent が取り下げた案を受け入れ待ちに戻す |\n" +
			"| `z` | 取り下げた案を畳む・開く |\n" +
			"| `ctrl+d` / `ctrl+u`・`ctrl+f` / `ctrl+b` | 右の流れを送る (gg で最初へ、G で最後へ) |\n\n" +
			"- 取り下げの提案の行の x はこの 1 件を取り下げる・u は残す (提案を消す)・e は直す (あなたの文になる)\n\n## ",
		"../../docs/en/guide/keys.md": "\n## agent (the talk with the agent)\n\n" +
			"Tab `5`, or `A`.\n\n" +
			"| Key | What it does |\n|---|---|\n" +
			"| `j` / `k`, `]p` / `[p` | next/previous thread (the sections' headings passed over) |\n" +
			"| `enter` / `d` | this thread in the diff |\n" +
			"| `@` | ask the agent |\n" +
			"| `i` | ask (write, on a local thread and the change's talk) |\n" +
			"| `r` | write, reply |\n" +
			"| `a` | accept the proposal |\n" +
			"| `e` | edit and accept |\n" +
			"| `x` | throw the proposal away (its text stays in the conversation) |\n" +
			"| `tab` | switch proposals |\n" +
			"| `X` | resolve / reopen a local thread |\n" +
			"| `w` | withdraw all the drafts suggested for withdrawal |\n" +
			"| `u` | restore a draft the agent withdrew, to wait for you |\n" +
			"| `z` | fold / open the withdrawn drafts |\n" +
			"| `ctrl+d` / `ctrl+u`, `ctrl+f` / `ctrl+b` | scroll the flow on the right (gg to the start, G to the end) |\n\n" +
			"- on the row of one of them, x withdraws it, u keeps it (the suggestion goes), e edits it (it becomes your text)\n\n## ",
	} {
		page, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(page), want) {
			t.Errorf("%s has not, to the letter:\n%s", file, want)
		}
	}
}

func TestAgentTabKeysLineToTheLetter(t *testing.T) {
	t.Parallel()
	// A thread on a line, a word said on it, so that it is listed.
	local := func(edit ...func(*readmodel.Thread)) readmodel.Thread {
		th := hintThread("th", 0)
		th.Messages = 1
		for _, f := range edit {
			f(&th)
		}
		return th
	}
	github := func(edit ...func(*readmodel.Thread)) readmodel.Thread {
		th := hintGHThread("th", false, false)
		th.Messages = 1
		for _, f := range edit {
			f(&th)
		}
		return th
	}
	reply := func(state string) func(*readmodel.Thread) {
		return func(th *readmodel.Thread) {
			th.ReplyDraft = &readmodel.ReplyDraft{ID: "rp", Body: "案", WrittenBy: "agent:cli", AuthorKind: "agent", Proposal: state, Version: 1}
		}
	}
	plan := func(state string) func(*readmodel.Thread) {
		return func(th *readmodel.Thread) { th.Plan = planOf(state, 1, "直します") }
	}
	rewrite := func(state string, stale bool) func(*readmodel.Thread) {
		return func(th *readmodel.Thread) {
			th.Anchor, th.About = nil, &readmodel.ThreadAbout{Part: "title"}
			th.Plan = planOf(state, 1, "題を直します")
			th.Plan.Rewrite = &readmodel.PlanRewrite{Title: true, Stale: stale}
		}
	}
	noPlace := func(th *readmodel.Thread) { th.Anchor = nil }
	draft := func(state, path string, line int) *readmodel.DraftItem {
		return &readmodel.DraftItem{Thread: "gone", Kind: "line", Path: termsafe.Text(path), Line: line, Body: "案", AuthorKind: "agent", Proposal: state}
	}
	for _, tc := range []struct {
		name   string
		thread readmodel.Thread
		draft  *readmodel.DraftItem // a proposal whose thread is not read
		conv   convState
		sel    string
		open   bool // the withdrawn drafts unfolded
		unread bool
		ja, en string
	}{
		{name: "not read", unread: true, ja: "@ 聞く", en: "@ ask"},
		{name: "the whole talk", sel: agentWholeID, ja: "@ 聞く", en: "@ ask"},

		{name: "local", thread: local(), sel: "th", ja: "r 書く  X 解決  enter 差分へ", en: "r write  X resolve  enter to the diff"},
		{name: "local, resolved", thread: local(func(th *readmodel.Thread) { th.State = "resolved" }), sel: "th",
			ja: "r 書く  X 開き直す  enter 差分へ", en: "r write  X reopen  enter to the diff"},
		{name: "local, only drafts", thread: local(func(th *readmodel.Thread) { th.Comments[0].Draft = true }), sel: "th",
			ja: "r 書く  enter 差分へ", en: "r write  enter to the diff"},
		{name: "local, on no place", thread: local(noPlace), sel: "th", ja: "r 書く  X 解決", en: "r write  X resolve"},
		{name: "local, a plan waiting", thread: local(plan("waiting")), sel: "th",
			ja: "a 受け入れる  e 直す  x 案を捨てる  r 書く  enter 差分へ", en: "a accept  e edit  x drop proposal  r write  enter to the diff"},
		{name: "local, a plan accepted", thread: local(plan("accepted")), sel: "th",
			ja: "x 案を捨てる  r 書く  X 解決  enter 差分へ", en: "x drop proposal  r write  X resolve  enter to the diff"},

		{name: "about the title", thread: local(func(th *readmodel.Thread) {
			th.Anchor, th.About = nil, &readmodel.ThreadAbout{Part: "title"}
		}), sel: "th", ja: "r 書く  X 解決  d 題と本文へ", en: "r write  X resolve  d title and body"},
		{name: "a rewrite waiting", thread: local(rewrite("waiting", false)), sel: "th",
			ja: "a 受け入れる  e 直す  x 案を捨てる  r 書く  d 題と本文へ", en: "a accept  e edit  x drop proposal  r write  d title and body"},
		{name: "a rewrite waiting, stale", thread: local(rewrite("waiting", true)), sel: "th",
			ja: "x 案を捨てる  r 書く  d 題と本文へ", en: "x drop proposal  r write  d title and body"},
		{name: "a rewrite accepted", thread: local(rewrite("accepted", false)), sel: "th",
			ja: "r 書く  X 解決  d 題と本文へ", en: "r write  X resolve  d title and body"},

		{name: "GitHub", thread: github(), sel: "th", ja: "@ 聞く  r 返事  enter 差分へ", en: "@ ask  r reply  enter to the diff"},
		{name: "GitHub, no reply", thread: github(func(th *readmodel.Thread) { th.GitHub.CanReply = false }), sel: "th",
			ja: "@ 聞く  enter 差分へ", en: "@ ask  enter to the diff"},
		{name: "GitHub, on no place", thread: github(noPlace), sel: "th", ja: "@ 聞く  r 返事", en: "@ ask  r reply"},
		{name: "GitHub, a reply waiting", thread: github(reply("waiting")), sel: "th",
			ja: "a 受け入れる  e 直す  x 案を捨てる  @ 聞く  enter 差分へ", en: "a accept  e edit  x drop proposal  @ ask  enter to the diff"},
		{name: "GitHub, a reply accepted", thread: github(reply("accepted")), sel: "th",
			ja: "@ 聞く  r 返事  enter 差分へ", en: "@ ask  r reply  enter to the diff"},
		{name: "GitHub, a reply and a plan waiting", thread: github(reply("waiting"), plan("waiting")), sel: "th",
			ja: "a 受け入れる  e 直す  x 案を捨てる  tab 案を替える  @ 聞く  enter 差分へ",
			en: "a accept  e edit  x drop proposal  tab switch proposal  @ ask  enter to the diff"},
		{name: "GitHub, a reply and a plan accepted", thread: github(reply("accepted"), plan("accepted")), sel: "th",
			ja: "tab 案を替える  @ 聞く  r 返事  enter 差分へ", en: "tab switch proposal  @ ask  r reply  enter to the diff"},

		{name: "no thread, waiting on a line", draft: draft("waiting", "a.go", 3), sel: "gone",
			ja: "a 受け入れる  e 直す  x 案を捨てる  @ 聞く  enter 差分へ", en: "a accept  e edit  x drop proposal  @ ask  enter to the diff"},
		{name: "no thread, waiting on no line", draft: draft("waiting", "", 0), sel: "gone",
			ja: "a 受け入れる  e 直す  x 案を捨てる  @ 聞く", en: "a accept  e edit  x drop proposal  @ ask"},
		{name: "no thread, accepted on a line", draft: draft("accepted", "a.go", 3), sel: "gone",
			ja: "@ 聞く  enter 差分へ", en: "@ ask  enter to the diff"},

		{name: "suggested", thread: local(), conv: convState{suggested: []readmodel.WithdrawSuggestion{{ID: "rp", ThreadID: "th"}}}, sel: sugPrefix + "rp",
			ja: "w まとめて取り下げ  x この 1 件  u 残す  e 直す  enter 差分へ", en: "w withdraw all  x this one  u keep  e edit  enter to the diff"},
		{name: "suggested, no thread", conv: convState{suggested: []readmodel.WithdrawSuggestion{{ID: "rp", ThreadID: "gone"}}}, sel: sugPrefix + "rp",
			ja: "w まとめて取り下げ  x この 1 件  u 残す", en: "w withdraw all  x this one  u keep"},

		{name: "withdrawn, folded", conv: withdrawnConv("th"), sel: wdFoldID, ja: "enter 開く", en: "enter open"},
		{name: "withdrawn, open", conv: withdrawnConv("th"), sel: wdFoldID, open: true, ja: "enter 畳む", en: "enter fold"},
		{name: "withdrawn draft", thread: local(), conv: withdrawnConv("th"), sel: wdPrefix + "rp", open: true,
			ja: "u 戻す  enter 差分へ  z 畳む", en: "u restore  enter to the diff  z fold"},
		{name: "withdrawn draft, no thread", conv: withdrawnConv("gone"), sel: wdPrefix + "rp", open: true,
			ja: "u 戻す  z 畳む", en: "u restore  z fold"},
	} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			var ths []readmodel.Thread
			if tc.thread.ID != "" {
				ths = append(ths, tc.thread)
			}
			m := hintDiff(l, 100, 30, []readmodel.DiffFile{sampleFile()}, nil, ths...)
			if !tc.unread {
				m.conv = tc.conv
				m.conv.key, m.conv.change = "k", m.changeID
				if tc.draft != nil {
					m.conv.drafts = []readmodel.DraftItem{*tc.draft}
				}
			}
			at := &agentTab{sel: tc.sel, wdOpen: tc.open}
			got, want := at.keys(m), tc.ja
			if l == i18n.En {
				want = tc.en
			}
			if got != want {
				t.Errorf("%s (%v): %q, want %q", tc.name, l, got, want)
			}
			if at.sel != tc.sel {
				t.Errorf("%s (%v): the row picked is %q, not %q", tc.name, l, at.sel, tc.sel)
			}
		}
	}
}

// withdrawnConv is a conversation with one withdrawn draft, on thread.
func withdrawnConv(thread string) convState {
	return convState{withdrawn: readmodel.WithdrawnDrafts{Total: 1, Drafts: []readmodel.WithdrawnDraft{{ID: "rp", ThreadID: thread, Body: "案"}}}}
}
