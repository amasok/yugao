package tui

import "github.com/amasok/yugao/internal/i18n"

// The key list (?, R7 of openspec tui-redesign): the keys that work anywhere, the vim
// motions, then the screen's own keys and what its marks mean (design.md 2・3.2).
var (
	tHelpSecAnywhere = i18n.New("── どこでも", "── Anywhere")
	// The English lines of the key list are not wider than the Japanese ones (width_test.go).
	tHelpSecVim    = i18n.New("── vim の動き", "── Vim keys")
	tHelpSecScreen = i18n.New("── この画面 (キーと印)", "── This screen")
	// tHelpHintNote heads the list: the keys' line at the foot shows only some (key-hints).
	tHelpHintNote = i18n.New(" 下の行には今の場所でよく使うキーだけを出します。ほかはこの一覧にあります",
		" The line at the foot shows the keys used most here; all are in this list")

	tHelpAnywhere = i18n.New(" ? キーの一覧  esc 閉じる・上の階層へ  q 戻る (一覧では終わる)  ctrl+r 読み直す  ctrl+c 終わる",
		" ? the key list  esc close / go up  q back (quits on the list)  ctrl+r read again  ctrl+c quit")
	tHelpHistory = i18n.New(" H 戻る  L 進む  gh 移動の履歴  ctrl+o 届いた先へ",
		" H back  L forward  gh history  ctrl+o to arrival")
	// tHelpInput has the keys of input_save, input_editor and input_preview ([keys],
	// input_keys.go).
	tHelpInput = i18n.New(" 入力欄     %s 保存  %s $EDITOR  %s 整形の確認 / 入力に戻る  esc やめる (入力中は H・L・j なども字として入る)",
		" Entries    %s save  %s $EDITOR  %s see it formatted / back to typing  esc cancel (H, L, j are letters)")
	tHelpAsk = i18n.New(" 相談       %s: agent のタブ (5) を開く。差分では横に会話の欄を出し、i で今の行について書く",
		" Agent      %s: the agent's tab (5); on the diff, a chat beside it, i writes on the line")

	// tHelpSend is on every screen of a change with a pull request (sendKey, send.go).
	tHelpSend = i18n.New(" 送る       S 送るもの (どのタブ・画面からも開き、esc で元の場所へ)  M merge の画面",
		" Sending    S what to send (on any tab or screen, esc comes back)  M merge")
	// tHelpAt and tHelpWaits are the keys the same on every screen of a change, as asagao has
	// them (openspec/changes/archive/2026-12-26-send-all design-entry.md 6 章).
	tHelpAt = i18n.New(" agent に   @ 聞く・頼む (どの画面でも同じ窓。スレッドと差分の行の上では、そこについて聞く)",
		" The agent  @ ask it (the same window everywhere; on a thread or a line, about it)")
	tHelpWaits = i18n.New(" 待ち       ! 待っているもの (ダッシュボードの 4 承認待ち。esc・H で元の場所へ)",
		" Waiting    ! what waits for you (4, approvals; esc or H comes back)")

	tHelpVimMove = i18n.New(" j/k 1 つ  gg/G 先頭・最後  ctrl+d/ctrl+u 半画面  ctrl+f/ctrl+b 1 画面",
		" j/k one  gg/G top/end  ctrl+d/ctrl+u half page  ctrl+f/ctrl+b page")
	tHelpVimJump = i18n.New(" 1〜5・gt/gT タブ  ]u/[u 次・前の新しい返事  ]r/[r 次・前の自分の返事待ち  }/{ 次・前のコメント",
		" 1-5 gt/gT tabs  ]u/[u next/prev new reply  ]r/[r next/prev awaiting you  }/{ next/prev comment")
	tHelpVimDiff = i18n.New(" n/N 次・前のファイル (差分。検索中は一致)  :42 差分の右の 42 行 (無ければ近い行)",
		" n/N next/prev file (diff) or search match  :42 line 42 on the right (or nearest)")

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

// helpSections lays the key list out: the note on the keys' line, then a heading and its
// lines for each part not empty, the screen's first (openspec key-hints design.md 3 章):
// the keys the line leaves out are there.
func helpSections(l i18n.Lang, anywhere, vim, screen []string) []string {
	out := []string{tHelpHintNote.In(l)}
	for _, s := range []struct {
		head  i18n.Text
		lines []string
	}{{tHelpSecScreen, screen}, {tHelpSecAnywhere, anywhere}, {tHelpSecVim, vim}} {
		if len(s.lines) == 0 {
			continue
		}
		out = append(out, "")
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
