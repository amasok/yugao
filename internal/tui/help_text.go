package tui

import "github.com/amasok/yugao/internal/i18n"

// The key list (?, R7 of openspec tui-redesign): the keys that work anywhere, the vim
// motions, then the screen's own keys and what its marks mean (design.md 2・3.2).
var (
	tHelpSecAnywhere = i18n.New("── どこでも", "── Anywhere")
	tHelpSecVim      = i18n.New("── vim の動き", "── Vim motions")
	tHelpSecScreen   = i18n.New("── この画面 (キーと印)", "── This screen (keys and marks)")

	tHelpAnywhere = i18n.New(" ? キーの一覧  esc 閉じる・上の階層へ  q 戻る (一覧では終わる)  ctrl+r 読み直す  ctrl+c 終わる",
		" ? the key list  esc close / go up  q back (quits on the list)  ctrl+r read again  ctrl+c quit")
	tHelpHistory = i18n.New(" H 戻る  L 進む  gh 移動の履歴  ctrl+o 届いた先へ",
		" H back  L forward  gh the history of moves  ctrl+o go to what arrived")
	// tHelpInput has the keys of input_save, input_editor and input_preview ([keys],
	// input_keys.go).
	tHelpInput = i18n.New(" 入力欄     %s 保存  %s $EDITOR  %s 整形の確認 / 入力に戻る  esc やめる (入力中は H・L・j なども字として入る)",
		" Entries    %s save  %s $EDITOR  %s see it formatted / back to typing  esc cancel (H, L, j and the like are letters while typing)")
	tHelpAsk = i18n.New(" 相談       %s: agent のタブ (5) を開く。差分では横に会話の欄を出し、i で今の行について書く",
		" Agent      %s: open the agent's tab (5). On the diff, the conversation beside it; i writes about the line")

	tHelpVimMove = i18n.New(" j/k 1 つ  gg/G 先頭・最後  ctrl+d/ctrl+u 半画面  ctrl+f/ctrl+b 1 画面",
		" j/k one  gg/G first / last  ctrl+d/ctrl+u half a screen  ctrl+f/ctrl+b a screen")
	tHelpVimJump = i18n.New(" 1〜5・gt/gT タブ  ]u/[u 次・前の新しい返事  ]r/[r 次・前の自分の返事待ち  }/{ 次・前のコメント",
		" 1-5, gt/gT tabs  ]u/[u next / previous new reply  ]r/[r next / previous awaiting your reply  }/{ next / previous comment")
	tHelpVimDiff = i18n.New(" n/N 次・前のファイル (差分)  :42 差分の右の 42 行 (無ければ近い行)",
		" n/N next / previous file (diff)  :42 line 42 on the diff's right (or the nearest)")

	// The cross-repository screen's (the dashboard and R, the repositories).
	tCrossHelpAnywhere = i18n.New(" ? キーの一覧  ctrl+r 読み直す  g GitHub から読み直す (60 秒に 1 回)  q 終わる  ctrl+c 終わる",
		" ? the key list  ctrl+r read again  g read GitHub again (once in 60 seconds)  q quit  ctrl+c quit")
	tDashHelpVim = i18n.New(" j/k 1 つ  home/G 先頭・最後  ctrl+d/ctrl+u・ctrl+f/ctrl+b 半画面  1〜4 セクション  h/l 前・次のセクション",
		" j/k one  home/G first / last  ctrl+d/ctrl+u, ctrl+f/ctrl+b half a screen  1-4 section  h/l previous / next section")
	tDashHelpVim2 = i18n.New(" ]u/[u 新しい返事のある次・前の PR  ]r/[r 自分の返事待ちのある次・前の PR  }/{ 次・前の頼んだこと (4 承認待ち)",
		" ]u/[u next / previous PR with a new reply  ]r/[r next / previous PR awaiting your reply  }/{ next / previous request (4, approvals)")
	tReposHelpVim = i18n.New(" j/k 1 つ  home/G 先頭・最後  ctrl+d/ctrl+u 半画面  ctrl+f/ctrl+b 1 画面",
		" j/k one  home/G first / last  ctrl+d/ctrl+u half a screen  ctrl+f/ctrl+b a screen")
)

// helpSections lays the key list out: a heading, then its lines, for each part not empty.
func helpSections(l i18n.Lang, anywhere, vim, screen []string) []string {
	var out []string
	for _, s := range []struct {
		head  i18n.Text
		lines []string
	}{{tHelpSecAnywhere, anywhere}, {tHelpSecVim, vim}, {tHelpSecScreen, screen}} {
		if len(s.lines) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, s.head.In(l))
		out = append(out, s.lines...)
	}
	return out
}

// texts are ts in l.
func texts(l i18n.Lang, ts ...i18n.Text) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.In(l))
	}
	return out
}
